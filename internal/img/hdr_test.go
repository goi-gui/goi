package img

import (
	"bytes"
	"testing"
)

type hdrPixelBytes [4]byte

func hdrBytes(header, resolution string, body []byte) []byte {
	var b bytes.Buffer
	b.WriteString("#?RADIANCE\n")
	b.WriteString(header)
	b.WriteString("\n\n")
	b.WriteString(resolution)
	b.WriteString("\n")
	b.Write(body)
	return b.Bytes()
}

func flatPixels(px ...hdrPixelBytes) []byte {
	var b bytes.Buffer
	for _, p := range px {
		b.Write(p[:])
	}
	return b.Bytes()
}

func TestDecodeHDRFlatAndToneMap(t *testing.T) {
	body := flatPixels(
		hdrPixelBytes{128, 0, 0, 129}, // linear red ~1.0
		hdrPixelBytes{32, 0, 0, 129},  // dimmer red ~0.25
		hdrPixelBytes{0, 0, 0, 0},     // black
		hdrPixelBytes{255, 255, 255, 133},
	)
	data, err := Decode(hdrBytes("FORMAT=32-bit_rle_rgbe\nEXPOSURE=1.0", "-Y 2 +X 2", body))
	if err != nil {
		t.Fatal(err)
	}
	if data.W != 2 || data.H != 2 || len(data.Pix) != 16 {
		t.Fatalf("size = %dx%d pix=%d", data.W, data.H, len(data.Pix))
	}
	bright := data.Pix[0:4]
	dim := data.Pix[4:8]
	black := data.Pix[8:12]
	white := data.Pix[12:16]
	if bright[0] < 200 || bright[1] != 0 || bright[2] != 0 || bright[3] != 255 {
		t.Errorf("bright red = %v, want a strong red with zero g/b and alpha 255", bright)
	}
	if dim[0] == 0 || dim[0] >= bright[0] {
		t.Errorf("dim red = %d, bright red = %d; want 0 < dim < bright", dim[0], bright[0])
	}
	if black[0] != 0 || black[1] != 0 || black[2] != 0 || black[3] != 255 {
		t.Errorf("black = %v", black)
	}
	if white[0] != 255 || white[1] != 255 || white[2] != 255 || white[3] != 255 {
		t.Errorf("bright white = %v, want 255,255,255,255", white)
	}
}

func TestDecodeHDRNewRLE(t *testing.T) {
	var body bytes.Buffer
	body.Write([]byte{2, 2, 0, 8})
	const w = 8
	for _, val := range []byte{128, 64, 32, 129} {
		body.WriteByte(byte(128 + w))
		body.WriteByte(val)
	}
	data, err := Decode(hdrBytes("FORMAT=32-bit_rle_rgbe", "-Y 1 +X 8", body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b := hdrPixel([]byte{128, 64, 32, 129})
	if data.W != 8 || data.H != 1 {
		t.Fatalf("size = %dx%d", data.W, data.H)
	}
	for x := 0; x < w; x++ {
		p := data.Pix[x*4 : x*4+4]
		if p[0] != r || p[1] != g || p[2] != b || p[3] != 255 {
			t.Fatalf("pixel %d = %v, want %d,%d,%d,255", x, p, r, g, b)
		}
	}
}

func TestDecodeHDRFlipAndErrors(t *testing.T) {
	// +Y scans bottom-to-top, so row 0 in the file lands on the bottom.
	body := flatPixels(hdrPixelBytes{128, 0, 0, 129}, hdrPixelBytes{0, 0, 0, 0})
	data, err := Decode(hdrBytes("FORMAT=32-bit_rle_rgbe", "+Y 2 +X 1", body))
	if err != nil {
		t.Fatal(err)
	}
	if data.Pix[0] != 0 || data.Pix[4] < 200 {
		t.Fatalf("flipped rows = top %v bottom %v", data.Pix[0:4], data.Pix[4:8])
	}
	bad := []struct {
		name string
		data []byte
	}{
		{"format", hdrBytes("FORMAT=32-bit_rle_xyze", "-Y 1 +X 1", flatPixels(hdrPixelBytes{1, 1, 1, 1}))},
		{"orientation", hdrBytes("FORMAT=32-bit_rle_rgbe", "-X 1 +Y 1", flatPixels(hdrPixelBytes{1, 1, 1, 1}))},
		{"truncated", hdrBytes("FORMAT=32-bit_rle_rgbe", "-Y 1 +X 1", nil)},
		{"too large", hdrBytes("FORMAT=32-bit_rle_rgbe", "-Y 20000 +X 1", nil)},
		{"resolution", []byte("#?RADIANCE\n\n-Y two +X 1\n")},
	}
	for _, tc := range bad {
		if _, err := Decode(tc.data); err == nil {
			t.Errorf("%s HDR was accepted", tc.name)
		}
	}
}
