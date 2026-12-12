package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func testList(ops ...Op) *List {
	l := &List{Theme: m3.Dark()}
	l.Ops = append(l.Ops, ops...)
	return l
}

func fillOp(y, h float64, color uint32) Op {
	return Op{Kind: Fill, Rect: [4]float32{0, float32(y), 100, float32(h)}, Color: color}
}

// TestStripReadsTheBand: a dark fill over the band reads as dark, and a band
// nothing covers reports false so the caller keeps the scheme's default.
func TestStripReadsTheBand(t *testing.T) {
	dark := testList(Op{Kind: Fill, Rect: [4]float32{0, 0, 100, 200}, Color: 0x101010FF})
	r, g, b, ok := Strip(dark, 0, 24)
	if !ok || r > 0.1 || g > 0.1 || b > 0.1 {
		t.Fatalf("strip = %v %v %v %v, want dark", r, g, b, ok)
	}

	if _, _, _, ok := Strip(dark, 400, 424); ok {
		t.Fatal("a band with nothing in it reported a colour")
	}

	light := testList(Op{Kind: Fill, Rect: [4]float32{0, 0, 100, 200}, Color: 0xFFFFFFFF})
	r, g, b, ok = Strip(light, 0, 24)
	if !ok || r < 0.9 || g < 0.9 || b < 0.9 {
		t.Fatalf("strip = %v %v %v %v, want white", r, g, b, ok)
	}
}

// TestStripBlendsInDrawOrder: an op over another wins where it covers, and a
// half-covered band is the mean of the two.
func TestStripBlendsInDrawOrder(t *testing.T) {
	l := testList(
		fillOp(0, 100, 0x000000FF),
		Op{Kind: Fill, Rect: [4]float32{0, 0, 100, 12}, Color: 0xFFFFFFFF},
	)
	r, _, _, ok := Strip(l, 0, 24)
	if !ok {
		t.Fatal("no colour")
	}
	if r < 0.4 || r > 0.6 {
		t.Fatalf("r = %v, want about half (white over half the band)", r)
	}
}

// TestStripUsesTheBitmapMean: a photograph contributes its average colour, not
// its rectangle's fill.
func TestStripUsesTheBitmapMean(t *testing.T) {
	d := &img.Data{W: 2, H: 2, Pix: []byte{
		255, 255, 255, 255, 255, 255, 255, 255,
		255, 255, 255, 255, 255, 255, 255, 255,
	}}
	l := testList(Op{Kind: Bitmap, Rect: [4]float32{0, 0, 100, 200}, Src: d, UV: [4]float32{0, 0, 1, 1}})
	r, g, b, ok := Strip(l, 0, 24)
	if !ok || r < 0.9 || g < 0.9 || b < 0.9 {
		t.Fatalf("strip = %v %v %v %v, want the picture's white", r, g, b, ok)
	}
}

// TestStripIgnoresTextAndShadow: glyphs and shadows cover too little of a bar to
// decide its icons.
func TestStripIgnoresTextAndShadow(t *testing.T) {
	l := testList(
		fillOp(0, 100, 0xFFFFFFFF),
		Op{Kind: Text, Rect: [4]float32{0, 0, 100, 24}, Color: 0x000000FF},
		Op{Kind: Shadow, Rect: [4]float32{0, 0, 100, 24}, Color: 0x000000FF},
	)
	r, _, _, ok := Strip(l, 0, 24)
	if !ok || r < 0.9 {
		t.Fatalf("r = %v, want the fill's white", r)
	}
}

// TestStripSamplesAGradientAtTheBand: a dark-to-light gradient reads dark at the
// top and light at the bottom, so each bar follows its own end.
func TestStripSamplesAGradientAtTheBand(t *testing.T) {
	g, ok := tree.ParseGradient("linear-gradient(180deg, #000000, #ffffff)")
	if !ok {
		t.Fatal("the gradient did not parse")
	}
	g.Resolve(100, 800)
	l := testList(Op{Kind: Fill, Shape: CSSGradient, Rect: [4]float32{0, 0, 100, 800}, Gradient: g})
	if r, _, _, ok := Strip(l, 0, 24); !ok || r > 0.1 {
		t.Fatalf("top band = %v %v, want near black", r, ok)
	}
	if r, _, _, ok := Strip(l, 776, 800); !ok || r < 0.9 {
		t.Fatalf("bottom band = %v %v, want near white", r, ok)
	}
}

// TestStripIgnoresClippedOps: a card scrolled out of its viewport does not tint
// the bar it can no longer reach.
func TestStripIgnoresClippedOps(t *testing.T) {
	l := testList(Op{
		Kind:  Fill,
		Rect:  [4]float32{0, 0, 100, 800},
		Color: 0xFFFFFFFF,
		Clip:  [4]float32{0, 400, 100, 400},
	})
	if _, _, _, ok := Strip(l, 0, 24); ok {
		t.Fatal("a clipped-away op coloured the band")
	}
}
