package capture

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
)

// Renderer 负责把一帧 BGRX 原始画面缩放、叠加鼠标指针并编码成 JPEG。
// 内部复用输出画布与编码缓冲，避免每帧分配大块内存；非线程安全，只在一个协程里用。
type Renderer struct {
	dst  *image.RGBA
	jbuf bytes.Buffer
}

// Render 渲染并编码一帧。outW/outH 为输出尺寸（不能大于源尺寸），cur 可为 nil。
func (r *Renderer) Render(src []byte, bpl, sw, sh int, cur *Cursor, outW, outH, quality int) ([]byte, error) {
	if outW > sw {
		outW = sw
	}
	if outH > sh {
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
	if cur != nil && cur.W > 0 && cur.H > 0 && len(cur.RGBA) >= cur.W*cur.H*4 {
		pasteCursor(r.dst, cur, float64(outW)/float64(sw), float64(outH)/float64(sh))
	}
	r.jbuf.Reset()
	if err := jpeg.Encode(&r.jbuf, r.dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	out := make([]byte, r.jbuf.Len())
	copy(out, r.jbuf.Bytes())
	return out, nil
}

// copySwap 原尺寸：BGRX -> RGBA（一字不缩放）。
func (r *Renderer) copySwap(src []byte, bpl, sw, sh int) {
	dst := r.dst
	for y := 0; y < sh; y++ {
		srow := src[y*bpl : y*bpl+sw*4]
		drow := dst.Pix[y*dst.Stride : y*dst.Stride+sw*4]
		for x := 0; x < sw; x++ {
			s := srow[x*4 : x*4+4 : x*4+4]
			d := drow[x*4 : x*4+4 : x*4+4]
			d[0], d[1], d[2], d[3] = s[2], s[1], s[0], 0xFF
		}
	}
}

// scaleBilinear 双线性缩放：源 BGRX -> 目标 RGBA。
// 权重用 8 位定点小数（0..256）表示，整数运算，速度较快且画质平滑。
func (r *Renderer) scaleBilinear(src []byte, bpl, sw, sh, outW, outH int) {
	dst := r.dst
	xs0 := make([]int32, outW)
	xs1 := make([]int32, outW)
	wx := make([]uint32, outW)
	maxX := int64(sw-1) << 8
	for dx := 0; dx < outW; dx++ {
		// 以目标像素中心反推源坐标 (dx+0.5)*sw/outW - 0.5，再转成 8 位定点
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
		xs0[dx], xs1[dx], wx[dx] = i, j, uint32(fx&0xFF)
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
		wy := uint32(fy & 0xFF)
		wy0 := 256 - wy
		rowA := src[int(y0)*bpl:]
		rowB := src[int(y1)*bpl:]
		drow := dst.Pix[dy*dst.Stride:]
		for dx := 0; dx < outW; dx++ {
			i0 := int(xs0[dx]) * 4
			i1 := int(xs1[dx]) * 4
			w1 := wx[dx]
			w0 := 256 - w1
			// 四个角像素的权重（总和恒为 65536）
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
