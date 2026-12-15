package platform

import (
	"image"
	"image/color"
	"testing"
)

func TestRotateRGBA(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 3))
	colors := []color.RGBA{
		{1, 0, 0, 255}, {2, 0, 0, 255},
		{3, 0, 0, 255}, {4, 0, 0, 255},
		{5, 0, 0, 255}, {6, 0, 0, 255},
	}
	for i, c := range colors {
		src.SetRGBA(i%2, i/2, c)
	}
	r90 := rotateRGBA(src, 90)
	if r90.Bounds().Dx() != 3 || r90.Bounds().Dy() != 2 {
		t.Fatalf("90 bounds = %v", r90.Bounds())
	}
	if got := r90.RGBAAt(2, 0).R; got != 1 {
		t.Fatalf("90 top-left = %d, want 1", got)
	}
	if got := r90.RGBAAt(0, 1).R; got != 6 {
		t.Fatalf("90 bottom-left = %d, want 6", got)
	}
	r270 := rotateRGBA(src, 270)
	if got := r270.RGBAAt(0, 0).R; got != 2 {
		t.Fatalf("270 top-left = %d, want 2", got)
	}
	r180 := rotateRGBA(src, 180)
	if got := r180.RGBAAt(0, 0).R; got != 6 {
		t.Fatalf("180 top-left = %d, want 6", got)
	}
	if rotateRGBA(src, 0) != src {
		t.Fatal("zero rotation copied the frame")
	}
}
