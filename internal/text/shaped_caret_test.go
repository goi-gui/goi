package text

import (
	"math"
	"testing"
)

func shapedWidth(f *Face, s string) float64 {
	w := 0.0
	for _, r := range f.ShapeRuns(s) {
		w += float64(r.Output.Advance) / 64
	}
	return w
}

func TestShapedCaretMapClustersAndBidi(t *testing.T) {
	l := NewLibrary()
	f := l.Face(16, WeightRegular)
	if f == nil {
		t.Fatal("no face")
	}
	// LTR basics: caret 0 at left, end at right, index round-trip.
	m := f.CaretMap("abc")
	if m.LineWidth() <= 0 || math.Abs(m.LineWidth()-shapedWidth(f, "abc")) > 0.05 {
		t.Fatalf("LTR width = %v, want %v", m.LineWidth(), shapedWidth(f, "abc"))
	}
	if math.Abs(m.CaretX(0)) > 1e-6 || math.Abs(m.CaretX(3)-m.LineWidth()) > 1e-6 {
		t.Errorf("LTR caret ends = %v, %v (width %v)", m.CaretX(0), m.CaretX(3), m.LineWidth())
	}
	if got := m.IndexAt(0); got != 0 {
		t.Errorf("IndexAt(0) = %d", got)
	}
	if got := m.IndexAt(m.LineWidth()); got != 3 {
		t.Errorf("IndexAt(width) = %d", got)
	}
	// Pure RTL: logical start is the visual right edge.
	ar := "مرحبا"
	mr := f.CaretMap(ar)
	if math.Abs(mr.LineWidth()-shapedWidth(f, ar)) > 0.05 {
		t.Fatalf("RTL width = %v, want %v", mr.LineWidth(), shapedWidth(f, ar))
	}
	if math.Abs(mr.CaretX(0)-mr.LineWidth()) > 0.05 || math.Abs(mr.CaretX(len(ar))) > 0.05 {
		t.Errorf("RTL caret ends = %v and %v (width %v)", mr.CaretX(0), mr.CaretX(len(ar)), mr.LineWidth())
	}
	// Mixed LTR + RTL + Hebrew: width matches shaping and stops are finite.
	for _, s := range []string{"abc مرحبا", "שלום world", "hello שלום مرحبا 123"} {
		sm := f.CaretMap(s)
		if math.Abs(sm.LineWidth()-shapedWidth(f, s)) > 0.1 {
			t.Errorf("%q width = %v, want %v", s, sm.LineWidth(), shapedWidth(f, s))
		}
		for _, stop := range sm.Stops() {
			if math.IsNaN(stop.X) || math.IsInf(stop.X, 0) || stop.X < -0.01 || stop.X > sm.LineWidth()+0.01 {
				t.Errorf("%q stop = %+v outside [0,%v]", s, stop, sm.LineWidth())
			}
		}
	}
	// Combining mark is one cluster: width stays one glyph and caret boundaries stay on cluster edges.
	comb := "e\u0301"
	mc := f.CaretMap(comb)
	if len(mc.clusters) != 1 {
		t.Errorf("combining clusters = %d, want 1", len(mc.clusters))
	}
	if math.Abs(mc.LineWidth()-shapedWidth(f, comb)) > 0.05 {
		t.Errorf("combining width = %v, want %v", mc.LineWidth(), shapedWidth(f, comb))
	}
	if math.Abs(mc.CaretX(0)) > 1e-6 || math.Abs(mc.CaretX(len(comb))-mc.LineWidth()) > 0.05 {
		t.Errorf("combining caret ends = %v, %v", mc.CaretX(0), mc.CaretX(len(comb)))
	}
	// Ligatures/standard text never produce more clusters than runes, and
	// selection covers whole clusters.
	lig := "office fi ffi"
	ml := f.CaretMap(lig)
	if len(ml.clusters) > len([]rune(lig)) {
		t.Errorf("clusters %d > runes", len(ml.clusters))
	}
	spans := ml.SelectionRanges(0, len(lig))
	if len(spans) != 1 || math.Abs(spans[0][1]-ml.LineWidth()) > 0.05 {
		t.Errorf("full selection spans = %v width=%v", spans, ml.LineWidth())
	}
	// Emoji fallback clusters still map to the caret width the renderer draws.
	if l.HasEmoji() {
		em := "Hi 😀 مرحبا"
		me := f.CaretMap(em)
		if math.Abs(me.LineWidth()-shapedWidth(f, em)) > 0.2 {
			t.Errorf("emoji width = %v, want %v", me.LineWidth(), shapedWidth(f, em))
		}
		for _, stop := range me.Stops() {
			if stop.X < -0.01 || stop.X > me.LineWidth()+0.1 {
				t.Errorf("emoji stop %+v outside width %v", stop, me.LineWidth())
			}
		}
		if me.IndexAt(0) != 0 && me.CaretX(0) == 0 {
			t.Errorf("emoji IndexAt(0) = %d", me.IndexAt(0))
		}
	}
}

func TestStyledCaretMapWeights(t *testing.T) {
	l := NewLibrary()
	reg := l.Face(16, WeightRegular)
	bold := l.Face(16, Weight(700))
	if reg == nil || bold == nil {
		t.Fatal("no faces")
	}
	runs := []StyledRun{
		{Text: "abc ", Face: reg},
		{Text: "مرحبا", Face: bold},
		{Text: " 🚀", Face: reg},
	}
	m := StyledCaretMap(runs)
	text := "abc مرحبا 🚀"
	if len(m.clusters) == 0 {
		t.Fatal("no clusters")
	}
	if m.LineWidth() <= 0 {
		t.Fatal("zero styled width")
	}
	for _, idx := range []int{0, 3, 4, 4 + len("مرحبا"), len(text)} {
		x := m.CaretX(idx)
		if x < -0.01 || x > m.LineWidth()+0.01 {
			t.Errorf("styled caret %d = %v outside width %v", idx, x, m.LineWidth())
		}
	}
}

// Last exposes clusters for tests in this package.
func (m *ShapedCaretMap) Last() *ShapedCaretMap { return m }
