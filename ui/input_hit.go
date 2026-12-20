package ui

import (
	"github.com/goi-gui/goi/internal/tree"
)

// hit finds the topmost node at a point, respecting clipping and visibility.
func (i *interactor) hit(x, y float64) tree.Node {
	if i.tree.Root == nil {
		return nil
	}
	// An open command palette is the topmost modal surface.
	if p := tree.OpenCommandPalette(i.tree); p != nil {
		return p
	}
	// A fullscreen video covers everything, so it owns every press. Its own
	// control bar still decides what the press does.
	if v := tree.FullscreenVideo(i.tree); v != nil {
		return v
	}
	// An open select paints its list outside its own box, so a press there has
	// to find it before the walk of the tree does.
	if n, _ := i.openSelectAt(x, y); n != nil {
		return n
	}
	var found tree.Node
	window := tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()}
	walkHit(i.tree.Root.Base(), 0, 0, x, y, window, window, &found)
	return found
}

// frozenTableHit finds the frozen header column or row cell drawn at a point
// inside a table's leading frozen strip. The strip is painted above the
// scrolled content, so it takes presses before the normal child walk.
func frozenTableHit(t *tree.Table, box, clip tree.Rect, x, y float64) tree.Node {
	n := t.FrozenCount()
	if n <= 0 {
		return nil
	}
	cols := t.TableColumns()
	widths := t.ColumnWidths()
	if len(cols) < n || len(widths) < n {
		return nil
	}
	total := 0.0
	for i := 0; i < n; i++ {
		total += widths[i]
	}
	if total <= 0 {
		return nil
	}
	pe, be := t.Base().PaddingEdges(), t.Base().BorderEdges()
	rtl := t.Base().RTL()
	regionX := box.X + pe.Left + be.Left
	if rtl {
		regionX = box.Right() - pe.Right - be.Right - total
	}
	region := intersectRect(clip, tree.Rect{X: regionX, Y: box.Y, W: total, H: box.H})
	if !region.Contains(x, y) {
		return nil
	}
	_, oy := t.Base().ScrollShift()
	hh := t.HeaderBand()
	sticky := hh > 0 && t.StickyHeader.Get()
	if hh > 0 && len(cols) > 0 {
		hb := cols[0].Base().Bounds()
		hy := box.Y + hb.Y
		if !sticky {
			hy += oy
		}
		if region.Contains(x, y) && y >= hy && y < hy+hb.H {
			if i := frozenColumnIndex(regionX, total, widths, n, rtl, x); i >= 0 {
				return cols[i]
			}
		}
	}
	rowsClip := clip
	if sticky && len(cols) > 0 {
		top := box.Y + cols[0].Base().Bounds().Y + hh
		rowsClip = intersectRect(clip, tree.Rect{X: box.X, Y: top, W: box.W, H: box.Bottom() - top})
	}
	if !rowsClip.Contains(x, y) {
		return nil
	}
	j := frozenColumnIndex(regionX, total, widths, n, rtl, x)
	if j < 0 {
		return nil
	}
	for _, row := range t.TableRows() {
		rb := row.Base().Bounds()
		ry := box.Y + rb.Y + oy
		if y < ry || y >= ry+rb.H {
			continue
		}
		cells := tree.CellNodes(row)
		if j < len(cells) {
			return cells[j]
		}
		return nil
	}
	return nil
}

// frozenColumnIndex maps an x inside the frozen strip to one of the frozen
// columns, counting from the leading edge in the table's direction.
func frozenColumnIndex(regionX, total float64, widths []float64, n int, rtl bool, x float64) int {
	if !rtl {
		left := regionX
		for i := 0; i < n; i++ {
			if x >= left && x < left+widths[i] {
				return i
			}
			left += widths[i]
		}
		return -1
	}
	right := regionX + total
	for i := 0; i < n; i++ {
		if x <= right && x > right-widths[i] {
			return i
		}
		right -= widths[i]
	}
	return -1
}

// panelHitPlace gives a popover panel the same bounds and clip paint gives it,
// so a press on the floating surface lands where it is drawn. ox, oy is the
// parent's absolute origin, and anchor its absolute box.
func panelHitPlace(b *tree.NodeBase, anchor tree.Rect, k *tree.NodeBase, kb tree.Rect, clip, scroll tree.Rect, ox, oy float64) (tree.Rect, tree.Rect) {
	fp, ok := b.Node().(interface {
		PanelNode() tree.Node
		ShiftPanel(anchor, panel tree.Rect, winW, winH float64) (dx, dy float64)
	})
	if !ok || fp.PanelNode() == nil || k != fp.PanelNode().Base() {
		return kb, clip
	}
	winW, winH := b.TreeRef().Viewport()
	if winW <= 0 || winH <= 0 {
		return kb, clip
	}
	abs := tree.Rect{X: ox + kb.X, Y: oy + kb.Y, W: kb.W, H: kb.H}
	// Paint leaves a panel whose anchor scrolled out of the viewport where the
	// content put it, so hit-testing must not clamp it into the window either.
	if vis := intersectRect(anchor, scroll); vis.W <= 0 || vis.H <= 0 {
		return kb, scroll
	}
	dx, dy := fp.ShiftPanel(anchor, abs, winW, winH)
	kb.X += dx
	kb.Y += dy
	return kb, scroll
}

// clickOutside reports a primary press to every element that declared
// onClickOutside and does not contain the press. A popover uses it to dismiss
// itself, so the handler runs on the press, before the control under the
// pointer sees its click. Targets are collected first: a handler that rebuilds
// a list must not change the walk it was found by.
func (i *interactor) clickOutside(hit tree.Node, x, y float64) {
	var targets []*tree.NodeBase
	i.tree.WalkVisible(func(n tree.Node) {
		b := n.Base()
		if b.Outside.Len() == 0 || isDescendantOf(hit, n) || !b.PointerEventsEnabled() {
			return
		}
		// A popover whose panel is hidden is not asking to be dismissed: the
		// element is on the page, but nothing is showing.
		if p, ok := n.(*tree.Popover); ok && p.Panel != nil && !p.Panel.Base().Visible() {
			return
		}
		targets = append(targets, b)
	})
	ev := tree.ClickEvent{X: x, Y: y}
	for _, b := range targets {
		b.Outside.Emit(ev)
	}
}

// walkHit visits children last-first so the topmost node wins.
func walkHit(b *tree.NodeBase, ox, oy float64, x, y float64, clip, scroll tree.Rect, found *tree.Node) {
	if !b.Visible() {
		return
	}
	// A closed command palette is a full-window placeholder that draws
	// nothing; it must not swallow presses meant for the page beneath it.
	if p, ok := b.Node().(*tree.CommandPalette); ok && !p.Shown.Get() {
		return
	}
	br := b.Bounds()
	ox += br.X
	oy += br.Y
	box := tree.Rect{X: ox, Y: oy, W: br.W, H: br.H}

	inner := b.ScrollClip(box)
	kidClip := clip
	if b.ClipsChildren() {
		kidClip = intersectRect(clip, inner)
	}
	if b.ScrollAxis() != tree.AxisNone && b.ClipsChildren() {
		scroll = intersectRect(scroll, inner)
	}
	if t, ok := b.Node().(*tree.Table); ok {
		if hit := frozenTableHit(t, box, kidClip, x, y); hit != nil {
			*found = hit
			return
		}
	}
	kids := b.PaintOrder()
	dw, isDrawer := b.Node().(*tree.DrawerWrapper)
	for n := len(kids) - 1; n >= 0; n-- {
		side := ""
		if isDrawer {
			side = dw.SideOf(kids[n])
		}
		if isDrawer && dw.BlocksContent() && side == "" {
			continue
		}
		kb := kids[n].Bounds()
		kx, ky := b.ChildScrollShift(kids[n])
		kb.X += kx
		kb.Y += ky
		if d, ok := b.Node().(*tree.Dismissible); ok {
			kb.X += d.OffsetX
			kb.Y += d.OffsetY
		}
		if isDrawer {
			if side != "" {
				kb.X += dw.PanelOffset(side)
			} else if dw.IsPush() {
				kb.X += dw.ContentOffset()
			}
		}
		if m, ok := b.Node().(*tree.Map); ok {
			if p, ok := kids[n].Node().(*tree.Point); ok {
				if ax, ay, ok := p.Anchor(m); ok {
					kb.X, kb.Y = ax-kb.W/2, ay-kb.H/2
				} else {
					continue
				}
			}
		}
		kc := b.ChildClip(kids[n], box, kidClip)
		kb, kc = panelHitPlace(b, box, kids[n], kb, kc, scroll, ox, oy)
		walkHitOffset(kids[n], ox, oy, kb, x, y, kc, scroll, found)
		if *found != nil {
			return
		}
	}
	if b.PointerEventsEnabled() && box.Contains(x, y) && clip.Contains(x, y) {
		*found = b.Node()
	}
}

func walkHitOffset(b *tree.NodeBase, ox, oy float64, bounds tree.Rect, x, y float64, clip, scroll tree.Rect, found *tree.Node) {
	if !b.Visible() {
		return
	}
	if p, ok := b.Node().(*tree.CommandPalette); ok && !p.Shown.Get() {
		return
	}
	ox += bounds.X
	oy += bounds.Y
	box := tree.Rect{X: ox, Y: oy, W: bounds.W, H: bounds.H}
	inner := b.ScrollClip(box)
	kidClip := clip
	if b.ClipsChildren() {
		kidClip = intersectRect(clip, inner)
	}
	if b.ScrollAxis() != tree.AxisNone && b.ClipsChildren() {
		scroll = intersectRect(scroll, inner)
	}
	if t, ok := b.Node().(*tree.Table); ok {
		if hit := frozenTableHit(t, box, kidClip, x, y); hit != nil {
			*found = hit
			return
		}
	}
	kids := b.PaintOrder()
	dw, isDrawer := b.Node().(*tree.DrawerWrapper)
	for n := len(kids) - 1; n >= 0; n-- {
		side := ""
		if isDrawer {
			side = dw.SideOf(kids[n])
		}
		if isDrawer && dw.BlocksContent() && side == "" {
			continue
		}
		kb := kids[n].Bounds()
		kx, ky := b.ChildScrollShift(kids[n])
		kb.X += kx
		kb.Y += ky
		if d, ok := b.Node().(*tree.Dismissible); ok {
			kb.X += d.OffsetX
			kb.Y += d.OffsetY
		}
		if isDrawer {
			if side != "" {
				kb.X += dw.PanelOffset(side)
			} else if dw.IsPush() {
				kb.X += dw.ContentOffset()
			}
		}
		if m, ok := b.Node().(*tree.Map); ok {
			if p, ok := kids[n].Node().(*tree.Point); ok {
				if ax, ay, ok := p.Anchor(m); ok {
					kb.X, kb.Y = ax-kb.W/2, ay-kb.H/2
				} else {
					continue
				}
			}
		}
		kc := b.ChildClip(kids[n], box, kidClip)
		kb, kc = panelHitPlace(b, box, kids[n], kb, kc, scroll, ox, oy)
		walkHitOffset(kids[n], ox, oy, kb, x, y, kc, scroll, found)
		if *found != nil {
			return
		}
	}
	if b.PointerEventsEnabled() && box.Contains(x, y) && clip.Contains(x, y) {
		*found = b.Node()
	}
}

// windowRTL reports whether the window lays its content out right to left.
func (i *interactor) windowRTL() bool {
	return i.tree != nil && i.tree.Root != nil && i.tree.Root.Direction.Get() == "rtl"
}

// rtlNode reports whether the tree a node belongs to lays out right to left.
func rtlNode(n tree.Node) bool {
	if n == nil {
		return false
	}
	tr := n.Base().TreeRef()
	return tr != nil && tr.Root != nil && tr.Root.Direction.Get() == "rtl"
}

func (i *interactor) windowW() float64 {
	if i.viewportW > 0 {
		return i.viewportW
	}
	if d, ok := i.app.driver.(*gpuDriver); ok {
		return d.windowLogicalW()
	}
	return 0
}

func (i *interactor) windowH() float64 {
	if i.viewportH > 0 {
		return i.viewportH
	}
	if d, ok := i.app.driver.(*gpuDriver); ok {
		return d.windowLogicalH()
	}
	return 0
}
