package ui

import (
	"github.com/goi-gui/goi/internal/tree"
)

// setFocus moves keyboard focus, clearing the old field.
func (i *interactor) setFocus(c *tree.Component) {
	if i.focus == c {
		return
	}
	if old := i.focus; old != nil {
		if cell, ok := old.Base().Node().(*tree.TableCell); ok && cell.Editing {
			i.commitCellEdit(cell)
		}
	}
	if i.selMenu != nil && i.selMenu != c {
		i.closeSelMenu()
	}
	if i.focus != nil {
		if nf, ok := i.focus.Base().Node().(*tree.NumberField); ok {
			i.commitNumber(nf)
		}
		// Leaving a field ends its composition: the input method will not
		// commit text for a field the user has left.
		i.focus.ClearPreedit()
		if cp := colorPickerOf(i.focus); cp != nil && cp.HexActive {
			cp.HexActive = false
			cp.CommitHex()
		}
		i.focus.Focused = false
		i.focus.Base().SetStateFocused(false)
		i.focus.Base().MarkDirty(tree.DirtyPaint)
	}
	i.focus = c
	if c != nil {
		if of, ok := c.Base().Node().(*tree.OTPField); ok {
			c.Caret = len(of.Text.Get())
		}
		c.Focused = true
		c.ResetCaretBlink()
		c.Base().SetStateFocused(true)
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.imeSync()
	i.markDirty()
}

// focusables returns the nodes Tab can reach, in document order. Hidden
// subtrees and disabled controls are skipped, which is what makes focus order
// match what the user can see. A written `focusable` decides on its own; an
// unwritten one keeps the keyboard access the control already had.
func (i *interactor) focusables() []tree.Node {
	var out []tree.Node
	var walk func(tree.Node)
	walk = func(n tree.Node) {
		if n == nil || !n.Base().Visible() {
			return
		}
		if focusable(n) {
			out = append(out, n)
		}
		for _, k := range n.Base().Kids() {
			walk(k.Node())
		}
	}
	if i.tree != nil {
		walk(i.tree.Root)
	}
	return out
}

// focusable reports whether n takes keyboard focus. A design that writes
// `focusable` decides alone; an unwritten one leaves a control with the focus
// it already had, and a plain element with none.
func focusable(n tree.Node) bool {
	b := n.Base()
	if c := comp(n); c != nil && c.Disabled.Get() {
		return false
	}
	if b.PropWritten("focusable") {
		return b.Focusable()
	}
	if c := comp(n); c != nil && (interactive(n) || n.Kind() == "TextArea") {
		return true
	}
	return false
}

// focusableAt finds the nearest element at or above n that takes focus, which
// is what a press focuses: a label inside a focusable Column focuses the
// Column, while a control inside it keeps its own focus.
func focusableAt(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if focusable(n) {
			return n
		}
	}
	return nil
}

// applyAutoFocus focuses the first visible text field whose design asked for
// autoFocus. It runs once per appearance: the fields are marked done, and
// hiding, disabling or turning autoFocus off re-arms them. The first field takes
// focus and the rest wait, so a later frame does not steal it.
func (i *interactor) applyAutoFocus() {
	if i.tree == nil {
		return
	}
	var target tree.Node
	var pending []*tree.Component
	i.tree.Walk(func(n tree.Node) {
		c := comp(n)
		if c == nil {
			return
		}
		if !c.AutoFocus.Get() || !visibleInTree(n) || c.Disabled.Get() || !isTextField(c) {
			c.ResetAutoFocus()
			return
		}
		if !c.AutoFocusPending() {
			return
		}
		pending = append(pending, c)
		if target == nil {
			target = n
		}
	})
	if target == nil {
		return
	}
	for _, c := range pending {
		c.MarkAutoFocus()
	}
	i.setKbd(target)
}

// visibleInTree reports whether n and every ancestor is visible.
func visibleInTree(n tree.Node) bool {
	for ; n != nil; n = n.Base().Parent() {
		if !n.Base().Visible() {
			return false
		}
	}
	return true
}

// setKbd moves keyboard focus. A text field also takes the character focus, so
// Tab lands in a field ready to type; any other target releases the field.
func (i *interactor) setKbd(n tree.Node) {
	if i.kbd == n {
		// A press clears character focus before retargeting keyboard focus; if it
		// lands on the field that already holds it, put the focus back.
		if c := comp(n); c != nil && isTextField(c) && i.focus != c {
			i.setFocus(c)
		}
		return
	}
	if old := i.kbd; old != nil {
		if nf, ok := old.(*tree.NumberField); ok {
			i.commitNumber(nf)
		}
		old.Base().SetStateFocused(false)
		if c := comp(old); c != nil {
			c.Focused = false
			c.FocusRing = false
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.kbd = n
	if n == nil {
		i.imeSync()
		return
	}
	if c := comp(n); c != nil && isTextField(c) {
		i.setFocus(c)
	} else {
		// A plain focusable element holds the state itself, so a child can read
		// `parent.state.focus`; a control also mirrors its own focused field.
		i.setFocus(nil)
		n.Base().SetStateFocused(true)
		n.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(n); c != nil {
			c.Focused = true
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.imeSync()
	i.markDirty()
}

// tabFocus moves to the next or previous focusable and wraps at the ends.
func (i *interactor) tabFocus(back bool) {
	list := i.focusables()
	if len(list) == 0 {
		return
	}
	idx := -1
	for j, n := range list {
		if n == i.kbd {
			idx = j
			break
		}
	}
	next := 0
	if idx >= 0 {
		if back {
			next = (idx - 1 + len(list)) % len(list)
		} else {
			next = (idx + 1) % len(list)
		}
	}
	i.setKbd(list[next])
	// Tab is keyboard focus, so it is the one path that asks for the M3 ring.
	if c := comp(list[next]); c != nil {
		c.FocusRing = true
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.markDirty()
}
