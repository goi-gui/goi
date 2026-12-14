package tree

import "unicode/utf8"

// Rich text style bits carried per byte of a RichTextEditor's Text.
const (
	richBold byte = 1 << iota
	richItalic
	richUnderline
	richStrike
	richCode
)

// RichTextEditor is a multiline editor whose runs carry bold, italic,
// underline, strike and inline-code styles. Text is the single source of the
// characters; styles holds one flag byte per byte of it, so the common field
// editing path (caret, selection, IME, wrapping) works unchanged. Formatting
// applies to the current selection with ToggleBold/Italic/Underline/Strike/
// Code or Ctrl+B/I/U in the editor; Spans and SetSpans exchange runs with Go.
type RichTextEditor struct {
	Component
	styles   []byte
	lastText string
}

// Kind implements Node.
func (*RichTextEditor) Kind() string { return "RichTextEditor" }

func (r *RichTextEditor) namedProps() []NamedProp { return r.props("RichTextEditor") }

// syncStylesTo aligns styles with text, adjusting through the diff when the
// text changed outside the normal edit path.
func (r *RichTextEditor) syncStylesTo(text string) {
	if text == r.lastText && len(r.styles) == len(text) {
		return
	}
	r.adjust(r.lastText, text)
	r.lastText = text
}

// ApplyEdit updates the style bytes for an edit from old to text. It is called
// before Text is written, so the style run under an insertion is known.
func (r *RichTextEditor) ApplyEdit(old, text string) {
	if r == nil {
		return
	}
	r.syncStylesTo(old)
	r.adjust(old, text)
	r.lastText = text
	r.Base().MarkDirty(DirtyPaint)
}

// adjust maps old rune styles through the changed span to new text.
func (r *RichTextEditor) adjust(old, new string) {
	oldRunes := []rune(old)
	newRunes := []rune(new)
	oldFlags := make([]byte, len(oldRunes))
	bi := 0
	for i, ru := range oldRunes {
		var f byte
		if bi < len(r.styles) {
			f = r.styles[bi]
		}
		oldFlags[i] = f
		bi += utf8.RuneLen(ru)
	}
	p := 0
	for p < len(oldRunes) && p < len(newRunes) && oldRunes[p] == newRunes[p] {
		p++
	}
	s := 0
	for s < len(oldRunes)-p && s < len(newRunes)-p &&
		oldRunes[len(oldRunes)-1-s] == newRunes[len(newRunes)-1-s] {
		s++
	}
	inserted := len(newRunes) - p - s
	inherit := byte(0)
	if p > 0 {
		inherit = oldFlags[p-1]
	} else if p < len(oldFlags) {
		inherit = oldFlags[p]
	}
	flags := make([]byte, 0, len(newRunes))
	flags = append(flags, oldFlags[:p]...)
	for i := 0; i < inserted; i++ {
		flags = append(flags, inherit)
	}
	flags = append(flags, oldFlags[len(oldFlags)-s:]...)
	styles := make([]byte, 0, len(new))
	for i, ru := range newRunes {
		f := byte(0)
		if i < len(flags) {
			f = flags[i]
		}
		for j := 0; j < utf8.RuneLen(ru); j++ {
			styles = append(styles, f)
		}
	}
	r.styles = styles
}

// StyleBytes returns the per-byte style flags aligned with Text.
func (r *RichTextEditor) StyleBytes() []byte {
	if r == nil {
		return nil
	}
	r.syncStylesTo(r.Text.Get())
	return r.styles
}

// Spans returns the styled runs, coalescing adjacent equal styles. Joining
// their Text values gives the editor's plain Text.
func (r *RichTextEditor) Spans() []Span {
	if r == nil {
		return nil
	}
	r.syncStylesTo(r.Text.Get())
	text := r.Text.Get()
	if text == "" {
		return nil
	}
	var out []Span
	start := 0
	startFlag := byte(0)
	first := true
	for i, size := range runeOffsets(text) {
		var flag byte
		if i < len(r.styles) {
			flag = r.styles[i]
		}
		if first {
			first = false
			startFlag = flag
			start = i
			continue
		}
		if flag != startFlag {
			out = append(out, styleSpan(text[start:i], startFlag))
			start = i
			startFlag = flag
		}
		_ = size
	}
	out = append(out, styleSpan(text[start:], startFlag))
	return out
}

// runeOffsets yields byte offsets of runes in s.
func runeOffsets(s string) []int {
	out := make([]int, 0, len(s))
	for i := range s {
		if i == 0 || s[i]&0xC0 != 0x80 {
			out = append(out, i)
		}
	}
	return out
}

func styleSpan(s string, f byte) Span {
	return Span{
		Text:      s,
		Bold:      f&richBold != 0,
		Italic:    f&richItalic != 0,
		Underline: f&richUnderline != 0,
		Strike:    f&richStrike != 0,
		Code:      f&richCode != 0,
	}
}

// SetSpans replaces the text and formatting with styled runs. Their Text
// values are concatenated into Text; unfilled spans become plain runs.
func (r *RichTextEditor) SetSpans(spans []Span) {
	if r == nil {
		return
	}
	var text string
	styles := make([]byte, 0)
	for _, sp := range spans {
		text += sp.Text
		var f byte
		if sp.Bold {
			f |= richBold
		}
		if sp.Italic {
			f |= richItalic
		}
		if sp.Underline {
			f |= richUnderline
		}
		if sp.Strike {
			f |= richStrike
		}
		if sp.Code {
			f |= richCode
		}
		for i := 0; i < len(sp.Text); i++ {
			styles = append(styles, f)
		}
	}
	r.Text.Set(text)
	r.styles = styles
	r.lastText = text
	r.Caret = len(text)
	r.SelAnchor = -1
	r.ClearPreedit()
	r.ResetCaretBlink()
	r.Base().MarkDirty(DirtyLayout)
}

// styleToggle applies one style bit to the current selection, setting it when
// any selected run lacks it and clearing it when all already have it.
func (r *RichTextEditor) styleToggle(bit byte) bool {
	if r == nil || r.ReadOnly.Get() || r.Disabled.Get() {
		return false
	}
	r.syncStylesTo(r.Text.Get())
	a, b, ok := r.Selection()
	if !ok || b <= a {
		return false
	}
	all := true
	for i := a; i < b && i < len(r.styles); i++ {
		if r.styles[i]&bit == 0 {
			all = false
			break
		}
	}
	for i := a; i < b && i < len(r.styles); i++ {
		if all {
			r.styles[i] &^= bit
		} else {
			r.styles[i] |= bit
		}
	}
	r.Base().MarkDirty(DirtyLayout)
	return true
}

// ToggleBold toggles bold on the current selection.
func (r *RichTextEditor) ToggleBold() bool { return r.styleToggle(richBold) }

// ToggleItalic toggles italic on the current selection.
func (r *RichTextEditor) ToggleItalic() bool { return r.styleToggle(richItalic) }

// ToggleUnderline toggles underline on the current selection.
func (r *RichTextEditor) ToggleUnderline() bool { return r.styleToggle(richUnderline) }

// ToggleStrike toggles strike-through on the current selection.
func (r *RichTextEditor) ToggleStrike() bool { return r.styleToggle(richStrike) }

// ToggleCode toggles inline-code styling on the current selection.
func (r *RichTextEditor) ToggleCode() bool { return r.styleToggle(richCode) }
