package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// treeRelOrigin returns n's top-left relative to the ancestor root, summing
// the bounds of every node between them.
func treeRelOrigin(root, n *tree.NodeBase) (x, y float64) {
	for cur := n; cur != nil && cur != root; cur = cur.Parent().Base() {
		b := cur.Bounds()
		x += b.X
		y += b.Y
	}
	return x, y
}

// paintTreeTable draws the table surface, header band, stripes, selected
// rows, separators and expand/collapse chevrons; the header columns, cells and
// their children paint on top in the normal walk.
func (l *List) paintTreeTable(c *tree.Component, r tree.Rect, clip tree.Rect) {
	tt, ok := c.Node().(*tree.TreeTable)
	if !ok {
		return
	}
	col := l.Theme.Colors
	rad := tt.Base().Radius()
	v := variant(&tt.Component, "outlined")
	view := tt.Base().ScrollViewport(r)
	tableClip := intersect(clip, view)

	box := r
	band := func(b tree.Rect, color uint32, c tree.Rect) {
		if color == 0 {
			return
		}
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect, Rect: rectArr(b), Color: color,
			Clip: clipArr(c), ClipRadius: float32(rad), ClipBox: rectArr(box),
		})
	}
	switch v {
	case "plain":
	case "filled":
		band(r, col.SurfaceContainerLow, tableClip)
	default:
		band(r, col.Surface, tableClip)
	}

	rows := tt.Rows()
	var cols []*tree.TableColumn
	for _, k := range tt.Base().Kids() {
		if c, ok := k.Node().(*tree.TableColumn); ok {
			cols = append(cols, c)
		}
	}
	hh := tt.HeaderBand()
	sticky := hh > 0 && tt.StickyHeader.Get()
	ox, oy := tt.Base().ScrollShift()
	headerY := r.Y + hh
	if len(cols) > 0 {
		headerY = r.Y + cols[0].Base().Bounds().Y
	}
	if !sticky {
		headerY += oy
	}
	rowsClip := tableClip
	if sticky {
		rowsClip = tt.RowsClip(r, tableClip)
	}
	if hh > 0 {
		band(tree.Rect{X: r.X, Y: headerY, W: r.W, H: hh}, withAlpha(col.OnSurface, 0.04), tableClip)
		l.hLine(r.X, headerY+hh, r.W, col.OutlineVariant, tableClip)
	}

	mode := tt.SelectableMode()
	anyFlag := false
	if mode == tree.SelectSingle {
		for _, info := range rows {
			if info.Row.Selected.Get() {
				anyFlag = true
				break
			}
		}
	}
	selIdx := -1
	if mode == tree.SelectSingle && !anyFlag {
		selIdx = int(tt.SelectedRow.Get())
	}
	isSelected := func(i int, info tree.TreeTableRow) bool {
		switch mode {
		case tree.SelectMultiple:
			return info.Row.Selected.Get()
		case tree.SelectSingle:
			if anyFlag {
				return info.Row.Selected.Get()
			}
			return i == selIdx
		}
		return false
	}
	for i, info := range rows {
		row := info.Row.Base()
		rx, ry := treeRelOrigin(tt.Base(), row)
		rowX := r.X + rx + ox
		rowY := r.Y + ry + oy
		rw := row.Bounds().W
		rh := row.Bounds().H
		selRow := isSelected(i, info)
		if selRow {
			band(tree.Rect{X: rowX, Y: rowY, W: rw, H: rh}, col.SecondaryContainer, rowsClip)
		} else if tt.Striped.Get() && i%2 == 1 {
			band(tree.Rect{X: rowX, Y: rowY, W: rw, H: rh}, withAlpha(col.OnSurface, 0.03), rowsClip)
		}
		if i > 0 {
			l.hLine(rowX, rowY, rw, withAlpha(col.OutlineVariant, 0.6), rowsClip)
		}
		if !info.Row.HasTreeChildren() {
			continue
		}
		var first *tree.TableCell
		for _, k := range info.Row.Kids() {
			if c, ok := k.Node().(*tree.TableCell); ok {
				first = c
				break
			}
		}
		if first == nil {
			continue
		}
		cx, cy := treeRelOrigin(tt.Base(), first.Base())
		cellRect := tree.Rect{
			X: r.X + cx + ox,
			Y: r.Y + cy + oy,
			W: first.Base().Bounds().W,
			H: first.Base().Bounds().H,
		}
		arrowBox := tt.ArrowRect(info.Row, cellRect, l.RTL)
		arrow := "chevron_right"
		if info.Row.Expanded.Get() {
			arrow = "expand_more"
		} else if l.RTL {
			arrow = "chevron_left"
		}
		fg := col.OnSurfaceVariant
		if selRow {
			fg = col.OnSecondaryContainer
		}
		if info.Row.Disabled.Get() {
			fg = withAlpha(fg, m3.DisabledOpacity)
		}
		l.iconIn(arrow, 20, fg, arrowBox.X+arrowBox.W/2, arrowBox.Y+arrowBox.H/2, rowsClip)
	}

	if v != "plain" {
		l.treeTableDividers(tt, rows, r, headerY, ox, oy, tableClip)
		l.fillRect(r, 0, rad, col.OutlineVariant, 1, clip)
	}
}

// treeTableDividers draws the rules between columns from the header top to
// the last visible row's bottom.
func (l *List) treeTableDividers(tt *tree.TreeTable, rows []tree.TreeTableRow, r tree.Rect, headerY, ox, oy float64, clip tree.Rect) {
	if len(rows) == 0 {
		return
	}
	last := rows[len(rows)-1].Row
	_, lastY := treeRelOrigin(tt.Base(), last.Base())
	rowBottom := r.Y + lastY + last.Base().Bounds().H + oy
	color := withAlpha(l.Theme.Colors.OutlineVariant, 0.6)
	tree.EachCell(rows[0].Row, func(i int, cellNode *tree.TableCell) {
		if i == 0 {
			return
		}
		cell := cellNode.Base()
		cx, _ := treeRelOrigin(tt.Base(), cell)
		x := r.X + cx + ox
		if l.RTL {
			x += cell.Bounds().W
		}
		l.vLine(x, headerY, rowBottom-headerY, color, clip)
	})
}
