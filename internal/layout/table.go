package layout

import (
	"github.com/goi-gui/goi/internal/tree"
)

// table column metrics, in dp.
const (
	tableCellInset = 16.0
	// cellIconLead is the room a leading cell icon takes: 18dp glyph and 8dp
	// between it and the content.
	cellIconLead = 26.0
	// tableFlexColumn is the intrinsic width one flexible column asks for when
	// the table has no declared width.
	tableFlexColumn = 140.0
)

// tableWidths resolves each column's width inside total. A percentage takes
// its share of total, a declared width is kept as written, and the rest share
// what is left, never below TableColumnMin. The remainder goes to the last
// flexible column so the row always fills the table.
func tableWidths(cols []*tree.TableColumn, total float64) []float64 {
	out := make([]float64, len(cols))
	fixed := 0.0
	var flexCols []int
	for i, c := range cols {
		if f, ok := c.PercentWidth(); ok {
			out[i] = total * f
			fixed += out[i]
			continue
		}
		if w := c.Width(); w >= 0 {
			out[i] = w
			fixed += w
			continue
		}
		flexCols = append(flexCols, i)
	}
	flex := len(flexCols)
	if flex == 0 {
		return out
	}
	share := (total - fixed) / float64(flex)
	if share < tree.TableColumnMin {
		share = tree.TableColumnMin
	}
	for _, i := range flexCols {
		out[i] = share
	}
	last := flexCols[flex-1]
	out[last] = total - fixed - share*float64(flex-1)
	if out[last] < tree.TableColumnMin {
		out[last] = tree.TableColumnMin
	}
	return out
}

// tableRowHeight is the tallest cell's intrinsic height, with an explicit row
// height or a written table rowHeight acting as a minimum. A row is no longer a
// fixed 48dp band; a taller cell grows it.
func (e *Engine) tableRowHeight(row *tree.TableRow, widths []float64, minHeight float64) float64 {
	h := minHeight
	for i, cell := range tree.CellNodes(row) {
		w := 0.0
		if i < len(widths) {
			w = widths[i]
		}
		_, ch := e.natural(cell.Base(), w, 0)
		if ch > h {
			h = ch
		}
	}
	if h < 1 {
		h = 1
	}
	return h
}

// tableRowMin is the floor a row's content height must meet: its own height
// when the design declared one, otherwise the table's rowHeight. A row taller
// than the floor still grows with its content.
func tableRowMin(t *tree.Table, row *tree.TableRow) float64 {
	if h := row.Height(); h >= 0 {
		return h
	}
	if def := t.RowHeight.Get(); def > 0 {
		return def
	}
	return 0
}

// tableNatural is the intrinsic size: the declared column widths plus a request
// per flexible column, and the header plus every row.
func (e *Engine) tableNatural(b *tree.NodeBase, availW, availH float64) (float64, float64) {
	t, ok := b.Node().(*tree.Table)
	if !ok {
		return e.containerNatural(b, availW, availH)
	}
	cols := t.TableColumns()
	rows := t.TableRows()
	fixed, flex := 0.0, 0
	for _, c := range cols {
		// A percentage needs a table width to be a percentage of; while the
		// width is still unknown, ask for the flexible default like any auto
		// column.
		if _, ok := c.PercentWidth(); ok {
			flex++
			continue
		}
		if w := c.Width(); w >= 0 {
			fixed += w
		} else {
			flex++
		}
	}
	w := fixed + float64(flex)*tableFlexColumn
	if b.Width() >= 0 {
		w = b.Width()
	}
	widths := tableWidths(cols, w)
	h := t.HeaderBand()
	if t.VirtualExtent > 0 || t.VirtualLead > 0 {
		// A windowed table only holds the visible rows; the loop knows the
		// height of the whole row area.
		h += t.VirtualExtent
	} else {
		var prev *tree.TableRow
		for _, r := range rows {
			if t.StartsGroup(r, prev) {
				h += tree.TableGroupHeaderHeight
			}
			prev = r
			h += e.tableRowHeight(r, widths, tableRowMin(t, r))
		}
	}
	return w, h
}

// tableChildren places the header columns and every row, sharing the widths
// across the table's content box.
func (e *Engine) tableChildren(b *tree.NodeBase, w, h float64) {
	t, ok := b.Node().(*tree.Table)
	if !ok {
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	left := pe.Left + be.Left
	top := pe.Top + be.Top
	cw := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)

	cols := t.TableColumns()
	widths := tableWidths(cols, cw)
	hh := t.HeaderBand()
	// Rows take the columns' full extent, so a table wider than its frame paints
	// its stripes and separators across the whole scrollable width.
	rowW := cw
	if total := tableWidthSum(widths); total > rowW {
		rowW = total
	}

	x := left
	for i, c := range cols {
		if hh <= 0 {
			c.SetBounds(tree.Rect{})
			continue
		}
		bx := x
		if e.rtl {
			bx = left + rowW - (x - left) - widths[i]
		}
		c.SetBounds(tree.Rect{X: bx, Y: top, W: widths[i], H: hh})
		x += widths[i]
	}

	y := top + hh + t.VirtualLead
	var prev *tree.TableRow
	for _, row := range t.TableRows() {
		if t.StartsGroup(row, prev) {
			y += tree.TableGroupHeaderHeight
		}
		prev = row
		rh := e.tableRowHeight(row, widths, tableRowMin(t, row))
		row.SetBounds(tree.Rect{X: left, Y: y, W: rowW, H: rh})
		// Cells are placed inside the row, so their bounds are row-relative,
		// which is what every other child in the tree uses.
		e.tableCells(row, 0, 0, rh, widths, rowW)
		y += rh
	}
}

// tableWidthSum adds the resolved column widths.
func tableWidthSum(widths []float64) float64 {
	total := 0.0
	for _, w := range widths {
		total += w
	}
	return total
}

// tableCells spreads one row's cells across the columns. A row with more cells
// than columns puts the extras past the last column's width, which is a design
// mistake the validator can still catch by looking at the file.
func (e *Engine) tableCells(row *tree.TableRow, x, y, h float64, widths []float64, rowW float64) {
	tree.EachCell(row, func(i int, cell *tree.TableCell) {
		w := 0.0
		if i < len(widths) {
			w = widths[i]
		}
		cx := x
		if e.rtl {
			cx = rowW - x - w
		}
		cell.SetBounds(tree.Rect{X: cx, Y: y, W: w, H: h})
		// A cell is a container now: its children are the visible content.
		e.children(cell.Base(), w, h)
		x += w
	})
}

// cellChildren lays a cell's children out as one run inside its content box,
// aligned by the cell's own align or its column's. A cell normally holds one
// Text; a Run of several children keeps its declaration order.
func (e *Engine) cellChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h float64) {
	cell, ok := b.Node().(*tree.TableCell)
	if !ok || len(kids) == 0 {
		return
	}
	inset := tableCellInset
	if w < inset*2 {
		inset = w / 4
	}
	lead := tree.TreeCellLead(cell)
	if cell.Icon.Get() != "" {
		lead += cellIconLead
	}
	cw := maxf(w-2*inset-lead, 0)

	sizes := make([]float64, len(kids))
	var used, flex float64
	for i, k := range kids {
		me := k.MarginEdges()
		mw, _ := e.natural(k, cw, h)
		s := mw
		if d := declaredMain(k, true); d >= 0 {
			s = d
		}
		s = clampSize(s, minSize(k, true), maxSize(k, true))
		sizes[i] = s
		used += s + me.Left + me.Right
		flex += k.Flex()
	}
	if flex > 0 && used < cw {
		delta := (cw - used) / flex
		for i, k := range kids {
			if f := k.Flex(); f > 0 {
				sizes[i] = clampSize(sizes[i]+delta*f, minSize(k, true), maxSize(k, true))
			}
		}
	}
	// Only the children move; the icon is drawn at the leading edge by paint.
	x := inset + lead
	if e.rtl {
		// The icon takes the right edge, so the run uses the rest of the cell.
		x = inset
	}
	switch cell.AlignMode() {
	case "center":
		x += (cw - used) / 2
	case "end":
		x += cw - used
	}
	for i, k := range kids {
		me := k.MarginEdges()
		_, mh := e.natural(k, cw, h)
		cs := mh
		if d := declaredCross(k, true); d >= 0 {
			cs = d
		}
		cs = clampSize(cs, minSize(k, false), maxSize(k, false))
		// One run, centred in the row's height.
		y := (h - cs) / 2
		rx := x + me.Left
		if e.rtl {
			rx = inset + cw - (rx - inset) - sizes[i]
		}
		r := tree.Rect{X: rx, Y: y + me.Top, W: sizes[i], H: cs}
		k.SetBounds(r)
		e.children(k, r.W, r.H)
		x += me.Left + sizes[i] + me.Right
	}
}

// treeTableRowMin is the floor a tree row's content height must meet.
func treeTableRowMin(t *tree.TreeTable, row *tree.TableRow) float64 {
	if h := row.Height(); h >= 0 {
		return h
	}
	if def := t.RowHeight.Get(); def > 0 {
		return def
	}
	return 0
}

// treeTableRowHeight measures a tree row's cells, narrowing the first cell by
// its indentation and arrow lead so wrapped labels reserve the right height.
func (e *Engine) treeTableRowHeight(t *tree.TreeTable, row *tree.TableRow, widths []float64) float64 {
	h := treeTableRowMin(t, row)
	tree.EachCell(row, func(i int, cell *tree.TableCell) {
		w := 0.0
		if i < len(widths) {
			w = widths[i]
		}
		if i == 0 {
			w = maxf(w-tree.TreeCellLead(cell), 0)
		}
		_, ch := e.natural(cell.Base(), w, 0)
		if ch > h {
			h = ch
		}
	})
	if h < 1 {
		h = 1
	}
	return h
}

// treeTableNatural measures a TreeTable: declared column widths plus the
// flexible request, and the header plus every visible row at its depth.
func (e *Engine) treeTableNatural(b *tree.NodeBase, availW, availH float64) (float64, float64) {
	t, ok := b.Node().(*tree.TreeTable)
	if !ok {
		return e.containerNatural(b, availW, availH)
	}
	cols := t.TreeColumns()
	fixed, flex := 0.0, 0
	for _, c := range cols {
		if _, ok := c.PercentWidth(); ok {
			flex++
			continue
		}
		if w := c.Width(); w >= 0 {
			fixed += w
		} else {
			flex++
		}
	}
	w := fixed + float64(flex)*tableFlexColumn
	if b.Width() >= 0 {
		w = b.Width()
	}
	widths := tableWidths(cols, w)
	h := t.HeaderBand()
	for _, info := range t.Rows() {
		h += e.treeTableRowHeight(t, info.Row, widths)
	}
	return w, h
}

// treeTableChildren places header columns and the visible row tree. Root rows
// sit directly under the table; child rows sit inside their parent row's
// coordinate space, so painting and hit-testing walk them naturally.
func (e *Engine) treeTableChildren(b *tree.NodeBase, w, h float64) {
	t, ok := b.Node().(*tree.TreeTable)
	if !ok {
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	left := pe.Left + be.Left
	top := pe.Top + be.Top
	cw := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	cols := t.TreeColumns()
	widths := tableWidths(cols, cw)
	hh := t.HeaderBand()
	rowW := cw
	if total := tableWidthSum(widths); total > rowW {
		rowW = total
	}
	for _, k := range t.Kids() {
		if root, ok := k.Node().(*tree.TableRow); ok {
			zeroBounds(root.Base())
		}
	}
	x := left
	for i, c := range cols {
		if hh <= 0 {
			c.SetBounds(tree.Rect{})
			continue
		}
		bx := x
		if e.rtl {
			bx = left + rowW - (x - left) - widths[i]
		}
		c.SetBounds(tree.Rect{X: bx, Y: top, W: widths[i], H: hh})
		x += widths[i]
	}
	y := top + hh
	for _, k := range t.Kids() {
		root, ok := k.Node().(*tree.TableRow)
		if !ok || !root.Visible() {
			continue
		}
		y += e.placeTreeTableRow(t, root, 0, y, rowW, widths)
	}
}

// placeTreeTableRow lays out one tree row and its visible expanded children,
// returning the total height used.
func (e *Engine) placeTreeTableRow(t *tree.TreeTable, row *tree.TableRow, rx, ry, rowW float64, widths []float64) float64 {
	rh := e.treeTableRowHeight(t, row, widths)
	row.SetBounds(tree.Rect{X: rx, Y: ry, W: rowW, H: rh})
	e.tableCells(row, 0, 0, rh, widths, rowW)
	total := rh
	if row.Expanded.Get() {
		for _, k := range row.Kids() {
			child, ok := k.Node().(*tree.TableRow)
			if !ok || !child.Visible() {
				continue
			}
			total += e.placeTreeTableRow(t, child, 0, total, rowW, widths)
		}
	}
	return total
}
