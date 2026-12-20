package ui

import (
	"math"
	"strings"

	"github.com/goi-gui/goi/internal/tree"
)

// sliderStep is the arrow-key increment as a fraction of the range, matching
// M3's 5% suggestion when the slider declares no step of its own.
const sliderStep = 0.05

// sliderKey applies an arrow, Home or End press to a focused slider and reports
// whether it consumed the key. Shift makes an arrow jump ten steps.
func (i *interactor) sliderKey(n tree.Node, k tree.Key, mods tree.Mods) bool {
	c := comp(n)
	if c == nil || readOnly(c) {
		return false
	}
	lo, hi := c.Min.Get(), c.Max.Get()
	if hi <= lo {
		return false
	}
	step := c.Step.Get()
	if step <= 0 {
		step = (hi - lo) * sliderStep
	}
	if mods.Shift {
		step *= 10
	}
	v := c.Value.Get()
	// A range slider's keys move the handle the pointer last took, which starts
	// at the low one.
	s, isRange := n.(*tree.Slider)
	grabbedEnd := isRange && s.Variant.Get() == "range" && s.Grab == 1
	if grabbedEnd {
		v = s.End.Get()
	}
	switch k {
	case tree.KeyRight, tree.KeyUp:
		v += step
	case tree.KeyLeft, tree.KeyDown:
		v -= step
	case tree.KeyHome:
		v = lo
	case tree.KeyEnd:
		v = hi
	default:
		return false
	}
	// Snap to the grid so repeated steps do not drift off a declared step.
	if s := c.Step.Get(); s > 0 {
		v = lo + float64(int((v-lo)/s+0.5))*s
	}
	v = math.Max(lo, math.Min(hi, v))
	if grabbedEnd {
		low, _ := s.Range()
		v = math.Max(v, low)
		if v == s.End.Get() {
			return true
		}
		s.End.Set(v)
		s.RangeEvent.Emit([2]float64{low, v})
		c.Change.Emit(v)
		c.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return true
	}
	if v == c.Value.Get() {
		return true
	}
	c.Value.Set(v)
	if isRange && s.Variant.Get() == "range" {
		_, high := s.Range()
		s.RangeEvent.Emit([2]float64{v, high})
	}
	c.Change.Emit(v)
	c.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// activateKey presses the focused node, the way a click would. Coordinates are
// the centre of the node in window space, because a click handler may read them.
func (i *interactor) activateKey(n tree.Node) {
	x, y, w, h := absoluteBounds(n)
	i.activate(n, comp(n), x+w/2, y+h/2)
}

// absoluteBounds sums the layout offsets up to the window.
func absoluteBounds(n tree.Node) (x, y, w, h float64) {
	b := n.Base().Bounds()
	x, y, w, h = b.X, b.Y, b.W, b.H
	for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
		pb := p.Base().Bounds()
		x += pb.X
		y += pb.Y
	}
	return x, y, w, h
}

// numberFieldAt returns the number field at or above a hit node.
func numberFieldAt(n tree.Node) *tree.NumberField {
	c := fieldAt(n)
	if c == nil {
		return nil
	}
	nf, _ := c.Base().Node().(*tree.NumberField)
	return nf
}

// nudgeNumber steps a number field from its steppers or its arrow keys.
func (i *interactor) nudgeNumber(nf *tree.NumberField, dir int) {
	if nf.Nudge(dir) {
		i.markDirty()
	}
}

// commitNumber parses the field's text and writes the normalized value back.
func (i *interactor) commitNumber(nf *tree.NumberField) {
	if nf.Commit() {
		i.markDirty()
	}
}

// fieldAt finds the text field at or above a hit node. A control placed in a
// field's leading or trailing slot takes the press itself: focusing the field
// would swallow the control's click.
func fieldAt(n tree.Node) *tree.Component {
	for n != nil {
		if cell, ok := n.(*tree.TableCell); ok && cell.Editing {
			return &cell.Component
		}
		if code, ok := n.(*tree.Code); ok && code.Editable.Get() {
			return &code.Component
		}
		switch n.Kind() {
		case "TextField", "NumberField", "OTPField", "SearchBar", "TextArea", "RichTextEditor":
			return comp(n)
		}
		if n.Base().Click.Len() > 0 {
			return nil
		}
		if c := comp(n); c != nil && interactive(n) {
			return nil
		}
		n = n.Base().Parent()
	}
	return nil
}

// selectableChildAt returns the nearest selectable child of a container hit.
func selectableChildAt(t *tree.Tree, hit tree.Node) tree.Node {
	for n := hit; n != nil; n = n.Base().Parent() {
		switch n.Kind() {
		case "Tab", "SegmentedButton", "MenuItem", "ListItem":
			return n
		}
	}
	return nil
}

func isDescendantOf(n, ancestor tree.Node) bool {
	for n != nil {
		if n == ancestor {
			return true
		}
		n = n.Base().Parent()
	}
	return false
}

// deleteRange removes s[a:b], leaving the caret at a. Ctrl+Backspace and
// Ctrl+Delete use it to delete a whole word at once.
func (i *interactor) deleteRange(f *tree.Component, a, b int) {
	s := f.Text.Get()
	a, b = clampRune(s, a), clampRune(s, b)
	if a >= b {
		return
	}
	ns, caret := s[:a]+s[b:], a
	if tf := textField(f); tf != nil {
		ns, caret = tree.InputRemove(tf.Type.Get(), tf.Mask.Get(), s, a, b)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputRemove(colorHexRunes, "", s, a, b)
	}
	i.applyEdit(f, ns, caret)
}

func (i *interactor) deleteBefore(f *tree.Component) {
	s := f.Text.Get()
	c := f.Caret
	if c <= 0 || c > len(s) {
		return
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if code.BoxSelect && i.editCodeBox(f, code, s, "", true, false) {
			return
		}
		if len(code.ExtraCarets) > 0 && i.deleteCodeMulti(f, code, s, true) {
			return
		}
		if start, end, ok := codePairDelete(s, c); ok {
			i.applyEdit(f, s[:start]+s[end:], start)
			return
		}
	}
	p := prevRune(s, c)
	ns, caret := s[:p]+s[c:], p
	if tf := textField(f); tf != nil {
		ns, caret = tree.InputDelete(tf.Type.Get(), tf.Mask.Get(), s, c, true)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputDelete(colorHexRunes, "", s, c, true)
	}
	i.applyEdit(f, ns, caret)
}

func (i *interactor) deleteAfter(f *tree.Component) {
	s := f.Text.Get()
	c := f.Caret
	if c >= len(s) {
		return
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if code.BoxSelect && i.editCodeBox(f, code, s, "", false, true) {
			return
		}
		if len(code.ExtraCarets) > 0 && i.deleteCodeMulti(f, code, s, false) {
			return
		}
	}
	n := nextRune(s, c)
	ns, caret := s[:c]+s[n:], c
	if tf := textField(f); tf != nil {
		ns, caret = tree.InputDelete(tf.Type.Get(), tf.Mask.Get(), s, c, false)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputDelete(colorHexRunes, "", s, c, false)
	}
	i.applyEdit(f, ns, caret)
}

// colorHexRunes is what the picker's hex field accepts: the hash and hex digits
// in either case.
const colorHexRunes = "0123456789abcdefABCDEF#"

// hasColorHexRune reports whether text contains a character the hex field takes,
// which is what starts editing when the card itself has keyboard focus.
func hasColorHexRune(text string) bool {
	for _, r := range text {
		if strings.ContainsRune(colorHexRunes, r) {
			return true
		}
	}
	return false
}

// colorPickerOf returns the ColorPicker behind an editing component, or nil.
func colorPickerOf(c *tree.Component) *tree.ColorPicker {
	if c == nil {
		return nil
	}
	cp, _ := c.Base().Node().(*tree.ColorPicker)
	return cp
}

// textField returns the TextField behind an editing component, or nil.
func textField(c *tree.Component) *tree.TextField {
	if c == nil {
		return nil
	}
	return tree.AsTextField(c.Base().Node())
}

// applyEdit writes an edit back and reports it through onEdit. A colour picker's
// field reports the colour only once the text parses, so a half-typed hex does
// not reach the app.
func (i *interactor) applyEdit(f *tree.Component, s string, caret int) {
	if readOnly(f) {
		return
	}
	i.clearFormError(f.Base().Node())
	old := f.Text.Get()
	if rte, ok := f.Base().Node().(*tree.RichTextEditor); ok {
		rte.ApplyEdit(old, s)
	}
	f.Text.Set(s)
	if of, ok := f.Base().Node().(*tree.OTPField); ok {
		of.Value.Set(s)
	}
	f.Caret = caret
	f.ScrollFree = false
	f.ClearSelection()
	f.ResetCaretBlink()
	if code, ok := f.Base().Node().(*tree.Code); ok {
		code.CaretChange.Emit(caret)
	}
	f.Base().MarkDirty(tree.DirtyPaint)
	if cp := colorPickerOf(f); cp != nil {
		if hex, ok := cp.ValidHex(); ok {
			f.Edit.Emit(hex)
		}
	} else {
		f.Edit.Emit(s)
	}
	i.markDirty()
}
