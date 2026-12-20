package ui

import (
	"github.com/goi-gui/goi/internal/tree"
)

// accessibilityAction is what a platform screen reader asks a node to do:
// focus it, click it, or replace a text field's value. It runs on the UI
// goroutine, the same one that owns the tree.
func (i *interactor) accessibilityAction(n tree.Node, action, text string) {
	if n == nil {
		return
	}
	switch action {
	case "focus":
		i.setKbd(n)
		if c := comp(n); c != nil && isTextField(c) {
			i.setFocus(c)
		}
		i.markDirty()
	case "click":
		r := absoluteRect(n)
		y := r.Y + r.H/2
		if acc, ok := n.(*tree.Accordion); ok {
			y = r.Y + acc.HeaderHeight()/2
		}
		i.setKbd(n)
		i.activate(n, comp(n), r.X+r.W/2, y)
		i.markDirty()
	case "setText":
		c := comp(n)
		if c == nil || !isTextField(c) {
			return
		}
		i.setKbd(n)
		i.setFocus(c)
		i.applyEdit(c, text, len(text))
		i.imeSync()
	}
}

// transferListAt returns the TransferList at or above a hit node, if any.
func transferListAt(n tree.Node) *tree.TransferList {
	for ; n != nil; n = n.Base().Parent() {
		if tl, ok := n.(*tree.TransferList); ok {
			return tl
		}
	}
	return nil
}

// transferPosition finds an option index in a pane's display order, or -1.
func transferPosition(items []int, index int) int {
	for i, v := range items {
		if v == index {
			return i
		}
	}
	return -1
}

// transferEnsure scrolls a pane just enough to show row pos within rows.
func transferEnsure(scroll *int, pos, rows, total int) {
	if rows < 1 {
		rows = 1
	}
	maxScroll := total - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if pos < *scroll {
		*scroll = pos
	}
	if pos >= *scroll+rows {
		*scroll = pos - rows + 1
	}
	if *scroll > maxScroll {
		*scroll = maxScroll
	}
	if *scroll < 0 {
		*scroll = 0
	}
}

// transferActivate handles a press on a pane row or one of the arrow buttons.
func (i *interactor) transferActivate(n tree.Node, tl *tree.TransferList, x, y float64) {
	if tl.ReadOnly.Get() {
		return
	}
	r := absoluteRect(n)
	lay := tree.TransferLayoutOf(r, i.windowRTL())
	if lay.MoveToTarget.Contains(x, y) {
		i.transferMove(tl, true, lay)
		return
	}
	if lay.MoveToSource.Contains(x, y) {
		i.transferMove(tl, false, lay)
		return
	}
	if lay.SourcePane.Contains(x, y) {
		tl.ActivePane = 0
		if y >= lay.SourceBody.Y && y < lay.SourceBody.Y+lay.SourceBody.H {
			row := int((y-lay.SourceBody.Y)/tree.TransferRow) + tl.SourceScroll
			items := tl.SourceIndices()
			if row >= 0 && row < len(items) {
				tl.SourceCursor = items[row]
			}
		}
		i.markDirty()
		return
	}
	if lay.TargetPane.Contains(x, y) {
		tl.ActivePane = 1
		if y >= lay.TargetBody.Y && y < lay.TargetBody.Y+lay.TargetBody.H {
			row := int((y-lay.TargetBody.Y)/tree.TransferRow) + tl.TargetScroll
			items := tl.TargetIndices()
			if row >= 0 && row < len(items) {
				tl.TargetCursor = items[row]
			}
		}
		i.markDirty()
	}
}

// transferMove moves the highlighted row across the panes, then places the
// cursors on the next row the same pane and on the moved row in the other.
func (i *interactor) transferMove(tl *tree.TransferList, fromSource bool, lay tree.TransferLayout) bool {
	if tl.Disabled.Get() || tl.ReadOnly.Get() {
		return false
	}
	rows := lay.Rows
	moved := false
	if fromSource {
		if !tl.CanMoveToTarget() {
			return false
		}
		idx := tl.SourceCursor
		pos := transferPosition(tl.SourceIndices(), idx)
		if !tl.MoveToTarget(idx) {
			return false
		}
		moved = true
		src := tl.SourceIndices()
		if len(src) == 0 {
			tl.SourceCursor, tl.SourceScroll = -1, 0
		} else {
			if pos < 0 || pos >= len(src) {
				pos = len(src) - 1
			}
			tl.SourceCursor = src[pos]
			transferEnsure(&tl.SourceScroll, pos, rows, len(src))
		}
		dst := tl.TargetIndices()
		tl.TargetCursor = idx
		if p := transferPosition(dst, idx); p >= 0 {
			transferEnsure(&tl.TargetScroll, p, rows, len(dst))
		}
	} else {
		if !tl.CanMoveToSource() {
			return false
		}
		idx := tl.TargetCursor
		pos := transferPosition(tl.TargetIndices(), idx)
		if !tl.MoveToSource(idx) {
			return false
		}
		moved = true
		dst := tl.TargetIndices()
		if len(dst) == 0 {
			tl.TargetCursor, tl.TargetScroll = -1, 0
		} else {
			if pos < 0 || pos >= len(dst) {
				pos = len(dst) - 1
			}
			tl.TargetCursor = dst[pos]
			transferEnsure(&tl.TargetScroll, pos, rows, len(dst))
		}
		src := tl.SourceIndices()
		tl.SourceCursor = idx
		if p := transferPosition(src, idx); p >= 0 {
			transferEnsure(&tl.SourceScroll, p, rows, len(src))
		}
	}
	tl.ClampScroll(rows)
	if moved {
		i.markDirty()
	}
	return moved
}

// transferKey drives a focused transfer list: Up/Down move in the active pane,
// Left/Right switch panes, Home/End jump, Enter/Space transfer the cursor row.
func (i *interactor) transferKey(n tree.Node, tl *tree.TransferList, k tree.Key) bool {
	if tl.Disabled.Get() || tl.ReadOnly.Get() {
		return false
	}
	r := absoluteRect(n)
	lay := tree.TransferLayoutOf(r, i.windowRTL())
	rows := lay.Rows
	source := tl.ActivePane == 0
	items := tl.SourceIndices()
	cursor := tl.SourceCursor
	if !source {
		items = tl.TargetIndices()
		cursor = tl.TargetCursor
	}
	switch k {
	case tree.KeyUp, tree.KeyDown, tree.KeyHome, tree.KeyEnd:
		if len(items) == 0 {
			return true
		}
		pos := transferPosition(items, cursor)
		switch k {
		case tree.KeyUp:
			if pos < 0 {
				pos = 0
			} else {
				pos--
			}
		case tree.KeyDown:
			if pos < 0 {
				pos = 0
			} else {
				pos++
			}
		case tree.KeyHome:
			pos = 0
		case tree.KeyEnd:
			pos = len(items) - 1
		}
		if pos < 0 {
			pos = 0
		}
		if pos >= len(items) {
			pos = len(items) - 1
		}
		if source {
			tl.SourceCursor = items[pos]
			transferEnsure(&tl.SourceScroll, pos, rows, len(items))
		} else {
			tl.TargetCursor = items[pos]
			transferEnsure(&tl.TargetScroll, pos, rows, len(items))
		}
		i.markDirty()
		return true
	case tree.KeyLeft, tree.KeyRight:
		toTarget := tree.KeyRight
		if i.windowRTL() {
			toTarget = tree.KeyLeft
		}
		if k == toTarget {
			tl.ActivePane = 1
			dst := tl.TargetIndices()
			if transferPosition(dst, tl.TargetCursor) < 0 && len(dst) > 0 {
				tl.TargetCursor = dst[0]
				transferEnsure(&tl.TargetScroll, 0, rows, len(dst))
			}
		} else {
			tl.ActivePane = 0
			src := tl.SourceIndices()
			if transferPosition(src, tl.SourceCursor) < 0 && len(src) > 0 {
				tl.SourceCursor = src[0]
				transferEnsure(&tl.SourceScroll, 0, rows, len(src))
			}
		}
		i.markDirty()
		return true
	case tree.KeyEnter, tree.KeySpace:
		i.transferMove(tl, source, lay)
		return true
	}
	return false
}

// selectTreeItem makes one row the selected row of its tree, clearing the
// previous one under the same TreeView.
func (i *interactor) selectTreeItem(n tree.Node, c *tree.Component) {
	root := n.Base()
	for p := root.Parent(); p != nil; p = p.Base().Parent() {
		if p.Kind() == "TreeView" {
			root = p.Base()
			break
		}
	}
	var walk func(b *tree.NodeBase)
	walk = func(b *tree.NodeBase) {
		if ti, ok := b.Node().(*tree.TreeItem); ok && b != n.Base() && ti.Selected.Get() {
			ti.Selected.Set(false)
		}
		for _, k := range b.Kids() {
			walk(k)
		}
	}
	walk(root)
	c.Selected.Set(true)
}

// paginationKey moves a focused pagination one page at a time.
func (i *interactor) paginationKey(pg *tree.Pagination, k tree.Key) bool {
	switch k {
	case tree.KeyLeft:
		pg.SetPage(pg.CurrentPage() - 1)
	case tree.KeyRight:
		pg.SetPage(pg.CurrentPage() + 1)
	case tree.KeyHome:
		pg.SetPage(0)
	case tree.KeyEnd:
		pg.SetPage(pg.PageCount() - 1)
	default:
		return false
	}
	i.markDirty()
	return true
}

// keyboardType is the on-screen keyboard a focused field asks for.
func (i *interactor) keyboardType(f *tree.Component) string {
	return keyboardTypeFor(f.Keyboard.Get(), f.Obscured(), isMultiline(f))
}
