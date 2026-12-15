package ui

import (
	"strings"

	"github.com/goi-gui/goi/internal/paint"
)

// CodeCaretPoint returns the window coordinates of an editable Code block's
// caret (the top-left of the caret cell), its line height, and whether the
// block could be measured. Go apps use it to anchor menus, completions and
// tooltips to the edited text rather than to the whole window.
func (w *Window) CodeCaretPoint(code *Code) (x, y, lineHeight float64, ok bool) {
	if w == nil || w.tree == nil || code == nil {
		return 0, 0, 0, false
	}
	f := code.M3()
	text := code.Text.Get()
	if !code.Editable.Get() {
		text = code.Source()
	}
	caret := code.Caret
	if caret < 0 {
		caret = 0
	}
	if caret > len(text) {
		caret = len(text)
	}
	rawLines := paint.CodeLines(text)
	if len(rawLines) == 0 {
		return 0, 0, 0, false
	}
	lineIdx := strings.Count(text[:caret], "\n")
	if lineIdx >= len(rawLines) {
		lineIdx = len(rawLines) - 1
	}
	rawLine := rawLines[lineIdx]
	endInLine := caret - rawLine.Start
	if endInLine < 0 {
		endInLine = 0
	}
	if endInLine > len(rawLine.Text) {
		endInLine = len(rawLine.Text)
	}
	tabs := paint.CodeTabSize(f)
	displayPos := paint.CodeDisplayIndex(rawLine.Text, endInLine, tabs)
	box := paint.CodeTextRect(f, absoluteRect(code))
	st := paint.CodeStyleFor(f)
	lh := st.LineHeight
	if lh <= 0 {
		lh = 16
	}
	advance := func(s string) float64 {
		if s == "" {
			return 0
		}
		if w.app != nil {
			if d, ok := w.app.driver.(*gpuDriver); ok && d.input != nil {
				return d.input.fieldWidth(f, s)
			}
		}
		return float64(len([]rune(s))) * st.Size * 0.55
	}
	rows := paint.CodeWrapRows(f, rawLines, box.W, advance)
	rowIndex := 0
	row := paint.CodeRow{Line: lineIdx, From: 0, To: len(paint.CodeExpandLine(rawLine.Text, tabs))}
	found := false
	for ri, r := range rows {
		if r.Line != lineIdx {
			continue
		}
		if !found {
			rowIndex = ri
			row = r
			found = true
		}
		last := ri+1 >= len(rows) || rows[ri+1].Line != lineIdx
		if displayPos < r.To || displayPos == r.To && last || r.From == r.To && displayPos == r.From {
			rowIndex = ri
			row = r
			found = true
			break
		}
	}
	expanded := paint.CodeExpandLine(rawLine.Text, tabs)
	from, to := row.From, row.To
	if from < 0 {
		from = 0
	}
	if to > len(expanded) {
		to = len(expanded)
	}
	if from > len(expanded) {
		from = len(expanded)
	}
	if from > to {
		from = to
	}
	if displayPos < from {
		displayPos = from
	}
	if displayPos > to {
		displayPos = to
	}
	x = box.X + advance(expanded[from:displayPos])
	y = box.Y + float64(rowIndex)*lh - code.TextScroll
	return x, y, lh, true
}
