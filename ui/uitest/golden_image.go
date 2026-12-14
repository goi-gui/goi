package uitest

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// GoldenImage compares img with testdata/<name>.png. With -update it writes the
// PNG. A small per-channel tolerance absorbs GPU-driver and MSAA rounding
// differences: the mean absolute channel difference may be at most 2 (of 255)
// and no single channel may differ by more than 128.
func GoldenImage(t testing.TB, name string, img image.Image) {
	t.Helper()
	if img == nil {
		t.Fatal("uitest: GoldenImage got a nil image")
	}
	got := toRGBA(img)
	path := filepath.Join("testdata", filepath.FromSlash(name)+".png")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, got); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Fatalf("golden image %s missing; run with -update", path)
		}
		t.Fatal(err)
	}
	wantImg, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	want := toRGBA(wantImg)
	if got.Bounds() != want.Bounds() {
		t.Fatalf("golden image %s size = %v, want %v", path, got.Bounds(), want.Bounds())
	}
	var sum uint64
	maxDiff := 0
	for i := range got.Pix {
		d := int(got.Pix[i]) - int(want.Pix[i])
		if d < 0 {
			d = -d
		}
		sum += uint64(d)
		if d > maxDiff {
			maxDiff = d
		}
	}
	mean := float64(sum) / float64(len(got.Pix))
	if mean > 2.0 || maxDiff > 128 {
		t.Fatalf("golden image %s differs: mean channel diff %.3f, max %d\nrun with -update to accept", path, mean, maxDiff)
	}
}

func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok {
		return r
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}
