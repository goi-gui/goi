package ui

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// drag updates a slider from the pointer position. In range mode it moves the
// handle the press took, clamped so the two cannot cross.
func (i *interactor) drag(x, y float64) {
	if i.pressed == nil || i.pressed.Kind() != "Slider" {
		return
	}
	c := comp(i.pressed)
	if readOnly(c) {
		return
	}
	box := absoluteRect(i.pressed)
	s, _ := i.pressed.(*tree.Slider)
	frac := sliderFracFor(s, box, x, y, i.windowRTL())
	lo, hi := c.Min.Get(), c.Max.Get()
	v := lo + frac*(hi-lo)
	if step := c.Step.Get(); step > 0 {
		v = lo + float64(int((v-lo)/step+0.5))*step
	}
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	isRange := s != nil
	if isRange && s.Variant.Get() == "range" {
		a, b := s.Range()
		if s.Grab == 1 {
			b = math.Max(v, a)
		} else {
			a = math.Min(v, b)
		}
		s.Value.Set(a)
		s.End.Set(b)
		s.RangeEvent.Emit([2]float64{a, b})
		c.Change.Emit(v)
		i.markDirty()
		return
	}
	c.Value.Set(v)
	c.Change.Emit(v)
	i.markDirty()
}

// updateSliderHover records which handle the pointer is over, so a range
// slider's value tooltip names the handle a press would move.
func (i *interactor) updateSliderHover(hit tree.Node, x, y float64) {
	if s, ok := hit.(*tree.Slider); ok {
		s.HoverGrab = sliderHandleAt(s, absoluteRect(s), x, y, i.windowRTL())
	}
}

// sliderHandleAt is the handle nearest a pointer position: the low one unless
// the high one of a range slider is nearer.
func sliderHandleAt(s *tree.Slider, box tree.Rect, x, y float64, rtl bool) int {
	if s.Variant.Get() != "range" {
		return 0
	}
	lo, hi := s.Min.Get(), s.Max.Get()
	if hi <= lo {
		return 0
	}
	frac := sliderFracFor(s, box, x, y, rtl)
	a, b := s.Range()
	if math.Abs(frac-(b-lo)/(hi-lo)) < math.Abs(frac-(a-lo)/(hi-lo)) {
		return 1
	}
	return 0
}

// grabSlider picks the handle a press takes: in range mode the nearer of the
// two, otherwise the only one.
func (i *interactor) grabSlider(n tree.Node, x, y float64) {
	s, ok := n.(*tree.Slider)
	if !ok {
		return
	}
	s.Grab = sliderHandleAt(s, absoluteRect(s), x, y, i.windowRTL())
	s.HoverGrab = s.Grab
}

// sliderFracFor is the pointer fraction on the slider's own axis: x for a
// horizontal slider, y for a vertical one.
func sliderFracFor(s *tree.Slider, box tree.Rect, x, y float64, rtl bool) float64 {
	if s != nil && s.Orientation.Get() == "vertical" {
		return verticalSliderFrac(box, y)
	}
	return sliderFrac(box, x, rtl)
}

// verticalSliderFrac turns a y position into a 0..1 fraction, 1 at the top.
func verticalSliderFrac(box tree.Rect, y float64) float64 {
	inset := 2.0 // half the 4dp handle
	trackH := box.H - 2*inset
	if trackH <= 0 {
		return 0
	}
	frac := 1 - (y-box.Y-inset)/trackH
	return math.Max(0, math.Min(1, frac))
}

// sliderFrac turns an x position into a 0..1 track fraction.
func sliderFrac(box tree.Rect, x float64, rtl bool) float64 {
	inset := 2.0 // half the 4dp handle, matching paintSlider
	trackW := box.W - 2*inset
	if trackW <= 0 {
		return 0
	}
	frac := (x - box.X - inset) / trackW
	if rtl {
		frac = 1 - frac
	}
	return math.Max(0, math.Min(1, frac))
}

// caretFromPoint places the caret at the nearest rune boundary to x, extending
// the selection when extend is set.
func (i *interactor) caretFromPoint(f *tree.Component, x, y float64, extend bool) {
	idx := i.indexAtXY(f, x, y)
	f.MoveCaret(idx, extend)
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// indexAtXY is the multiline form: a TextArea is mapped through its wrapped
// lines, everything else through the single line it draws.
func (i *interactor) indexAtXY(f *tree.Component, x, y float64) int {
	if isMultiline(f) {
		return i.areaIndexAt(f, x, y)
	}
	node := i.focusNode(f)
	if node == nil {
		return 0
	}
	// A hidden field paints dots, and the click is measured against them, so
	// the nearest boundary in that text is mapped back to the value it hides.
	s := f.Text.Get()
	obscure := f.Obscured()
	shown := tree.FieldText(s, obscure)
	box := fieldTextBox(node)
	size, _ := lineFieldSize(node)
	var cmap *text.ShapedCaretMap
	if !obscure {
		cmap = i.fieldLineMap(f, shown, 0, size)
	}
	lineW := i.textWidth(shown)
	if cmap != nil {
		lineW = cmap.LineWidth()
	}
	lineLeft := fieldTextStart(node)
	if i.windowRTL() {
		lineLeft = box.Right() - lineW
	}
	var best int
	if cmap != nil {
		best = cmap.IndexAt(x - lineLeft)
	} else {
		best = text.CaretIndexAt(shown, x-lineLeft, i.textWidth)
	}
	return tree.FieldValueIndex(s, best, obscure)
}

// fieldTextStart is where the visible value text begins inside a field,
// matching the painter: a 16dp inset plus room for a leading icon, minus the
// horizontal scroll that keeps the caret in view. A search bar starts after its
// own 52dp search icon instead.
func fieldTextStart(n tree.Node) float64 {
	c := comp(n)
	if c == nil {
		return absoluteRect(n).X + 16
	}
	// The text may be scrolled left to keep the caret in view.
	return fieldTextBox(n).X - c.TextScroll
}

// fieldTextBox is the visible area the value text occupies, in window
// coordinates. It matches the painter: 16dp inset plus room for icons, or the
// 52dp search inset.
func fieldTextBox(n tree.Node) tree.Rect {
	box := absoluteRect(n)
	if c := comp(n); c != nil && (n.Kind() == "TextField" || n.Kind() == "NumberField" || n.Kind() == "OTPField") {
		box = paint.TextFieldBox(box, c.Supporting.Get() != "")
	}
	if n.Kind() == "ColorPicker" {
		field := paint.ColorLayoutOf(box).Hex
		return tree.Rect{X: field.X + 12, Y: field.Y, W: field.W - 24, H: field.H}
	}
	if n.Kind() == "SearchBar" {
		return tree.Rect{X: box.X + 52, Y: box.Y, W: box.W - 104, H: box.H}
	}
	if n.Kind() == "Code" {
		return paint.CodeTextRect(comp(n), box)
	}
	if n.Kind() == "RichTextEditor" {
		return paint.RichEditorBox(box)
	}
	x, w := box.X+16, box.W-32
	if c := comp(n); c != nil {
		lead, trail := c.FieldGutters()
		rtl := rtlNode(n)
		if rtl {
			if trail {
				x += 40
				w -= 40
			}
			if lead {
				w -= 40
			}
		} else {
			if lead {
				x += 40
				w -= 40
			}
			if trail {
				w -= 40
			}
		}
	}
	if n.Kind() == "NumberField" {
		if rtlNode(n) {
			x += tree.NumberStepperWidth
		}
		w -= tree.NumberStepperWidth
	}
	if otp, ok := n.(*tree.OTPField); ok {
		cells := otp.CellsDir(box, rtlNode(n))
		if len(cells) > 0 {
			cell := cells[otp.ActiveCell()]
			return tree.Rect{X: cell.X, Y: cell.Y, W: cell.W, H: cell.H}
		}
	}
	return tree.Rect{X: x, Y: box.Y, W: w, H: box.H}
}

// textWidth is the advance width of field text, measured the same way the
// painter measures it so carets land between the glyphs they follow.
func (i *interactor) textWidth(s string) float64 {
	if s == "" {
		return 0
	}
	if i.measure != nil {
		return i.measure(s, 16, 400)
	}
	// shortcut: without a font library (headless), the painter's 0.55 estimate
	// stands in for shaped advances.
	return float64(len([]rune(s))) * 16 * 0.55
}

// lineEdge is the start or end of the logical line the caret is on, which is
// what Home and End mean in a multiline field.
func (i *interactor) lineEdge(f *tree.Component, end bool) int {
	s, c := f.Text.Get(), clampRune(f.Text.Get(), f.Caret)
	if !isMultiline(f) {
		if end {
			return len(s)
		}
		return 0
	}
	if end {
		if n := strings.IndexByte(s[c:], '\n'); n >= 0 {
			return c + n
		}
		return len(s)
	}
	if n := strings.LastIndexByte(s[:c], '\n'); n >= 0 {
		return n + 1
	}
	return 0
}

// moveCaretVertical walks the wrapped lines, keeping the caret at the same
// horizontal position rather than the same byte column, which is what the eye
// expects when a line wraps.
// fieldWidth measures one field's text at the size its painter uses.
// fieldLineMap builds the cluster-exact caret map for one visual line of an
// editing field. RichTextEditor style runs use their own weight face so bold
// runs measure wider and caret positions land on real glyph clusters.
func (i *interactor) fieldLineMap(f *tree.Component, line string, lineStart int, size float64) *text.ShapedCaretMap {
	if i.caretFace == nil || line == "" {
		return nil
	}
	weight := 400
	var rte *tree.RichTextEditor
	if f != nil {
		if n, ok := f.Base().Node().(*tree.RichTextEditor); ok {
			rte = n
		}
	}
	if rte == nil {
		face := i.caretFace(size, weight, "")
		if face == nil {
			return nil
		}
		return face.CaretMap(line)
	}
	styles := rte.StyleBytes()
	var runs []text.StyledRun
	start := 0
	for start < len(line) {
		_, sz := utf8.DecodeRuneInString(line[start:])
		if sz < 1 {
			sz = 1
		}
		flag := byte(0)
		if at := lineStart + start; at < len(styles) {
			flag = styles[at]
		}
		end := start + sz
		for end < len(line) {
			_, n := utf8.DecodeRuneInString(line[end:])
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
		w := weight
		if flag&1 != 0 {
			w = text.StepWeight(w, true)
		}
		face := i.caretFace(size, w, "")
		if face == nil {
			return nil
		}
		runs = append(runs, text.StyledRun{Text: line[start:end], Face: face})
		start = end
	}
	return text.StyledCaretMap(runs)
}

// lineFieldSize returns the point size and line height an editing node paints
// with, matching paint's text-role choices.
func lineFieldSize(n tree.Node) (size, lh float64) {
	if n != nil && n.Kind() == "Code" {
		var comp *tree.Component
		if code, ok := n.(*tree.Code); ok {
			comp = code.M3()
		}
		st := paint.CodeStyleFor(comp)
		return st.Size, st.LineHeight
	}
	st := m3.RoleStyle("bodyLarge")
	lh = st.LineHeight
	if lh <= 0 {
		lh = st.Size * 1.2
	}
	return st.Size, lh
}

func (i *interactor) fieldWidth(f *tree.Component, s string) float64 {
	if s == "" {
		return 0
	}
	size := 16.0
	if n := f.Base().Node(); n != nil && n.Kind() == "Code" {
		size = paint.CodeStyleFor(f).Size
	}
	if i.measure != nil {
		return i.measure(s, size, 400)
	}
	return float64(len([]rune(s))) * size * 0.55
}

func (i *interactor) moveCaretVertical(f *tree.Component, dir int, extend bool) {
	if !isMultiline(f) {
		// Single-line fields treat Up/Down as home/end, as they always have.
		if dir < 0 {
			i.caretTo(f, 0, extend)
		} else {
			i.caretTo(f, len(f.Text.Get()), extend)
		}
		return
	}
	lines := i.areaLines(f)
	if len(lines) == 0 {
		return
	}
	measure := func(t string) float64 { return i.fieldWidth(f, t) }
	size, _ := lineFieldSize(i.focusNode(f))
	isCode := i.focusNode(f).Kind() == "Code"
	codeTabs := paint.CodeTabSize(f)
	cur, x, curW := 0, 0.0, 0.0
	for idx, ln := range lines {
		if f.Caret >= ln.Start && f.Caret <= ln.End {
			cur = idx
			lineText := ln.Text
			local := clampRune(ln.Text, f.Caret-ln.Start)
			if isCode {
				lineText = paint.CodeExpandLine(ln.Text, codeTabs)
				local = paint.CodeDisplayIndex(ln.Text, local, codeTabs)
			}
			if cm := i.fieldLineMap(f, lineText, ln.Start, size); cm != nil {
				x, curW = cm.CaretX(local), cm.LineWidth()
			} else {
				x, curW = text.CaretX(lineText, local, measure)
			}
			break
		}
	}
	next := cur + dir
	if next < 0 || next >= len(lines) {
		return
	}
	target := lines[next]
	targetText := target.Text
	if isCode {
		targetText = paint.CodeExpandLine(target.Text, codeTabs)
	}
	var targetW float64
	var stops []text.CaretStop
	if cm := i.fieldLineMap(f, targetText, target.Start, size); cm != nil {
		targetW = cm.LineWidth()
		stops = cm.Stops()
	} else {
		targetW = measure(targetText)
		stops = text.CaretStops(targetText, measure)
	}
	want := x
	if i.windowRTL() {
		want = x + targetW - curW
	}
	best, bestD := 0, math.Inf(1)
	for _, stop := range stops {
		if d := math.Abs(stop.X - want); d < bestD {
			best, bestD = stop.Index, d
		}
	}
	if isCode {
		best = paint.CodeRawIndex(target.Text, best, codeTabs)
	}
	i.caretTo(f, target.Start+best, extend)
}

// areaFilled reports whether a multiline field uses the filled variant, whose
// content starts under the label band.
func areaFilled(f *tree.Component) bool { return f.Variant.Get() != "outlined" }

// areaLines wraps the focused TextArea's value the way the painter does, so the
// caret and the pointer agree on which visual line is which.
func (i *interactor) areaLines(f *tree.Component) []text.Line {
	n := i.focusNode(f)
	if n == nil {
		return nil
	}
	if n.Kind() == "Code" {
		return paint.CodeLines(f.Text.Get())
	}
	box := paint.TextAreaBox(absoluteRect(n), f.Supporting.Get() != "", areaFilled(f))
	if n.Kind() == "RichTextEditor" {
		box = paint.RichEditorBox(absoluteRect(n))
	}
	return paint.TextAreaLines(f.Text.Get(), box.W, i.textWidth)
}

// areaIndexAt maps a pointer to a byte index inside a wrapped TextArea.
func (i *interactor) areaIndexAt(f *tree.Component, x, y float64) int {
	n := i.focusNode(f)
	if n == nil {
		return 0
	}
	var box tree.Rect
	lh := textAreaLineHeight()
	if n.Kind() == "Code" {
		box = paint.CodeTextRect(f, absoluteRect(n))
		lh = paint.CodeStyleFor(f).LineHeight
	} else if n.Kind() == "RichTextEditor" {
		box = paint.RichEditorBox(absoluteRect(n))
		lh = paint.RichEditorLineHeight()
	} else {
		box = paint.TextAreaBox(absoluteRect(n), f.Supporting.Get() != "", areaFilled(f))
	}
	lines := i.areaLines(f)
	if len(lines) == 0 {
		return 0
	}
	if n.Kind() == "Code" {
		if code, ok := n.(*tree.Code); ok && code.WordWrap.Get() {
			rows := paint.CodeWrapRows(f, lines, box.W, func(t string) float64 { return i.fieldWidth(f, t) })
			if len(rows) == 0 {
				return 0
			}
			ri := int((y - box.Y + f.TextScroll) / lh)
			if ri < 0 {
				ri = 0
			}
			if ri >= len(rows) {
				ri = len(rows) - 1
			}
			row := rows[ri]
			if row.Line < 0 || row.Line >= len(lines) {
				return 0
			}
			rawLine := lines[row.Line]
			tabs := paint.CodeTabSize(f)
			expanded := paint.CodeExpandLine(rawLine.Text, tabs)
			from, to := clampInt(row.From, 0, len(expanded)), clampInt(row.To, 0, len(expanded))
			if from > to {
				from = to
			}
			segment := expanded[from:to]
			measure := func(t string) float64 { return i.fieldWidth(f, t) }
			size, _ := lineFieldSize(n)
			cmap := i.fieldLineMap(f, segment, rawLine.Start, size)
			lineW := measure(segment)
			if cmap != nil {
				lineW = cmap.LineWidth()
			}
			lineLeft := box.X
			if i.windowRTL() {
				lineLeft = box.Right() - lineW
			}
			var best int
			if cmap != nil {
				best = cmap.IndexAt(x - lineLeft)
			} else {
				best = text.CaretIndexAt(segment, x-lineLeft, measure)
			}
			rawLocal := paint.CodeRawIndex(rawLine.Text, from+best, tabs)
			return rawLine.Start + rawLocal
		}
	}
	li := int((y - box.Y + f.TextScroll) / lh)
	if li < 0 {
		li = 0
	}
	if li >= len(lines) {
		li = len(lines) - 1
	}
	line := lines[li]
	isCode := n.Kind() == "Code"
	codeTabs := paint.CodeTabSize(f)
	lineText := line.Text
	if isCode {
		lineText = paint.CodeExpandLine(line.Text, codeTabs)
	}
	measure := func(t string) float64 { return i.fieldWidth(f, t) }
	size, _ := lineFieldSize(n)
	cmap := i.fieldLineMap(f, lineText, line.Start, size)
	lineW := measure(lineText)
	if cmap != nil {
		lineW = cmap.LineWidth()
	}
	lineLeft := box.X
	if i.windowRTL() {
		lineLeft = box.Right() - lineW
	}
	var best int
	if cmap != nil {
		best = cmap.IndexAt(x - lineLeft)
	} else {
		best = text.CaretIndexAt(lineText, x-lineLeft, measure)
	}
	if isCode {
		best = paint.CodeRawIndex(line.Text, best, codeTabs)
	}
	return line.Start + best
}

// textAreaLineHeight is the line advance the TextArea painter uses.
func textAreaLineHeight() float64 {
	lh := m3.RoleStyle("bodyLarge").LineHeight
	if lh <= 0 {
		lh = 16 * 1.2
	}
	return lh
}

// isMultiline reports whether a field holds more than one line.
func isMultiline(c *tree.Component) bool {
	n := c.Base().Node()
	if n == nil {
		return false
	}
	switch n.Kind() {
	case "TextArea", "RichTextEditor":
		return true
	case "Code":
		code, ok := n.(*tree.Code)
		return ok && code.Editable.Get()
	}
	return false
}

// pressText handles a press inside a field: single click places the caret,
// shift-click extends, double click selects a word, triple click selects all.
func (i *interactor) pressText(f *tree.Component, x, y float64, shift bool) {
	i.closeSelMenu()
	if code, ok := f.Base().Node().(*tree.Code); ok {
		code.ExtraCarets = nil
		code.BoxSelect = false
	}
	idx := i.indexAtXY(f, x, y)
	now := time.Now()
	multi := f == i.lastField && now.Sub(i.lastClick) < 400*time.Millisecond &&
		math.Abs(x-i.lastClickX) <= 6 && math.Abs(y-i.lastClickY) <= 6
	if multi {
		i.clickCount++
	} else {
		i.clickCount = 1
	}
	i.lastClick, i.lastClickX, i.lastClickY, i.lastField = now, x, y, f

	f.ScrollFree = false
	switch {
	case multi && (i.clickCount >= 3 || f.Obscured()):
		// A hidden field has no readable words: a double click selects the whole
		// value, the same as a triple click on a visible one.
		f.SelectAll()
	case multi:
		a, b := wordBounds(f.Text.Get(), idx)
		f.SelAnchor, f.Caret = a, b
	case shift:
		f.MoveCaret(idx, true)
	default:
		f.MoveCaret(idx, false)
	}
	f.ResetCaretBlink()
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// armFieldLongPress starts the clock that turns a still press in a field into a
// word selection. Moving past the slop cancels it, so a drag selects text
// instead.
func (i *interactor) armFieldLongPress(f *tree.Component, x, y float64) {
	i.stopFieldTimer()
	i.fieldPressX, i.fieldPressY = x, y
	i.fieldTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.fireFieldLongPress(f) })
		}
	})
}

func (i *interactor) stopFieldTimer() {
	if i.fieldTimer != nil {
		i.fieldTimer.Stop()
		i.fieldTimer = nil
	}
}

// fireFieldLongPress selects the word under the finger and opens the copy/paste
// bar, the way a phone does. The keyboard stays up: the field keeps focus.
func (i *interactor) fireFieldLongPress(f *tree.Component) {
	i.fieldTimer = nil
	if i.textField != f || !i.selecting {
		return
	}
	idx := i.indexAtXY(f, i.fieldPressX, i.fieldPressY)
	a, b := wordBounds(f.Text.Get(), idx)
	f.SelAnchor, f.Caret = a, b
	f.ScrollFree = false
	f.ShowSelMenu = true
	f.ResetCaretBlink()
	i.selMenu = f
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	// A tick under the finger is the half of the feedback the eye misses.
	platform.Haptic(0.3, 15)
}

// pressSelMenu handles a press while the selection bar is open. It reports
// whether the bar took the press; a press anywhere else closes it and returns
// false, so the press still lands where it was aimed.
func (i *interactor) pressSelMenu(x, y float64) bool {
	f := i.selMenu
	if f == nil {
		return false
	}
	bar, buttons := tree.SelectionMenuRects(absoluteRect(f.Node()))
	if !bar.Contains(x, y) {
		i.closeSelMenu()
		return false
	}
	for idx, b := range buttons {
		if !b.Contains(x, y) {
			continue
		}
		switch idx {
		case 0:
			i.copySelection(f)
		case 1:
			i.insert(f, i.clipboardText())
		case 2:
			f.SelectAll()
			f.ResetCaretBlink()
			f.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return true
		}
		i.closeSelMenu()
		return true
	}
	return true
}

// closeSelMenu hides the copy/paste bar.
func (i *interactor) closeSelMenu() {
	f := i.selMenu
	i.selMenu = nil
	if f == nil {
		return
	}
	f.ShowSelMenu = false
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// overscrollMax is the deepest the edge glow's pull is allowed to go, in
// logical pixels.
const overscrollMax = 56.0

// pullEdge starts the glow at the edge a drag cannot scroll past. panX/panY are
// what the scroll chain could not use; their sign says which edge.
func (i *interactor) pullEdge(n tree.Node, panX, panY float64) {
	if n == nil {
		return
	}
	axis := tree.AxisY
	if i.dragAxis == tree.AxisX {
		axis = tree.AxisX
	}
	var amount float64
	if axis == tree.AxisX {
		amount = -panX * 0.45
	} else {
		amount = -panY * 0.45
	}
	if amount > overscrollMax {
		amount = overscrollMax
	} else if amount < -overscrollMax {
		amount = -overscrollMax
	}
	if i.overscrollNode != nil && i.overscrollNode != n {
		i.overscrollNode.Base().ClearOverscroll()
	}
	n.Base().SetOverscroll(axis, amount)
	i.overscrollNode = n
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// tickOverscroll eases a pulled edge back to rest and reports whether another
// frame is needed.
func (i *interactor) tickOverscroll(dt float64) bool {
	if i.overscrollNode == nil {
		return false
	}
	if i.scrolled && i.scrollNode != nil {
		// The finger is still down: the pull holds where the last move left it,
		// and only letting go starts the ease back.
		return false
	}
	b := i.overscrollNode.Base()
	amount, axis := b.Overscroll()
	amount *= math.Exp(-dt * 16)
	if math.Abs(amount) < 0.5 {
		b.ClearOverscroll()
		i.overscrollNode = nil
	} else {
		b.SetOverscroll(axis, amount)
	}
	b.MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// insert replaces the selection (or the caret position) with text.
func (i *interactor) insert(f *tree.Component, text string) {
	if text == "" {
		return
	}
	s := f.Text.Get()
	a := clampRune(s, f.Caret)
	b := a
	if x, y, ok := f.Selection(); ok {
		a, b = x, y
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if code.BoxSelect && i.editCodeBox(f, code, s, text, false, false) {
			return
		}
		if a == b && len(code.ExtraCarets) > 0 && i.insertCodeMulti(f, code, s, text) {
			return
		}
		if utf8.RuneCountInString(text) == 1 {
			r, _ := utf8.DecodeRuneInString(text)
			if i.insertCodeRune(f, s, a, b, r) {
				return
			}
		}
	}
	ns, caret := s[:a]+text+s[b:], a+len(text)
	if of, ok := f.Base().Node().(*tree.OTPField); ok {
		if utf8.RuneCountInString(text) == 1 && b == a && a < len(s) {
			_, size := utf8.DecodeRuneInString(s[a:])
			b = a + size
		}
		ns, caret = tree.InputInsert("0123456789", "", s, a, b, text)
		ns = of.Code(ns)
		if caret > len(ns) {
			caret = len(ns)
		}
	} else if tf := textField(f); tf != nil {
		ns, caret = tree.InputInsert(tf.Type.Get(), tf.Mask.Get(), s, a, b, text)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputInsert(colorHexRunes, "", s, a, b, text)
	}
	if ns == s {
		return
	}
	i.applyEdit(f, ns, caret)
}

// deleteSelection removes the selected range and reports whether there was one.
func (i *interactor) deleteSelection(f *tree.Component) bool {
	a, b, ok := f.Selection()
	if !ok {
		return false
	}
	i.deleteRange(f, a, b)
	return true
}

// copySelection puts the selected text on the clipboard.
func (i *interactor) copySelection(f *tree.Component) bool {
	a, b, ok := f.Selection()
	if !ok {
		return false
	}
	i.putClipboard(f.Text.Get()[a:b])
	return true
}

func (i *interactor) clipboardText() string {
	if i.getClipboard != nil {
		return i.getClipboard()
	}
	return platform.Clipboard()
}

func (i *interactor) putClipboard(s string) {
	if s == "" {
		return
	}
	if i.setClipboard != nil {
		i.setClipboard(s)
		return
	}
	platform.SetClipboard(s)
}

// singleLine flattens pasted text: a TextField is one line, so newlines become
// spaces instead of silently drawing outside the box.
func singleLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.ReplaceAll(s, "\n", " ")
}

// moveCaret moves the caret by one rune or one word. Without shift, an existing
// selection collapses to the edge the movement points at.
func (i *interactor) moveCaret(f *tree.Component, dir int, extend, word bool) {
	s := f.Text.Get()
	if !extend {
		if a, b, ok := f.Selection(); ok {
			to := a
			if dir > 0 {
				to = b
			}
			f.MoveCaret(to, false)
			f.Base().MarkDirty(tree.DirtyPaint)
			return
		}
	}
	// Plain left/right walk visual caret stops so mixed right-to-left text
	// moves the caret where the eye expects; word jumps stay logical.
	if !word {
		if to, handled := i.visualCaretNeighbor(f, dir); handled {
			if to != f.Caret {
				f.MoveCaret(to, extend)
			}
			f.Base().MarkDirty(tree.DirtyPaint)
			return
		}
	}
	to := f.Caret
	switch {
	case dir < 0 && word:
		to = prevWord(s, to)
	case dir < 0:
		to = prevRune(s, to)
	case word:
		to = nextWord(s, to)
	default:
		to = nextRune(s, to)
	}
	f.MoveCaret(to, extend)
	f.Base().MarkDirty(tree.DirtyPaint)
}

// visualCaretNeighbor finds the next caret boundary to the left or right by
// visual x within the current logical line. It returns false at the line edge
// or when the line has no bidi stops, so moveCaret can fall back to logical
// rune/newline movement.
func (i *interactor) visualCaretNeighbor(f *tree.Component, dir int) (int, bool) {
	s := f.Text.Get()
	if s == "" || isObscuredField(f) {
		return 0, false
	}
	start, end := 0, len(s)
	if isMultiline(f) {
		c := clampRune(s, f.Caret)
		start = 0
		if n := strings.LastIndexByte(s[:c], '\n'); n >= 0 {
			start = n + 1
		}
		end = len(s)
		if n := strings.IndexByte(s[c:], '\n'); n >= 0 {
			end = c + n
		}
	}
	if f.Caret < start || f.Caret > end {
		return 0, false
	}
	lineRaw := s[start:end]
	isCode := f.Base().Node().Kind() == "Code"
	codeTabs := paint.CodeTabSize(f)
	line := lineRaw
	caret := clampRune(lineRaw, f.Caret-start)
	if isCode {
		line = paint.CodeExpandLine(lineRaw, codeTabs)
		caret = paint.CodeDisplayIndex(lineRaw, caret, codeTabs)
	}
	measure := func(t string) float64 { return i.fieldWidth(f, t) }
	size, _ := lineFieldSize(i.focusNode(f))
	var curX, lineW float64
	var stops []text.CaretStop
	if cm := i.fieldLineMap(f, line, start, size); cm != nil {
		curX, lineW, stops = cm.CaretX(caret), cm.LineWidth(), cm.Stops()
	} else {
		curX, lineW = text.CaretX(line, caret, measure)
		stops = text.CaretStops(line, measure)
	}
	if lineW <= 0 {
		return f.Caret, true
	}
	if dir > 0 {
		best, bestX := -1, math.Inf(1)
		for _, stop := range stops {
			if stop.X > curX+0.001 && stop.X < bestX {
				best, bestX = stop.Index, stop.X
			}
		}
		if best >= 0 {
			if isCode {
				best = paint.CodeRawIndex(lineRaw, best, codeTabs)
			}
			return start + best, true
		}
	} else {
		best, bestX := -1, math.Inf(-1)
		for _, stop := range stops {
			if stop.X < curX-0.001 && stop.X > bestX {
				best, bestX = stop.Index, stop.X
			}
		}
		if best >= 0 {
			if isCode {
				best = paint.CodeRawIndex(lineRaw, best, codeTabs)
			}
			return start + best, true
		}
	}
	if isMultiline(f) {
		// Let the logical fallback cross a newline at the line edge.
		return 0, false
	}
	return f.Caret, true
}

func isObscuredField(f *tree.Component) bool {
	return f != nil && f.Obscured()
}

// caretTo moves the caret to an absolute index, extending when shift is held.
func (i *interactor) caretTo(f *tree.Component, to int, extend bool) {
	f.MoveCaret(to, extend)
	f.Base().MarkDirty(tree.DirtyPaint)
}

// wordBounds expands idx to the run of runes of the same class (space, word or
// punctuation), which is what a double click selects.
func wordBounds(s string, idx int) (int, int) {
	idx = clampRune(s, idx)
	if idx == len(s) {
		if len(s) == 0 {
			return 0, 0
		}
		_, size := utf8.DecodeLastRuneInString(s)
		idx -= size
	}
	r, _ := utf8.DecodeRuneInString(s[idx:])
	cl := runeClass(r)
	start, end := idx, idx
	for start > 0 {
		p, size := utf8.DecodeLastRuneInString(s[:start])
		if runeClass(p) != cl {
			break
		}
		start -= size
	}
	for end < len(s) {
		q, size := utf8.DecodeRuneInString(s[end:])
		if runeClass(q) != cl {
			break
		}
		end += size
	}
	return start, end
}

func prevWord(s string, c int) int {
	c = clampRune(s, c)
	for c > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:c])
		if !unicode.IsSpace(r) {
			break
		}
		c -= size
	}
	if c == 0 {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(s[:c])
	cl := runeClass(r)
	for c > 0 {
		p, size := utf8.DecodeLastRuneInString(s[:c])
		if runeClass(p) != cl {
			break
		}
		c -= size
	}
	return c
}

func nextWord(s string, c int) int {
	c = clampRune(s, c)
	for c < len(s) {
		r, size := utf8.DecodeRuneInString(s[c:])
		if !unicode.IsSpace(r) {
			break
		}
		c += size
	}
	if c == len(s) {
		return c
	}
	r, _ := utf8.DecodeRuneInString(s[c:])
	cl := runeClass(r)
	for c < len(s) {
		q, size := utf8.DecodeRuneInString(s[c:])
		if runeClass(q) != cl {
			break
		}
		c += size
	}
	return c
}

// nextWordEnd is where Ctrl+Delete stops: the end of the next word plus the
// spaces after it, so repeated presses remove one word and its separator.
// Ctrl+Right keeps using nextWord, which stops at the word end.
func nextWordEnd(s string, c int) int {
	c = nextWord(s, c)
	for c < len(s) {
		r, size := utf8.DecodeRuneInString(s[c:])
		if !unicode.IsSpace(r) {
			break
		}
		c += size
	}
	return c
}

// runeClass groups runes for word selection: 0 space, 1 word, 2 punctuation.
func runeClass(r rune) int {
	if r < utf8.RuneSelf {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f':
			return 0
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_':
			return 1
		}
		return 2
	}
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	}
	return 2
}
