package ui

import (
	"math"
	"time"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

func (i *interactor) MouseDown(x, y float64, button int, shift bool) {
	if e := i.app.webviewAt(x, y); e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			// focusWebview also turns SDL's text input on; assigning the field
			// directly would leave committed text undelivered.
			i.app.focusWebview(e)
			i.app.pressWebview = e
			e.view.ForwardPointer(platform.PointerDown, x-frame.X, y-frame.Y, button, 0, 0, shift)
			// The press focuses the field in the page; ask for text input again
			// in case GTK took it during that focus change.
			i.app.reassertTextInput()
			return
		}
	}
	if i.app.focusedWebview != nil {
		// A press outside the native view returns the keyboard to the design.
		i.app.blurWebview()
	}
	// A release that never arrived leaves the entry behind; the next press is
	// not part of that drag.
	i.app.pressWebview = nil
	i.event("MouseDown", "x", x, "y", y, "button", button, "shift", shift)
	i.cursorX, i.cursorY = x, y
	i.pointerInside = true
	// Side mouse buttons navigate like a browser: button 3 back, button 4
	// forward. They do not press or click whatever is under the pointer.
	if button == 3 || button == 4 {
		if button == 3 {
			i.routerBack()
		} else {
			i.routerForward()
		}
		return
	}
	if button == 0 && i.pressSelMenu(x, y) {
		return
	}
	hit := i.hit(x, y)
	if m, ok := hit.(*tree.Model3D); ok && (button == 0 || button == 1 || button == 2) {
		i.modelDrag = m
		i.modelPan = button != 0 || shift
		i.modelMoved = false
		i.modelStartX, i.modelStartY = x, y
		i.modelLastX, i.modelLastY = x, y
		if button == 0 {
			i.setKbd(hit)
		}
		return
	}
	if button == 0 {
		i.hidePinnedTooltip()
		i.armTooltip(hit, x, y)
	}
	i.dismissNode = nil
	i.dismissMoved = false
	i.drawerNode, i.drawerMoved, i.drawerScrim = nil, false, false
	i.drawerHit, i.drawerDir = nil, 0
	if button == 0 {
		i.dismissNode = dismissibleAt(hit)
		i.dismissStartX, i.dismissStartY = x, y
		if dw, ok := hit.(*tree.DrawerWrapper); ok && dw.BlocksContent() {
			i.drawerNode = dw
			i.drawerHit = hit
			i.drawerStartX, i.drawerStartY = x, y
			i.drawerStartProgress = dw.Progress
			i.drawerMoved = false
			i.drawerScrim = true
			i.pressed = nil
			i.dragging = false
			i.scrolled = false
			i.scrollNode = nil
			i.markDirty()
			return
		}
	}
	if button == 2 {
		if cm := contextMenuAt(hit); cm != nil {
			i.openContextMenu(cm, x, y)
			i.pressed = nil
			i.dragging = false
			i.markDirty()
			return
		}
	}
	if button == 0 {
		if cp, ok := hit.(*tree.CommandPalette); ok && cp.Shown.Get() {
			i.closeMenusOutside(hit)
			i.setKbd(hit)
			i.pressed = hit
			i.dragging = false
			i.scrolled = false
			hit.Base().SetStatePressed(true)
			if c := comp(hit); c != nil {
				c.Pressed = true
			}
			i.markDirty()
			return
		}
		i.closeMenusOutside(hit)
		i.armContextMenu(hit, x, y)
		// A press on a split view's divider drags it, and nothing else.
		if sv, ok := hit.(*tree.SplitView); ok {
			if _, div, _ := sv.Panes(absoluteRect(hit)); div.Contains(x, y) {
				i.splitDrag, i.splitNode = sv, hit
				return
			}
		}
		// A press on an open list starts a drag of that list; a release without
		// movement is a tap on the row under it.
		if sel, ok := hit.(*tree.Select); ok && sel.Shown.Get() {
			panel, rows := sel.Panel(absoluteRect(hit),
				tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()})
			if rows > 0 && panel.Contains(x, y) {
				i.selDrag, i.selDragNode = sel, hit
				i.selDragY, i.selDragBase, i.selDragMoved = y, sel.Scroll, false
				i.setKbd(hit)
				return
			}
		}
		i.closeSelectsOutside(hit)
		i.clickOutside(hit, x, y)
	}
	// A press on a resizable table column's border starts a width drag before
	// the scrollbar, a cell selection or a sort can claim it.
	if button == 0 {
		if _, col, width, ok := tableResizeAt(hit, x, y); ok {
			i.resizeCol = col
			i.resizeX = x
			i.resizeW = width
			i.pressed = nil
			i.dragging = false
			i.selecting = false
			i.textField = nil
			i.scrollNode = nil
			i.scrollbar = nil
			i.pointer(platform.CursorResizeEW)
			return
		}
	}
	i.pressX, i.pressY = x, y
	if term := terminalAt(hit); term != nil && button <= 2 {
		i.setKbd(term)
		i.termSelMoved = false
		if row, col, ok := i.terminalCellAt(term, x, y); ok {
			if term.MouseReporting() {
				term.WriteMouse(button, row, col, true, false)
				i.termMouse, i.termMouseBtn = term, button
				i.termMouseRow, i.termMouseCol = row, col
				i.markDirty()
				return
			}
			if button == 0 {
				term.SelectionStart(row, col)
				i.termSel, i.termSelOn = term, true
				i.markDirty()
				return
			}
		}
	}
	i.pressed = nil
	i.dragging = false
	i.scrolled = false
	i.textField = nil
	i.selecting = false
	i.clearTextSelection()
	i.dragFromX, i.dragFromY = x, y
	i.dragLastX, i.dragLastY = x, y
	i.dragMoveAt = time.Now()
	i.dragVel, i.dragVelAt = 0, time.Time{}
	i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
	i.scrollNode = nil
	// A press on a visible scrollbar grabs the thumb before anything else: the
	// bar is drawn on top of the content, so it has to receive the press first.
	if button == 0 {
		if n, axis, in := i.scrollbarAt(x, y); n != nil {
			i.scrollbar = n
			i.scrollbarAxis = axis
			i.scrollbarIn = in
			thumb, _ := n.Base().ScrollbarThumbFor(in, axis)
			if i.scrollbarAxis == tree.AxisX {
				i.scrollbarGrab = x - thumb.X
			} else {
				i.scrollbarGrab = y - thumb.Y
			}
			i.showScrollbar(n)
			return
		}
	}
	// A map takes the press itself: its pan is a drag, not a click, so it must
	// not start a ripple, a gesture detector or a scroll. A second press on the
	// same spot zooms in; a press on a map that disabled panning falls through,
	// which leaves the page scrollable under it.
	if button == 0 && hit != nil {
		if m := mapAt(hit); m != nil {
			dbl := !i.mapClickAt.IsZero() && time.Since(i.mapClickAt) < gestureDoubleTap &&
				math.Hypot(x-i.mapClickX, y-i.mapClickY) < gestureSlop
			i.mapClickAt, i.mapClickX, i.mapClickY = time.Now(), x, y
			if dbl && !m.DisableZoom.Get() {
				ar := absoluteRect(m)
				m.ZoomAt(x-ar.X, y-ar.Y, 1)
				i.mapClickAt = time.Time{}
				i.markDirty()
				return
			}
			if !m.DisablePan.Get() {
				i.setFocus(nil)
				i.setKbd(m)
				i.scrollNode = nil
				// The press lands on an overlay (a Geom covers the map), but the
				// drag belongs to the Map; storing the hit made MouseMove's
				// *Map assertion fail and the pan silently stopped.
				i.mapNode, i.mapLastX, i.mapLastY = m, x, y
				i.pointer(platform.CursorMove)
				return
			}
		}
	}
	// A chart with zoom panning active or brush mode takes the press as a
	// drag; a press that does not move still selects the point on release.
	if button == 0 && hit != nil {
		if c := chartCore(hit); c != nil {
			wantDrag := c.Brushable.Get() || (c.Zoomable.Get() && c.Zoomed())
			if wantDrag {
				i.setFocus(nil)
				i.setKbd(hit)
				i.scrollNode = nil
				i.chartDrag = c
				i.chartDragNode = hit
				i.chartDragStartX, i.chartDragStartY = x, y
				i.chartDragLastX = x
				i.chartDragMoved = false
				i.chartPanLo, i.chartPanHi = c.ZoomRange()
				i.chartBrushAnchor = -1
				if c.Brushable.Get() {
					if idx, ok := chartCategoryAt(c, absoluteRect(hit), x, y); ok {
						i.chartBrushAnchor = c.OriginalCategory(idx)
					}
				}
				i.pointer(platform.CursorMove)
				return
			}
		}
	}
	if button == 0 {
		if m := mediaAt(hit); m != nil {
			// A press is intent, so the bar comes back even if the pointer has
			// not moved since it hid.
			i.showMediaControls(m)
			if i.pressMediaBar(m, x, y) || i.pressFullscreenMedia(m) {
				return
			}
		}
	}
	if button == 0 {
		if nf := numberFieldAt(hit); nf != nil {
			r := paint.TextFieldBox(absoluteRect(nf), nf.Supporting.Get() != "")
			up, down := nf.SteppersDir(r, i.windowRTL())
			switch {
			case up.Contains(x, y):
				i.nudgeNumber(nf, 1)
				return
			case down.Contains(x, y):
				i.nudgeNumber(nf, -1)
				return
			}
		}
	}
	field := fieldAt(hit)
	// A press in a scroll area can become a drag; a slider keeps the pointer,
	// and so does a text field, where the drag selects text.
	if hit != nil && hit.Kind() != "Slider" && field == nil {
		i.scrollNode = scrollableAt(hit)
	}

	// A selectable Text starts a selection drag before any container click:
	// reading a paragraph should not also press the card around it. The press
	// consumes the gesture, so MouseUp has nothing to activate.
	// A code block's copy button sits inside its selectable text, so it is
	// checked before the selection starts: the press copies and stops.
	if code := codeCopyAt(hit, x, y); code != nil && button == 0 {
		i.textSel = nil
		i.setFocus(nil)
		i.setKbd(nil)
		i.putClipboard(code.Source())
		// The button answers the press the way every other tappable surface
		// does: a ripple from the pointer, clipped to the button by paint.
		i.startRipple(code.Base().Node(), x, y)
		i.markDirty()
		return
	}

	if t := selectableAt(hit); t != nil && button == 0 && field == nil {
		i.setFocus(nil)
		i.setKbd(nil)
		i.scrollNode = nil
		i.pressTextNode(t, x, y, shift)
		return
	}

	// Text fields take focus wherever the press lands inside them. Only the
	// primary button moves the caret or starts a selection drag.
	if field != nil {
		i.setKbd(field.Base().Node())
		i.setFocus(field)
		if of, ok := field.Base().Node().(*tree.OTPField); ok && button == 0 {
			r := paint.TextFieldBox(absoluteRect(of), field.Supporting.Get() != "")
			if cell := of.CellAtDir(r, x, i.windowRTL()); cell >= 0 {
				field.Caret = minInt(cell, len(of.Text.Get()))
			}
			field.ResetCaretBlink()
			field.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return
		}
		if button == 0 {
			i.textField = field
			i.selecting = true
			i.dragX, i.dragY = x, y
			i.pressText(field, x, y, shift)
			i.armFieldLongPress(field, x, y)
		}
		return
	}
	i.setFocus(nil)
	i.setKbd(focusableAt(hit))

	if hit == nil {
		return
	}
	// The picker's hex field is a text field inside the card: focus it, put the
	// caret where the press landed, and drag a selection from there.
	if button == 0 {
		if n, c, cp, ok := colorFieldAt(hit, x, y); ok {
			i.scrollNode = nil
			i.setKbd(n)
			i.beginColorHex(cp, false)
			c.FocusRing = false
			i.textField = c
			i.selecting = true
			i.dragX = x
			i.pressText(c, x, y, shift)
			return
		}
	}
	// The dial is dragged, not clicked once: the press moves the hand to the
	// pointer and every move follows, so any minute is reachable.
	if button == 0 {
		if n, c, tp := i.pickDialAt(hit, x, y); n != nil && !readOnly(c) {
			i.setKbd(n)
			i.pickNode, i.pickField = n, c.PickerField
			i.resetPick(tp)
			i.pickAt(n, c, tp, x, y)
			return
		}
	}
	// A colour picker's square and hue bar are dragged the same way: the press
	// picks the point and every move follows, clamped to that control.
	if button == 0 {
		if n, mode, ok := colorAt(hit, x, y); ok && !readOnly(comp(n)) {
			i.scrollNode = nil
			i.setKbd(n)
			i.colorNode, i.colorMode = n, mode
			i.dragColor(x, y)
			return
		}
	}
	if button == 0 {
		if r := routerAt(hit); r != nil {
			i.routerNode = r
			i.routerHit = hit
			i.routerStartX, i.routerStartY = x, y
			i.routerStartProgress = 0
			i.routerMoved = false
			i.routerVel, i.routerVelAt = 0, time.Time{}
			i.routerLastX, i.routerLastAt = x, time.Now()
		}
		if dw := drawerWrapperAt(hit); dw != nil && !drawerSwipeBlocked(hit, dw) {
			i.drawerNode = dw
			i.drawerHit = hit
			i.drawerStartX, i.drawerStartY = x, y
			i.drawerStartProgress = dw.Progress
			i.drawerMoved = false
			i.drawerScrim = false
			i.drawerDir = 0
		}
		i.armGesture(hit, x, y)
		i.armDrag(hit, x, y)
	}
	// A press inside a table cell selects its row; a control in the cell keeps
	// its own click.
	hit = pressTarget(hit)
	// A detector with a click handler owns its whole area: a press on a child
	// that is not itself a control belongs to the detector.
	if i.pressed == nil {
		if g, gn := gestureAt(hit); g != nil && g.Base().Click.Len() > 0 {
			i.pressed = gn
			gn.Base().SetStatePressed(true)
			gn.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	// A press on a child belongs to the nearest node that has an action when
	// the child itself has none: `onClick` on a Row must answer a press on its
	// label or icon. A ripple-only child is feedback, not an action, so the
	// action still bubbles to its parent; only a child with its own handler
	// stops it. With no action anywhere, a ripple surface takes the press so a
	// card still answers on its empty space.
	if !i.activatable(hit, x, y) && selectableAt(hit) == nil {
		if action := i.actionAt(hit, x, y); action != nil {
			hit = action
		} else if !i.clickable(hit, x, y) {
			if host := rippleHost(hit); host != nil {
				hit = host
			}
		}
	}
	if i.clickable(hit, x, y) {
		// An explicit `focusable: false` also keeps a press from moving focus;
		// an unwritten control keeps the click-to-focus it always had.
		if !hit.Base().PropWritten("focusable") || hit.Base().Focusable() {
			i.setKbd(hit)
		}
		i.pressed = hit
		hit.Base().SetStatePressed(true)
		hit.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(hit); c != nil {
			c.Pressed = true
			c.Base().MarkDirty(tree.DirtyPaint)
			if hit.Kind() == "Slider" && !readOnly(c) {
				i.dragging = true
				i.grabSlider(hit, x, y)
				i.drag(x, y)
				i.markDirty()
				return
			}
		}
		// Every element can carry the press feedback, not only a component; paint
		// draws it when the element asks for one.
		i.startRipple(hit, x, y)
		i.markDirty()
		return
	}
	// Tapping a container selects its nearest selectable child.
	if sel := selectableChildAt(i.tree, hit); sel != nil {
		i.pressed = sel
		sel.Base().SetStatePressed(true)
		sel.Base().MarkDirty(tree.DirtyPaint)
	}
	_ = button
}

func (i *interactor) MouseUp(x, y float64, button int) {
	i.stopTooltipTimer()
	if m := i.modelDrag; m != nil {
		moved, pan := i.modelMoved, i.modelPan
		i.modelDrag, i.modelMoved, i.modelPan = nil, false, false
		if !moved && !pan {
			r := absoluteRect(m)
			m.Pick(x-r.X, y-r.Y, r.W, r.H)
		}
		i.markDirty()
		return
	}
	if e := i.app.pressWebview; e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			e.view.ForwardPointer(platform.PointerUp, x-frame.X, y-frame.Y, button, 0, 0, false)
		}
		// The engine focuses the clicked field between the press and the
		// release, and asking for text input again after it keeps it here.
		i.app.reassertTextInput()
		i.app.pressWebview = nil
		return
	}
	if button == 3 || button == 4 {
		return
	}
	if i.splitDrag != nil {
		i.splitDrag, i.splitNode = nil, nil
		return
	}
	if i.selDrag != nil {
		sel, node, moved := i.selDrag, i.selDragNode, i.selDragMoved
		i.selDrag, i.selDragNode, i.selDragMoved = nil, nil, false
		if !moved {
			i.selectActivate(node, sel, x, y)
		}
		return
	}
	if i.chartDrag != nil {
		c, node := i.chartDrag, i.chartDragNode
		moved, anchor := i.chartDragMoved, i.chartBrushAnchor
		i.chartDrag, i.chartDragNode = nil, nil
		i.chartBrushAnchor = -1
		if !moved {
			i.selectChartPoint(node, x, y)
		} else if c.Brushable.Get() && anchor >= 0 {
			if lo, hi, ok := c.BrushSelection(); ok {
				c.BrushEvent.Emit([2]int{lo, hi})
			}
		}
		i.markDirty()
		return
	}
	i.stopMenuTimer()
	i.event("MouseUp", "x", x, "y", y, "button", button)
	if i.menuLong {
		i.menuLong = false
		i.endPress()
		i.markDirty()
		return
	}
	if i.dragActive {
		i.finishDrag(true)
		i.endPress()
		return
	}
	i.dragCandidate = nil
	i.dragNode = nil
	if i.resizeCol != nil {
		i.resizeCol = nil
		i.cursorX, i.cursorY = x, y
		i.pointerAt(i.hit(x, y))
		i.markDirty()
		return
	}
	if i.termMouse != nil {
		row, col := i.termMouseRow, i.termMouseCol
		if r, c, ok := i.terminalCellAt(i.termMouse, x, y); ok {
			row, col = r, c
		}
		i.termMouse.WriteMouse(i.termMouseBtn, row, col, false, false)
		i.termMouse = nil
		i.markDirty()
		return
	}
	if i.termSelOn {
		term := i.termSel
		i.termSelOn = false
		i.termSel = nil
		if button == 0 && !i.termSelMoved && term != nil {
			if row, col, ok := i.terminalCellAt(term, x, y); ok {
				grid := term.Grid()
				if link := term.LinkAt(grid.Rows, row, col); link != "" {
					i.openLink(link)
				}
			}
		}
		i.markDirty()
		return
	}
	if i.colorNode != nil {
		n := i.colorNode
		i.colorNode = nil
		defer i.endPress()
		if c := comp(n); c != nil {
			c.Submit.Emit(c.Text.Get())
		}
		i.markDirty()
		return
	}
	if i.pickNode != nil {
		n := i.pickNode
		i.pickNode = nil
		defer i.endPress()
		if c := comp(n); c != nil {
			if tp := timePickerAt(n); tp != nil {
				i.finishPick(n, c, tp)
			}
		}
		return
	}
	i.finishSeek()
	swallow := i.gestureRelease(x, y)
	defer i.endPress()
	if i.pressed == nil {
		i.dragging = false
		return
	}
	target := i.pressed
	target.Base().SetStatePressed(false)
	target.Base().MarkDirty(tree.DirtyPaint)
	c := comp(target)
	if c != nil && c.Pressed {
		c.Pressed = false
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.dragging = false
	if swallow {
		// A double tap or a long press already answered the press; the click it
		// would otherwise become is suppressed.
		i.markDirty()
		return
	}

	hit := i.hit(x, y)
	if target.Kind() == "Slider" && !readOnly(c) {
		i.markDirty()
		return
	}
	if !isDescendantOf(hit, target) && hit != target {
		return // press and release must land on the same component
	}

	i.activate(target, c, x, y)
	_ = button
}

// endPress drops the state one press owns, however the press ended: a click, a
// picker drag, a swallowed gesture. A scrollNode left behind is the one that
// bites: every later move would drag the page as if the button were still down.
func (i *interactor) endPress() {
	i.finishDismiss()
	i.finishRouter()
	i.finishDrawer()
	i.finishRefresh()
	if i.scrolled && i.scrollNode != nil {
		if !i.startDragCoast() {
			i.settleSnap(i.scrollNode, tree.AxisNone)
		}
	}
	i.dragMoveAt, i.dragVelAt = time.Time{}, time.Time{}
	i.dragVel = 0
	i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
	// A thumb that was pulled and let go settles the same way a drag does.
	if i.scrollbar != nil {
		i.settleSnap(i.scrollbar, i.scrollbarAxis)
	}
	if i.pressed != nil {
		i.pressed.Base().SetStatePressed(false)
		i.pressed.Base().MarkDirty(tree.DirtyPaint)
	}
	i.pressed = nil
	i.dragging = false
	i.scrollNode = nil
	i.scrolled = false
	i.textField = nil
	i.selecting = false
	i.stopFieldTimer()
	i.scrollbar = nil
	i.mapNode = nil
	i.chartDrag, i.chartDragNode = nil, nil
	i.chartBrushAnchor = -1
}
