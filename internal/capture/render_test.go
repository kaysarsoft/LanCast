package capture

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"runtime"
	"testing"
)

func makeTestFrame(sw, sh int) []byte {
	bpl := sw * 4
	src := make([]byte, bpl*sh)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			o := y*bpl + x*4
			src[o+0] = byte((x*17 + y*5) % 256) // B
			src[o+1] = byte((x*7 + y*13) % 256) // G
			src[o+2] = byte((x*3 + y*11) % 256) // R
			src[o+3] = 0xFF                     // X（不参与转换）
		}
	}
	return src
}

func TestCopySwap(t *testing.T) {
	sw, sh, bpl := 2, 2, 2*4
	src := []byte{
		10, 20, 30, 255, 1, 2, 3, 0,
		250, 251, 252, 128, 0, 0, 0, 255,
	}
	r := &Renderer{dst: image.NewRGBA(image.Rect(0, 0, sw, sh))}
	r.copySwap(src, bpl, sw, sh)
	want := []byte{
		30, 20, 10, 255, 3, 2, 1, 255,
		252, 251, 250, 255, 0, 0, 0, 255,
	}
	if !bytes.Equal(r.dst.Pix, want) {
		t.Fatalf("copySwap 结果不正确\n got: %v\nwant: %v", r.dst.Pix, want)
	}
}

// refScaleBilinear 是浮点参考实现，用来校验 8 位定点缩放的像素结果。
func refScaleBilinear(src []byte, bpl, sw, sh, outW, outH int) []byte {
	out := make([]byte, outW*outH*4)
	for dy := 0; dy < outH; dy++ {
		fy := (float64(dy)+0.5)*float64(sh)/float64(outH) - 0.5
		if fy < 0 {
			fy = 0
		}
		if fy > float64(sh-1) {
			fy = float64(sh - 1)
		}
		y0 := int(fy)
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := fy - float64(y0)
		for dx := 0; dx < outW; dx++ {
			fx := (float64(dx)+0.5)*float64(sw)/float64(outW) - 0.5
			if fx < 0 {
				fx = 0
			}
			if fx > float64(sw-1) {
				fx = float64(sw - 1)
			}
			x0 := int(fx)
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := fx - float64(x0)
			for c := 0; c < 3; c++ {
				a := float64(src[y0*bpl+x0*4+c])
				b := float64(src[y0*bpl+x1*4+c])
				d := float64(src[y1*bpl+x0*4+c])
				e := float64(src[y1*bpl+x1*4+c])
				top := a*(1-wx) + b*wx
				bot := d*(1-wx) + e*wx
				v := int(math.Round(top*(1-wy) + bot*wy))
				if v < 0 {
					v = 0
				}
				if v > 255 {
					v = 255
				}
				o := dy*outW*4 + dx*4
				switch c {
				case 0:
					out[o+2] = byte(v) // B -> RGBA 第三字节
				case 1:
					out[o+1] = byte(v)
				case 2:
					out[o+0] = byte(v) // R -> RGBA 第一字节
				}
			}
			out[dy*outW*4+dx*4+3] = 0xFF
		}
	}
	return out
}

func TestScaleBilinearMatchesReference(t *testing.T) {
	cases := []struct {
		sw, sh, ow, oh int
	}{
		{7, 5, 5, 4}, // 缩小
		{5, 4, 8, 6}, // 放大
		{8, 6, 8, 6}, // 同尺寸
		{9, 7, 4, 9}, // 宽高比例不同
		{6, 6, 1, 1}, // 极小输出
	}
	for _, c := range cases {
		src := makeTestFrame(c.sw, c.sh)
		r := &Renderer{}
		r.dst = image.NewRGBA(image.Rect(0, 0, c.ow, c.oh))
		r.scaleBilinear(src, c.sw*4, c.sw, c.sh, c.ow, c.oh)
		got := append([]byte(nil), r.dst.Pix...)
		want := refScaleBilinear(src, c.sw*4, c.sw, c.sh, c.ow, c.oh)
		if len(got) != len(want) {
			t.Fatalf("尺寸 %v: 输出长度 %d != %d", c, len(got), len(want))
		}
		for i := range want {
			diff := int(got[i]) - int(want[i])
			if diff < 0 {
				diff = -diff
			}
			// 定点与浮点参考允许 ±2 的舍入误差
			if diff > 2 {
				t.Fatalf("尺寸 %v: 像素字节 %d 差异 %d（got %d want %d）", c, i, diff, got[i], want[i])
			}
		}

		// 相同尺寸再调一次：走缓存表，结果必须完全一致
		r2 := image.NewRGBA(image.Rect(0, 0, c.ow, c.oh))
		r.dst = r2
		r.scaleBilinear(src, c.sw*4, c.sw, c.sh, c.ow, c.oh)
		if !bytes.Equal(got, r.dst.Pix) {
			t.Fatalf("尺寸 %v: 复用预计算表后的输出与首次不一致", c)
		}
	}
}

func TestRenderJPEG(t *testing.T) {
	sw, sh := 24, 16
	src := makeTestFrame(sw, sh)
	r := &Renderer{}
	cur := &Cursor{
		X: 12, Y: 8, W: 4, H: 4, HotX: 2, HotY: 2, Serial: 7,
		RGBA: bytes.Repeat([]byte{255, 255, 255, 255}, 16),
	}

	// 缩放输出（缓存表建立 + 复用）
	for i, dims := range [][2]int{{12, 8}, {12, 8}, {20, 14}, {24, 16}} {
		jpg, err := r.Render(src, sw*4, sw, sh, cur, dims[0], dims[1], 80)
		if err != nil {
			t.Fatalf("第 %d 次 Render 失败: %v", i, err)
		}
		img, err := jpeg.Decode(bytes.NewReader(jpg))
		if err != nil {
			t.Fatalf("第 %d 次 JPEG 解码失败: %v", i, err)
		}
		if img.Bounds().Dx() != dims[0] || img.Bounds().Dy() != dims[1] {
			t.Fatalf("第 %d 次输出尺寸 %dx%d，期望 %dx%d", i, img.Bounds().Dx(), img.Bounds().Dy(), dims[0], dims[1])
		}
	}

	// 非法的源尺寸应返回错误而不是越界 panic
	if _, err := r.Render(src, sw*4, sw, sh+1, nil, 12, 8, 75); err == nil {
		t.Fatal("源尺寸不足时应返回错误")
	}
	// 输出尺寸超过源尺寸时收敛到源尺寸
	jpg, err := r.Render(src, sw*4, sw, sh, nil, 100, 100, 75)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil || img.Bounds().Dx() != sw || img.Bounds().Dy() != sh {
		t.Fatalf("超限输出应收敛到源尺寸，实际 %v err=%v", img.Bounds(), err)
	}
}

// TestRenderCursorReusesBase 验证：源画面不变、仅指针变化时复用基帧的结果与完整渲染完全一致，
// 且基帧缺失或输出尺寸变化时返回错误以便调用方退回完整渲染。
func TestRenderCursorReusesBase(t *testing.T) {
	sw, sh := 32, 24
	src := makeTestFrame(sw, sh)
	cur1 := &Cursor{X: 10, Y: 8, W: 4, H: 4, HotX: 2, HotY: 2, Serial: 1,
		RGBA: bytes.Repeat([]byte{255, 255, 255, 255}, 16)}
	cur2 := &Cursor{X: 20, Y: 14, W: 4, H: 4, HotX: 2, HotY: 2, Serial: 2,
		RGBA: bytes.Repeat([]byte{0, 0, 0, 128}, 16)}
	cur3 := &Cursor{X: 2, Y: 2, W: 4, H: 4, HotX: 2, HotY: 2, Serial: 3,
		RGBA: bytes.Repeat([]byte{255, 0, 0, 255}, 16)}

	r := &Renderer{}
	if _, err := r.RenderCursor(cur1, 24, 18, 80); err == nil {
		t.Fatal("尚未渲染基帧时 RenderCursor 应返回错误")
	}
	if _, err := r.Render(src, sw*4, sw, sh, cur1, 24, 18, 80); err != nil {
		t.Fatal(err)
	}
	check := func(cur *Cursor, r *Renderer) {
		t.Helper()
		got, err := r.RenderCursor(cur, 24, 18, 80)
		if err != nil {
			t.Fatalf("RenderCursor 失败: %v", err)
		}
		full := &Renderer{}
		want, err := full.Render(src, sw*4, sw, sh, cur, 24, 18, 80)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatal("RenderCursor 复用基帧的结果与完整渲染不一致")
		}
	}
	check(cur2, r)
	check(cur3, r)
	// 无指针时直接编码干净基帧
	if _, err := r.RenderCursor(nil, 24, 18, 80); err != nil {
		t.Fatalf("无指针 RenderCursor 失败: %v", err)
	}
	// 输出尺寸变化后基帧失效：必须报错让调用方走完整渲染
	if _, err := r.RenderCursor(cur3, 16, 12, 80); err == nil {
		t.Fatal("输出尺寸变化后 RenderCursor 应返回错误")
	}
	if _, err := r.Render(src, sw*4, sw, sh, cur3, 16, 12, 80); err != nil {
		t.Fatal(err)
	}
	check2, err := r.RenderCursor(cur2, 16, 12, 80)
	if err != nil {
		t.Fatalf("重新渲染基帧后 RenderCursor 失败: %v", err)
	}
	full := &Renderer{}
	want, err := full.Render(src, sw*4, sw, sh, cur2, 16, 12, 80)
	if err != nil || !bytes.Equal(check2, want) {
		t.Fatalf("尺寸变化后 RenderCursor 与完整渲染不一致: err=%v", err)
	}
}

// TestSharpenRGBA 验证锐化：平坦区域保持不变，边缘对比度提升，输出 alpha 恒为 255。
func TestSharpenRGBA(t *testing.T) {
	const w, h = 16, 8
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := byte(100)
			if x >= w/2 {
				v = 150 // 竖直边缘
			}
			o := y*src.Stride + x*4
			src.Pix[o], src.Pix[o+1], src.Pix[o+2], src.Pix[o+3] = v, v, v, 255
		}
	}
	sharpenRGBA(src, dst)
	// 远离边缘的平坦区域不变
	for _, p := range [][2]int{{2, 2}, {3, 5}, {w - 3, 2}, {w - 2, 5}} {
		o := p[1]*dst.Stride + p[0]*4
		if dst.Pix[o] != src.Pix[o] {
			t.Fatalf("平坦像素 (%d,%d) 被改动: %d -> %d", p[0], p[1], src.Pix[o], dst.Pix[o])
		}
	}
	// 边缘两侧应被增强（暗侧更暗、亮侧更亮）
	left := 2*dst.Stride + (w/2-1)*4
	right := 2*dst.Stride + (w/2)*4
	if !(dst.Pix[left] < 100 && dst.Pix[right] > 150) {
		t.Fatalf("边缘锐化不足: 左 %d（期望 <100），右 %d（期望 >150）", dst.Pix[left], dst.Pix[right])
	}
	for i := 3; i < len(dst.Pix); i += 4 {
		if dst.Pix[i] != 0xFF {
			t.Fatalf("输出 alpha 异常 at %d: %d", i, dst.Pix[i])
		}
	}
}

func BenchmarkCopySwap1080p(b *testing.B) {
	sw, sh := 1920, 1080
	src := makeTestFrame(sw, sh)
	r := &Renderer{dst: image.NewRGBA(image.Rect(0, 0, sw, sh))}
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.copySwap(src, sw*4, sw, sh)
	}
}

func BenchmarkRender1080pTo810p(b *testing.B) {
	sw, sh, ow, oh := 1920, 1080, 1440, 810
	src := makeTestFrame(sw, sh)
	r := &Renderer{}
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := r.Render(src, sw*4, sw, sh, nil, ow, oh, 75); err != nil {
			b.Fatal(err)
		}
	}
}

// TestParallelPaths 验证大画面并行渲染路径与单协程结果完全一致（覆盖缩放与 1:1 换色）。
func TestParallelPaths(t *testing.T) {
	sw, sh := 640, 480
	src := makeTestFrame(sw, sh)
	prev := runtime.GOMAXPROCS(4)
	defer runtime.GOMAXPROCS(prev)

	scale := func(n int) []byte {
		runtime.GOMAXPROCS(n)
		r := &Renderer{}
		r.dst = image.NewRGBA(image.Rect(0, 0, 480, 360))
		r.scaleBilinear(src, sw*4, sw, sh, 480, 360)
		return append([]byte(nil), r.dst.Pix...)
	}
	if a, b := scale(4), scale(1); !bytes.Equal(a, b) {
		t.Fatal("并行缩放的输出与单协程不一致")
	}

	swap := func(n int) []byte {
		runtime.GOMAXPROCS(n)
		r := &Renderer{}
		r.dst = image.NewRGBA(image.Rect(0, 0, sw, sh))
		r.copySwap(src, sw*4, sw, sh)
		return append([]byte(nil), r.dst.Pix...)
	}
	if a, b := swap(4), swap(1); !bytes.Equal(a, b) {
		t.Fatal("并行 copySwap 的输出与单协程不一致")
	}
}

// BenchmarkRenderCursorOnly1080p 测「仅指针移动」路径：复用基帧，只做贴指针 + JPEG 编码。
func BenchmarkRenderCursorOnly1080p(b *testing.B) {
	sw, sh, ow, oh := 1920, 1080, 1440, 810
	src := makeTestFrame(sw, sh)
	cur := &Cursor{X: 900, Y: 500, W: 32, H: 32, HotX: 4, HotY: 4, Serial: 1,
		RGBA: bytes.Repeat([]byte{255, 255, 255, 255}, 32*32)}
	r := &Renderer{}
	if _, err := r.Render(src, sw*4, sw, sh, cur, ow, oh, 75); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cur.X = 900 + i%200
		if _, err := r.RenderCursor(cur, ow, oh, 75); err != nil {
			b.Fatal(err)
		}
	}
}
