package capture

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func jpegDecodeImage(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	return img
}

// makeColorStripes 生成 1 像素宽的红蓝交替竖条 + 彩色细线，模拟屏幕上的彩色文字/图标。
func makeColorStripes(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.RGBA
			switch {
			case x%2 == 0:
				c = color.RGBA{255, 30, 20, 255}
			default:
				c = color.RGBA{20, 40, 255, 255}
			}
			if y > h/2 {
				c = color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 160, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestJPEG444RoundTrip(t *testing.T) {
	const w, h = 97, 53
	img := makeColorStripes(w, h)
	var enc jpeg444
	data := enc.Encode(img, 95)
	if len(data) < 200 || data[0] != 0xFF || data[1] != 0xD8 || data[len(data)-2] != 0xFF || data[len(data)-1] != 0xD9 {
		t.Fatalf("JPEG 头尾标记异常，len=%d", len(data))
	}
	// SOF0 中三个分量采样因子均应为 0x11（4:4:4）
	sof := []byte{0xFF, 0xC0, 0x00, 0x11, 0x08, 0x00, byte(h), 0x00, byte(w), 0x03, 0x01, 0x11, 0x00, 0x02, 0x11, 0x01, 0x03, 0x11, 0x01}
	if !bytes.Contains(data, sof) {
		t.Fatalf("SOF0 不是 4:4:4 采样")
	}
	dec := jpegDecodeImage(t, data)
	if b := dec.Bounds(); b.Dx() != w || b.Dy() != h {
		t.Fatalf("解码尺寸 %dx%d，期望 %dx%d", b.Dx(), b.Dy(), w, h)
	}

	var sumErr float64
	var n int
	var redDiff, blueDiff float64
	var cnt int
	for y := 0; y < h/2; y++ {
		for x := 0; x < w; x++ {
			or, og, ob, _ := img.At(x, y).RGBA()
			r, g, b, _ := dec.At(x, y).RGBA()
			dr, dg, db := float64(r>>8)-float64(or>>8), float64(g>>8)-float64(og>>8), float64(b>>8)-float64(ob>>8)
			sumErr += (absF(dr) + absF(dg) + absF(db)) / 3
			n++
			if x%2 == 0 {
				redDiff += float64(r>>8) - float64(b>>8)
			} else {
				blueDiff += float64(r>>8) - float64(b>>8)
			}
			cnt++
		}
	}
	meanErr := sumErr / float64(n)
	redMean := redDiff / float64(cnt/2)
	blueMean := blueDiff / float64(cnt/2)
	t.Logf("444 平均误差 %.2f，红条 R-B=%.1f，蓝条 R-B=%.1f，字节 %d", meanErr, redMean, blueMean, len(data))
	if meanErr > 20 {
		t.Fatalf("平均像素误差过大: %.2f", meanErr)
	}
	if redMean < 90 || blueMean > -90 {
		t.Fatalf("相邻 1px 红蓝色条被抹糊: 红 %.1f / 蓝 %.1f", redMean, blueMean)
	}
}

// TestJPEG444ChromaSharperThan420 对比同画质下标准库 4:2:0 与本编码器 4:4:4 的彩色细节误差。
func TestJPEG444ChromaSharperThan420(t *testing.T) {
	const w, h = 128, 64
	img := makeColorStripes(w, h)

	var enc jpeg444
	data444 := enc.Encode(img, 95)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}

	// 只看上半部分 1px 红蓝交替条的色差 |(R-B) - 原始 (R-B)| 均值
	errOf := func(dec image.Image) float64 {
		var sum float64
		for y := 0; y < h/2; y++ {
			for x := 0; x < w; x++ {
				r, _, b, _ := dec.At(x, y).RGBA()
				orig := 1.0 // 红条 R-B = 235
				if x%2 == 1 {
					orig = -1 // 蓝条 R-B = -235
				}
				got := (float64(r>>8) - float64(b>>8)) / 235.0
				sum += absF(got - orig)
			}
		}
		return sum / float64((h/2)*w)
	}
	e444 := errOf(jpegDecodeImage(t, data444))
	e420 := errOf(jpegDecodeImage(t, buf.Bytes()))
	t.Logf("彩色细节误差 444=%.3f 420=%.3f，字节 444=%d 420=%d", e444, e420, len(data444), buf.Len())
	if e444 >= e420*0.75 {
		t.Fatalf("4:4:4 彩色细节未明显优于 4:2:0: 444=%.3f 420=%.3f", e444, e420)
	}
}

func TestJPEG444SizesAndQualities(t *testing.T) {
	sizes := [][2]int{{1, 1}, {7, 7}, {8, 8}, {17, 9}, {33, 65}, {64, 48}}
	qualities := []int{1, 50, 95, 100}
	var enc jpeg444
	for _, s := range sizes {
		img := makeColorStripes(s[0], s[1])
		for _, q := range qualities {
			data := enc.Encode(img, q)
			dec := jpegDecodeImage(t, data)
			if b := dec.Bounds(); b.Dx() != s[0] || b.Dy() != s[1] {
				t.Fatalf("尺寸 %dx%d q=%d 解码得到 %dx%d", s[0], s[1], q, b.Dx(), b.Dy())
			}
		}
	}
}

// TestRendererUses444 确认渲染出口确实是 4:4:4（SOF0 采样因子 0x11）。
func TestRendererUses444(t *testing.T) {
	const w, h = 64, 32
	src := makeTestFrame(w, h)
	r := &Renderer{}
	jpg, err := r.Render(src, w*4, w, h, nil, w, h, 95)
	if err != nil {
		t.Fatal(err)
	}
	sof := []byte{0xFF, 0xC0, 0x00, 0x11, 0x08, 0x00, byte(h), 0x00, byte(w), 0x03, 0x01, 0x11, 0x00, 0x02, 0x11, 0x01, 0x03, 0x11, 0x01}
	if !bytes.Contains(jpg, sof) {
		t.Fatalf("Renderer 输出不是 4:4:4 JPEG")
	}
	jpegDecodeImage(t, jpg)
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// benchmarkJPEGInput 构造接近桌面截图的测试图：渐变背景 + 块状窗口 + 密集文字状细线，
// 比纯随机噪声更接近实际屏幕内容（真实帧会有大片平坦区域）。
func benchmarkJPEGInput(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			o := x * 4
			// 背景：偏暗的柔和渐变
			r, g, b := uint8(18+x/16), uint8(22+y/16), uint8(28+x/94)
			// 几个浅色“窗口”与深色“文字行”
			switch {
			case x > 120 && x < 900 && y > 90 && y < 700:
				r, g, b = 238, 240, 243
				if y%18 < 2 || (x%23 < 2 && y%18 < 12) {
					r, g, b = 34, 38, 46 // 文字/线条
				} else if x > 700 && y > 120 && y < 360 {
					r, g, b = uint8(x/4), uint8(y/3), 180 // 彩色图表区域
				}
			case x > 980 && x < 1800 && y > 80 && y < 520:
				r, g, b = 24, 30, 40
				if (x+y)%29 < 3 || y%37 < 2 {
					r, g, b = 90, 220, 150
				}
			}
			row[o], row[o+1], row[o+2], row[o+3] = r, g, b, 0xFF
		}
	}
	return img
}

func BenchmarkJPEG444Encode1080p(b *testing.B) {
	img := benchmarkJPEGInput(1920, 1080)
	var enc jpeg444
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = enc.Encode(img, 95)
	}
}

func BenchmarkStdJPEG420Encode1080p(b *testing.B) {
	img := benchmarkJPEGInput(1920, 1080)
	var buf bytes.Buffer
	opt := jpeg.Options{Quality: 95}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		if err := jpeg.Encode(&buf, img, &opt); err != nil {
			b.Fatal(err)
		}
	}
}
