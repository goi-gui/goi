package paint

import (
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/highlight"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// Code geometry.
const (
	codePad  = 12.0
	codeSize = 13.0
	// codeCopySize is the hit area of the copy button in the corner.
	codeCopySize = 32.0
)

// CodeBox is the text box inside a Code block, in the same space as r.
func CodeBox(r tree.Rect) tree.Rect {
	return tree.Rect{X: r.X + codePad, Y: r.Y + codePad, W: maxf(r.W-2*codePad, 0), H: maxf(r.H-2*codePad, 0)}
}

// CodeGutterWidth is the numbered gutter's width for a Code block, or 0 when
// line numbers are off.
func CodeGutterWidth(c *tree.Component) float64 {
	if c == nil {
		return 0
	}
	code, ok := c.Node().(*tree.Code)
	if !ok || !code.LineNumbers.Get() {
		return 0
	}
	lines := len(CodeLines(c.Text.Get()))
	if lines < 1 {
		lines = 1
	}
	return float64(len(strconv.Itoa(lines)))*7.5 + 14
}

// CodeTextRect is where a Code block's source text starts, after its gutter.
// Paint and input both use it so clicks land on the glyphs under the pointer.
func CodeTextRect(c *tree.Component, r tree.Rect) tree.Rect {
	box := CodeBox(r)
	if gw := CodeGutterWidth(c); gw > 0 {
		box.X += gw
		box.W = maxf(box.W-gw, 0)
	}
	return box
}

// CodeCopyRect is the copy button's box, which is also its hit area. The input
// layer reads it so a click lands where the glyph is drawn.
func CodeCopyRect(r tree.Rect) tree.Rect {
	return tree.Rect{
		X: r.Right() - 8 - codeCopySize,
		Y: r.Y + 8,
		W: codeCopySize,
		H: codeCopySize,
	}
}

// CodeStyle is the style a Code block draws with. The input layer measures with
// it too, so a click cannot drift from the glyphs.
func CodeStyle() m3.TextStyle {
	st := m3.RoleStyle("bodyMedium")
	st.Size = codeSize
	st.LineHeight = codeSize * 1.55
	return st
}

// CodeDefaultTabSize is how many columns a tab expands to when no tabSize is
// given or the Code block leaves it unset.
const CodeDefaultTabSize = 4

func codeTabWidth(tabSize []int) int {
	if len(tabSize) > 0 && tabSize[0] > 0 {
		return tabSize[0]
	}
	return CodeDefaultTabSize
}

// CodeTabSize returns a Code block's effective tab width.
func CodeTabSize(c *tree.Component) int {
	if c == nil {
		return CodeDefaultTabSize
	}
	if code, ok := c.Node().(*tree.Code); ok {
		if n := int(code.TabSize.Get()); n > 0 {
			return n
		}
	}
	return CodeDefaultTabSize
}

// CodeExpandLine expands tabs in one raw source line the way Code paints it.
func CodeExpandLine(s string, tabSize ...int) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	return strings.ReplaceAll(s, "\t", strings.Repeat(" ", codeTabWidth(tabSize)))
}

// CodeDisplayIndex maps a byte offset in a raw line to the expanded line the
// painter and caret shaper use.
func CodeDisplayIndex(raw string, rawPos int, tabSize ...int) int {
	if rawPos <= 0 {
		return 0
	}
	if rawPos > len(raw) {
		rawPos = len(raw)
	}
	tabs := codeTabWidth(tabSize)
	off := 0
	for i := 0; i < rawPos; i++ {
		if raw[i] == '\t' {
			off += tabs
		} else {
			off++
		}
	}
	return off
}

// CodeRawIndex maps a byte offset in the expanded line back to the raw line,
// snapping a point inside a tab to the nearer tab boundary.
func CodeRawIndex(raw string, dispPos int, tabSize ...int) int {
	if dispPos <= 0 {
		return 0
	}
	tabs := codeTabWidth(tabSize)
	d := 0
	for i := 0; i < len(raw); i++ {
		w := 1
		if raw[i] == '\t' {
			w = tabs
		}
		if dispPos < d+w {
			if dispPos-d <= w/2 {
				return i
			}
			return i + 1
		}
		d += w
		if dispPos == d {
			return i + 1
		}
	}
	return len(raw)
}

func codeBracketPositions(s string, caret int) (open, close int, ok bool) {
	isOpen := func(b byte) bool { return b == '(' || b == '[' || b == '{' }
	isClose := func(b byte) bool { return b == ')' || b == ']' || b == '}' }
	openFor := func(b byte) byte {
		switch b {
		case ')':
			return '('
		case ']':
			return '['
		}
		return '{'
	}
	closeFor := func(b byte) byte {
		switch b {
		case '(':
			return ')'
		case '[':
			return ']'
		}
		return '}'
	}
	pos := -1
	if caret < len(s) && (isOpen(s[caret]) || isClose(s[caret])) {
		pos = caret
	} else if caret > 0 && caret-1 < len(s) && (isOpen(s[caret-1]) || isClose(s[caret-1])) {
		pos = caret - 1
	}
	if pos < 0 {
		return 0, 0, false
	}
	if isOpen(s[pos]) {
		stack := []byte{closeFor(s[pos])}
		for i := pos + 1; i < len(s); i++ {
			b := s[i]
			if isOpen(b) {
				stack = append(stack, closeFor(b))
			} else if isClose(b) {
				if b != stack[len(stack)-1] {
					return 0, 0, false
				}
				stack = stack[:len(stack)-1]
				if len(stack) == 0 {
					return pos, i, true
				}
			}
		}
		return 0, 0, false
	}
	stack := []byte{openFor(s[pos])}
	for i := pos - 1; i >= 0; i-- {
		b := s[i]
		if isClose(b) {
			stack = append(stack, openFor(b))
		} else if isOpen(b) {
			if b != stack[len(stack)-1] {
				return 0, 0, false
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return i, pos, true
			}
		}
	}
	return 0, 0, false
}

// CodeLines splits a code block's source on hard line breaks. A code block does
// not wrap: it keeps its shape, and a line that does not fit is clipped.
func CodeLines(src string) []text.Line {
	count := 1
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			count++
		}
	}
	out := make([]text.Line, 0, count)
	from := 0
	for i := 0; i <= len(src); i++ {
		if i == len(src) || src[i] == '\n' {
			out = append(out, text.Line{Text: src[from:i], Start: from, End: i})
			from = i + 1
		}
	}
	return out
}

func (l *List) cachedCodeLines(src string) []text.Line {
	if l.codeLines != nil {
		if lines, ok := l.codeLines[src]; ok {
			return lines
		}
	}
	lines := CodeLines(src)
	if l.codeLines == nil || len(l.codeLines) >= 32 {
		l.codeLines = make(map[string][]text.Line)
	}
	l.codeLines[src] = lines
	return lines
}

// paintCode draws a fenced code block with syntax colours, the reader's
// selection underneath, and the copy button when the design asks for it.
func (l *List) paintCode(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	l.fillRect(r, col.SurfaceContainerLow, m3.ShapeMedium, 0, 0, clip)
	// Outlined is the default: a code block reads as a block without a declared
	// border, and `variant: filled` is the one that drops it.
	if variant(c, "outlined") != "filled" {
		l.fillRect(r, 0, m3.ShapeMedium, col.OutlineVariant, 1, clip)
	}

	st := CodeStyle()
	outerBox := CodeBox(r)
	box := CodeTextRect(c, r)
	gutter := CodeGutterWidth(c)
	textClip := intersect(clip, box)
	outerClip := intersect(clip, outerBox)
	body := disabledAlpha(c, col.OnSurface)
	advance := func(s string) float64 { return textWidth(l, s, st) }

	code, _ := c.Node().(*tree.Code)
	if code == nil {
		return
	}
	src, spans := code.Source(), code.Spans()
	lines := l.cachedCodeLines(src)
	editable := code.Editable.Get()
	rawLines := lines
	if editable {
		rawLines = l.cachedCodeLines(c.Text.Get())
	}

	selA, selB := code.SelA, code.SelB
	if editable {
		selA, selB = 0, 0
		if a, b, ok := c.Selection(); ok {
			selA, selB = a, b
		}
	}
	if selA > selB {
		selA, selB = selB, selA
	}
	visible := int(box.H / st.LineHeight)
	if visible < 1 {
		visible = 1
	}
	maxScroll := float64(maxInt(len(lines)-visible, 0)) * st.LineHeight
	if c.TextScroll > maxScroll {
		c.TextScroll = maxScroll
	}
	if c.TextScroll < 0 {
		c.TextScroll = 0
	}
	tabs := CodeTabSize(c)
	caretLine := -1
	if editable {
		for i, ln := range rawLines {
			if c.Caret >= ln.Start && c.Caret <= ln.End {
				caretLine = i
				break
			}
		}
	}
	if editable && c.Focused && !c.ScrollFree {
		if caretLine < 0 {
			caretLine = 0
		}
		// Keep a wheel-scrolled view where it is: only pull the view to the
		// caret when the caret is actually outside the visible lines, so a
		// click on a partially visible line does not shift the page.
		first := int(c.TextScroll / st.LineHeight)
		if caretLine < first {
			c.TextScroll = float64(caretLine) * st.LineHeight
		} else if float64(caretLine)*st.LineHeight >= c.TextScroll+box.H {
			top := caretLine - visible + 1
			if top < 0 {
				top = 0
			}
			c.TextScroll = float64(top) * st.LineHeight
		}
	}
	shift := c.TextScroll
	if editable && c.Focused && code.HighlightCurrentLine.Get() && caretLine >= 0 {
		y := box.Y + float64(caretLine)*st.LineHeight - shift
		if y+st.LineHeight > box.Y && y < box.Bottom() {
			l.fillRect(tree.Rect{X: outerBox.X, Y: y, W: outerBox.W, H: st.LineHeight},
				withAlpha(col.OnSurface, 0.08), 0, 0, 0, outerClip)
		}
	}
	if editable && c.Focused {
		rawText := c.Text.Get()
		if openPos, closePos, ok := codeBracketPositions(rawText, c.Caret); ok {
			bracketColor := withAlpha(col.Primary, 0.28)
			for _, pos := range []int{openPos, closePos} {
				line := -1
				for i, raw := range rawLines {
					if pos >= raw.Start && pos < raw.End {
						line = i
						break
					}
				}
				if line < 0 || line >= len(lines) {
					continue
				}
				raw := rawLines[line]
				local := pos - raw.Start
				from := CodeDisplayIndex(raw.Text, local, tabs)
				to := CodeDisplayIndex(raw.Text, local+1, tabs)
				lineText := lines[line].Text
				if from > len(lineText) || to > len(lineText) || from >= to {
					continue
				}
				x0 := box.X + advance(lineText[:from])
				x1 := box.X + advance(lineText[:to])
				y := box.Y + float64(line)*st.LineHeight - shift
				if y+st.LineHeight <= box.Y || y >= box.Bottom() {
					continue
				}
				l.fillRect(tree.Rect{X: x0 - 1, Y: y + 3, W: x1 - x0 + 2, H: st.LineHeight - 6},
					bracketColor, 2, 0, 0, textClip)
			}
		}
	}
	numStyle := st
	numStyle.Size = 11
	for i, ln := range lines {
		y := box.Y + float64(i)*st.LineHeight - shift
		if y+st.LineHeight <= box.Y+1 || y >= box.Bottom() {
			continue
		}
		if gutter > 0 {
			numColor := withAlpha(col.OnSurfaceVariant, 0.7)
			if editable && c.Focused && i == caretLine {
				numColor = col.OnSurface
			}
			l.textIn(strconv.Itoa(i+1), numStyle, numColor,
				tree.Rect{X: outerBox.X, Y: y, W: maxf(gutter-10, 0), H: st.LineHeight}, AlignEnd, outerClip)
		}
		if selA != selB {
			from, to := 0, 0
			if editable {
				if i < len(rawLines) && rawLines[i].End > selA && rawLines[i].Start < selB {
					raw := rawLines[i]
					from = CodeDisplayIndex(raw.Text, clampInt(selA-raw.Start, 0, len(raw.Text)), tabs)
					to = CodeDisplayIndex(raw.Text, clampInt(selB-raw.Start, 0, len(raw.Text)), tabs)
				}
			} else if ln.End > selA && ln.Start < selB {
				from = clampInt(selA-ln.Start, 0, len(ln.Text))
				to = clampInt(selB-ln.Start, 0, len(ln.Text))
			}
			if from != to {
				l.codeSelection(ln.Text, from, to, st, box, y, advance, textClip)
			}
		}
		l.codeLine(src, ln, spans, st, body, box, y, advance, textClip)
	}
	if editable && c.Focused && code.BoxSelect {
		aLine, bLine := code.BoxAnchorLine, code.BoxCaretLine
		if aLine > bLine {
			aLine, bLine = bLine, aLine
		}
		aCol, bCol := code.BoxAnchorCol, code.BoxCaretCol
		if aCol > bCol {
			aCol, bCol = bCol, aCol
		}
		for row := aLine; row <= bLine; row++ {
			if row < 0 || row >= len(lines) {
				continue
			}
			y := box.Y + float64(row)*st.LineHeight - shift
			if y+st.LineHeight <= box.Y || y >= box.Bottom() {
				continue
			}
			runes := []rune(lines[row].Text)
			ca, cb := clampInt(aCol, 0, len(runes)), clampInt(bCol, 0, len(runes))
			if cb > ca {
				x0 := box.X + advance(string(runes[:ca]))
				x1 := box.X + advance(string(runes[:cb]))
				l.fillRect(tree.Rect{X: x0, Y: y + st.LineHeight*0.1, W: x1 - x0, H: st.LineHeight * 0.8},
					withAlpha(col.Primary, m3.SelectionOpacity), 2, 0, 0, textClip)
			} else {
				x := box.X + advance(string(runes[:ca]))
				l.fillRect(tree.Rect{X: x, Y: y + 3, W: 2, H: st.LineHeight - 6}, col.Primary, 0, 0, 0, textClip)
			}
		}
	}
	if editable && c.Focused && c.CaretBlink {
		for _, extra := range code.ExtraCarets {
			line := 0
			for i, ln := range rawLines {
				if extra >= ln.Start && extra <= ln.End {
					line = i
					break
				}
			}
			prefix := ""
			if line < len(rawLines) {
				end := clampInt(extra-rawLines[line].Start, 0, len(rawLines[line].Text))
				prefix = CodeExpandLine(rawLines[line].Text[:end], tabs)
			}
			x := box.X + advance(prefix)
			y := box.Y + float64(line)*st.LineHeight - shift
			if y+st.LineHeight > box.Y && y < box.Bottom() {
				l.Ops = append(l.Ops, Op{
					Kind: Fill, Shape: RoundedRect,
					Rect:  [4]float32{float32(x), float32(y + 3), 2, float32(st.LineHeight - 6)},
					Color: col.Primary, Clip: clipArr(textClip),
				})
			}
		}
	}
	if editable && c.Focused && c.CaretBlink {
		line := 0
		for i, ln := range rawLines {
			if c.Caret >= ln.Start && c.Caret <= ln.End {
				line = i
				break
			}
		}
		prefix := ""
		if line < len(rawLines) {
			end := clampInt(c.Caret-rawLines[line].Start, 0, len(rawLines[line].Text))
			prefix = CodeExpandLine(rawLines[line].Text[:end], tabs)
		}
		x := box.X + advance(prefix)
		y := box.Y + float64(line)*st.LineHeight - shift
		if y+st.LineHeight > box.Y && y < box.Bottom() {
			l.Ops = append(l.Ops, Op{
				Kind: Fill, Shape: RoundedRect,
				Rect:  [4]float32{float32(x), float32(y + 3), 2, float32(st.LineHeight - 6)},
				Color: col.Primary, Clip: clipArr(textClip),
			})
		}
	}

	if c.ShowCopy.Get() {
		btn := CodeCopyRect(r)
		l.fillRect(btn, withAlpha(col.SecondaryContainer, 0.9), m3.ShapeSmall, 0, 0, clip)
		// The copy button is one small press target inside the block, so its
		// ripple is clipped to the button rather than to the whole Code box.
		l.ripple(c, btn, m3.ShapeSmall, col.OnSecondaryContainer, intersect(clip, btn))
		l.iconIn("content_copy", 18, col.OnSecondaryContainer, btn.X+btn.W/2, btn.Y+btn.H/2, clip)
	}
	if c.Base().ScrollbarVisible() {
		if thumb, ok := codeScrollbarThumb(c, r, maxScroll); ok {
			color := c.Base().ScrollbarColor()
			if color == 0 {
				color = withAlpha(col.OnSurfaceVariant, 0.4)
			}
			l.fillRect(thumb, color, c.Base().ScrollbarWidth()/2, 0, 0, clip)
		}
	}
}

// codeScrollbarThumb returns the proportional pill for a scrolled Code box.
func codeScrollbarThumb(c *tree.Component, r tree.Rect, maxScroll float64) (tree.Rect, bool) {
	if maxScroll <= 0 {
		return tree.Rect{}, false
	}
	box := CodeBox(r)
	view := box.H
	if view <= 0 {
		return tree.Rect{}, false
	}
	thumb := view * view / (view + maxScroll)
	if thumb < tree.ScrollbarMinLength {
		thumb = tree.ScrollbarMinLength
	}
	if thumb > view {
		thumb = view
	}
	frac := c.TextScroll / maxScroll
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	w := c.Base().ScrollbarWidth()
	return tree.Rect{
		X: r.Right() - w - tree.ScrollbarInset,
		Y: box.Y + (view-thumb)*frac,
		W: w,
		H: thumb,
	}, true
}

// codeSelection draws the highlight for a byte range on one line.
func (l *List) codeSelection(line string, from, to int, st m3.TextStyle, box tree.Rect, y float64,
	advance func(string) float64, clip tree.Rect,
) {
	from = clampInt(from, 0, len(line))
	to = clampInt(to, 0, len(line))
	if from == to {
		return
	}
	x0 := advance(line[:from])
	x1 := advance(line[:to])
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect,
		Rect:   [4]float32{float32(box.X + x0), float32(y + st.LineHeight*0.1), float32(x1 - x0), float32(st.LineHeight * 0.8)},
		Radius: [4]float32{2, 2, 2, 2},
		Color:  withAlpha(l.Theme.Colors.Primary, m3.SelectionOpacity),
		Clip:   clipArr(clip),
	})
}

// codeLine draws one source line, splitting it into highlighted runs.
func (l *List) codeLine(src string, ln text.Line, spans []highlight.Span, st m3.TextStyle, body uint32,
	box tree.Rect, y float64, advance func(string) float64, clip tree.Rect,
) {
	col := l.Theme.Colors
	x := box.X
	at := ln.Start
	for _, sp := range spans {
		if sp.End <= ln.Start || sp.Start >= ln.End {
			continue
		}
		from, to := maxInt(sp.Start, ln.Start), minInt(sp.End, ln.End)
		if from > at {
			l.codeRun(src[at:from], col.OnSurface, st, x, y, box, clip, advance)
			x += advance(src[at:from])
		}
		run := src[from:to]
		l.codeRun(run, codeColor(sp.Kind, col, body), st, x, y, box, clip, advance)
		x += advance(run)
		at = to
	}
	if at < ln.End {
		l.codeRun(src[at:ln.End], col.OnSurface, st, x, y, box, clip, advance)
	}
}

// codeRun draws one colored run of a line.
func (l *List) codeRun(s string, color uint32, st m3.TextStyle, x, y float64, box tree.Rect, clip tree.Rect, advance func(string) float64) {
	if s == "" {
		return
	}
	if x >= box.Right() {
		return // fully past the right edge
	}
	l.textIn(s, st, color, tree.Rect{X: x, Y: y, W: advance(s), H: st.LineHeight}, AlignStart, clip)
}

// codeColor maps a span kind to a theme role, so a scheme change recolors the
// code with the rest of the page.
func codeColor(k highlight.Kind, col m3.Colors, body uint32) uint32 {
	switch k {
	case highlight.Keyword, highlight.Function:
		return col.Primary
	case highlight.String, highlight.Attribute:
		return col.Tertiary
	case highlight.Number, highlight.Type:
		return col.Secondary
	case highlight.Comment, highlight.Operator:
		return col.OnSurfaceVariant
	}
	return body
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
