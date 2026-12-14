package platform

import (
	"image"
	"testing"
)

func TestCopyRGBAFramePadsPitch(t *testing.T) {
	src := []byte{
		1, 2, 3, 4, 5, 6, 7, 8, 99, 99,
		9, 10, 11, 12, 13, 14, 15, 16, 99, 99,
	}
	dst := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if !copyRGBAFrame(dst, src, 2, 2, 10) {
		t.Fatal("copy failed")
	}
	want := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	for i := range want {
		if dst.Pix[i] != want[i] {
			t.Fatalf("pixel byte %d = %d, want %d", i, dst.Pix[i], want[i])
		}
	}
	if copyRGBAFrame(dst, src, 2, 2, 4) {
		t.Error("narrow pitch was accepted")
	}
	if copyRGBAFrame(dst, src, 3, 2, 10) {
		t.Error("oversized width was accepted")
	}
	if copyRGBAFrame(nil, src, 2, 2, 10) {
		t.Error("nil destination was accepted")
	}
}
