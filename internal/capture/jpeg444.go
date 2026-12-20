package capture

import "image"

// 本文件实现 4:4:4（无色度抽样）Baseline JPEG 编码器，专门用于屏幕共享帧。
//
// Go 标准库 image/jpeg 编码固定使用 4:2:0 色度抽样：色度分辨率只有亮度的一半，
// 屏幕上的彩色文字、图标、细线边缘会被明显抹糊。4:4:4 对每个像素保留完整的
// Y/Cb/Cr，彩色细节清晰得多，代价是色度块数量增加（编码量约为 4:2:0 的 2 倍），
// 因此这里把「采样 + DCT + 量化」按行多核并行预计算，再做顺序熵编码。
//
// 量化表、Huffman 表、zig-zag 顺序与 FDCT 取自 Go 标准库 image/jpeg（BSD 许可）
// 及 IJG jfdctint.c，仅做 4:4:4 适配与并行/定点优化。

const (
	jpegBlockSize = 64

	jpegHuffLumDC = 0
	jpegHuffLumAC = 1
	jpegHuffChrDC = 2
	jpegHuffChrAC = 3
)

type jpegQuant struct {
	quant [2][jpegBlockSize]byte   // 量化表（zig-zag 顺序），用于写 DQT 头
	recip [2][jpegBlockSize]uint64 // 量化倒数乘数（ceil(2^32 / (8*q))）
}

// unscaledQuant 为未缩放的亮度/色度量化表（zig-zag 顺序），来自 JPEG 规范 K.1 节。
var jpegUnscaledQuant = [2][jpegBlockSize]byte{
	{
		16, 11, 12, 14, 12, 10, 16, 14,
		13, 14, 18, 17, 16, 19, 24, 40,
		26, 24, 22, 22, 24, 49, 35, 37,
		29, 40, 58, 51, 61, 60, 57, 51,
		56, 55, 64, 72, 92, 78, 64, 68,
		87, 69, 55, 56, 80, 109, 81, 87,
		95, 98, 103, 104, 103, 62, 77, 113,
		121, 112, 100, 120, 92, 101, 103, 99,
	},
	{
		17, 18, 18, 24, 21, 24, 47, 26,
		26, 47, 99, 66, 56, 66, 99, 99,
		99, 99, 99, 99, 99, 99, 99, 99,
		99, 99, 99, 99, 99, 99, 99, 99,
		99, 99, 99, 99, 99, 99, 99, 99,
		99, 99, 99, 99, 99, 99, 99, 99,
		99, 99, 99, 99, 99, 99, 99, 99,
		99, 99, 99, 99, 99, 99, 99, 99,
	},
}

// jpegUnzig 把 zig-zag 序号映射到自然矩阵序号。
var jpegUnzig = [jpegBlockSize]int{
	0, 1, 8, 16, 9, 2, 3, 10,
	17, 24, 32, 25, 18, 11, 4, 5,
	12, 19, 26, 33, 40, 48, 41, 34,
	27, 20, 13, 6, 7, 14, 21, 28,
	35, 42, 49, 56, 57, 50, 43, 36,
	29, 22, 15, 23, 30, 37, 44, 51,
	58, 59, 52, 45, 38, 31, 39, 46,
	53, 60, 61, 54, 47, 55, 62, 63,
}

// jpegBitCount[i] 为 i 的二进制位宽。
var jpegBitCount = [256]byte{
	0, 1, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 4, 4, 4, 4,
	5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
	8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8, 8,
}

type jpegHuffSpec struct {
	count [16]byte
	value []byte
}

// jpegHuffSpecs 为 JPEG 规范 K.3 节的标准 Huffman 表（亮度/色度的 DC、AC）。
var jpegHuffSpecs = [4]jpegHuffSpec{
	// 亮度 DC
	{
		[16]byte{0, 1, 5, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0},
		[]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
	},
	// 亮度 AC
	{
		[16]byte{0, 2, 1, 3, 3, 2, 4, 3, 5, 5, 4, 4, 0, 0, 1, 125},
		[]byte{
			0x01, 0x02, 0x03, 0x00, 0x04, 0x11, 0x05, 0x12,
			0x21, 0x31, 0x41, 0x06, 0x13, 0x51, 0x61, 0x07,
			0x22, 0x71, 0x14, 0x32, 0x81, 0x91, 0xa1, 0x08,
			0x23, 0x42, 0xb1, 0xc1, 0x15, 0x52, 0xd1, 0xf0,
			0x24, 0x33, 0x62, 0x72, 0x82, 0x09, 0x0a, 0x16,
			0x17, 0x18, 0x19, 0x1a, 0x25, 0x26, 0x27, 0x28,
			0x29, 0x2a, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39,
			0x3a, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48, 0x49,
			0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59,
			0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69,
			0x6a, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78, 0x79,
			0x7a, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89,
			0x8a, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98,
			0x99, 0x9a, 0xa2, 0xa3, 0xa4, 0xa5, 0xa6, 0xa7,
			0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6,
			0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3, 0xc4, 0xc5,
			0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xd2, 0xd3, 0xd4,
			0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xe1, 0xe2,
			0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea,
			0xf1, 0xf2, 0xf3, 0xf4, 0xf5, 0xf6, 0xf7, 0xf8,
			0xf9, 0xfa,
		},
	},
	// 色度 DC
	{
		[16]byte{0, 3, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0},
		[]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
	},
	// 色度 AC
	{
		[16]byte{0, 2, 1, 2, 4, 4, 3, 4, 7, 5, 4, 4, 0, 1, 2, 119},
		[]byte{
			0x00, 0x01, 0x02, 0x03, 0x11, 0x04, 0x05, 0x21,
			0x31, 0x06, 0x12, 0x41, 0x51, 0x07, 0x61, 0x71,
			0x13, 0x22, 0x32, 0x81, 0x08, 0x14, 0x42, 0x91,
			0xa1, 0xb1, 0xc1, 0x09, 0x23, 0x33, 0x52, 0xf0,
			0x15, 0x62, 0x72, 0xd1, 0x0a, 0x16, 0x24, 0x34,
			0xe1, 0x25, 0xf1, 0x17, 0x18, 0x19, 0x1a, 0x26,
			0x27, 0x28, 0x29, 0x2a, 0x35, 0x36, 0x37, 0x38,
			0x39, 0x3a, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48,
			0x49, 0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58,
			0x59, 0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68,
			0x69, 0x6a, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78,
			0x79, 0x7a, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87,
			0x88, 0x89, 0x8a, 0x92, 0x93, 0x94, 0x95, 0x96,
			0x97, 0x98, 0x99, 0x9a, 0xa2, 0xa3, 0xa4, 0xa5,
			0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4,
			0xb5, 0xb6, 0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3,
			0xc4, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xd2,
			0xd3, 0xd4, 0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda,
			0xe2, 0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9,
			0xea, 0xf2, 0xf3, 0xf4, 0xf5, 0xf6, 0xf7, 0xf8,
			0xf9, 0xfa,
		},
	},
}

// jpegHuffLUT[table][value] = 码长(高 8 位) | 码字(低 24 位)
var jpegHuffLUT [4][256]uint32

func init() {
	for i, s := range jpegHuffSpecs {
		code := uint32(0)
		k := 0
		for l := 0; l < 16; l++ {
			nBits := uint32(l+1) << 24
			for j := 0; j < int(s.count[l]); j++ {
				jpegHuffLUT[i][s.value[k]] = nBits | code
				code++
				k++
			}
			code <<= 1
		}
	}
}

// buildJPEGQuant 按 JPEG 质量（1-100）缩放量化表，并预计算量化用的倒数乘数。
func buildJPEGQuant(quality int) jpegQuant {
	if quality < 1 {
		quality = 1
	} else if quality > 100 {
		quality = 100
	}
	var scale int
	if quality < 50 {
		scale = 5000 / quality
	} else {
		scale = 200 - quality*2
	}
	var t jpegQuant
	for q := 0; q < 2; q++ {
		for i := 0; i < jpegBlockSize; i++ {
			x := (int(jpegUnscaledQuant[q][i])*scale + 50) / 100
			if x < 1 {
				x = 1
			} else if x > 255 {
				x = 255
			}
			t.quant[q][i] = byte(x)
			// FDCT 输出整体放大 8 倍，量化分母为 8*q；用定点倒数乘法代替除法
			d := uint64(x * 8)
			t.recip[q][i] = (uint64(1)<<32 + d - 1) / d
		}
	}
	return t
}

// jpegQuantize 用倒数乘法把 FDCT 系数除以 8*q 并四舍五入（对称处理负数）。
func jpegQuantize(v int32, r uint64) int16 {
	neg := v < 0
	if neg {
		v = -v
	}
	q := int32((uint64(v)*r + (1 << 31)) >> 32)
	if neg {
		q = -q
	}
	return int16(q)
}

// jpegBitWriter 把 Huffman 码字按 MSB 优先写入字节流，并做 0xFF 字节填充。
type jpegBitWriter struct {
	out []byte
	acc uint32
	n   uint32
}

// put 写入 n 位码字（n <= 16）。
func (w *jpegBitWriter) put(code uint32, n uint32) {
	w.acc = w.acc<<n | code
	w.n += n
	for w.n >= 8 {
		b := byte(w.acc >> (w.n - 8))
		w.out = append(w.out, b)
		if b == 0xFF {
			w.out = append(w.out, 0x00)
		}
		w.n -= 8
	}
}

func (w *jpegBitWriter) huff(table int, v int32) {
	x := jpegHuffLUT[table][v]
	w.put(x&0xFFFFFF, x>>24)
}

// rle 输出「(run, value)」的 Huffman 编码与附加位。
func (w *jpegBitWriter) rle(table int, run, value int32) {
	a, b := value, value
	if a < 0 {
		a, b = -value, value-1
	}
	var nBits uint32
	if a < 256 {
		nBits = uint32(jpegBitCount[a])
	} else {
		nBits = 8 + uint32(jpegBitCount[a>>8])
	}
	w.huff(table, run<<4|int32(nBits))
	if nBits > 0 {
		w.put(uint32(b)&(1<<nBits-1), nBits)
	}
}

// writeBlock 对一个 8x8 块（zig-zag 顺序的量化系数）做差分 DC + RLE AC 熵编码。
func (w *jpegBitWriter) writeBlock(c []int16, dcHuff, acHuff int, prevDC int32) int32 {
	dc := int32(c[0])
	w.rle(dcHuff, 0, dc-prevDC)
	run := int32(0)
	for zig := 1; zig < jpegBlockSize; zig++ {
		ac := int32(c[zig])
		if ac == 0 {
			run++
			continue
		}
		for run > 15 {
			w.huff(acHuff, 0xF0)
			run -= 16
		}
		w.rle(acHuff, run, ac)
		run = 0
	}
	if run > 0 {
		w.huff(acHuff, 0x00)
	}
	return dc
}

type jpegBlock [jpegBlockSize]int32

// jpegFDCT 为整数正向 DCT（含电平偏移 -128），输出整体放大 8 倍。
// 取自 IJG jfdctint.c / Go image/jpeg/fdct.go。
func jpegFDCT(b *jpegBlock) {
	const (
		fix0_298631336 = 2446
		fix0_390180644 = 3196
		fix0_541196100 = 4433
		fix0_765366865 = 6270
		fix0_899976223 = 7373
		fix1_175875602 = 9633
		fix1_501321110 = 12299
		fix1_847759065 = 15137
		fix1_961570560 = 16069
		fix2_053119869 = 16819
		fix2_562915447 = 20995
		fix3_072711026 = 25172
		constBits      = 13
		pass1Bits      = 2
		centerSample   = 128
	)
	// 行变换
	for y := 0; y < 8; y++ {
		s := b[y*8 : y*8+8 : y*8+8]
		x0, x1, x2, x3 := s[0], s[1], s[2], s[3]
		x4, x5, x6, x7 := s[4], s[5], s[6], s[7]

		tmp0 := x0 + x7
		tmp1 := x1 + x6
		tmp2 := x2 + x5
		tmp3 := x3 + x4

		tmp10 := tmp0 + tmp3
		tmp12 := tmp0 - tmp3
		tmp11 := tmp1 + tmp2
		tmp13 := tmp1 - tmp2

		tmp0 = x0 - x7
		tmp1 = x1 - x6
		tmp2 = x2 - x5
		tmp3 = x3 - x4

		s[0] = (tmp10 + tmp11 - 8*centerSample) << pass1Bits
		s[4] = (tmp10 - tmp11) << pass1Bits
		z1 := (tmp12 + tmp13) * fix0_541196100
		z1 += 1 << (constBits - pass1Bits - 1)
		s[2] = (z1 + tmp12*fix0_765366865) >> (constBits - pass1Bits)
		s[6] = (z1 - tmp13*fix1_847759065) >> (constBits - pass1Bits)

		tmp10 = tmp0 + tmp3
		tmp11 = tmp1 + tmp2
		tmp12 = tmp0 + tmp2
		tmp13 = tmp1 + tmp3
		z1 = (tmp12 + tmp13) * fix1_175875602
		z1 += 1 << (constBits - pass1Bits - 1)
		tmp0 *= fix1_501321110
		tmp1 *= fix3_072711026
		tmp2 *= fix2_053119869
		tmp3 *= fix0_298631336
		tmp10 *= -fix0_899976223
		tmp11 *= -fix2_562915447
		tmp12 *= -fix0_390180644
		tmp13 *= -fix1_961570560

		tmp12 += z1
		tmp13 += z1
		s[1] = (tmp0 + tmp10 + tmp12) >> (constBits - pass1Bits)
		s[3] = (tmp1 + tmp11 + tmp13) >> (constBits - pass1Bits)
		s[5] = (tmp2 + tmp11 + tmp12) >> (constBits - pass1Bits)
		s[7] = (tmp3 + tmp10 + tmp13) >> (constBits - pass1Bits)
	}
	// 列变换
	for x := 0; x < 8; x++ {
		tmp0 := b[0*8+x] + b[7*8+x]
		tmp1 := b[1*8+x] + b[6*8+x]
		tmp2 := b[2*8+x] + b[5*8+x]
		tmp3 := b[3*8+x] + b[4*8+x]

		tmp10 := tmp0 + tmp3 + 1<<(pass1Bits-1)
		tmp12 := tmp0 - tmp3
		tmp11 := tmp1 + tmp2
		tmp13 := tmp1 - tmp2

		tmp0 = b[0*8+x] - b[7*8+x]
		tmp1 = b[1*8+x] - b[6*8+x]
		tmp2 = b[2*8+x] - b[5*8+x]
		tmp3 = b[3*8+x] - b[4*8+x]

		b[0*8+x] = (tmp10 + tmp11) >> pass1Bits
		b[4*8+x] = (tmp10 - tmp11) >> pass1Bits

		z1 := (tmp12 + tmp13) * fix0_541196100
		z1 += 1 << (constBits + pass1Bits - 1)
		b[2*8+x] = (z1 + tmp12*fix0_765366865) >> (constBits + pass1Bits)
		b[6*8+x] = (z1 - tmp13*fix1_847759065) >> (constBits + pass1Bits)

		tmp10 = tmp0 + tmp3
		tmp11 = tmp1 + tmp2
		tmp12 = tmp0 + tmp2
		tmp13 = tmp1 + tmp3
		z1 = (tmp12 + tmp13) * fix1_175875602
		z1 += 1 << (constBits + pass1Bits - 1)
		tmp0 *= fix1_501321110
		tmp1 *= fix3_072711026
		tmp2 *= fix2_053119869
		tmp3 *= fix0_298631336
		tmp10 *= -fix0_899976223
		tmp11 *= -fix2_562915447
		tmp12 *= -fix0_390180644
		tmp13 *= -fix1_961570560

		tmp12 += z1
		tmp13 += z1
		b[1*8+x] = (tmp0 + tmp10 + tmp12) >> (constBits + pass1Bits)
		b[3*8+x] = (tmp1 + tmp11 + tmp13) >> (constBits + pass1Bits)
		b[5*8+x] = (tmp2 + tmp11 + tmp12) >> (constBits + pass1Bits)
		b[7*8+x] = (tmp3 + tmp10 + tmp13) >> (constBits + pass1Bits)
	}
}

// jpeg444 是 4:4:4 JPEG 编码器状态（复用系数缓冲、头与量化表；非线程安全）。
type jpeg444 struct {
	quant  jpegQuant
	quantQ int
	header []byte
	hdrW   int
	hdrH   int
	hdrQ   int
	coeff  []int16
	out    []byte
}

// ensureQuant 在画质变化时重建量化表。
func (e *jpeg444) ensureQuant(quality int) {
	if e.quantQ == quality && quality >= 1 {
		return
	}
	e.quant = buildJPEGQuant(quality)
	e.quantQ = quality
}

// buildHeader 缓存 JPEG 头（SOI/APP0/DQT/SOF0/DHT/SOS），尺寸或画质不变时直接复用。
func (e *jpeg444) buildHeader(w, h int) {
	if e.hdrW == w && e.hdrH == h && e.hdrQ == e.quantQ && len(e.header) > 0 {
		return
	}
	b := make([]byte, 0, 512)
	// SOI
	b = append(b, 0xFF, 0xD8)
	// APP0 JFIF 1.01
	b = append(b, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00)
	// DQT：两张量化表（zig-zag 顺序）
	b = append(b, 0xFF, 0xDB, 0x00, 0x84)
	for q := 0; q < 2; q++ {
		b = append(b, byte(q))
		b = append(b, e.quant.quant[q][:]...)
	}
	// SOF0：8 位精度；三个分量采样因子全部 0x11（4:4:4，无色度抽样）
	b = append(b, 0xFF, 0xC0, 0x00, 0x11, 0x08,
		byte(h>>8), byte(h), byte(w>>8), byte(w), 0x03,
		0x01, 0x11, 0x00,
		0x02, 0x11, 0x01,
		0x03, 0x11, 0x01)
	// DHT
	length := 2
	for _, s := range jpegHuffSpecs {
		length += 1 + 16 + len(s.value)
	}
	b = append(b, 0xFF, 0xC4, byte(length>>8), byte(length))
	ids := [4]byte{0x00, 0x10, 0x01, 0x11}
	for i, s := range jpegHuffSpecs {
		b = append(b, ids[i])
		b = append(b, s.count[:]...)
		b = append(b, s.value...)
	}
	// SOS：分量 1 用表 0，分量 2/3 用表 1
	b = append(b, 0xFF, 0xDA, 0x00, 0x0C, 0x03,
		0x01, 0x00,
		0x02, 0x11,
		0x03, 0x11,
		0x00, 0x3F, 0x00)
	e.header, e.hdrW, e.hdrH, e.hdrQ = b, w, h, e.quantQ
}

// computeCoeffs 按 8x8 块把 RGBA 采样成 Y/Cb/Cr、做 FDCT 与量化，结果按 MCU 顺序
// 写入 e.coeff（每块 3 组 × 64 个 zig-zag 系数）。大画面按 MCU 行多核并行。
func (e *jpeg444) computeCoeffs(img *image.RGBA, w, h, bwN, bhN int) []int16 {
	total := bwN * bhN * 3 * jpegBlockSize
	if cap(e.coeff) < total {
		e.coeff = make([]int16, total)
	}
	coeff := e.coeff[:total]
	recip := &e.quant.recip
	parallelRows(bhN, w*h, func(by0, by1 int) {
		var yb, cbb, crb jpegBlock
		for by := by0; by < by1; by++ {
			baseY := by * 8
			for bx := 0; bx < bwN; bx++ {
				baseX := bx * 8
				for j := 0; j < 8; j++ {
					sy := baseY + j
					if sy >= h {
						sy = h - 1
					}
					row := img.Pix[sy*img.Stride:]
					off := j * 8
					for i := 0; i < 8; i++ {
						sx := baseX + i
						if sx >= w {
							sx = w - 1
						}
						o := sx * 4
						r := int32(row[o])
						g := int32(row[o+1])
						b := int32(row[o+2])
						yb[off+i] = (19595*r + 38470*g + 7471*b + 32768) >> 16
						cbb[off+i] = ((-11059*r - 21709*g + 32768*b + 32768) >> 16) + 128
						crb[off+i] = ((32768*r - 27439*g - 5329*b + 32768) >> 16) + 128
					}
				}
				jpegFDCT(&yb)
				jpegFDCT(&cbb)
				jpegFDCT(&crb)
				ci := (by*bwN + bx) * 3 * jpegBlockSize
				dst := coeff[ci : ci+3*jpegBlockSize]
				for zig := 0; zig < jpegBlockSize; zig++ {
					k := jpegUnzig[zig]
					dst[zig] = jpegQuantize(yb[k], recip[0][zig])
					dst[jpegBlockSize+zig] = jpegQuantize(cbb[k], recip[1][zig])
					dst[2*jpegBlockSize+zig] = jpegQuantize(crb[k], recip[1][zig])
				}
			}
		}
	})
	return coeff
}

// Encode 把 img 编码为 4:4:4 Baseline JPEG，返回的切片归编码器复用（下一帧会被覆盖）。
func (e *jpeg444) Encode(img *image.RGBA, quality int) []byte {
	if quality < 1 {
		quality = 1
	} else if quality > 100 {
		quality = 100
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= 0 || h <= 0 || w >= 1<<16 || h >= 1<<16 {
		return nil
	}
	e.ensureQuant(quality)
	e.buildHeader(w, h)
	bwN := (w + 7) / 8
	bhN := (h + 7) / 8
	coeff := e.computeCoeffs(img, w, h, bwN, bhN)

	out := e.out[:0]
	out = append(out, e.header...)
	wtr := jpegBitWriter{out: out}
	var dcY, dcCb, dcCr int32
	for m := 0; m < bwN*bhN; m++ {
		c := coeff[m*3*jpegBlockSize : (m+1)*3*jpegBlockSize]
		dcY = wtr.writeBlock(c[0:jpegBlockSize], jpegHuffLumDC, jpegHuffLumAC, dcY)
		dcCb = wtr.writeBlock(c[jpegBlockSize:2*jpegBlockSize], jpegHuffChrDC, jpegHuffChrAC, dcCb)
		dcCr = wtr.writeBlock(c[2*jpegBlockSize:3*jpegBlockSize], jpegHuffChrDC, jpegHuffChrAC, dcCr)
	}
	// 末尾补 1 填满最后一个字节，再写 EOI
	wtr.put(0x7F, 7)
	wtr.out = append(wtr.out, 0xFF, 0xD9)
	e.out = wtr.out
	return e.out
}
