package platform

import (
	"strings"
	"testing"
)

func TestDroppedFileRoundTrip(t *testing.T) {
	src := PutDroppedFile("dir/photo.png", []byte("png-bytes"))
	if !strings.HasPrefix(src, "goi://picked/") || !strings.HasSuffix(src, "/photo.png") {
		t.Fatalf("src = %q, want a picked-file src ending in /photo.png", src)
	}
	b, ok := DroppedFile(src)
	if !ok || string(b) != "png-bytes" {
		t.Fatalf("DroppedFile = %q, %v", b, ok)
	}
	if _, ok := DroppedFile("goi://picked/missing/x"); ok {
		t.Fatal("missing dropped file reported as present")
	}
}
