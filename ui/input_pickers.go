package ui

import (
	"fmt"
	"time"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

// pickDate reads the click against the same layout the painter used: the
// arrows move the month, a day cell becomes the value.
func (i *interactor) pickDate(n tree.Node, c *tree.Component, x, y float64) {
	if readOnly(c) {
		return
	}
	d := paint.DateLayoutOf(absoluteRect(n), c.Text.Get(), c.PickerMonth)
	switch {
	case hitRect(d.Prev, x, y):
		c.PickerMonth = d.Month - 1
	case hitRect(d.Next, x, y):
		c.PickerMonth = d.Month + 1
	default:
		iso, ok := d.DateAt(x, y)
		if !ok {
			return
		}
		c.Text.Set(iso)
		c.Submit.Emit(iso)
	}
	n.Base().MarkDirty(tree.DirtyPaint)
}

// pickDateRange moves the month or picks one endpoint of a date range.
func (i *interactor) pickDateRange(n tree.Node, c *tree.Component, x, y float64) {
	dr, ok := n.(*tree.DateRangePicker)
	if !ok || readOnly(c) {
		return
	}
	d := paint.DateLayoutOf(absoluteRect(n), dr.Start.Get(), c.PickerMonth)
	switch {
	case hitRect(d.Prev, x, y):
		c.PickerMonth = d.Month - 1
	case hitRect(d.Next, x, y):
		c.PickerMonth = d.Month + 1
	default:
		if iso, ok := d.DateAt(x, y); ok {
			dr.Pick(iso)
		}
	}
	n.Base().MarkDirty(tree.DirtyPaint)
}

// pickTime sets the hour or the minutes from where the dial was clicked, and
// hands the dial over: hour first, then minutes.
func (i *interactor) pickTime(n tree.Node, c *tree.Component, x, y float64) {
	if readOnly(c) {
		return
	}
	tp, _ := n.(*tree.TimePicker)
	r := absoluteRect(n)
	format := 12
	if tp != nil && tp.HourFormat.Get() == 24 {
		format = 24
	}
	t := paint.TimeLayoutOf(r, c.Text.Get(), c.PickerField, c.Variant.Get(), format)
	switch {
	case hitRect(t.Switch, x, y):
		// The corner icon is the way between the clock and the fields, the same
		// toggle the M3 picker has.
		if t.Variant == "input" {
			c.Variant.Set("dial")
		} else {
			c.Variant.Set("input")
		}
	case hitRect(t.Cancel, x, y):
		if tp != nil {
			tp.Cancel.Emit(c.Text.Get())
		}
		i.resetPick(tp)
	case hitRect(t.OK, x, y):
		c.Submit.Emit(c.Text.Get())
		if tp != nil {
			tp.OK.Emit(c.Text.Get())
		}
	case t.Format == 12 && hitRect(t.AMBox, x, y):
		i.setPickHalf(c, true)
	case t.Format == 12 && hitRect(t.PMBox, x, y):
		i.setPickHalf(c, false)
	case hitRect(t.FormatToggle, x, y):
		// The chip is the visual way between the clocks.
		if t.Format == 24 {
			tp.HourFormat.Set(12)
		} else {
			tp.HourFormat.Set(24)
		}
	case hitRect(t.HourBox, x, y):
		i.focusPickField(tp, c, 0)
	case hitRect(t.MinBox, x, y):
		i.focusPickField(tp, c, 1)
	default:
		return
	}
	n.Base().MarkDirty(tree.DirtyPaint)
}

// timePickerAt returns the nearest TimePicker at or above n.
func timePickerAt(n tree.Node) *tree.TimePicker {
	for ; n != nil; n = n.Base().Parent() {
		if tp, ok := n.(*tree.TimePicker); ok {
			return tp
		}
	}
	return nil
}

// pickDialAt reports whether the point is on the dial of a time picker, which
// is dragged rather than clicked once.
func (i *interactor) pickDialAt(hit tree.Node, x, y float64) (tree.Node, *tree.Component, *tree.TimePicker) {
	tp := timePickerAt(hit)
	if tp == nil {
		return nil, nil, nil
	}
	n := tp.Base().Node()
	c := comp(n)
	if c == nil || c.Variant.Get() == "input" {
		return nil, nil, nil
	}
	format := 12
	if tp.HourFormat.Get() == 24 {
		format = 24
	}
	t := paint.TimeLayoutOf(absoluteRect(n), c.Text.Get(), c.PickerField, "dial", format)
	if !hitRect(t.Dial, x, y) {
		return nil, nil, nil
	}
	return n, c, tp
}

// pickAt moves the time to the pointer's angle on the dial. The field stays
// where it was, so dragging the minutes does not jump back to the hour.
func (i *interactor) pickAt(n tree.Node, c *tree.Component, tp *tree.TimePicker, x, y float64) {
	if readOnly(c) {
		return
	}
	format := 12
	if tp.HourFormat.Get() == 24 {
		format = 24
	}
	t := paint.TimeLayoutOf(absoluteRect(n), c.Text.Get(), c.PickerField, "dial", format)
	v, _, ok := t.TimeAt(x, y)
	if !ok {
		return
	}
	c.Text.Set(v)
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// finishPick ends a dial drag: the hour hands over to the minutes, the minutes
// stay put, and the value is reported once, on release.
func (i *interactor) finishPick(n tree.Node, c *tree.Component, tp *tree.TimePicker) {
	if readOnly(c) {
		return
	}
	if i.pickField == 0 {
		c.PickerField = 1
	} else {
		c.PickerField = 1
	}
	i.resetPick(tp)
	// The dial reports a changed value, not a confirmation: onOK belongs to the
	// OK action (and Enter), not to every drag.
	c.Submit.Emit(c.Text.Get())
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// colorFieldAt returns the ColorPicker whose hex field holds the point.
func colorFieldAt(hit tree.Node, x, y float64) (tree.Node, *tree.Component, *tree.ColorPicker, bool) {
	for ; hit != nil; hit = hit.Base().Parent() {
		if _, ok := hit.(*tree.ColorPicker); ok {
			break
		}
	}
	if hit == nil {
		return nil, nil, nil, false
	}
	cp, _ := hit.(*tree.ColorPicker)
	c := comp(hit)
	if cp == nil || c == nil {
		return nil, nil, nil, false
	}
	cl := paint.ColorLayoutOf(absoluteRect(hit))
	if !hitRect(cl.Hex, x, y) {
		return nil, nil, nil, false
	}
	return hit, c, cp, true
}

// beginColorHex makes the picker's field the text focus. Typing from the card
// selects the old value so the first character replaces it.
func (i *interactor) beginColorHex(cp *tree.ColorPicker, selectAll bool) {
	n := cp.Base().Node()
	c := comp(n)
	if c == nil {
		return
	}
	cp.HexActive = true
	if cp.Text.Get() != "" {
		cp.Text.Set(cp.Hex())
	}
	i.setFocus(c)
	if selectAll {
		cp.SelectAll()
	} else {
		cp.Caret = len(cp.Text.Get())
		cp.ClearSelection()
	}
	cp.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// Colour-picker drag modes: the square, the hue bar and the alpha bar.
const (
	colorSV = iota
	colorHue
	colorAlpha
)

// colorAt returns the ColorPicker whose square, hue bar or alpha bar holds the
// point, and which one. A few pixels around a thin bar still grab it, but the
// bars sit four pixels apart so their padded hit areas do not overlap.
func colorAt(hit tree.Node, x, y float64) (tree.Node, int, bool) {
	for ; hit != nil; hit = hit.Base().Parent() {
		if _, ok := hit.(*tree.ColorPicker); ok {
			break
		}
	}
	if hit == nil {
		return nil, 0, false
	}
	cl := paint.ColorLayoutOf(absoluteRect(hit))
	switch {
	case hitRect(cl.SV, x, y):
		return hit, colorSV, true
	case x >= cl.Hue.X && x <= cl.Hue.Right() && y >= cl.Hue.Y-4 && y <= cl.Hue.Bottom()+4:
		return hit, colorHue, true
	case x >= cl.Alpha.X && x <= cl.Alpha.Right() && y >= cl.Alpha.Y-4 && y <= cl.Alpha.Bottom()+4:
		return hit, colorAlpha, true
	}
	return nil, 0, false
}

// pickColorAction runs the Cancel and OK actions a press on the picker releases.
func (i *interactor) pickColorAction(n tree.Node, x, y float64) {
	cp, _ := n.(*tree.ColorPicker)
	if cp == nil {
		return
	}
	cl := paint.ColorLayoutOf(absoluteRect(n))
	switch {
	case hitRect(cl.Cancel, x, y):
		i.colorCancel(cp)
	case hitRect(cl.OK, x, y):
		i.colorOK(cp)
	}
}

// colorOK reports the normalized value through onSubmit and onOK, then leaves
// the hex field.
func (i *interactor) colorOK(cp *tree.ColorPicker) {
	hex := cp.CommitHex()
	cp.HexActive = false
	if c := comp(cp); c != nil {
		c.Submit.Emit(hex)
	}
	cp.OK.Emit(hex)
	i.setFocus(nil)
	cp.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// colorCancel reports the current value through onCancel and closes the hex
// field; the app decides whether that means reverting.
func (i *interactor) colorCancel(cp *tree.ColorPicker) {
	hex := cp.CommitHex()
	cp.HexActive = false
	cp.Cancel.Emit(hex)
	i.setFocus(nil)
	cp.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// dragColor follows the pointer on the control the press took, so leaving the
// square clamps to its edge instead of jumping to the hue bar.
func (i *interactor) dragColor(x, y float64) {
	n := i.colorNode
	cp, ok := n.(*tree.ColorPicker)
	if !ok {
		return
	}
	c := comp(n)
	if c == nil || readOnly(c) {
		return
	}
	cl := paint.ColorLayoutOf(absoluteRect(n))
	h, s, v := cp.HSV()
	switch i.colorMode {
	case colorHue:
		h = cl.HueAt(x)
	case colorAlpha:
		cp.Alpha = cl.AlphaAt(x)
		c.Edit.Emit(cp.SetHSVA(h, s, v, cp.Alpha))
		n.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return
	default:
		s, v = cl.SVAt(x, y)
	}
	c.Edit.Emit(cp.SetHSVA(h, s, v, cp.Alpha))
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// colorKey drives a focused colour picker: arrows change the hue, the value and
// with Ctrl the saturation, and Enter reports the value.
func (i *interactor) colorKey(n tree.Node, k tree.Key, mods tree.Mods) bool {
	cp, ok := n.(*tree.ColorPicker)
	if !ok {
		return false
	}
	c := comp(n)
	if c == nil || readOnly(c) {
		return false
	}
	step := 1.0
	if mods.Shift {
		step = 10
	}
	h, s, v := cp.HSV()
	a := cp.Alpha
	switch k {
	case tree.KeyLeft:
		if mods.Control() {
			a -= step / 100
		} else {
			h -= step
		}
	case tree.KeyRight:
		if mods.Control() {
			a += step / 100
		} else {
			h += step
		}
	case tree.KeyUp:
		if mods.Control() {
			s += step / 100
		} else {
			v += step / 100
		}
	case tree.KeyDown:
		if mods.Control() {
			s -= step / 100
		} else {
			v -= step / 100
		}
	case tree.KeyEnter:
		i.colorOK(cp)
		return true
	case tree.KeyEscape:
		i.colorCancel(cp)
		return true
	default:
		return false
	}
	c.Edit.Emit(cp.SetHSVA(h, s, v, a))
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// focusPickField makes one half of the time active and starts its digit buffer
// from scratch.
func (i *interactor) focusPickField(tp *tree.TimePicker, c *tree.Component, field int) {
	c.PickerField = field
	i.resetPick(tp)
}

// resetPick drops the digits typed so far, so a new field starts from zero.
func (i *interactor) resetPick(tp *tree.TimePicker) {
	if tp != nil {
		tp.PickBuffer, tp.PickDigits = 0, 0
	}
}

// setPickHalf switches the time between AM and PM, keeping the 12-hour reading.
func (i *interactor) setPickHalf(c *tree.Component, am bool) {
	if readOnly(c) {
		return
	}
	h, m := clockOf(c.Text.Get())
	h %= 12
	if !am {
		h += 12
	}
	c.Text.Set(clockText(h, m))
}

// clockOf reads "15:04" as hours and minutes, or now when it does not parse.
func clockOf(v string) (int, int) {
	t, err := time.Parse("15:04", v)
	if err != nil {
		t = time.Now()
	}
	return t.Hour(), t.Minute()
}

// clockText writes hours and minutes as the picker's value.
func clockText(h, m int) string { return fmt.Sprintf("%02d:%02d", h, m) }

// clampPick holds a typed number inside the field's range.
func clampPick(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// pickTimeDigit types one digit into the active field: a second digit completes
// the number and moves the hour on to the minutes.
func (i *interactor) pickTimeDigit(n tree.Node, d int) bool {
	c := comp(n)
	tp, _ := n.(*tree.TimePicker)
	if c == nil || tp == nil || c.Variant.Get() != "input" || readOnly(c) {
		return false
	}
	if tp.PickDigits >= 2 {
		tp.PickBuffer, tp.PickDigits = 0, 0
	}
	if tp.PickDigits == 0 {
		tp.PickBuffer = d
	} else {
		tp.PickBuffer = tp.PickBuffer*10 + d
	}
	tp.PickDigits++
	h, m := clockOf(c.Text.Get())
	if c.PickerField == 0 {
		h = clampPick(tp.PickBuffer, 0, 23)
	} else {
		m = clampPick(tp.PickBuffer, 0, 59)
	}
	c.Text.Set(clockText(h, m))
	if tp.PickDigits == 2 {
		tp.PickDigits = 0
		if c.PickerField == 0 {
			c.PickerField = 1
		}
	}
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// pickerText types a committed run of digits into the focused time picker. It
// reports whether the picker took it, so the text field path stays untouched.
func (i *interactor) pickerText(text string) bool {
	if i.focus != nil || i.kbd == nil || i.kbd.Kind() != "TimePicker" || text == "" {
		return false
	}
	handled := false
	for _, r := range text {
		if r < '0' || r > '9' {
			return handled
		}
		if i.pickTimeDigit(i.kbd, int(r-'0')) {
			handled = true
		}
	}
	return handled
}

// pickerKey handles the keys a time picker owns while it has keyboard focus:
// arrows step and switch fields, Enter is OK and Escape is Cancel.
func (i *interactor) pickerKey(n tree.Node, k tree.Key, mods tree.Mods) bool {
	c := comp(n)
	tp, _ := n.(*tree.TimePicker)
	if c == nil || tp == nil || readOnly(c) {
		return false
	}
	h, m := clockOf(c.Text.Get())
	switch k {
	case tree.KeyLeft:
		c.PickerField = 0
	case tree.KeyRight:
		c.PickerField = 1
	case tree.KeyUp:
		if c.PickerField == 0 {
			h = (h + 1) % 24
		} else {
			m = (m + 1) % 60
		}
	case tree.KeyDown:
		if c.PickerField == 0 {
			h = (h + 23) % 24
		} else {
			m = (m + 59) % 60
		}
	case tree.KeyEnter, tree.KeySpace:
		c.Submit.Emit(c.Text.Get())
		tp.OK.Emit(c.Text.Get())
		return true
	case tree.KeyEscape:
		tp.Cancel.Emit(c.Text.Get())
		return true
	case tree.KeyBackspace:
		tp.PickBuffer, tp.PickDigits = 0, 0
		return true
	default:
		return false
	}
	tp.PickBuffer, tp.PickDigits = 0, 0
	c.Text.Set(clockText(h, m))
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}
