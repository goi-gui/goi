package ui

import (
	"math"
	"time"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

// openSelectAt finds the open select whose list covers the point, with its
// node. A select closes the others when it opens, so there is at most one.
func (i *interactor) openSelectAt(x, y float64) (tree.Node, *tree.Select) {
	var node tree.Node
	var found *tree.Select
	viewport := tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()}
	i.tree.WalkVisible(func(n tree.Node) {
		s, ok := n.(*tree.Select)
		if !ok || !s.Shown.Get() {
			return
		}
		panel, rows := s.Panel(absoluteRect(n), viewport)
		if rows > 0 && panel.Contains(x, y) {
			node, found = n, s
		}
	})
	return node, found
}

// closeSelectsOutside closes an open list a press landed outside of. The press
// still reaches what it hit, the way a click that dismisses a menu also acts.
func (i *interactor) closeSelectsOutside(hit tree.Node) {
	i.tree.WalkVisible(func(n tree.Node) {
		s, ok := n.(*tree.Select)
		if !ok || !s.Shown.Get() || isDescendantOf(hit, n) {
			return
		}
		s.SetOpen(false)
		n.Base().MarkDirty(tree.DirtyPaint)
	})
}

// contextMenuAt finds the ContextMenu a press belongs to. A press inside an
// open menu's own panel is not a request for a new one: it belongs to the item
// under the pointer.
func contextMenuAt(hit tree.Node) *tree.ContextMenu {
	for n := hit; n != nil; n = n.Base().Parent() {
		cm, ok := n.(*tree.ContextMenu)
		if !ok {
			continue
		}
		if cm.Panel != nil && isDescendantOf(hit, cm.Panel) {
			return nil
		}
		return cm
	}
	return nil
}

// openContextMenu puts a wrapper's menu at a window point, closing every other
// menu first. The point is stored relative to the wrapper so it follows the
// content when the page scrolls.
func (i *interactor) openContextMenu(cm *tree.ContextMenu, x, y float64) {
	i.closeAllMenus()
	r := unshiftedAbsoluteRect(cm)
	cm.OpenAt(x-r.X, y-r.Y)
	i.markDirty()
}

// armContextMenu starts the long press that opens a context menu on a touch
// screen; a right click opens it at once and never arms the timer.
func (i *interactor) armContextMenu(hit tree.Node, x, y float64) {
	i.stopMenuTimer()
	cm := contextMenuAt(hit)
	if cm == nil {
		return
	}
	i.menuNode = cm
	i.menuDownX, i.menuDownY = x, y
	i.menuTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.fireContextMenu() })
		}
	})
}

func (i *interactor) stopMenuTimer() {
	if i.menuTimer != nil {
		i.menuTimer.Stop()
		i.menuTimer = nil
	}
	i.menuNode = nil
}

// fireContextMenu opens the menu under the finger once it has rested long
// enough without becoming a scroll or a drag.
func (i *interactor) fireContextMenu() {
	cm := i.menuNode
	i.menuTimer = nil
	i.menuNode = nil
	if cm == nil {
		return
	}
	if math.Hypot(i.cursorX-i.menuDownX, i.cursorY-i.menuDownY) > gestureSlop || i.scrolled {
		return
	}
	i.menuLong = true
	i.openContextMenu(cm, i.menuDownX, i.menuDownY)
}

// formAt returns the nearest Form at or above n.
func formAt(n tree.Node) *tree.Form {
	for ; n != nil; n = n.Base().Parent() {
		if f, ok := n.(*tree.Form); ok {
			return f
		}
	}
	return nil
}

// clearFormError drops a field's validation error once the reader edits it,
// restoring the supporting line the field had before the form wrote the error.
func (i *interactor) clearFormError(n tree.Node) {
	if f := formAt(n); f != nil {
		if id := n.Base().ID(); id != "" {
			f.ClearError(id)
		}
	}
}

// submitField reports a field's Enter: inside a form it validates the whole
// form, otherwise it is the field's own onSubmit value event.
func (i *interactor) submitField(f *tree.Component) {
	if f == nil {
		return
	}
	if cell, ok := f.Base().Node().(*tree.TableCell); ok && cell.Editing {
		i.commitCellEdit(cell)
		return
	}
	if form := formAt(f.Base().Node()); form != nil {
		i.submitForm(form)
		return
	}
	f.Submit.Emit(f.Text.Get())
}

// submitForm validates a form, focuses and reveals the first failing field,
// and returns whether the form passed.
func (i *interactor) submitForm(form *tree.Form) bool {
	valid := form.Submit()
	if !valid {
		if id := form.FirstInvalid(); id != "" && i.tree != nil {
			if n, ok := i.tree.ByID(id); ok {
				i.setKbd(n)
				if c := comp(n); c != nil && isTextField(c) {
					i.setFocus(c)
				}
				for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
					if p.Base().ScrollAxis() != tree.AxisNone {
						p.Base().ScrollToChild(id, tree.ScrollCenter)
					}
				}
			}
		}
	}
	i.markDirty()
	return valid
}

// scrollsVertically reports whether a node's own scroll axis includes Y.
func scrollsVertically(n tree.Node) bool {
	if n == nil {
		return false
	}
	a := n.Base().ScrollAxis()
	return a == tree.AxisY || a == tree.AxisBoth
}

// tooltipAt returns the nearest Tooltip at or above n.
func tooltipAt(n tree.Node) *tree.Tooltip {
	for ; n != nil; n = n.Base().Parent() {
		if t, ok := n.(*tree.Tooltip); ok {
			return t
		}
	}
	return nil
}

// armTooltip starts the long press that reveals a tooltip on a touch screen
// (or a held mouse press). A move past the slop or an early release stops it.
func (i *interactor) armTooltip(hit tree.Node, x, y float64) {
	i.stopTooltipTimer()
	tip := tooltipAt(hit)
	if tip == nil || tip.Text.Get() == "" {
		return
	}
	i.tipNode = tip
	i.tipX, i.tipY = x, y
	i.tipTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.showTooltip(tip) })
		}
	})
}

// stopTooltipTimer cancels a pending tooltip without hiding a pinned one.
func (i *interactor) stopTooltipTimer() {
	if i.tipTimer != nil {
		i.tipTimer.Stop()
		i.tipTimer = nil
	}
	i.tipNode = nil
}

// showTooltip pins a tooltip's bubble until the next press elsewhere.
func (i *interactor) showTooltip(tip *tree.Tooltip) {
	if tip == nil || i.tipTimer == nil && i.tipNode != tip {
		return
	}
	if i.tipNode != nil && i.tipNode != tip {
		return
	}
	i.tipTimer = nil
	i.tipNode = nil
	i.hidePinnedTooltip()
	i.tipPinned = tip
	if c := comp(tip); c != nil {
		c.Hover = true
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.markDirty()
}

// hidePinnedTooltip drops the bubble a long press left on screen.
func (i *interactor) hidePinnedTooltip() {
	if i.tipPinned == nil {
		return
	}
	if c := comp(i.tipPinned); c != nil {
		c.Hover = false
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.tipPinned = nil
	i.markDirty()
}

// dismissibleAt returns the nearest Dismissible at or above n.
func dismissibleAt(n tree.Node) *tree.Dismissible {
	for ; n != nil; n = n.Base().Parent() {
		if d, ok := n.(*tree.Dismissible); ok {
			return d
		}
	}
	return nil
}

// refreshIndicatorAt returns the nearest RefreshIndicator at or above n.
func refreshIndicatorAt(n tree.Node) *tree.RefreshIndicator {
	for ; n != nil; n = n.Base().Parent() {
		if r, ok := n.(*tree.RefreshIndicator); ok {
			return r
		}
	}
	return nil
}

// routerAt returns the nearest Router at or above n.
func routerAt(n tree.Node) *tree.Router {
	for ; n != nil; n = n.Base().Parent() {
		if r, ok := n.(*tree.Router); ok {
			return r
		}
	}
	return nil
}

// routerSwipeBlocked reports a horizontally scrolling control between the
// press and the router: it owns the drag so a horizontal list still scrolls.
func routerSwipeBlocked(hit tree.Node, r *tree.Router) bool {
	for n := hit; n != nil && n.Base() != r.Base(); n = n.Base().Parent() {
		ax := n.Base().ScrollAxis()
		if (ax == tree.AxisX || ax == tree.AxisBoth) && n.Base().ScrollMaxFor(tree.AxisX) > 0 {
			return true
		}
	}
	return false
}

// cancelRouterPress drops a router candidate without navigating.
func (i *interactor) cancelRouterPress() {
	i.routerNode, i.routerHit = nil, nil
	i.routerMoved = false
	i.routerVel, i.routerVelAt = 0, time.Time{}
	i.routerSign = 0
}

// sampleRouterVel updates the horizontal release velocity after a pointer
// move. The sign makes positive velocity mean "towards the target page".
func (i *interactor) sampleRouterVel(x float64) {
	now := time.Now()
	dt := now.Sub(i.routerLastAt).Seconds()
	if dt <= 0 {
		dt = 1.0 / 120
	} else if dt > 0.12 {
		dt = 1.0 / 120
		i.routerVel = 0
	}
	delta := (x - i.routerLastX) * i.routerSign
	i.routerVel = delta / dt
	i.routerVelAt = now
	i.routerLastX, i.routerLastAt = x, now
}

// routerReleaseVel returns the velocity at release, or zero after a pause.
func (i *interactor) routerReleaseVel() float64 {
	if i.routerVelAt.IsZero() {
		return 0
	}
	elapsed := time.Since(i.routerVelAt).Seconds()
	if elapsed > 0.1 {
		return 0
	}
	return i.routerVel * math.Exp(-elapsed/0.04)
}

// claimRouter cancels the press target and starts previewing the page move.
func (i *interactor) claimRouter(sign float64) {
	i.routerMoved = true
	i.routerSign = sign
	if target := i.pressed; target != nil {
		target.Base().SetStatePressed(false)
		target.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(target); c != nil && c.Pressed {
			c.Pressed = false
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.pressed = nil
	i.scrollNode = nil
	i.dragging = false
	i.scrolled = false
	i.stopGestureTimer()
	i.gesture, i.gestureNode, i.gestureDown = nil, nil, false
	i.cancelDrawerPress()
}

// routerMove turns a horizontal press that left the slop into a Router swipe.
func (i *interactor) routerMove(x, y float64) bool {
	r := i.routerNode
	if r == nil {
		return false
	}
	if i.routerMoved && r.SwipeDisabled.Get() {
		commit := r.SwipeProgress() >= tree.RouterSwipeThreshold
		i.cancelRouterPress()
		r.FinishSwipe(commit)
		i.markDirty()
		return true
	}
	if !i.routerMoved {
		dx, dy := x-i.routerStartX, y-i.routerStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		if dx == 0 || math.Abs(dx) < math.Abs(dy) {
			i.cancelRouterPress()
			return false
		}
		if routerSwipeBlocked(i.routerHit, r) {
			i.cancelRouterPress()
			return false
		}
		rtl := i.windowRTL()
		dir := -1
		if (dx > 0) == rtl {
			dir = 1
		}
		if !r.StartSwipe(dir) {
			i.cancelRouterPress()
			return false
		}
		sign := 1.0
		if dx < 0 {
			sign = -1
		}
		i.claimRouter(sign)
		i.routerLastX = i.routerStartX
		i.routerVel = 0
		if i.routerLastAt.IsZero() {
			i.routerLastAt = time.Now()
		}
	}
	r = i.routerNode
	if r == nil {
		return false
	}
	i.sampleRouterVel(x)
	r = i.routerNode
	if r == nil {
		return false
	}
	w := absoluteRect(r).W
	if w <= 0 {
		return true
	}
	dx := (x - i.routerStartX) * i.routerSign
	r.DragSwipe(i.routerStartProgress + dx/w)
	i.markDirty()
	return true
}

// finishRouter settles a released router swipe: a fast fling overrides the
// share threshold, so a short flick can still navigate.
func (i *interactor) finishRouter() {
	r := i.routerNode
	moved := i.routerMoved
	vel := i.routerReleaseVel()
	i.cancelRouterPress()
	if r == nil || !moved || !r.SwipeDragging() {
		return
	}
	p := r.SwipeProgress()
	commit := p >= tree.RouterSwipeThreshold
	if math.Abs(vel) >= tree.RouterFlingMinSpeed {
		commit = vel > 0
	}
	r.FinishSwipe(commit)
	i.markDirty()
}

// drawerWrapperAt returns the nearest DrawerWrapper at or above n.
func drawerWrapperAt(n tree.Node) *tree.DrawerWrapper {
	for ; n != nil; n = n.Base().Parent() {
		if d, ok := n.(*tree.DrawerWrapper); ok {
			return d
		}
	}
	return nil
}

// drawerSwipeBlocked reports a horizontally scrolling control between the press
// and the wrapper: it owns the drag so a carousel or a horizontal list still
// scrolls inside the drawer wrapper.
func drawerSwipeBlocked(hit tree.Node, dw *tree.DrawerWrapper) bool {
	for n := hit; n != nil && n.Base() != dw.Base(); n = n.Base().Parent() {
		ax := n.Base().ScrollAxis()
		if (ax == tree.AxisX || ax == tree.AxisBoth) && n.Base().ScrollMaxFor(tree.AxisX) > 0 {
			return true
		}
	}
	return false
}

// parentDrawer returns the next DrawerWrapper above dw, if any.
func parentDrawer(dw *tree.DrawerWrapper) *tree.DrawerWrapper {
	if dw == nil {
		return nil
	}
	for n := dw.Base().Parent(); n != nil; n = n.Base().Parent() {
		if d, ok := n.(*tree.DrawerWrapper); ok {
			return d
		}
	}
	return nil
}

// drawerSwipeFor reports which side a horizontal swipe dx should move and its
// opening direction (+1 for a left-edge panel, -1 for a right-edge panel).
func drawerSwipeFor(dw *tree.DrawerWrapper, dx float64) (string, float64, bool) {
	if dw == nil {
		return "", 0, false
	}
	if active := dw.ActiveSide(); active != "" && (dw.Shown.Get() || dw.Progress > 0.001 || dw.BlocksContent()) {
		dir := 1.0
		if !dw.PanelOnLeft(active) {
			dir = -1
		}
		if dir*dx > 0 && dw.Progress >= 0.999 {
			return "", 0, false
		}
		if dir*dx < 0 && dw.Progress <= 0.001 {
			return "", 0, false
		}
		return active, dir, true
	}
	for _, side := range []string{tree.DrawerSideLeading, tree.DrawerSideTrailing} {
		if !dw.UsablePanel(side) {
			continue
		}
		dir := 1.0
		if !dw.PanelOnLeft(side) {
			dir = -1
		}
		if dir*dx > 0 {
			return side, dir, true
		}
	}
	return "", 0, false
}

// cancelDrawerPress drops a drawer candidate without settling it.
func (i *interactor) cancelDrawerPress() {
	i.drawerNode, i.drawerHit = nil, nil
	i.drawerMoved, i.drawerScrim = false, false
	i.drawerDir = 0
}

// claimDrawer starts dragging a side of dw in a fixed direction.
func (i *interactor) claimDrawer(dw *tree.DrawerWrapper, side string, dir float64) {
	i.drawerNode = dw
	i.drawerMoved = true
	i.drawerDir = dir
	i.drawerScrim = false
	dw.BeginDrag(side)
	i.drawerStartProgress = dw.Progress
	if target := i.pressed; target != nil {
		target.Base().SetStatePressed(false)
		target.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(target); c != nil && c.Pressed {
			c.Pressed = false
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.pressed = nil
	i.scrollNode = nil
	i.dragging = false
	i.scrolled = false
	i.stopGestureTimer()
	i.gesture, i.gestureNode, i.gestureDown = nil, nil, false
}

// openDrawerAt returns the visible drawer that is open or opening, if any.
func openDrawerAt(t *tree.Tree) *tree.DrawerWrapper {
	if t == nil {
		return nil
	}
	var out *tree.DrawerWrapper
	t.WalkVisible(func(n tree.Node) {
		if d, ok := n.(*tree.DrawerWrapper); ok && (d.IsOpen() || d.Progress > 0.001) {
			out = d
		}
	})
	return out
}

// drawerMove turns a horizontal press that left the slop into a drawer drag.
// It follows the pointer from either state; the card under the finger and a
// click are cancelled once the drag claims the gesture.
func (i *interactor) drawerMove(x, y float64) bool {
	dw := i.drawerNode
	if dw == nil {
		return false
	}
	if i.drawerMoved && dw.SwipeDisabled.Get() {
		open := dw.Progress >= tree.DrawerSnapThreshold
		i.cancelDrawerPress()
		dw.EndDrag(open)
		return true
	}
	if !i.drawerMoved {
		dx, dy := x-i.drawerStartX, y-i.drawerStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		if dx == 0 || math.Abs(dx) < math.Abs(dy) {
			i.cancelDrawerPress()
			return false
		}
		if i.drawerScrim {
			if dw.SwipeDisabled.Get() {
				i.cancelDrawerPress()
				return false
			}
			side, dir, ok := drawerSwipeFor(dw, dx)
			if !ok || side != dw.ActiveSide() {
				i.cancelDrawerPress()
				return false
			}
			i.claimDrawer(dw, side, dir)
		} else {
			claimed := false
			for cand := dw; cand != nil; cand = parentDrawer(cand) {
				if cand.SwipeDisabled.Get() {
					continue
				}
				if i.drawerHit != nil && drawerSwipeBlocked(i.drawerHit, cand) {
					continue
				}
				side, dir, ok := drawerSwipeFor(cand, dx)
				if !ok {
					continue
				}
				i.claimDrawer(cand, side, dir)
				claimed = true
				break
			}
			if !claimed {
				i.cancelDrawerPress()
				return false
			}
		}
	}
	dw = i.drawerNode
	if dw == nil {
		return false
	}
	side := dw.ActiveSide()
	if side == "" {
		return true
	}
	delta := x - i.drawerStartX
	panelW := dw.PanelWidth(side)
	if panelW <= 0 {
		if pb := dw.PanelBase(side); pb != nil {
			panelW = pb.Bounds().W
		}
	}
	if panelW <= 0 {
		return true
	}
	dw.DragTo(i.drawerStartProgress + i.drawerDir*delta/panelW)
	i.markDirty()
	return true
}

// finishDrawer settles a released drag: past half open it opens, otherwise it
// closes; a scrim tap closes on release and a press that never dragged leaves
// the animation alone.
func (i *interactor) finishDrawer() {
	dw := i.drawerNode
	moved, scrim := i.drawerMoved, i.drawerScrim
	i.cancelDrawerPress()
	if dw == nil {
		return
	}
	if !moved {
		if scrim {
			dw.Settle(false)
		} else {
			dw.CancelDrag()
		}
		return
	}
	dw.EndDrag(dw.Progress >= tree.DrawerSnapThreshold)
}

// dismissMove turns a press that has left the slop into a swipe. The wrapper's
// direction decides whether the movement belongs to it; otherwise a vertical
// scroll still owns the gesture.
func (i *interactor) dismissMove(x, y float64) bool {
	d := i.dismissNode
	if d == nil || d.Disabled.Get() {
		return false
	}
	if !i.dismissMoved {
		dx, dy := x-i.dismissStartX, y-i.dismissStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		horizontal := math.Abs(dx) >= math.Abs(dy)
		sign := 1.0
		if (horizontal && dx < 0) || (!horizontal && dy < 0) {
			sign = -1
		}
		if !d.Allows(horizontal, sign) {
			i.dismissNode = nil
			return false
		}
		i.dismissMoved = true
		i.dismissHorizontal = horizontal
		// A swipe is not a click, and it owns the gesture instead of the page.
		if target := i.pressed; target != nil {
			target.Base().SetStatePressed(false)
			target.Base().MarkDirty(tree.DirtyPaint)
			if c := comp(target); c != nil && c.Pressed {
				c.Pressed = false
			}
		}
		i.pressed = nil
		i.scrollNode = nil
		i.dragging = false
		i.scrolled = false
		i.stopGestureTimer()
		i.gesture, i.gestureNode, i.gestureDown = nil, nil, false
	}
	if i.dismissHorizontal {
		d.OffsetX = d.ClampOffset(true, x-i.dismissStartX)
		d.OffsetY = 0
	} else {
		d.OffsetY = d.ClampOffset(false, y-i.dismissStartY)
		d.OffsetX = 0
	}
	d.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// finishDismiss releases a swipe: past the threshold it slides off and emits
// Dismiss, short of it it slides back.
func (i *interactor) finishDismiss() {
	d := i.dismissNode
	i.dismissNode = nil
	if d == nil || !i.dismissMoved {
		i.dismissMoved = false
		return
	}
	i.dismissMoved = false
	offset := d.OffsetX
	dir := tree.DismissName(true, offset)
	if !i.dismissHorizontal {
		offset = d.OffsetY
		dir = tree.DismissName(false, offset)
	}
	r := absoluteRect(d)
	extent := r.W
	if !i.dismissHorizontal {
		extent = r.H
	}
	if i.tree.ReducedMotion() || extent <= 0 {
		d.OffsetX, d.OffsetY = 0, 0
		if math.Abs(offset) >= extent*tree.DismissThreshold {
			d.Base().SetVisible(false)
			d.Dismiss.Emit(dir)
		}
		d.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return
	}
	to := 0.0
	fire := false
	if math.Abs(offset) >= extent*tree.DismissThreshold {
		fire = true
		to = math.Copysign(extent+24, offset)
	}
	i.startDismiss(d, offset, to, fire, dir)
}

// startDismiss begins the slide a swipe ends in.
func (i *interactor) startDismiss(d *tree.Dismissible, from, to float64, fire bool, dir string) {
	i.dismissAnim = d
	i.dismissFrom = from
	i.dismissTo = to
	i.dismissT = 0
	i.dismissFire = fire
	i.dismissDir = dir
	i.markDirty()
}

// tickDismiss advances the release slide and reports whether it needs a frame.
func (i *interactor) tickDismiss(dt float64) bool {
	d := i.dismissAnim
	if d == nil {
		return false
	}
	i.dismissT += dt
	p := min(i.dismissT/tree.DismissDur, 1)
	v := i.dismissFrom + (i.dismissTo-i.dismissFrom)*Standard(p)
	if i.dismissHorizontal {
		d.OffsetX = v
	} else {
		d.OffsetY = v
	}
	d.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	if p >= 1 {
		i.dismissAnim = nil
		d.OffsetX, d.OffsetY = 0, 0
		if i.dismissFire {
			d.Base().SetVisible(false)
			d.Dismiss.Emit(i.dismissDir)
		}
		i.dismissFire = false
		i.dismissDir = ""
	}
	return true
}

// pullRefresh turns a pull at the top edge of a scrollable into a refresh
// indicator drag. It returns false when the wrapper does not own the pull.
func (i *interactor) pullRefresh(n tree.Node, panY float64) bool {
	ri := i.refreshPull
	if ri == nil {
		if i.dragAxis != tree.AxisY || panY >= 0 {
			return false
		}
		ri = refreshIndicatorAt(n)
		if ri == nil || ri.Disabled.Get() || ri.Refreshing.Get() {
			return false
		}
		i.refreshPull = ri
	}
	if ri.Disabled.Get() {
		return false
	}
	amount := -panY * 0.45
	ri.Pull += amount
	if ri.Pull < 0 {
		ri.Pull = 0
	}
	if ri.Pull > tree.RefreshMaxPull {
		ri.Pull = tree.RefreshMaxPull
	}
	if i.overscrollNode != nil {
		i.overscrollNode.Base().ClearOverscroll()
		i.overscrollNode = nil
	}
	ri.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// finishRefresh releases a pull: past the threshold it starts the spinner and
// fires Refresh, short of it the pull drops back.
func (i *interactor) finishRefresh() {
	ri := i.refreshPull
	i.refreshPull = nil
	if ri == nil {
		return
	}
	if ri.Pull >= tree.RefreshThreshold && !ri.Disabled.Get() && !ri.Refreshing.Get() {
		ri.Pull = 0
		ri.Refreshing.Set(true)
		ri.Refresh.Emit(struct{}{})
	} else {
		ri.Pull = 0
	}
	ri.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// syncPaletteFocus keeps keyboard focus on an open command palette and drops
// it when the palette closes, including a close the app did from Go.
func (i *interactor) syncPaletteFocus() {
	cp := tree.OpenCommandPalette(i.tree)
	if cp == nil {
		i.clearPaletteFocus()
		return
	}
	n := cp.Base().Node()
	if i.kbd != n {
		i.setKbd(n)
	}
}

// clearPaletteFocus drops both the keyboard target and the text focus a closed
// palette held. setKbd(nil) alone leaves focus behind, which would keep the
// on-screen keyboard up.
func (i *interactor) clearPaletteFocus() {
	if i.kbd != nil && i.kbd.Kind() == "CommandPalette" {
		i.setKbd(nil)
	}
	if i.focus != nil {
		if _, ok := i.focus.Base().Node().(*tree.CommandPalette); ok {
			i.setFocus(nil)
		}
	}
}

// paletteKey drives the open palette from the keyboard: arrows move the
// highlight, Enter runs it and Escape closes. Other keys fall through to the
// field editing path so the query can be typed, edited and pasted.
func (i *interactor) paletteKey(cp *tree.CommandPalette, k tree.Key, mods tree.Mods) bool {
	lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(cp.Sync()))
	rows := lay.Rows
	if rows < 1 {
		rows = 1
	}
	switch k {
	case tree.KeyEscape:
		i.closePalette(cp)
	case tree.KeyTab:
		// The palette is modal: Tab stays in its field.
	case tree.KeyDown:
		cp.MoveActive(1, rows)
	case tree.KeyUp:
		cp.MoveActive(-1, rows)
	case tree.KeyEnter:
		i.runPaletteActive(cp)
	default:
		return false
	}
	return true
}

// closePalette hides the palette and releases keyboard focus if it held it.
func (i *interactor) closePalette(cp *tree.CommandPalette) {
	if cp == nil {
		return
	}
	cp.Close()
	i.clearPaletteFocus()
	i.markDirty()
}

// runPaletteActive closes the palette and runs the highlighted command.
func (i *interactor) runPaletteActive(cp *tree.CommandPalette) {
	cmd, ok := cp.ActiveCommand()
	i.closePalette(cp)
	if ok && cmd.Run != nil {
		cmd.Run()
	}
	i.markDirty()
}

// paletteClick handles a press on the open palette: the field keeps focus, a
// row runs its command, and the scrim closes it.
func (i *interactor) paletteClick(cp *tree.CommandPalette, x, y float64) {
	if cp == nil || !cp.Shown.Get() {
		return
	}
	list := cp.Sync()
	lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(list))
	if !lay.Panel.Contains(x, y) {
		i.closePalette(cp)
		return
	}
	if lay.Field.Contains(x, y) {
		i.setKbd(cp.Base().Node())
		return
	}
	row := lay.RowAt(y)
	if row < 0 {
		return
	}
	pos := cp.Scroll + row
	if pos < 0 || pos >= len(list) {
		return
	}
	cmd, ok := cp.CommandAt(list[pos])
	if !ok {
		return
	}
	i.closePalette(cp)
	if cmd.Run != nil {
		cmd.Run()
	}
	i.markDirty()
}

// toggleMenuButton opens a title's menu and closes the others, or closes it
// when it is already open.
func (i *interactor) toggleMenuButton(mb *tree.MenuButton) {
	if mb.Open.Get() {
		mb.Open.Set(false)
		i.tree.Walk(func(n tree.Node) {
			if mi, ok := n.(*tree.MenuItem); ok && mi.Open.Get() && isDescendantOf(n, mb) {
				mi.Open.Set(false)
			}
		})
		return
	}
	i.closeAllMenus()
	mb.Open.Set(true)
}

// closeAllMenus closes every open menu button, submenu and context menu, and
// reports whether one was open.
func (i *interactor) closeAllMenus() bool {
	closed := false
	i.tree.WalkVisible(func(n tree.Node) {
		switch p := n.(type) {
		case *tree.MenuButton:
			if p.Open.Get() {
				p.Open.Set(false)
				closed = true
			}
		case *tree.MenuItem:
			if p.Open.Get() {
				p.Open.Set(false)
				closed = true
			}
		case *tree.ContextMenu:
			if p.Open.Get() {
				p.Open.Set(false)
				closed = true
			}
		}
	})
	return closed
}

// hoverSubmenus opens the submenu of the row under the pointer and closes the
// ones the pointer left. Walking past sibling rows therefore swaps the open
// branch, while moving into a submenu keeps the chain it belongs to.
func (i *interactor) hoverSubmenus(hit tree.Node) {
	if hit == nil {
		return
	}
	i.tree.WalkVisible(func(n tree.Node) {
		mi, ok := n.(*tree.MenuItem)
		if ok && mi.Panel != nil && mi.Open.Get() && !isDescendantOf(hit, n) &&
			!mi.Component.Disabled.Get() {
			mi.Open.Set(false)
			i.markDirty()
		}
	})
	for n := hit; n != nil; n = n.Base().Parent() {
		mi, ok := n.(*tree.MenuItem)
		if !ok || mi.Panel == nil {
			continue
		}
		if !mi.Open.Get() && !mi.Component.Disabled.Get() {
			mi.Open.Set(true)
			i.markDirty()
		}
		break
	}
}

// closeMenusOutside closes a menu a press did not land in. A menu button owns
// its whole box; a context menu only owns its floating panel, so a press on the
// content itself closes it and still does what the content says.
func (i *interactor) closeMenusOutside(hit tree.Node) {
	i.tree.WalkVisible(func(n tree.Node) {
		switch p := n.(type) {
		case *tree.MenuButton:
			if p.Open.Get() && !isDescendantOf(hit, n) {
				p.Open.Set(false)
			}
		case *tree.MenuItem:
			if p.Open.Get() && !isDescendantOf(hit, n) {
				p.Open.Set(false)
			}
		case *tree.ContextMenu:
			if p.Open.Get() && (p.Panel == nil || !isDescendantOf(hit, p.Panel)) {
				p.Open.Set(false)
			}
		}
	})
}

// closeOtherSelects keeps one list open: a second select closes the first.
func (i *interactor) closeOtherSelects(keep tree.Node) {
	i.tree.WalkVisible(func(n tree.Node) {
		s, ok := n.(*tree.Select)
		if !ok || n == keep || !s.Shown.Get() {
			return
		}
		s.SetOpen(false)
		n.Base().MarkDirty(tree.DirtyPaint)
	})
}

// closeOpenSelects closes every open list, which Tab does before it moves on.
func (i *interactor) closeOpenSelects() {
	i.closeOtherSelects(nil)
}

// selectActivate opens the list, closes it, or picks the row under the pointer.
func (i *interactor) selectActivate(n tree.Node, sel *tree.Select, x, y float64) {
	if sel.Shown.Get() {
		panel, rows := sel.Panel(absoluteRect(n), tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()})
		if rows > 0 && panel.Contains(x, y) {
			if idx := sel.RowAt(panel, y); idx >= 0 {
				if sel.Multiple.Get() {
					sel.ToggleIndex(idx)
				} else {
					sel.SelectIndex(idx)
				}
				i.markDirty()
			}
			return
		}
		sel.SetOpen(false)
		i.markDirty()
		return
	}
	i.closeOtherSelects(n)
	i.setKbd(n)
	if v := int(sel.SelectedIndex.Get()); v >= 0 {
		sel.Active = v
	}
	sel.SetOpen(true)
	i.markDirty()
}

// selectKey drives an open (or closed) select from the keyboard: arrows move,
// Enter picks, Escape closes.
func (i *interactor) selectKey(sel *tree.Select, k tree.Key, mods tree.Mods) bool {
	options := len(sel.Options.Get())
	if options == 0 || sel.ReadOnly.Get() {
		return false
	}
	if !sel.Shown.Get() {
		switch k {
		case tree.KeyEnter, tree.KeySpace, tree.KeyDown:
			i.closeOtherSelects(nil)
			sel.SetOpen(true)
			i.markDirty()
			return true
		case tree.KeyUp:
			i.closeOtherSelects(nil)
			sel.SetOpen(true)
			sel.Active = options - 1
			sel.EnsureVisible(sel.VisibleRows)
			i.markDirty()
			return true
		}
		return false
	}
	rows := sel.VisibleRows
	if rows <= 0 {
		rows = tree.SelectMaxRows
	}
	switch k {
	case tree.KeyDown:
		sel.MoveActive(1)
		sel.EnsureVisible(rows)
	case tree.KeyUp:
		sel.MoveActive(-1)
		sel.EnsureVisible(rows)
	case tree.KeyHome:
		if list := sel.Matches(); len(list) > 0 {
			sel.Active = list[0]
		}
		sel.EnsureVisible(rows)
	case tree.KeyEnd:
		if list := sel.Matches(); len(list) > 0 {
			sel.Active = list[len(list)-1]
		}
		sel.EnsureVisible(rows)
	case tree.KeyEnter, tree.KeySpace:
		sel.PickActive()
	case tree.KeyEscape:
		sel.SetOpen(false)
	default:
		return false
	}
	i.markDirty()
	return true
}

// searchSelectKey drives the field of a searchable select: Down and Up open the
// list and walk its matches, Enter picks one, Escape closes. Any other key is a
// text edit and falls through to the field path.
func (i *interactor) searchSelectKey(sel *tree.Select, k tree.Key) bool {
	if sel.ReadOnly.Get() {
		return false
	}
	if !sel.Shown.Get() {
		switch k {
		case tree.KeyDown, tree.KeyUp:
			i.closeOtherSelects(sel.Base().Node())
			sel.SetOpen(true)
			i.markDirty()
			return true
		}
		return false
	}
	rows := sel.VisibleRows
	if rows <= 0 {
		rows = tree.SelectMaxRows
	}
	switch k {
	case tree.KeyDown:
		sel.MoveActive(1)
		sel.EnsureVisible(rows)
	case tree.KeyUp:
		sel.MoveActive(-1)
		sel.EnsureVisible(rows)
	case tree.KeyEnter:
		sel.PickActive()
	case tree.KeyEscape:
		sel.SetOpen(false)
	default:
		return false
	}
	i.markDirty()
	return true
}
