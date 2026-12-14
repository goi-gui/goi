package text

import (
	"math"
	"testing"
	"unicode/utf8"
)

func runeMeasure(s string) float64 { return float64(utf8.RuneCountInString(s)) }

func TestBidiCaretXAndHit(t *testing.T) {
	// Pure LTR.
	for i, want := range []float64{0, 1, 2, 3} {
		x, w := CaretX("abc", i, runeMeasure)
		if x != want || w != 3 {
			t.Errorf("LTR CaretX(%d) = %v, %v; want %v, 3", i, x, w, want)
		}
	}
	if got := CaretIndexAt("abc", 1.4, runeMeasure); got != 1 {
		t.Errorf("LTR CaretIndexAt(1.4) = %d, want 1", got)
	}

	// Pure RTL: logical start is the visual right edge. Arabic runes are two
	// UTF-8 bytes each, so caret indexes step by 2.
	ar := "مرحبا"
	arIdx := []int{0, 2, 4, 6, 8, 10}
	for i, want := range []float64{5, 4, 3, 2, 1, 0} {
		x, w := CaretX(ar, arIdx[i], runeMeasure)
		if x != want || w != 5 {
			t.Errorf("RTL CaretX(%d) = %v, %v; want %v, 5", arIdx[i], x, w, want)
		}
	}
	stops := CaretStops(ar, runeMeasure)
	if len(stops) != 6 {
		t.Fatalf("RTL stops = %d", len(stops))
	}
	for i, want := range []int{10, 8, 6, 4, 2, 0} {
		if stops[i].Index != want {
			t.Errorf("RTL stop %d index = %d, want %d", i, stops[i].Index, want)
		}
	}
	if got := CaretIndexAt(ar, 2.4, runeMeasure); got != 6 {
		t.Errorf("RTL CaretIndexAt(2.4) = %d, want 6", got)
	}

	// LTR base followed by an RTL run: runs keep their internal direction and
	// the visual boundaries are monotonic.
	mixed := "abc مرحبا"
	if BaseDirection(mixed) {
		t.Fatal("mixed LTR/RTL text reported an RTL base")
	}
	mixedIdx := []int{0, 1, 2, 3, 4, 6, 8, 10, 12, 14}
	for i, want := range []float64{0, 1, 2, 3, 9, 8, 7, 6, 5, 4} {
		x, w := CaretX(mixed, mixedIdx[i], runeMeasure)
		if x != want || w != 9 {
			t.Errorf("mixed CaretX(%d) = %v, %v; want %v, 9", mixedIdx[i], x, w, want)
		}
	}
	stops = CaretStops(mixed, runeMeasure)
	wantOrder := []int{0, 1, 2, 3, 14, 12, 10, 8, 6, 4}
	for i, want := range wantOrder {
		if stops[i].Index != want {
			t.Errorf("mixed stop %d = %d, want %d (all %+v)", i, stops[i].Index, want, stops)
		}
	}
	// A click inside the visual left edge of the Arabic run lands at the
	// logical end; inside the run it follows the visual column.
	if got := CaretIndexAt(mixed, 4.2, runeMeasure); got != 14 {
		t.Errorf("mixed CaretIndexAt(4.2) = %d, want 14", got)
	}
	if got := CaretIndexAt(mixed, 7.2, runeMeasure); got != 8 {
		t.Errorf("mixed CaretIndexAt(7.2) = %d, want 8", got)
	}

	spans := SelectionRanges(mixed, 2, 6, runeMeasure)
	if len(spans) != 2 || spans[0] != [2]float64{2, 4} || spans[1] != [2]float64{8, 9} {
		t.Fatalf("mixed selection spans = %v, want [[2 4] [8 9]]", spans)
	}
	full := SelectionRanges(mixed, 0, len(mixed), runeMeasure)
	if len(full) != 2 || full[0] != [2]float64{0, 4} || full[1] != [2]float64{4, 9} {
		t.Fatalf("full selection spans = %v", full)
	}
	for _, sp := range full {
		if sp[0] > sp[1] || math.IsNaN(sp[0]) {
			t.Fatalf("bad span %v", sp)
		}
	}
}
