package csscolor

import "testing"

// TestGradientAt: the colour at a point follows the gradient's own geometry, so
// a top band and a bottom band of a dark-to-light gradient differ.
func TestGradientAt(t *testing.T) {
	g, ok := ParseGradient("linear-gradient(180deg, #000000, #ffffff)")
	if !ok || g == nil {
		t.Fatal("the gradient did not parse")
	}
	g.Resolve(100, 800)
	top := g.At(50, 12, 100, 800)
	mid := g.At(50, 400, 100, 800)
	bottom := g.At(50, 788, 100, 800)
	if top>>24 > 10 {
		t.Fatalf("top = %#x, want near black", top)
	}
	if bottom>>24 < 245 {
		t.Fatalf("bottom = %#x, want near white", bottom)
	}
	if mid>>24 < 120 || mid>>24 > 136 {
		t.Fatalf("middle = %#x, want about half grey", mid)
	}
	// A radial gradient starts at the centre.
	r, ok := ParseGradient("radial-gradient(closest-side, #ffffff, #000000)")
	if !ok {
		t.Fatal("the radial gradient did not parse")
	}
	r.Resolve(100, 100)
	if c := r.At(50, 50, 100, 100); c>>24 < 245 {
		t.Fatalf("centre = %#x, want white", c)
	}
}
