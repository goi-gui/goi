package ui

import (
	"github.com/goi-gui/goi/internal/tree"
)

// startCellEdit opens a cell's inline editor and gives it the keyboard.
func (i *interactor) startCellEdit(cell *tree.TableCell) {
	if cell == nil || !cell.Editable.Get() {
		return
	}
	if i.editingCell != nil && i.editingCell != cell {
		i.commitCellEdit(i.editingCell)
	}
	if !cell.BeginEdit() {
		return
	}
	i.editingCell = cell
	i.setKbd(cell.Base().Node())
	// The press may already have made the cell the keyboard target before it
	// became a text field, so setKbd returned early; give the editor focus.
	if i.focus != &cell.Component {
		i.setFocus(&cell.Component)
	}
	i.markDirty()
}

// commitCellEdit commits a cell's buffer, emits the table's CellEdit event when
// the value changed, and releases the editing marker.
func (i *interactor) commitCellEdit(cell *tree.TableCell) {
	if cell == nil || !cell.Editing {
		return
	}
	value, changed := cell.CommitEdit()
	if i.editingCell == cell {
		i.editingCell = nil
	}
	if changed {
		i.emitCellEdit(cell, value)
	}
	i.markDirty()
}

// cancelCellEdit discards a cell's buffer and releases the editing marker.
func (i *interactor) cancelCellEdit(cell *tree.TableCell) {
	if cell == nil || !cell.Editing {
		return
	}
	cell.CancelEdit()
	if i.editingCell == cell {
		i.editingCell = nil
	}
	i.markDirty()
}

// emitCellEdit tells a table that one of its editable cells committed a new
// value. Row and Column are display indexes, matching the rows the reader sees.
func (i *interactor) emitCellEdit(cell *tree.TableCell, value string) {
	n := cell.Base().Node()
	row, ok := n.Base().Parent().(*tree.TableRow)
	if !ok {
		return
	}
	table, ok := row.Base().Parent().(*tree.Table)
	if !ok {
		return
	}
	rowIdx := table.RowIndex(row)
	colIdx := -1
	for idx, c := range tree.CellNodes(row) {
		if c == cell {
			colIdx = idx
			break
		}
	}
	if rowIdx < 0 || colIdx < 0 {
		return
	}
	table.CellEdit.Emit(tree.CellEditEvent{Row: rowIdx, Column: colIdx, Value: value})
}

// toggleSort flips a table's sort when its header is pressed: the same column
// reverses, a new column starts ascending.
func (i *interactor) toggleSort(n tree.Node) {
	tc, ok := n.(*tree.TableColumn)
	if !ok || !tc.Sortable.Get() {
		return
	}
	p := n.Base().Parent()
	if p == nil {
		return
	}
	t, ok := p.(*tree.Table)
	if !ok {
		return
	}
	cols := t.TableColumns()
	col := -1
	for j, c := range cols {
		if c == tc {
			col = j
			break
		}
	}
	if col < 0 {
		return
	}
	asc := true
	if t.SortIndex() == col {
		asc = !t.SortAscending.Get()
	}
	t.Sort(col, asc)
	t.SortEvent.Emit(tree.SortOrder{Column: col, Key: tc.Key.Get(), Ascending: asc})
	i.markDirty()
}

// treeTableCellActivate handles a press in a TreeTable cell: a press on the
// chevron toggles the row's children, and any other press selects the row when
// the table is selectable.
func (i *interactor) treeTableCellActivate(tt *tree.TreeTable, row *tree.TableRow, cell *tree.TableCell, x, y float64) {
	if tt == nil || row == nil || cell == nil || row.Disabled.Get() {
		return
	}
	if tree.TreeCellIsFirst(cell) && row.HasTreeChildren() {
		cellRect := absoluteRect(cell)
		arrow := tt.ArrowRect(row, cellRect, i.windowRTL())
		if arrow.Contains(x, y) {
			tt.ToggleExpanded(row)
			i.markDirty()
			return
		}
	}
	if tt.SelectableMode() == tree.SelectNone {
		return
	}
	if idx := tt.RowIndex(row); idx >= 0 && tt.ToggleRow(idx) {
		tt.Select.Emit(idx)
		i.markDirty()
	}
}

// selectRow selects the row a pressed cell belongs to and reports its display
// index, which is what a reader means by "row 2" after sorting.
func (i *interactor) selectRow(n tree.Node) {
	cell := cellAt(n)
	if cell == nil {
		return
	}
	t := tableOf(cell)
	if t == nil {
		return
	}
	row, _ := cell.Base().Parent().(*tree.TableRow)
	if row == nil {
		return
	}
	idx := t.RowIndex(row)
	if idx < 0 || !t.ToggleRow(idx) {
		return
	}
	t.Select.Emit(idx)
	i.markDirty()
}

// segmentRun returns the contiguous siblings of the given kind around n. A
// sibling of another kind, such as a label, ends the run and starts a new group.
func segmentRun(n tree.Node, kind string) []tree.Node {
	p := n.Base().Parent()
	if p == nil {
		return []tree.Node{n}
	}
	kids := p.Base().Kids()
	idx := -1
	for j, k := range kids {
		if k == n.Base() {
			idx = j
			break
		}
	}
	if idx < 0 {
		return []tree.Node{n}
	}
	start, end := idx, idx
	for start > 0 && kids[start-1].Node().Kind() == kind {
		start--
	}
	for end < len(kids)-1 && kids[end+1].Node().Kind() == kind {
		end++
	}
	run := make([]tree.Node, 0, end-start+1)
	for j := start; j <= end; j++ {
		run = append(run, kids[j].Node())
	}
	return run
}
