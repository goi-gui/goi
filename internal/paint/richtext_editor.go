package paint

import (
	"unicode/utf8"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// Rich text editor geometry: a compact outlined surface with the same wrapping
// and caret helpers as a multiline field.
const richEditorPad = 12.0

// RichEditorBox is the text box inside a RichTextEditor, in the same space as r.
func RichEditorBox(r tree.Rect) tree.Rect {
	return tree.Rect{
		X: r.X + richEditorPad,
		Y: r.Y + richEditorPad,
		W: maxf(r.W-2*richEditorPad, 0),
		H: maxf(r.H-2*richEditorPad, 0),
	}
}

// RichEditorLineHeight is the line height the editor wraps with.
func RichEditorLineHeight() float64 {
	st := m3.RoleStyle("bodyLarge")
	if st.LineHeight > 0 {
		return st.LineHeight
	}
	return st.Size * 1.2
}

func (l *List) paintRichTextEditor(c *tree.Component, r tree.Rect, clip tree.Rect) {
	rte, ok := c.Node().(*tree.RichTextEditor)
	if !ok {
		return
	}
	col := l.Theme.Colors
	bg := col.SurfaceContainerHighest
	border := col.Outline
	bw := 1.0
	if c.Disabled.Get() {
		bg = withAlpha(bg, m3.DisabledContainerOpacity)
		border = withAlpha(border, m3.DisabledContainerOpacity)
	}
	if c.Focused {
		border, bw = col.Primary, 2
	}
	if c.Error.Get() && !c.Disabled.Get() {
		border = col.Error
	}
	l.fillRect(r, bg, m3.ShapeExtraSmall, border, bw, clip)

	st := l.style("bodyLarge")
	lh := st.LineHeight
	if lh <= 0 {
		lh = st.Size * 1.2
	}
	body := disabledAlpha(c, col.OnSurface)
	hint := disabledAlpha(c, col.OnSurfaceVariant)
	box := RichEditorBox(r)
	textClip := intersect(clip, box)
	align := AlignStart
	if l.RTL {
		align = AlignEnd
	}
	advance := func(s string) float64 { return textWidth(l, s, st) }
	lines := TextAreaLines(c.Text.Get(), box.W, advance)
	c.TextScroll = areaScroll(c, lines, box, lh)
	shift := c.TextScroll

	raw := c.Text.Get()
	styles := rte.StyleBytes()
	if c.Focused {
		if a, b, ok := c.Selection(); ok {
			richAreaSelection(l, lines, raw, a, b, box, st, lh, shift, textClip, styles)
		}
	}
	for i, ln := range lines {
		y := box.Y + float64(i)*lh - shift
		if y+lh < box.Y || y > box.Bottom() {
			continue
		}
		x := box.X
		start := 0
		for start < len(ln.Text) {
			_, size := utf8.DecodeRuneInString(ln.Text[start:])
			if size < 1 {
				size = 1
			}
			flag := byte(0)
			if at := ln.Start + start; at < len(styles) {
				flag = styles[at]
			}
			end := start + size
			for end < len(ln.Text) {
				_, n := utf8.DecodeRuneInString(ln.Text[end:])
				if n < 1 {
					n = 1
				}
				next := byte(0)
				if at := ln.Start + end; at < len(styles) {
					next = styles[at]
				}
				if next != flag {
					break
				}
				end += n
			}
			run := ln.Text[start:end]
			rsh := st
			if flag&1 != 0 {
				rsh.Weight = text.StepWeight(st.Weight, true)
			}
			runW := advance(run)
			if l.CaretFace != nil {
				if face := l.CaretFace(st.Size, rsh.Weight, l.family); face != nil {
					runW = face.CaretMap(run).LineWidth()
				}
			}
			if runW > 0 {
				color := body
				if flag&16 != 0 {
					color = col.Primary
					l.fillRect(tree.Rect{X: x - 2, Y: y + (lh-st.Size*1.3)/2, W: runW + 4, H: st.Size * 1.3},
						col.SurfaceContainer, 3, 0, 0, textClip)
				}
				before := len(l.Ops)
				l.textIn(run, rsh, color,
					tree.Rect{X: x, Y: y, W: runW, H: lh}, AlignStart, textClip)
				if flag&2 != 0 && len(l.Ops) > before {
					l.Ops[len(l.Ops)-1].Italic = true
				}
				if flag&4 != 0 {
					l.Ops = append(l.Ops, Op{
						Kind: Fill, Shape: RoundedRect,
						Rect:  [4]float32{float32(x), float32(y + lh - 4), float32(runW), 1},
						Color: color, Clip: clipArr(textClip),
					})
				}
				if flag&8 != 0 {
					l.Ops = append(l.Ops, Op{
						Kind: Fill, Shape: RoundedRect,
						Rect:  [4]float32{float32(x), float32(y + lh/2), float32(runW), 1},
						Color: color, Clip: clipArr(textClip),
					})
				}
			}
			x += runW
			start = end
		}
	}
	if raw == "" && c.Preedit == "" && c.Placeholder.Get() != "" {
		l.textIn(c.Placeholder.Get(), st, hint,
			tree.Rect{X: box.X, Y: box.Y, W: box.W, H: lh}, align, textClip)
	}
	if c.Focused && c.Preedit != "" {
		idx, x, lineW := richAreaCaret(l, lines, c.Caret, styles, st)
		lineLeft := box.X
		if l.RTL {
			lineLeft = box.X + box.W - lineW
		}
		y := box.Y + float64(idx)*lh - shift
		px := lineLeft + x
		if l.RTL {
			px -= textWidth(l, c.Preedit, st)
		}
		l.textIn(c.Preedit, st, body, tree.Rect{X: px, Y: y, W: box.Right() - px, H: lh}, AlignStart, textClip)
	}
	if c.Focused && c.CaretBlink {
		idx, x, lineW := richAreaCaret(l, lines, c.Caret, styles, st)
		lineLeft := box.X
		if l.RTL {
			lineLeft = box.X + box.W - lineW
		}
		y := box.Y + float64(idx)*lh - shift
		caretX := lineLeft + x
		if c.Preedit != "" {
			px := lineLeft + x
			if l.RTL {
				px -= textWidth(l, c.Preedit, st)
			}
			caretX = px + preeditCaretOffset(l, c.Preedit, c.PreeditCaret, st)
		}
		if y+lh > box.Y && y < box.Bottom() {
			l.Ops = append(l.Ops, Op{
				Kind: Fill, Shape: RoundedRect,
				Rect:  [4]float32{float32(caretX), float32(y + 3), 2, float32(lh - 6)},
				Color: col.Primary, Clip: clipArr(textClip),
			})
		}
	}
}

// richStyleRuns splits a line into style runs using the per-byte flags so each
// run gets the face matching its weight.
func richStyleRuns(l *List, lineText string, lineStart int, styles []byte, st m3.TextStyle) []text.StyledRun {
	if l.CaretFace == nil || lineText == "" {
		return nil
	}
	var runs []text.StyledRun
	start := 0
	for start < len(lineText) {
		_, size := utf8.DecodeRuneInString(lineText[start:])
		if size < 1 {
			size = 1
		}
		flag := byte(0)
		if at := lineStart + start; at < len(styles) {
			flag = styles[at]
		}
		end := start + size
		for end < len(lineText) {
			_, n := utf8.DecodeRuneInString(lineText[end:])
			if n < 1 {
				n = 1
			}
			next := byte(0)
			if at := lineStart + end; at < len(styles) {
				next = styles[at]
			}
			if next != flag {
				break
			}
			end += n
		}
		weight := st.Weight
		if flag&1 != 0 {
			weight = text.StepWeight(st.Weight, true)
		}
		face := l.CaretFace(st.Size, weight, l.family)
		if face == nil {
			return nil
		}
		runs = append(runs, text.StyledRun{Text: lineText[start:end], Face: face})
		start = end
	}
	return runs
}

func richCaretMap(l *List, lineText string, lineStart int, styles []byte, st m3.TextStyle) *text.ShapedCaretMap {
	runs := richStyleRuns(l, lineText, lineStart, styles, st)
	if len(runs) == 0 {
		return nil
	}
	return text.StyledCaretMap(runs)
}

func richAreaCaret(l *List, lines []text.Line, caret int, styles []byte, st m3.TextStyle) (idx int, x, lineW float64) {
	if len(lines) == 0 {
		return 0, 0, 0
	}
	for i, ln := range lines {
		if caret >= ln.Start && caret <= ln.End {
			local := clampInt(caret-ln.Start, 0, len(ln.Text))
			if cm := richCaretMap(l, ln.Text, ln.Start, styles, st); cm != nil {
				return i, cm.CaretX(local), cm.LineWidth()
			}
			cx, lw := textCaretX(l, ln.Text, local, st)
			return i, cx, lw
		}
	}
	last := lines[len(lines)-1]
	if cm := richCaretMap(l, last.Text, last.Start, styles, st); cm != nil {
		return len(lines) - 1, 0, cm.LineWidth()
	}
	return len(lines) - 1, 0, textWidth(l, last.Text, st)
}

func richAreaSelection(l *List, lines []text.Line, src string, a, b int, box tree.Rect, st m3.TextStyle, lh, shift float64, clip tree.Rect, styles []byte) {
	if a > b {
		a, b = b, a
	}
	for i, ln := range lines {
		if ln.End < a || ln.Start > b {
			continue
		}
		from := clampInt(a-ln.Start, 0, len(ln.Text))
		to := clampInt(b-ln.Start, 0, len(ln.Text))
		if from == to {
			continue
		}
		var spans [][2]float64
		lineW := textWidth(l, ln.Text, st)
		if cm := richCaretMap(l, ln.Text, ln.Start, styles, st); cm != nil {
			lineW = cm.LineWidth()
			spans = cm.SelectionRanges(from, to)
		} else {
			spans = textSelectionSpans(l, ln.Text, from, to, st)
		}
		lineLeft := box.X
		if l.RTL {
			lineLeft = box.X + box.W - lineW
		}
		y := box.Y + float64(i)*lh - shift
		for _, span := range spans {
			x0, x1 := lineLeft+span[0], lineLeft+span[1]
			if x1-x0 == 0 {
				x1 = x0 + 1
			}
			l.Ops = append(l.Ops, Op{
				Kind: Fill, Shape: RoundedRect,
				Rect:   [4]float32{float32(x0), float32(y + lh*0.1), float32(x1 - x0), float32(lh * 0.8)},
				Radius: [4]float32{2, 2, 2, 2},
				Color:  withAlpha(l.Theme.Colors.Primary, m3.SelectionOpacity),
				Clip:   clipArr(clip),
			})
		}
	}
}
