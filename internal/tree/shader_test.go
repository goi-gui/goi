package tree

import (
	"image"
	"image/color"
	"testing"
)

func TestShaderFragmentAndFrame(t *testing.T) {
	n := newNode("Shader")
	sh, ok := n.(*Shader)
	if !ok || sh.Kind() != "Shader" {
		t.Fatalf("newNode(Shader) = %T", n)
	}
	if sh.Fragment() != "" || sh.Animating() || sh.Revision() != 0 {
		t.Fatalf("zero shader = %q animate=%v rev=%d", sh.Fragment(), sh.Animating(), sh.Revision())
	}
	sh.SetFragment("A")
	r1 := sh.Revision()
	sh.SetFragment("A")
	if sh.Revision() != r1 {
		t.Fatal("setting the same source bumped the revision")
	}
	sh.SetFragment("B")
	if sh.Fragment() != "B" || sh.Revision() != r1+1 {
		t.Fatalf("fragment/revision = %q/%d", sh.Fragment(), sh.Revision())
	}
	sh.Animate(true)
	if !sh.Animating() || sh.Revision() != r1+2 {
		t.Fatal("Animate(true) did not bump the revision")
	}
	sh.Animate(true)
	if sh.Revision() != r1+2 {
		t.Fatal("Animate(true) repeated bumped the revision")
	}
	sh.Invalidate()
	if sh.Revision() != r1+3 {
		t.Fatal("Invalidate did not bump the revision")
	}

	frame := image.NewRGBA(image.Rect(0, 0, 2, 2))
	frame.SetRGBA(0, 0, color.RGBA{R: 10, A: 255})
	sh.SetFrame(frame)
	if sh.Data == nil || sh.Data.W != 2 || sh.Data.H != 2 || sh.Data.Pix[0] != 10 {
		t.Fatalf("first frame data = %+v", sh.Data)
	}
	first := sh.Data
	gen := first.Gen
	frame.SetRGBA(0, 0, color.RGBA{G: 20, A: 255})
	sh.SetFrame(frame)
	if sh.Data != first || sh.Data.Gen != gen+1 {
		t.Fatalf("same-size frame did not reuse Data: %p vs %p gen %d", sh.Data, first, sh.Data.Gen)
	}
	if sh.Data.Pix[0] != 0 || sh.Data.Pix[1] != 20 || sh.Data.Pix[3] != 255 {
		t.Fatalf("frame pixels = %v", sh.Data.Pix[:4])
	}
	sh.SetFragment("")
	if sh.Data != nil {
		t.Fatal("clearing the fragment kept the frame")
	}
}
