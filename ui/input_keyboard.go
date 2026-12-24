package ui

import (
	"strings"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

func (i *interactor) Key(k platform.Key, mods platform.Mods) {
	// Android has exactly one system key, and a phone user expects it to undo
	// the last thing they opened before it ends the app.
	if k == platform.KeyBack {
		i.back()
		return
	}
	if e := i.app.focusedWebview; e != nil {
		// A navigation or modifier key has to reach the page directly.
		if mods.Ctrl || mods.Alt || mods.Super || webviewNavKey(k) {
			e.view.ForwardKey(k, mods)
		}
		return
	}
	i.event("Key", "key", int(k), "shift", mods.Shift, "ctrl", mods.Ctrl, "alt", mods.Alt, "super", mods.Super)
	i.key(toTreeKey(k), tree.Mods{Shift: mods.Shift, Ctrl: mods.Ctrl, Alt: mods.Alt, Super: mods.Super})
}

// back is what the Android back button does: it takes the keyboard down, then
// cancels a drag, then asks the window to close, which the platform turns into
// the app exiting. A design that shows a dialog closes it from Go before the
// press reaches here, so this stays the framework-wide fallback.
func (i *interactor) back() {
	i.event("Back")
	if i.focus != nil {
		i.setFocus(nil)
		return
	}
	if i.dragActive || i.dragCandidate != nil {
		i.cancelDrag()
		return
	}
	if dw := openDrawerAt(i.tree); dw != nil {
		dw.Settle(false)
		i.markDirty()
		return
	}
	if i.routerBack() {
		return
	}
	if i.app.win != nil {
		i.app.win.Close()
	}
}

// visibleRouter returns the first visible Router that can move via can.
func visibleRouter(t *tree.Tree, can func(*tree.Router) bool) *tree.Router {
	var router *tree.Router
	if t != nil {
		t.WalkVisible(func(n tree.Node) {
			if router != nil {
				return
			}
			if r, ok := n.(*tree.Router); ok && can(r) {
				router = r
			}
		})
	}
	return router
}

// routerBack walks the visible routers and steps the first one that has a
// history entry, so the phone's back button and a mouse back button leave a
// page before the app.
func (i *interactor) routerBack() bool {
	router := visibleRouter(i.tree, (*tree.Router).CanBack)
	if router == nil {
		return false
	}
	router.Back()
	i.markDirty()
	return true
}

// routerForward steps the first visible router with a forward history entry.
func (i *interactor) routerForward() bool {
	router := visibleRouter(i.tree, (*tree.Router).CanForward)
	if router == nil {
		return false
	}
	router.Forward()
	i.markDirty()
	return true
}

// systemBack applies one native back-gesture event. A Router that can go back
// previews the move with the platform's progress; anything else falls back to
// the ordinary back path when the system invokes it.
func (i *interactor) systemBack(ev systemBackEvent) {
	switch ev.kind {
	case platform.SystemBackStart:
		if i.systemBackActive {
			return
		}
		i.systemBackActive = true
		i.systemBackRouter = nil
		if i.focus != nil || i.dragActive || i.dragCandidate != nil || openDrawerAt(i.tree) != nil {
			return
		}
		if r := visibleRouter(i.tree, (*tree.Router).CanBack); r != nil && r.StartSwipe(-1) {
			i.systemBackRouter = r
			i.markDirty()
		}
	case platform.SystemBackProgress:
		if !i.systemBackActive || i.systemBackRouter == nil {
			return
		}
		i.systemBackRouter.DragSwipe(ev.progress)
		i.markDirty()
	case platform.SystemBackCancel:
		if !i.systemBackActive {
			return
		}
		if r := i.systemBackRouter; r != nil {
			r.FinishSwipe(false)
		}
		i.systemBackActive, i.systemBackRouter = false, nil
		i.markDirty()
	case platform.SystemBackInvoke:
		was := i.systemBackActive
		r := i.systemBackRouter
		i.systemBackActive, i.systemBackRouter = false, nil
		if r != nil && r.SwipeDragging() {
			r.FinishSwipe(true)
			i.markDirty()
			return
		}
		if was {
			i.back()
		}
	}
}

// blurField drops a focused field after the platform took the keyboard away. The
// caret goes with it, so the next tap opens a keyboard again instead of typing
// into a field that looks focused but has no input.
func (i *interactor) blurField() {
	if i.focus != nil {
		i.setFocus(nil)
	}
}

// key handles a key press in framework terms, so tests need no platform types.
func (i *interactor) key(k tree.Key, mods tree.Mods) {
	if k == tree.KeyEscape && (i.dragActive || i.dragCandidate != nil) {
		i.cancelDrag()
		return
	}
	if i.app.win != nil {
		i.app.win.keys.Emit(tree.KeyEvent{Key: k, Mods: mods})
		captured := false
		for _, fn := range i.app.win.keyCapture {
			if fn != nil && fn(tree.KeyEvent{Key: k, Mods: mods}) {
				captured = true
				break
			}
		}
		if captured {
			i.syncPaletteFocus()
			i.markDirty()
			return
		}
		if i.app.win.handleShortcut(k, mods) {
			i.syncPaletteFocus()
			i.markDirty()
			return
		}
		if devBuild && mods.Control() && mods.Shift && !mods.Alt && k == tree.KeyI {
			i.app.ShowInspector(!i.app.Inspector())
			i.syncPaletteFocus()
			i.markDirty()
			return
		}
	}
	i.syncPaletteFocus()
	if cp := tree.OpenCommandPalette(i.tree); cp != nil {
		if i.paletteKey(cp, k, mods) {
			i.markDirty()
			return
		}
	}
	if cell := i.editingCell; cell != nil && cell.Editing {
		switch k {
		case tree.KeyEnter:
			i.commitCellEdit(cell)
			i.setKbd(nil)
			i.setFocus(nil)
			i.markDirty()
			return
		case tree.KeyEscape:
			i.cancelCellEdit(cell)
			i.setKbd(nil)
			i.setFocus(nil)
			i.markDirty()
			return
		}
	}
	// A terminal owns the keyboard while it has focus: Tab, Escape and the
	// control letters belong to the shell, not to focus traversal or copy.
	if term, ok := i.kbd.(*tree.Terminal); ok && i.focus == nil {
		if mods.Control() && mods.Shift {
			switch k {
			case tree.KeyC:
				if text := term.SelectedText(term.Grid().Rows); text != "" {
					i.putClipboard(text)
				}
				return
			case tree.KeyV:
				term.WritePaste(i.clipboardText())
				return
			}
		}
		if term.Key(k, mods) {
			i.markDirty()
			return
		}
	}
	// A static text selection is not an editable focus, so its two shortcuts
	// are handled before the field path.
	if mods.Control() && k == tree.KeyC && i.copyTextSelection() {
		return
	}
	if k == tree.KeyEscape {
		// Escape is the platform-wide way out of a fullscreen video, the same
		// as in every other player.
		if v := tree.FullscreenVideo(i.tree); v != nil {
			i.app.setFullscreen(v, false)
			return
		}
		// An open menu is the nearest thing to dismiss.
		if i.closeAllMenus() {
			return
		}
		if dw := openDrawerAt(i.tree); dw != nil {
			dw.Settle(false)
			i.markDirty()
			return
		}
	}
	if k == tree.KeyEscape && i.textSel != nil {
		i.clearTextSelection()
		return
	}
	if k == tree.KeyTab {
		if !mods.Shift && i.focus != nil {
			if code, ok := i.focus.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
				!code.ReadOnly.Get() && !code.Disabled.Get() {
				tabs := int(code.TabSize.Get())
				if tabs < 1 {
					tabs = 4
				}
				if code.InsertSpaces.Get() {
					i.insert(i.focus, strings.Repeat(" ", tabs))
				} else {
					i.insert(i.focus, "\t")
				}
				return
			}
		}
		i.closeOpenSelects()
		i.tabFocus(mods.Shift)
		return
	}
	if i.focus == nil && i.kbd != nil {
		// A slider takes arrow keys while it holds keyboard focus; that is the
		// M3 behaviour and the reason it is focusable at all.
		if i.kbd.Kind() == "Slider" && i.sliderKey(i.kbd, k, mods) {
			return
		}
		if i.kbd.Kind() == "TimePicker" && i.pickerKey(i.kbd, k, mods) {
			return
		}
		if i.kbd.Kind() == "ColorPicker" && i.colorKey(i.kbd, k, mods) {
			return
		}
		if sel, ok := i.kbd.(*tree.Select); ok && i.selectKey(sel, k, mods) {
			return
		}
		if pg, ok := i.kbd.(*tree.Pagination); ok && i.paginationKey(pg, k) {
			return
		}
		if tl, ok := i.kbd.(*tree.TransferList); ok && i.transferKey(i.kbd, tl, k) {
			return
		}
		if rt, ok := i.kbd.(*tree.Rating); ok && !rt.ReadOnly.Get() {
			switch k {
			case tree.KeyLeft:
				rt.SetRating(rt.RatingValue() - 1)
				return
			case tree.KeyRight:
				rt.SetRating(rt.RatingValue() + 1)
				return
			}
		}
		if k == tree.KeyEnter || k == tree.KeySpace {
			i.activateKey(i.kbd)
			return
		}
	}
	f := i.focus
	if f == nil {
		return
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if (k == tree.KeyDown || k == tree.KeyUp) && mods.Ctrl && mods.Alt && !mods.Shift {
			dir := 1
			if k == tree.KeyUp {
				dir = -1
			}
			i.addCodeCursorVertical(f, code, dir)
			return
		}
		if mods.Alt && mods.Shift {
			if i.extendCodeBox(f, code, k) {
				return
			}
		}
		if k == tree.KeyEscape && (len(code.ExtraCarets) > 0 || code.BoxSelect) {
			code.ExtraCarets = nil
			code.BoxSelect = false
			f.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return
		}
	}
	if sel, ok := f.Base().Node().(*tree.Select); ok && sel.Searchable.Get() {
		if i.searchSelectKey(sel, k) {
			return
		}
	}
	if nf, ok := f.Base().Node().(*tree.NumberField); ok {
		switch k {
		case tree.KeyUp:
			i.nudgeNumber(nf, 1)
			return
		case tree.KeyDown:
			i.nudgeNumber(nf, -1)
			return
		case tree.KeyEnter:
			i.commitNumber(nf)
			i.submitField(f)
			return
		}
	}
	if rte, ok := f.Base().Node().(*tree.RichTextEditor); ok && mods.Control() {
		switch k {
		case tree.KeyB:
			if rte.ToggleBold() {
				i.markDirty()
			}
			return
		case tree.KeyI:
			if rte.ToggleItalic() {
				i.markDirty()
			}
			return
		case tree.KeyU:
			if rte.ToggleUnderline() {
				i.markDirty()
			}
			return
		}
	}
	ctrl, shift := mods.Control(), mods.Shift
	// Alt is the other common word-delete modifier on Linux (Emacs style).
	word := ctrl || mods.Alt
	switch k {
	case tree.KeyA:
		if ctrl {
			f.SelectAll()
			f.Base().MarkDirty(tree.DirtyPaint)
		}
	case tree.KeyC:
		if ctrl {
			if !i.copySelection(f) {
				if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
					!code.ReadOnly.Get() && !code.Disabled.Get() {
					if line := codeCopyLine(f.Text.Get(), f.Caret); line != "" {
						i.putClipboard(line)
					}
				}
			}
		}
	case tree.KeyX:
		if ctrl {
			if i.copySelection(f) {
				i.deleteSelection(f)
			} else if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
				!code.ReadOnly.Get() && !code.Disabled.Get() {
				if line, out, caret, ok := codeCutLine(f.Text.Get(), f.Caret); ok {
					i.putClipboard(line)
					i.applyEdit(f, out, caret)
				}
			}
		}
	case tree.KeyV:
		if ctrl {
			pasted := i.clipboardText()
			if !isMultiline(f) {
				pasted = singleLine(pasted)
			}
			i.insert(f, strings.ReplaceAll(pasted, "\r\n", "\n"))
		}
	case tree.KeyBackspace:
		if !i.deleteSelection(f) {
			if word {
				i.deleteRange(f, prevWord(f.Text.Get(), f.Caret), f.Caret)
			} else {
				i.deleteBefore(f)
			}
		}
	case tree.KeyDelete:
		if !i.deleteSelection(f) {
			if word {
				i.deleteRange(f, f.Caret, nextWordEnd(f.Text.Get(), f.Caret))
			} else {
				i.deleteAfter(f)
			}
		}
	case tree.KeyLeft:
		i.moveCaret(f, -1, shift, ctrl)
	case tree.KeyRight:
		i.moveCaret(f, 1, shift, ctrl)
	case tree.KeyUp:
		i.moveCaretVertical(f, -1, shift)
	case tree.KeyDown:
		i.moveCaretVertical(f, 1, shift)
	case tree.KeyHome:
		i.caretTo(f, i.lineEdge(f, false), shift)
	case tree.KeyEnd:
		i.caretTo(f, i.lineEdge(f, true), shift)
	case tree.KeyEnter:
		// A multiline field takes the newline; a single-line one reports the
		// value, which is what submitting a form means.
		if isMultiline(f) {
			if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
				!code.ReadOnly.Get() && !code.Disabled.Get() {
				i.insertCodeNewline(f)
			} else {
				i.insert(f, "\n")
			}
		} else if cp := colorPickerOf(f); cp != nil {
			i.colorOK(cp)
		} else {
			i.submitField(f)
		}
	case tree.KeyEscape:
		if cp := colorPickerOf(f); cp != nil {
			i.colorCancel(cp)
		} else if _, _, ok := f.Selection(); ok {
			f.ClearSelection()
			f.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.markDirty()
}

// Char inserts committed text at the caret. IME commits arrive here as runes,
// so a composed run is inserted over the selection like typed text.
func (i *interactor) Char(r rune) {
	if e := i.app.focusedWebview; e != nil {
		e.view.ForwardText(r)
		return
	}
	i.event("Char", "rune", string(r))
	i.syncPaletteFocus()
	if term, ok := i.kbd.(*tree.Terminal); ok {
		if r >= 32 {
			term.WriteRune(r)
		}
		return
	}
	if i.pickerText(string(r)) {
		return
	}
	if i.focus == nil && r >= 32 {
		if cp, ok := i.kbd.(*tree.ColorPicker); ok && strings.ContainsRune(colorHexRunes, r) {
			i.beginColorHex(cp, true)
			i.insert(comp(cp), string(r))
			return
		}
	}
	f := i.focus
	if f == nil || r < 32 {
		return
	}
	if sel, ok := f.Base().Node().(*tree.Select); ok && sel.Searchable.Get() &&
		!sel.Shown.Get() && !sel.ReadOnly.Get() && !sel.Disabled.Get() {
		i.closeOtherSelects(sel.Base().Node())
		sel.SetOpen(true)
	}
	i.insert(f, string(r))
}

// Preedit shows the IME composition in the focused field. It is not part of the
// value until the input method commits it.
func (i *interactor) Preedit(text string, caret int) {
	i.event("Preedit", "text", text, "caret", caret)
	f := i.focus
	if f == nil || !isTextField(f) {
		return
	}
	f.SetPreedit(text, caret)
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// CommitText replaces the composition with finished text, over any selection.
func (i *interactor) CommitText(text string) {
	if e := i.app.focusedWebview; e != nil {
		for _, r := range text {
			e.view.ForwardText(r)
		}
		return
	}
	i.event("CommitText", "text", text)
	i.syncPaletteFocus()
	if term, ok := i.kbd.(*tree.Terminal); ok {
		term.WriteText(text)
		return
	}
	// A picker has no text field, but its input variant still takes digits from
	// the keyboard, and every platform delivers them here.
	if i.pickerText(text) {
		return
	}
	if i.focus == nil {
		if cp, ok := i.kbd.(*tree.ColorPicker); ok && hasColorHexRune(text) {
			i.beginColorHex(cp, true)
			i.insert(comp(cp), text)
			return
		}
	}
	f := i.focus
	if f == nil || !isTextField(f) {
		return
	}
	f.ClearPreedit()
	f.Base().MarkDirty(tree.DirtyPaint)
	i.insert(f, text)
	i.imeSync()
}

// DeleteSurrounding removes text around the caret on the input method's
// request, which is how an IME corrects input it already committed.
func (i *interactor) DeleteSurrounding(before, after int) {
	i.event("DeleteSurrounding", "before", before, "after", after)
	f := i.focus
	if f == nil || !isTextField(f) {
		return
	}
	s := f.Text.Get()
	c := f.Caret
	a := clampRune(s, c-before)
	b := clampRune(s, c+after)
	i.deleteRange(f, a, b)
	i.imeSync()
}

// minInt returns the smaller of two ints.
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// isTextField reports whether the component takes IME input.
func isTextField(c *tree.Component) bool {
	n := c.Base().Node()
	if n == nil {
		return false
	}
	if cp, ok := n.(*tree.ColorPicker); ok {
		return cp.HexActive
	}
	switch n.Kind() {
	case "TextField", "NumberField", "OTPField", "SearchBar", "TextArea", "RichTextEditor":
		return true
	case "Select":
		sel, ok := n.(*tree.Select)
		return ok && sel.Searchable.Get()
	case "CommandPalette":
		return true
	case "TableCell":
		cell, ok := n.(*tree.TableCell)
		return ok && cell.Editing
	case "Code":
		code, ok := n.(*tree.Code)
		return ok && code.Editable.Get()
	}
	return false
}

// imeSync tells the platform input method whether a field is focused and where
// its caret is, so composition and the candidate window follow the text.
func (i *interactor) imeSync() {
	d, ok := i.app.driver.(*gpuDriver)
	if !ok || d == nil || d.win == nil {
		return
	}
	if f := i.focus; f != nil && isTextField(f) {
		if n := i.focusNode(f); n != nil {
			i.syncAutofill(f, n)
		} else {
			platform.SetTextAutofill(nil)
		}
	} else {
		platform.SetTextAutofill(nil)
	}
	// A terminal has no Component text cell, but it still needs the platform's
	// text input: SDL delivers ordinary characters through that path, and
	// without it only the special keys would reach the shell.
	if t, ok := i.kbd.(*tree.Terminal); ok {
		r := absoluteRect(t)
		d.win.SetTextInput(true, r.X+r.W/2, r.Y+r.H/2, 2, 20, "text")
		return
	}
	if i.focus != nil {
		if cp, ok := i.focus.Base().Node().(*tree.CommandPalette); ok {
			lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(cp.Sync()))
			d.win.SetTextInput(true, lay.Field.X+lay.Field.W/2, lay.Field.Y+lay.Field.H/2, 2, 20, "text")
			return
		}
	}
	// A time picker's input variant takes digits from the keyboard too, so the
	// platform's text input has to stay on for it, anchored to the active field.
	if i.focus == nil {
		// A colour picker takes letters even when its hex field is not open yet:
		// the first one opens the field. Keeping the platform input on anchored
		// to that field is what lets the browser deliver the character.
		if _, ok := i.kbd.(*tree.ColorPicker); ok {
			cl := paint.ColorLayoutOf(absoluteRect(i.kbd))
			d.win.SetTextInput(true, cl.Hex.X+cl.Hex.W/2, cl.Hex.Y+cl.Hex.H/2, 2, 20, "text")
			return
		}
		if tp, ok := i.kbd.(*tree.TimePicker); ok && tp.Variant.Get() == "input" {
			format := 12
			if tp.HourFormat.Get() == 24 {
				format = 24
			}
			t := paint.TimeLayoutOf(absoluteRect(i.kbd), tp.Text.Get(), tp.PickerField, "input", format)
			box := t.HourBox
			if tp.PickerField == 1 {
				box = t.MinBox
			}
			d.win.SetTextInput(true, box.X+box.W/2, box.Y+box.H/2, 2, 20, "number")
			return
		}
	}
	f := i.focus
	if f == nil || !isTextField(f) {
		d.win.SetTextInput(false, 0, 0, 0, 0, "")
		return
	}
	kind := i.keyboardType(f)
	n := i.focusNode(f)
	if n == nil {
		return
	}
	if of, ok := f.Base().Node().(*tree.OTPField); ok {
		box := paint.TextFieldBox(absoluteRect(n), f.Supporting.Get() != "")
		cells := of.CellsDir(box, i.windowRTL())
		if len(cells) > 0 {
			cell := cells[of.ActiveCell()]
			d.win.SetTextInput(true, cell.X+cell.W/2, cell.Y+cell.H/2, 2, 20, "number")
		}
		return
	}
	if isMultiline(f) {
		// A multiline field puts the candidate window on the caret's own line,
		// which may be scrolled out of the single-line box.
		box := paint.TextAreaBox(absoluteRect(n), f.Supporting.Get() != "", areaFilled(f))
		lines := i.areaLines(f)
		lh := textAreaLineHeight()
		if n.Kind() == "Code" {
			box = paint.CodeTextRect(f, absoluteRect(n))
			lh = paint.CodeStyleFor(f).LineHeight
		} else if n.Kind() == "RichTextEditor" {
			box = paint.RichEditorBox(absoluteRect(n))
			lh = paint.RichEditorLineHeight()
		}
		line, x := 0, 0.0
		for idx, ln := range lines {
			if f.Caret >= ln.Start && f.Caret <= ln.End {
				line = idx
				prefix := ln.Text[:clampRune(ln.Text, f.Caret-ln.Start)]
				if n.Kind() == "Code" {
					prefix = paint.CodeExpandLine(prefix, paint.CodeTabSize(f))
				}
				x = i.textWidth(prefix)
				break
			}
		}
		if i.windowRTL() {
			x = box.W
		}
		d.win.SetTextInput(true, box.X+x, box.Y+float64(line)*lh-f.TextScroll, 2, lh, kind)
		return
	}
	box := fieldTextBox(n)
	// The caret sits after the value up to the caret, plus any composition
	// text before its own caret.
	value := f.Text.Get()
	obscure := f.Obscured()
	nCaret := tree.FieldIndex(value, minInt(f.Caret, len(value)), obscure)
	x := fieldTextStart(n) + i.textWidth(tree.FieldText(value, obscure)[:nCaret])
	if i.windowRTL() {
		x = fieldTextBox(n).Right()
	}
	if f.Preedit != "" {
		p := f.Preedit
		nPre := tree.FieldIndex(p, minInt(f.PreeditCaret, len(p)), obscure)
		x += i.textWidth(tree.FieldText(p, obscure)[:nPre])
	}
	y := box.Y + box.H/2 - 10
	d.win.SetTextInput(true, x, y, 2, 20, kind)
}

// syncAutofill publishes the focused field's hint, label, value and bounds for
// the platform autofill service. An obscured field defaults to the password
// hint; `autofill: off` (or an empty hint on a visible field) clears it.
func (i *interactor) syncAutofill(f *tree.Component, n tree.Node) {
	hint := f.Autofill.Get()
	if hint == "" && f.Obscured() {
		hint = "password"
	}
	if hint == "" || hint == "off" {
		platform.SetTextAutofill(nil)
		return
	}
	label := f.Label.Get()
	if label == "" {
		label = f.Placeholder.Get()
	}
	r := absoluteRect(n)
	platform.SetTextAutofill(&platform.AutofillInfo{
		Hint:  hint,
		Label: label,
		Value: f.Text.Get(),
		ID:    i.tree.SemanticID(n.Base()),
		X:     r.X, Y: r.Y, W: r.W, H: r.H,
	})
}
