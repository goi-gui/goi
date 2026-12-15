package img

import (
	"bytes"
	"testing"

	"github.com/goi-gui/goi/internal/widecolor"
)

func perfHDRBytes(w, h int) []byte {
	var b bytes.Buffer
	b.WriteString("#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n")
	b.WriteString("-Y 64 +X 96\n")
	// New-style RLE scanlines for 96 columns: each channel is one literal run.
	for y := 0; y < 64; y++ {
		b.Write([]byte{2, 2, 0, 96})
		for c := 0; c < 4; c++ {
			b.WriteByte(96)
			for x := 0; x < 96; x++ {
				switch c {
				case 0:
					b.WriteByte(byte(32 + (x*3+y)%200))
				case 1:
					b.WriteByte(byte(16 + (x+y*2)%200))
				case 2:
					b.WriteByte(byte(8 + (x*5+y)%200))
				default:
					b.WriteByte(byte(127 + (x+y)%8))
				}
			}
		}
	}
	return b.Bytes()
}

func BenchmarkFeature_HDRWideColor(b *testing.B) {
	buf := perfHDRBytes(96, 64)
	h, err := DecodeHDR(buf)
	if err != nil {
		b.Fatal(err)
	}
	pixels := h.W * h.H
	b.ReportAllocs()
	b.ResetTimer()
	var sink float64
	for i := 0; i < b.N; i++ {
		h2, err := DecodeHDR(buf)
		if err != nil {
			b.Fatal(err)
		}
		d, err := h2.ToneMap(HDRDecodeOptions{Exposure: 0.8, ToneMap: "aces"})
		if err != nil {
			b.Fatal(err)
		}
		d16, err := h2.ToneMap16(HDRDecodeOptions{Exposure: 0.8, ToneMap: "reinhard"})
		if err != nil {
			b.Fatal(err)
		}
		sink += float64(d.Pix[0]) + float64(d16.Pix[0])
		for j := 0; j < pixels/16; j++ {
			c := widecolor.P3ToSRGB(widecolor.RGB{R: 0.9, G: 0.2, B: 0.1})
			sink += c.R
			sink += widecolor.ToneMapValue(1.2, 0.6, "filmic")
		}
	}
	_ = sink
}
