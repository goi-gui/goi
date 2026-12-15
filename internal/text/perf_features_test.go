package text

import (
	"testing"
	"unicode/utf8"
)

func BenchmarkFeature_BidiCaret(b *testing.B) {
	s := "Hello مرحبا بالعالم world שלום עולם 12345"
	measure := func(x string) float64 { return float64(utf8.RuneCountInString(x)) }
	mid := len(s) / 2
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for i := 0; i < b.N; i++ {
		x, _ := CaretX(s, mid, measure)
		sink += int(x)
		sink += CaretIndexAt(s, x, measure)
		_ = SelectionRanges(s, 3, len(s)-4, measure)
		sink += len(CaretStops(s, measure))
	}
	_ = sink
}

func BenchmarkFeature_ShapingCaret(b *testing.B) {
	lib := NewLibrary()
	face := lib.Face(16, WeightRegular)
	if face == nil {
		b.Fatal("no regular face")
	}
	s := "office fi ffi مرحبا بالعالم שלום 😀👍🏽 combining e\u0301 text"
	runs := []StyledRun{{Text: "office فo ", Face: face}, {Text: "مرحبا 😀", Face: face}, {Text: " שלום e\u0301", Face: face}}
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for i := 0; i < b.N; i++ {
		m := StyledCaretMap(runs)
		sink += int(m.CaretX(3))
		sink += m.IndexAt(m.LineWidth() / 2)
		_ = m.SelectionRanges(2, len(s)-2)
		sink += len(m.Stops())
		cm := face.CaretMap(s)
		sink += int(cm.LineWidth())
		sink += cm.IndexAt(cm.LineWidth() / 2)
		_ = cm.SelectionRanges(1, len(s)-1)
	}
	_ = sink
}
