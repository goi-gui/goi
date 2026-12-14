package text

import (
	"unicode/utf8"

	"github.com/go-text/typesetting/language"
	"golang.org/x/text/unicode/bidi"
)

// splitBidi cuts a line into runs that share a direction. Script is taken from
// the first strong rune of the run, which is what picks Arabic shaping for an
// Arabic stretch without any language hint from the app.
func splitBidi(s string) []bidiRun {
	if s == "" {
		return nil
	}
	var p bidi.Paragraph
	if _, err := p.SetString(s); err != nil {
		return []bidiRun{{text: s, script: language.Latin}}
	}
	ord, err := p.Order()
	if err != nil {
		return []bidiRun{{text: s, script: language.Latin}}
	}
	// Pos returns rune indices; build a rune-to-byte offset table once so each
	// run can carry byte bounds for caret mapping.
	rs := []rune(s)
	offsets := make([]int, len(rs)+1)
	for i, r := range rs {
		offsets[i+1] = offsets[i] + utf8.RuneLen(r)
	}
	runs := make([]bidiRun, 0, ord.NumRuns())
	for i := 0; i < ord.NumRuns(); i++ {
		r := ord.Run(i)
		start, end := r.Pos()
		if start < 0 {
			start = 0
		}
		if end+1 > len(rs) {
			end = len(rs) - 1
		}
		if start > end || start >= len(rs) {
			continue
		}
		text := string(rs[start : end+1])
		if text == "" {
			continue
		}
		runs = append(runs, bidiRun{
			text:   text,
			rtl:    r.Direction() == bidi.RightToLeft,
			script: scriptOf(text),
			start:  offsets[start],
			end:    offsets[end+1],
		})
	}
	if len(runs) == 0 {
		return []bidiRun{{text: s, start: 0, end: len(s), script: language.Latin}}
	}
	return runs
}

// BaseDirection reports whether a paragraph is predominantly right to left.
// Layout and paint use it to put the line on its own starting edge.
func BaseDirection(s string) bool { return baseDirection(s) }

// baseDirection reports whether a line is predominantly right to left.
func baseDirection(s string) bool {
	var p bidi.Paragraph
	if _, err := p.SetString(s); err != nil {
		return false
	}
	ord, err := p.Order()
	if err != nil {
		return false
	}
	return ord.Direction() == bidi.RightToLeft
}

// scriptOf returns the script of the first strong rune, defaulting to Latin.
func scriptOf(s string) language.Script {
	for _, r := range s {
		prop, _ := bidi.LookupRune(r)
		switch prop.Class() {
		case bidi.L, bidi.R, bidi.AL:
			// A strong class decides the script; punctuation and digits do not.
			return language.LookupScript(r)
		}
	}
	return language.Latin
}

// runeSlice returns the text between two rune indices.
func runeSlice(s string, start, end int) string {
	rs := []rune(s)
	if start < 0 {
		start = 0
	}
	if end > len(rs) {
		end = len(rs)
	}
	if start >= end {
		return ""
	}
	return string(rs[start:end])
}
