package ui

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func hdrTestBytes() []byte {
	var b bytes.Buffer
	b.WriteString("#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 1\n")
	b.Write([]byte{200, 100, 50, 130})
	return b.Bytes()
}

func TestImageHDRExposureAndToneMapProps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hdr.hdr")
	if err := os.WriteFile(path, hdrTestBytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	a, win := reloadApp(t, `Window { Image { id: pic src: "`+filepath.ToSlash(path)+`" width: 10 height: 10 } }`)
	im := MustByID[*Image](win, "pic")
	a.loadImages(win.tree)
	if im.HDR == nil || im.Data == nil {
		t.Fatalf("HDR image did not load: hdr=%v data=%v err=%v", im.HDR != nil, im.Data != nil, im.LoadErr)
	}
	first := im.Data.Pix[0]
	im.Exposure.Set(4)
	a.syncImages()
	if im.RenderedExposure != 4 || im.Data.Pix[0] == first {
		t.Errorf("exposure change did not re-tone-map: rendered=%v pix %d -> %d", im.RenderedExposure, first, im.Data.Pix[0])
	}
	im.ToneMap.Set("linear")
	a.syncImages()
	if im.RenderedToneMap != "linear" || im.Data.Pix[0] != 255 {
		t.Errorf("toneMap linear = %v pix %d", im.RenderedToneMap, im.Data.Pix[0])
	}
}

func TestColorSpaceConversionAndCapture16(t *testing.T) {
	if cs, err := ParseColorSpace("p3"); err != nil || cs != ColorSpaceDisplayP3 {
		t.Fatalf("ParseColorSpace(p3) = %v, %v", cs, err)
	}
	if _, err := ParseColorSpace("cmyk"); err == nil {
		t.Error("invalid color space accepted")
	}
	orig := uint32(0x804020FF)
	if ConvertSRGBColor(orig, ColorSpaceSRGB) != orig {
		t.Error("sRGB conversion changed color")
	}
	p3 := ConvertSRGBColor(orig, ColorSpaceDisplayP3)
	if p3 == orig {
		t.Error("P3 conversion was a no-op")
	}
	if ThemeInColorSpace(M3LightTheme(), ColorSpaceDisplayP3).Colors.Primary == M3LightTheme().Colors.Primary {
		t.Error("ThemeInColorSpace did not convert roles")
	}
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 0, G: 128, B: 64, A: 128})
	out := convertCapture16(src, ColorSpaceSRGB)
	if out.NRGBA64At(0, 0).R != 0xFFFF || out.NRGBA64At(0, 0).A != 0xFFFF {
		t.Errorf("16-bit expansion = %+v", out.NRGBA64At(0, 0))
	}
	if got := out.NRGBA64At(1, 0); got.G != 0x8080 || got.A != 0x8080 {
		t.Errorf("16-bit G/A = %+v", got)
	}
	p3out := convertCapture16(src, ColorSpaceDisplayP3)
	if p3out.NRGBA64At(0, 0) == out.NRGBA64At(0, 0) {
		t.Error("P3 capture16 did not convert red")
	}
}
