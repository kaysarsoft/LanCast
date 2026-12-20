package capture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"runtime"
	"sync"
)

const (
	// parallelMinPixels 是启用按行并行的最小像素数（约 400x300），小画面不拆分。
	parallelMinPixels = 120000
	// maxRenderWorkers 是渲染并行的最大协程数（JPEG 编码本身仍单线程）。
	maxRenderWorkers = 4
	// sharpenAmount 是编码前锐化强度（8 位定点小数，0.34 左右）：
	// 补偿 JPEG 压缩带来的边缘发虚，让 1080P 文字与细线更清晰。
	sharpenAmount = 88
)

// Renderer 负责把一帧 BGRX 原始画面缩放、叠加鼠标指针并编码成 JPEG。
// 内部复用输出画布、缩放预计算表与编码缓冲，避免每帧重复分配与除法；
// 同时缓存「干净基帧」（不含指针的缩放结果），仅指针移动时跳过整帧缩放直接编码；
// 非线程安全，只在抓屏协程里使用。
type Renderer struct {
	dst     *image.RGBA // 缩放/换色后的干净画布（不含指针），同时作为基帧缓存
	out     *image.RGBA // 需要叠加指针时的输出画布（拷贝自 dst 再贴指针）
	jbuf    bytes.Buffer
	jpegOpt jpeg.Options

	// baseOK 表示 dst 里的干净基帧仍对应当前源画面（源未变化、尺寸一致）
	baseOK         bool
	baseSW, baseSH int
	baseOW, baseOH int

	// 缩放预计算表：源尺寸、行跨度与输出尺寸都不变时直接复用（常见情况：屏幕分辨率和设置不变）
	linOK            bool
	linBpl           int
	linSW, linSH     int
	linOutW, linOutH int
	xs0, xs1         []int32  // 水平相邻源像素的字节偏移（x*4）
	xw               []uint32 // 水平权重 0..256
	ys0, ys1         []int32  // 垂直相邻源行的起始字节偏移（y*bpl）
	yw               []uint32 // 垂直权重 0..256
}

// errNoBase 表示没有可复用的干净基帧（尚未渲染或输出尺寸已变化）。
var errNoBase = errors.New("没有可复用的基帧")

// Render 渲染并编码一帧。outW/outH 为输出尺寸（不能大于源尺寸），cur 可为 nil。
func (r *Renderer) Render(src []byte, bpl, sw, sh int, cur *Cursor, outW, outH, quality int) ([]byte, error) {
	if sw <= 0 || sh <= 0 || bpl < sw*4 || len(src) < sh*bpl {
		return nil, errors.New("无效的源画面尺寸")
	}
	if outW <= 0 || outW > sw {
		outW = sw
	}
	if outH <= 0 || outH > sh {
		outH = sh
	}
	if r.dst == nil || r.dst.Rect.Dx() != outW || r.dst.Rect.Dy() != outH {
		r.dst = image.NewRGBA(image.Rect(0, 0, outW, outH))
	}
	if outW == sw && outH == sh {
		r.copySwap(src, bpl, sw, sh)
	} else {
		r.scaleBilinear(src, bpl, sw, sh, outW, outH)
	}
	r.baseOK = true
	r.baseSW, r.baseSH, r.baseOW, r.baseOH = sw, sh, outW, outH
	return r.encode(cur, outW, outH, quality)
}

// RenderCursor 在源画面未变化、仅鼠标指针移动（或显隐）时复用缓存的干净基帧：
// 跳过整帧缩放/换色，只做指针叠加与 JPEG 编码；基帧不存在或尺寸已变化时返回错误，
// 调用方应退回 Render 走完整渲染。
func (r *Renderer) RenderCursor(cur *Cursor, outW, outH, quality int) ([]byte, error) {
	if !r.baseOK || r.dst == nil {
		return nil, errNoBase
	}
	if outW <= 0 || outW > r.baseSW {
		outW = r.baseSW
	}
	if outH <= 0 || outH > r.baseSH {
		outH = r.baseSH
	}
	if outW != r.baseOW || outH != r.baseOH {
		return nil, errNoBase
	}
	return r.encode(cur, outW, outH, quality)
}

// encode 把干净基帧锐化后与指针合成到输出画布，再编码为 JPEG。
func (r *Renderer) encode(cur *Cursor, outW, outH, quality int) ([]byte, error) {
	if r.out == nil || r.out.Rect.Dx() != outW || r.out.Rect.Dy() != outH {
		r.out = image.NewRGBA(image.Rect(0, 0, outW, outH))
	}
	// 基帧 -> 输出画布：同时完成锐化，避免 JPEG 压缩后文字发虚
	sharpenRGBA(r.dst, r.out)
	if cur != nil && cur.W > 0 && cur.H > 0 && len(cur.RGBA) >= cur.W*cur.H*4 {
		pasteCursor(r.out, cur, float64(outW)/float64(r.baseSW), float64(outH)/float64(r.baseSH))
	}
	r.jbuf.Reset()
	r.jpegOpt.Quality = quality
	if err := jpeg.Encode(&r.jbuf, r.out, &r.jpegOpt); err != nil {
		return nil, err
	}
	// jpeg 结果会被 Hub 持有到下一帧，必须拷贝出缓冲再返回
	out := make([]byte, r.jbuf.Len())
	copy(out, r.jbuf.Bytes())
	return out, nil
}

// parallelRows 把 rows 行按像素量决定是否拆分到多个 CPU 核心并行处理：
// 大画面（如 1080p 及以上）按行切块并行，小画面直接单协程，避免无意义的调度开销。
func parallelRows(rows, pixels int, fn func(y0, y1 int)) {
	workers := 1
	if pixels >= parallelMinPixels && rows > 1 {
		workers = runtime.GOMAXPROCS(0)
		if workers > maxRenderWorkers {
			workers = maxRenderWorkers
		}
		if workers > rows {
			workers = rows
		}
	}
	if workers <= 1 {
		fn(0, rows)
		return
	}
	per := (rows + workers - 1) / workers
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		y0 := w * per
		y1 := y0 + per
		if y1 > rows {
			y1 = rows
		}
		if y0 >= y1 {
			break
		}
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			fn(a, b)
		}(y0, y1)
	}
	wg.Wait()
}

// copySwap 原尺寸：BGRX -> RGBA（不缩放）。
// 按 32 位小端字读写，比逐字节赋值快数倍；目标平台（windows/linux/darwin 的 amd64/arm64）均为小端。
func (r *Renderer) copySwap(src []byte, bpl, sw, sh int) {
	dst := r.dst
	parallelRows(sh, sw*sh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			srow := src[y*bpl : y*bpl+sw*4]
			drow := dst.Pix[y*dst.Stride : y*dst.Stride+sw*4]
			for x := 0; x < sw; x++ {
				// 源像素小端布局 [B,G,R,X]；目标 RGBA 小端布局 [R,G,B,A]
				s := binary.LittleEndian.Uint32(srow[x*4:])
				v := 0xFF000000 | (s&0xFF)<<16 | (s & 0xFF00) | (s>>16)&0xFF
				binary.LittleEndian.PutUint32(drow[x*4:], v)
			}
		}
	})
}

// buildScaleTables 计算并缓存双线性缩放的采样位置与权重（8 位定点小数 0..256，整数运算）。
// 目标像素中心反推源坐标：(dx+0.5)*sw/outW - 0.5，再转成 8 位定点。
func (r *Renderer) buildScaleTables(bpl, sw, sh, outW, outH int) {
	if r.linOK && r.linBpl == bpl && r.linSW == sw && r.linSH == sh && r.linOutW == outW && r.linOutH == outH {
		return
	}
	if cap(r.xs0) < outW {
		r.xs0 = make([]int32, outW)
		r.xs1 = make([]int32, outW)
		r.xw = make([]uint32, outW)
	} else {
		r.xs0, r.xs1, r.xw = r.xs0[:outW], r.xs1[:outW], r.xw[:outW]
	}
	if cap(r.ys0) < outH {
		r.ys0 = make([]int32, outH)
		r.ys1 = make([]int32, outH)
		r.yw = make([]uint32, outH)
	} else {
		r.ys0, r.ys1, r.yw = r.ys0[:outH], r.ys1[:outH], r.yw[:outH]
	}

	maxX := int64(sw-1) << 8
	for dx := 0; dx < outW; dx++ {
		fx := ((int64(dx)*2+1)*int64(sw)<<7)/int64(outW) - 128
		if fx < 0 {
			fx = 0
		}
		if fx > maxX {
			fx = maxX
		}
		i := int32(fx >> 8)
		j := i + 1
		if j >= int32(sw) {
			j = int32(sw - 1)
		}
		r.xs0[dx], r.xs1[dx], r.xw[dx] = i*4, j*4, uint32(fx&0xFF)
	}
	maxY := int64(sh-1) << 8
	for dy := 0; dy < outH; dy++ {
		fy := ((int64(dy)*2+1)*int64(sh)<<7)/int64(outH) - 128
		if fy < 0 {
			fy = 0
		}
		if fy > maxY {
			fy = maxY
		}
		y0 := int32(fy >> 8)
		y1 := y0 + 1
		if y1 >= int32(sh) {
			y1 = int32(sh - 1)
		}
		r.ys0[dy], r.ys1[dy], r.yw[dy] = y0*int32(bpl), y1*int32(bpl), uint32(fy&0xFF)
	}
	r.linOK = true
	r.linBpl, r.linSW, r.linSH, r.linOutW, r.linOutH = bpl, sw, sh, outW, outH
}

// scaleBilinear 双线性缩放：源 BGRX -> 目标 RGBA。
// 四个抽头的权重总和恒为 65536（8 位定点 × 8 位定点）。
func (r *Renderer) scaleBilinear(src []byte, bpl, sw, sh, outW, outH int) {
	r.buildScaleTables(bpl, sw, sh, outW, outH)
	xs0, xs1, xw := r.xs0, r.xs1, r.xw
	ys0, ys1, yw := r.ys0, r.ys1, r.yw
	dst := r.dst
	parallelRows(outH, outW*outH, func(y0, y1 int) {
		for dy := y0; dy < y1; dy++ {
			rowA := src[ys0[dy]:]
			rowB := src[ys1[dy]:]
			wy := yw[dy]
			wy0 := 256 - wy
			drow := dst.Pix[dy*dst.Stride:]
			for dx := 0; dx < outW; dx++ {
				i0, i1 := xs0[dx], xs1[dx]
				w1 := xw[dx]
				w0 := 256 - w1
				a00 := w0 * wy0 // 左上
				a01 := w1 * wy0 // 右上
				a10 := w0 * wy  // 左下
				a11 := w1 * wy  // 右下
				// BGRX 布局：offset+0=B, +1=G, +2=R
				b := (uint32(rowA[i0])*a00 + uint32(rowA[i1])*a01 + uint32(rowB[i0])*a10 + uint32(rowB[i1])*a11 + 32768) >> 16
				g := (uint32(rowA[i0+1])*a00 + uint32(rowA[i1+1])*a01 + uint32(rowB[i0+1])*a10 + uint32(rowB[i1+1])*a11 + 32768) >> 16
				rr := (uint32(rowA[i0+2])*a00 + uint32(rowA[i1+2])*a01 + uint32(rowB[i0+2])*a10 + uint32(rowB[i1+2])*a11 + 32768) >> 16
				d := drow[dx*4 : dx*4+4 : dx*4+4]
				d[0], d[1], d[2], d[3] = byte(rr), byte(g), byte(b), 0xFF
			}
		}
	})
}

// sharpenRGBA 对 src 做轻度拉普拉斯锐化写到 dst（保持基帧不变，便于指针移动时复用）。
// 逐通道用十字邻域计算：out = center + (4*center - 左 - 右 - 上 - 下) * sharpenAmount / 256，
// 平坦区域差值接近 0 不受影响，仅增强文字/线条边缘；大画面按行并行。
func sharpenRGBA(src, dst *image.RGBA) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			yUp := y - 1
			if yUp < 0 {
				yUp = 0
			}
			yDn := y + 1
			if yDn >= h {
				yDn = h - 1
			}
			row := y * src.Stride
			rowU := yUp * src.Stride
			rowD := yDn * src.Stride
			drow := y * dst.Stride
			for x := 0; x < w; x++ {
				xL := x - 1
				if xL < 0 {
					xL = 0
				}
				xR := x + 1
				if xR >= w {
					xR = w - 1
				}
				o := row + x*4
				ol, or := row+xL*4, row+xR*4
				ou, od := rowU+x*4, rowD+x*4
				do := drow + x*4
				for c := 0; c < 3; c++ {
					cc := int32(src.Pix[o+c])
					lap := 4*cc - int32(src.Pix[ol+c]) - int32(src.Pix[or+c]) - int32(src.Pix[ou+c]) - int32(src.Pix[od+c])
					v := cc + (lap*sharpenAmount)>>8
					if v < 0 {
						v = 0
					} else if v > 255 {
						v = 255
					}
					dst.Pix[do+c] = uint8(v)
				}
				dst.Pix[do+3] = 0xFF
			}
		}
	})
}

// pasteCursor 把鼠标指针按缩放比例贴到输出画布上（最近邻缩放 + 透明度混合）。
func pasteCursor(dst *image.RGBA, cur *Cursor, sx, sy float64) {
	left := float64(cur.X-cur.HotX) * sx
	top := float64(cur.Y-cur.HotY) * sy
	dw := int(math.Round(float64(cur.W) * sx))
	dh := int(math.Round(float64(cur.H) * sy))
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dx0 := int(math.Round(left))
	dy0 := int(math.Round(top))
	W, H := dst.Rect.Dx(), dst.Rect.Dy()
	for j := 0; j < dh; j++ {
		y := dy0 + j
		if y < 0 || y >= H {
			continue
		}
		srow := (j * cur.H / dh) * cur.W * 4
		drow := y * dst.Stride
		for i := 0; i < dw; i++ {
			x := dx0 + i
			if x < 0 || x >= W {
				continue
			}
			s := srow + (i*cur.W/dw)*4
			a := uint32(cur.RGBA[s+3])
			if a == 0 {
				continue
			}
			d := drow + x*4
			if a == 255 {
				dst.Pix[d], dst.Pix[d+1], dst.Pix[d+2] = cur.RGBA[s], cur.RGBA[s+1], cur.RGBA[s+2]
				continue
			}
			ia := 255 - a
			dst.Pix[d] = uint8((uint32(cur.RGBA[s])*a + uint32(dst.Pix[d])*ia + 127) / 255)
			dst.Pix[d+1] = uint8((uint32(cur.RGBA[s+1])*a + uint32(dst.Pix[d+1])*ia + 127) / 255)
			dst.Pix[d+2] = uint8((uint32(cur.RGBA[s+2])*a + uint32(dst.Pix[d+2])*ia + 127) / 255)
		}
	}
}
