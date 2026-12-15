package img

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"golang.org/x/image/tiff"

	"github.com/goi-gui/goi/internal/widecolor"
)

func TestHDRFilmicAndSanitize(t *testing.T) {
	if filmic := widecolor.ToneMapValue(1, 0.6, "filmic"); filmic <= 0 || filmic >= 1 {
		t.Errorf("filmic(1) = %v", filmic)
	}
	if a, f := widecolor.ToneMapValue(1, 0.6, "aces"), widecolor.ToneMapValue(1, 0.6, "filmic"); a == f {
		t.Error("filmic matched ACES")
	}
	if widecolor.ToneMapValue(1e300, 0.6, "linear") != 1 {
		t.Error("overflowing linear tone map did not clamp")
	}
	if sanitizeHDR(math.Inf(1)) != maxHDRLinear || sanitizeHDR(math.NaN()) != 0 || sanitizeHDR(-5) != 0 {
		t.Error("sanitizeHDR did not clamp non-finite/negative values")
	}
	h := &HDRImage{W: 1, H: 1, Pix: []float32{maxHDRLinear, float32(0.5), 0}}
	d, err := h.ToneMap(HDRDecodeOptions{ToneMap: "filmic", Exposure: 1})
	if err != nil {
		t.Fatal(err)
	}
	if d.Pix[0] < 200 || d.Pix[3] != 255 {
		t.Errorf("clamped HDR pixel = %v", d.Pix)
	}
	hl, err := h.ToneMap(HDRDecodeOptions{ToneMap: "linear", Exposure: 1})
	if err != nil || hl.Pix[0] != 255 {
		t.Errorf("linear HDR clamp = %v err=%v", hl, err)
	}
}

func TestHighBitPNGAndTIFFDecode(t *testing.T) {
	src16 := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	src16.SetNRGBA64(0, 0, color.NRGBA64{R: 0x8000, G: 0x4000, B: 0xC000, A: 0xFFFF})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src16); err != nil {
		t.Fatal(err)
	}
	d, err := Decode(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if d.W != 2 || d.Pix[0] < 126 || d.Pix[0] > 130 || d.Pix[1] < 62 || d.Pix[1] > 66 {
		t.Errorf("16-bit PNG decoded = %v", d.Pix[:4])
	}
	var tbuf bytes.Buffer
	if err := tiff.Encode(&tbuf, src16, nil); err != nil {
		t.Skipf("tiff encoder unavailable: %v", err)
	}
	td, err := Decode(tbuf.Bytes())
	if err != nil {
		t.Fatalf("TIFF decode: %v", err)
	}
	if td.W != 2 || td.Pix[3] != 255 {
		t.Errorf("TIFF decoded = %+v", td)
	}
}
