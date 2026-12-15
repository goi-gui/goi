package text

import (
	"unicode/utf8"

	"github.com/go-text/typesetting/language"
	"golang.org/x/text/unicode/bidi"
)

// splitBidi cuts a line into runs that share a direction. Script is taken from
// the first strong rune of the run, which is what picks Arabic shaping for an
// Arabic stretch without any language hint from the app.
// needsBidi reports whether s contains right-to-left text or explicit bidi
// controls. Most UI strings are plain LTR and skip the bidi paragraph machinery
// (and its allocations).
func needsBidi(s string) bool {
	for _, r := range s {
		if (r >= 0x0590 && r <= 0x08FF) ||
			(r >= 0x200E && r <= 0x200F) ||
			(r >= 0x202A && r <= 0x202E) ||
			(r >= 0x2066 && r <= 0x2069) ||
			(r >= 0xFB1D && r <= 0xFEFF) ||
			(r >= 0x10800 && r <= 0x10FFF) ||
			(r >= 0x1E800 && r <= 0x1EFFF) {
			return true
		}
	}
	return false
}

func splitBidi(s string) []bidiRun {
	if s == "" {
		return nil
	}
	if !needsBidi(s) {
		return []bidiRun{{text: s, start: 0, end: len(s), script: scriptOf(s)}}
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

// baseDirection reports whether a line is predominantly right to left. It is
// UAX #9 P2/P3: the first strong character decides, skipping isolate runs, so
// a scan avoids building a full bidi paragraph just to pick a base direction.
func baseDirection(s string) bool {
	if !needsBidi(s) {
		return false
	}
	isolate := 0
	for _, r := range s {
		if r < 0x80 {
			if isolate == 0 && (r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
				return false
			}
			continue
		}
		prop, _ := bidi.LookupRune(r)
		switch prop.Class() {
		case bidi.LRI, bidi.RLI, bidi.FSI:
			isolate++
		case bidi.PDI:
			if isolate > 0 {
				isolate--
			}
		case bidi.R, bidi.AL:
			if isolate == 0 {
				return true
			}
		case bidi.L:
			if isolate == 0 {
				return false
			}
		}
	}
	return false
}

// scriptOf returns the script of the first strong rune, defaulting to Latin.
func scriptOf(s string) language.Script {
	ascii := true
	for _, r := range s {
		if r >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return language.Latin
	}
	for _, r := range s {
		if r < 0x80 {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				return language.Latin
			}
			continue
		}
		prop, _ := bidi.LookupRune(r)
		switch prop.Class() {
		case bidi.L, bidi.R, bidi.AL:
			// A strong class decides the script; punctuation and digits do not.
			return language.LookupScript(r)
		}
	}
	return language.Latin
}
