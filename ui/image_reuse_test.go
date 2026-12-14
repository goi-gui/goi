package ui

import (
	"image"
	"image/color"
	"testing"
)

func TestImageSetImageReusesPixelsAtSameSize(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
		Image { id: im width: 4 height: 4 }
	}`, 100, 100)
	im := MustByID[*Image](win, "im")
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	src.SetRGBA(0, 0, color.RGBA{R: 10, A: 255})
	im.SetImage(src)
	first := im.Data
	if first == nil || first.W != 4 {
		t.Fatalf("first data = %+v", first)
	}
	gen := first.Gen
	src.SetRGBA(0, 0, color.RGBA{G: 200, A: 255})
	im.SetImage(src)
	if im.Data != first {
		t.Fatal("same-size SetImage replaced Data instead of reusing it")
	}
	if im.Data.Gen != gen+1 {
		t.Fatalf("Gen = %d, want %d", im.Data.Gen, gen+1)
	}
	if got := im.Data.Pix[:4]; got[0] != 0 || got[1] != 200 || got[2] != 0 || got[3] != 255 {
		t.Fatalf("reused pixels = %v, want updated green", got)
	}
	im.SetImage(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	if im.Data == first || im.Data.W != 2 {
		t.Fatalf("different-size SetImage did not replace Data: %+v", im.Data)
	}
}
