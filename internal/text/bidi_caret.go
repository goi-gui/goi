package text

import (
	"math"
	"sort"
	"unicode/utf8"
)

// CaretStop is one logical caret position and its line-local visual x.
type CaretStop struct {
	Index int
	X     float64
}

type caretRun struct {
	start, end int
	text       string
	rtl        bool
	width      float64
	x          float64
}

func fallbackMeasure(s string) float64 { return float64(utf8.RuneCountInString(s)) }

func measureOrFallback(measure func(string) float64) func(string) float64 {
	if measure != nil {
		return measure
	}
	return fallbackMeasure
}

// caretRunLayout splits s into bidi runs, orders them visually exactly as
// shapeBidi does, and records each run's line-local x and width.
func caretRunLayout(s string, measure func(string) float64) ([]caretRun, float64) {
	if s == "" {
		return nil, 0
	}
	measure = measureOrFallback(measure)
	brs := splitBidi(s)
	runs := make([]caretRun, len(brs))
	for i, r := range brs {
		runs[i] = caretRun{
			start: r.start, end: r.end, text: r.text, rtl: r.rtl,
			width: measure(r.text),
		}
	}
	x := 0.0
	if baseDirection(s) {
		for i := len(runs) - 1; i >= 0; i-- {
			runs[i].x = x
			x += runs[i].width
		}
	} else {
		for i := range runs {
			runs[i].x = x
			x += runs[i].width
		}
	}
	return runs, x
}

func runCaretLocalX(r caretRun, p int, measure func(string) float64) float64 {
	if p < 0 {
		p = 0
	}
	if p > len(r.text) {
		p = len(r.text)
	}
	if r.rtl {
		return r.x + measure(r.text[p:])
	}
	return r.x + measure(r.text[:p])
}

func caretXWithRuns(runs []caretRun, total float64, s string, idx int, measure func(string) float64) float64 {
	if len(runs) == 0 {
		return 0
	}
	if idx < 0 {
		idx = 0
	}
	if idx > len(s) {
		idx = len(s)
	}
	if idx <= 0 {
		r := runs[0]
		if r.rtl {
			return r.x + r.width
		}
		return r.x
	}
	if idx >= len(s) {
		r := runs[len(runs)-1]
		if r.rtl {
			return r.x
		}
		return r.x + r.width
	}
	for _, r := range runs {
		if idx == r.start {
			// A boundary before a run takes that run's logical start, which is
			// its right edge for RTL and left edge for LTR.
			return runCaretLocalX(r, 0, measure)
		}
		if idx > r.start && idx < r.end {
			return runCaretLocalX(r, idx-r.start, measure)
		}
		// idx == r.end: if another run follows, its idx == r.start branch wins;
		// at the paragraph end this run's logical end is returned below.
	}
	last := runs[len(runs)-1]
	return runCaretLocalX(last, len(last.text), measure)
}

// CaretX returns the line-local x position of the caret at byte index and the
// total visual line width. It handles mixed right-to-left and left-to-right
// runs with the same visual run ordering the painter shapes.
func CaretX(s string, index int, measure func(string) float64) (x, lineW float64) {
	measure = measureOrFallback(measure)
	runs, total := caretRunLayout(s, measure)
	if len(runs) == 0 {
		return 0, 0
	}
	return caretXWithRuns(runs, total, s, index, measure), total
}

// runeBoundaries returns every caret byte index in s, including 0 and len(s).
func runeBoundaries(s string) []int {
	out := make([]int, 0, utf8.RuneCountInString(s)+1)
	out = append(out, 0)
	for i := range s {
		if i == 0 {
			continue
		}
		out = append(out, i)
	}
	if len(s) > 0 {
		out = append(out, len(s))
	}
	return out
}

// CaretIndexAt returns the byte index of the caret boundary nearest to the
// line-local x.
func CaretIndexAt(s string, x float64, measure func(string) float64) int {
	if s == "" {
		return 0
	}
	measure = measureOrFallback(measure)
	runs, total := caretRunLayout(s, measure)
	if len(runs) == 0 {
		return 0
	}
	best, bestD := 0, math.Inf(1)
	for _, idx := range runeBoundaries(s) {
		cx := caretXWithRuns(runs, total, s, idx, measure)
		if d := math.Abs(cx - x); d < bestD {
			best, bestD = idx, d
		}
	}
	return best
}

// SelectionRanges returns one [x0,x1] visual span per bidi run touched by the
// logical byte range [a,b), in line-local coordinates. Spans are ordered low
// to high and can be painted directly under the text.
func SelectionRanges(s string, a, b int, measure func(string) float64) [][2]float64 {
	if s == "" {
		return nil
	}
	if a > b {
		a, b = b, a
	}
	if a < 0 {
		a = 0
	}
	if b > len(s) {
		b = len(s)
	}
	if b <= a {
		return nil
	}
	measure = measureOrFallback(measure)
	runs, _ := caretRunLayout(s, measure)
	out := make([][2]float64, 0, len(runs))
	for _, r := range runs {
		lo := a
		if lo < r.start {
			lo = r.start
		}
		hi := b
		if hi > r.end {
			hi = r.end
		}
		if hi <= lo {
			continue
		}
		x0 := runCaretLocalX(r, lo-r.start, measure)
		x1 := runCaretLocalX(r, hi-r.start, measure)
		if x0 > x1 {
			x0, x1 = x1, x0
		}
		out = append(out, [2]float64{x0, x1})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	return out
}

// CaretStops returns every caret boundary of s ordered by visual x (then byte
// index), which is what left/right arrow keys walk in mixed-direction text.
func CaretStops(s string, measure func(string) float64) []CaretStop {
	if s == "" {
		return []CaretStop{{Index: 0, X: 0}}
	}
	measure = measureOrFallback(measure)
	runs, total := caretRunLayout(s, measure)
	if len(runs) == 0 {
		return []CaretStop{{Index: 0, X: 0}}
	}
	stops := make([]CaretStop, 0, utf8.RuneCountInString(s)+1)
	for _, idx := range runeBoundaries(s) {
		stops = append(stops, CaretStop{
			Index: idx,
			X:     caretXWithRuns(runs, total, s, idx, measure),
		})
	}
	sort.SliceStable(stops, func(i, j int) bool {
		if stops[i].X == stops[j].X {
			return stops[i].Index < stops[j].Index
		}
		return stops[i].X < stops[j].X
	})
	return stops
}

// RuneIndexAtByte rounds byte index idx down to a UTF-8 boundary.
func RuneIndexAtByte(s string, idx int) int {
	if idx <= 0 {
		return 0
	}
	if idx >= len(s) {
		return len(s)
	}
	for idx > 0 && !utf8.RuneStart(s[idx]) {
		idx--
	}
	return idx
}
