package tree

import (
	"sort"
	"strconv"
	"strings"
)

// Table defaults, in dp, following the M3 data-table metrics.
const (
	DefaultRowHeight    = 48.0
	DefaultHeaderHeight = 40.0
	// TableColumnMin is the width a flexible column never drops below.
	TableColumnMin = 80.0
)

// TableColumns returns the TableColumn children, in declaration order.
func (t *Table) TableColumns() []*TableColumn {
	var out []*TableColumn
	for _, k := range t.Kids() {
		if c, ok := k.Node().(*TableColumn); ok {
			out = append(out, c)
		}
	}
	return out
}

// HeaderBand is the header's height, or 0 when the design hides the header.
func (t *Table) HeaderBand() float64 {
	if !t.ShowHeader.Get() {
		return 0
	}
	if h := t.HeaderHeight.Get(); h > 0 {
		return h
	}
	return DefaultHeaderHeight
}

// RowsClip narrows clip to the area the rows show in: below the band when the
// header sticks, unchanged otherwise. r is the table's frame.
func (t *Table) RowsClip(r, clip Rect) Rect {
	hh := t.HeaderBand()
	if hh <= 0 || !t.StickyHeader.Get() {
		return clip
	}
	top := r.Y + hh
	if cols := t.TableColumns(); len(cols) > 0 {
		top = r.Y + cols[0].Base().Bounds().Y
	}
	out := clip
	if y := top + hh; y > out.Y {
		bottom := out.Bottom()
		out.Y = y
		if h := bottom - y; h < 0 {
			out.H = 0
		} else {
			out.H = h
		}
	}
	return out
}

// ChildClip is the clip for one child: a table's rows stop below a sticky
// header so they cannot paint or take a press through it, while the header
// columns and every other node's children keep the node's clip.
func (b *NodeBase) ChildClip(k *NodeBase, r, clip Rect) Rect {
	t, ok := b.Node().(*Table)
	if !ok || !t.StickyHeader.Get() || k.Node().Kind() == "TableColumn" {
		return clip
	}
	return t.RowsClip(r, clip)
}

// TableRows returns the row children in display order: the sort column decides
// when one is set, ties keep declaration order. Layout, paint and hit-testing
// all use this, so the row a reader sees is the row a click selects.
func (t *Table) TableRows() []*TableRow {
	rows := make([]*TableRow, 0, len(t.Kids()))
	for _, k := range t.Kids() {
		c, ok := k.Node().(*TableRow)
		if !ok || !c.Visible() {
			continue
		}
		rows = append(rows, c)
	}
	col := t.SortIndex()
	if col < 0 || len(rows) < 2 || t.Virtual {
		// A windowed table only holds part of the data; sorting the window
		// would scramble it. The app sorts the store and lets the fill rebuild
		// the window in the new order.
		return rows
	}
	numeric := false
	if cols := t.TableColumns(); col < len(cols) {
		numeric = cols[col].Numeric.Get()
	}
	asc := t.SortAscending.Get()
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := CellValue(rows[i], col), CellValue(rows[j], col)
		// Two numeric values compare as numbers whether or not the column says
		// `numeric`, so `value: 42` sorts after `value: 7`; anything else
		// compares as text, which is what a mixed column wants.
		if af, aok := numberIn(a); aok {
			if bf, bok := numberIn(b); bok {
				if asc {
					return af < bf
				}
				return af > bf
			}
		} else if numeric {
			// A numeric column with one unparsable value keeps a stable order.
			if _, bok := numberIn(b); bok {
				return false
			}
		}
		if asc {
			return strings.ToLower(a) < strings.ToLower(b)
		}
		return strings.ToLower(a) > strings.ToLower(b)
	})
	return rows
}

// SortIndex returns the column being sorted, or -1.
func (t *Table) SortIndex() int {
	i := int(t.SortColumn.Get())
	if i < 0 || i >= len(t.TableColumns()) {
		return -1
	}
	return i
}

// SortState reports the sorted column index (-1 for none) and the direction.
func (t *Table) SortState() (int, bool) {
	return t.SortIndex(), t.SortAscending.Get()
}

// Sort sorts by column index. It only reorders the rows, so no layout of the
// surrounding page changes beyond the row positions.
func (t *Table) Sort(column int, ascending bool) {
	if column < 0 || column >= len(t.TableColumns()) {
		t.SortColumn.Set(-1)
	} else {
		t.SortColumn.Set(float64(column))
	}
	t.SortAscending.Set(ascending)
	t.MarkDirty(DirtyLayout)
}

// SortBy sorts by a column key, which is what Go usually knows. It reports
// false when no column declares that key.
func (t *Table) SortBy(key string, ascending bool) bool {
	for i, c := range t.TableColumns() {
		if c.Key.Get() == key {
			t.Sort(i, ascending)
			return true
		}
	}
	return false
}

// Rows returns the rows in display order, as the shared component type.
func (t *Table) Rows() []*Component {
	rows := t.TableRows()
	out := make([]*Component, len(rows))
	for i, r := range rows {
		out[i] = &r.Component
	}
	return out
}

// RowCount returns how many rows the data has. A windowed table counts its
// whole data list, not only the built rows.
func (t *Table) RowCount() int {
	if t.Virtual {
		return t.VirtualCount
	}
	return len(t.TableRows())
}

// RowIndex is the row's display index: its data index while the table is
// windowed, otherwise its position among the built rows.
func (t *Table) RowIndex(row *TableRow) int {
	if t.Virtual {
		return row.VirtualIndex
	}
	for i, r := range t.TableRows() {
		if r == row {
			return i
		}
	}
	return -1
}

// Selection mode names, as `selectable` accepts them.
const (
	SelectNone     = "none"
	SelectSingle   = "single"
	SelectMultiple = "multiple"
)

// SelectableMode returns the table's selection mode, defaulting to none.
func (t *Table) SelectableMode() string {
	switch t.Selectable.Get() {
	case SelectSingle, SelectMultiple:
		return t.Selectable.Get()
	}
	return SelectNone
}

// SelectedIndex returns the first selected row in display order, or -1.
func (t *Table) SelectedIndex() int {
	sel := t.SelectedRows()
	if len(sel) == 0 {
		return -1
	}
	return sel[0]
}

// SelectedRows returns every selected row's display index, in display order.
// In single mode the `selectedRow` cell is the state; in multiple mode the
// rows' own `selected` flags are, so a design can seed them row by row.
func (t *Table) SelectedRows() []int {
	if t.Virtual {
		switch t.SelectableMode() {
		case SelectNone:
			return nil
		case SelectMultiple:
			out := make([]int, 0, len(t.virtualSelection))
			for i := range t.virtualSelection {
				if i >= 0 && i < t.VirtualCount {
					out = append(out, i)
				}
			}
			sort.Ints(out)
			return out
		}
		i := int(t.SelectedRow.Get())
		if i < 0 || i >= t.VirtualCount {
			return nil
		}
		return []int{i}
	}
	rows := t.TableRows()
	switch t.SelectableMode() {
	case SelectNone:
		return nil
	case SelectMultiple:
		out := make([]int, 0, len(rows))
		for i, r := range rows {
			if r.Selected.Get() {
				out = append(out, i)
			}
		}
		return out
	}
	i := int(t.SelectedRow.Get())
	if i < 0 || i >= len(rows) {
		return nil
	}
	return []int{i}
}

// SetSelectedRow selects a row by display index; -1 clears the selection.
func (t *Table) SetSelectedRow(i int) {
	if t.Virtual {
		t.selectVirtual([]int{i})
		return
	}
	if i < 0 || i >= len(t.TableRows()) {
		i = -1
	}
	t.SelectedRow.Set(float64(i))
	for n, row := range t.TableRows() {
		row.Selected.Set(n == i)
	}
	t.MarkDirty(DirtyPaint)
}

// SetSelectedRows replaces the selection with the given display indices.
// Multiple keeps them all, single keeps the last one and none clears them.
func (t *Table) SetSelectedRows(indexes ...int) {
	if t.Virtual {
		t.selectVirtual(indexes)
		return
	}
	rows := t.TableRows()
	want := make(map[int]bool, len(indexes))
	for _, i := range indexes {
		if i >= 0 && i < len(rows) {
			want[i] = true
		}
	}
	if t.SelectableMode() != SelectMultiple && len(want) > 1 {
		last := -1
		for _, i := range indexes {
			if want[i] {
				last = i
			}
		}
		clear(want)
		if last >= 0 {
			want[last] = true
		}
	}
	if t.SelectableMode() == SelectNone {
		clear(want)
	}
	t.SelectedRow.Set(-1)
	for i, row := range rows {
		row.Selected.Set(want[i])
		if want[i] {
			t.SelectedRow.Set(float64(i))
		}
	}
	t.MarkDirty(DirtyPaint)
}

// ToggleRow flips one row the way a click does, following the selectable mode:
// single holds at most one row, multiple toggles each independently, none
// ignores the press. It reports false for an out-of-range index.
func (t *Table) ToggleRow(i int) bool {
	if t.Virtual {
		return t.toggleVirtual(i)
	}
	rows := t.TableRows()
	if i < 0 || i >= len(rows) {
		return false
	}
	switch t.SelectableMode() {
	case SelectNone:
		return false
	case SelectMultiple:
		row := rows[i]
		row.Selected.Set(!row.Selected.Get())
		if row.Selected.Get() {
			t.SelectedRow.Set(float64(i))
		} else if !t.anyRowSelected() {
			t.SelectedRow.Set(-1)
		}
		t.MarkDirty(DirtyPaint)
		return true
	}
	if t.SelectedIndex() == i {
		t.SetSelectedRow(-1)
	} else {
		t.SetSelectedRow(i)
	}
	return true
}

// anyRowSelected reports whether any row carries the selection flag.
func (t *Table) anyRowSelected() bool {
	for _, row := range t.TableRows() {
		if row.Selected.Get() {
			return true
		}
	}
	return false
}

// selectVirtual replaces the selection over the data indices, then syncs the
// flags on the built rows that carry them.
func (t *Table) selectVirtual(indexes []int) {
	t.syncVirtualSelection()
	want := make(map[int]bool, len(indexes))
	for _, i := range indexes {
		if i >= 0 && i < t.VirtualCount {
			want[i] = true
		}
	}
	mode := t.SelectableMode()
	if mode != SelectMultiple && len(want) > 1 {
		last := -1
		for _, i := range indexes {
			if want[i] {
				last = i
			}
		}
		clear(want)
		if last >= 0 {
			want[last] = true
		}
	}
	if mode == SelectNone {
		clear(want)
	}
	clear(t.virtualSelection)
	t.SelectedRow.Set(-1)
	last := -1
	for i := range want {
		t.virtualSelection[i] = true
		if i > last {
			last = i
		}
	}
	if last >= 0 {
		t.SelectedRow.Set(float64(last))
	}
	for _, row := range t.TableRows() {
		row.Selected.Set(want[row.VirtualIndex])
	}
	t.MarkDirty(DirtyPaint)
}

// toggleVirtual flips one data row while the rows are windowed.
func (t *Table) toggleVirtual(i int) bool {
	if i < 0 || i >= t.VirtualCount {
		return false
	}
	switch t.SelectableMode() {
	case SelectNone:
		return false
	case SelectMultiple:
		t.syncVirtualSelection()
		on := !t.virtualSelection[i]
		if on {
			t.virtualSelection[i] = true
			t.SelectedRow.Set(float64(i))
		} else {
			delete(t.virtualSelection, i)
			if len(t.virtualSelection) == 0 {
				t.SelectedRow.Set(-1)
			}
		}
		for _, row := range t.TableRows() {
			if row.VirtualIndex == i {
				row.Selected.Set(on)
				break
			}
		}
		t.MarkDirty(DirtyPaint)
		return true
	}
	if t.SelectedIndex() == i {
		t.SetSelectedRow(-1)
	} else {
		t.SetSelectedRow(i)
	}
	return true
}

// SetCellValue sets a cell's value, the string sorting uses, and the text of its
// first Text child when it has one so the cell shows the new value. It reports
// false when either index is out of range.
func (t *Table) SetCellValue(row, column int, value string) bool {
	tr := t.rowAt(row)
	if tr == nil {
		return false
	}
	cells := CellNodes(tr)
	if column < 0 || column >= len(cells) {
		return false
	}
	cell := cells[column]
	cell.Value.Set(value)
	for _, k := range cell.Kids() {
		if txt, ok := k.Node().(*Text); ok {
			txt.Text.Set(value)
			break
		}
	}
	t.MarkDirty(DirtyLayout)
	return true
}

// CellValue returns a cell's value by display row and column index, "" when
// either is out of range.
func (t *Table) CellValue(row, column int) string {
	tr := t.rowAt(row)
	if tr == nil {
		return ""
	}
	return CellValue(tr, column)
}

// rowAt resolves a display index to a built row. A windowed table only holds
// the rows in view, so an off-window index has no node to read or write.
func (t *Table) rowAt(i int) *TableRow {
	rows := t.TableRows()
	if t.Virtual {
		for _, row := range rows {
			if row.VirtualIndex == i {
				return row
			}
		}
		return nil
	}
	if i < 0 || i >= len(rows) {
		return nil
	}
	return rows[i]
}

// CellNodes returns one row's cells in column order.
func CellNodes(row *TableRow) []*TableCell {
	var out []*TableCell
	for _, k := range row.Kids() {
		if c, ok := k.Node().(*TableCell); ok {
			out = append(out, c)
		}
	}
	return out
}

// CellValue returns the value of a row's cell at a column index, "" when the
// row has no such cell. It is what sorting reads; the cell's children are what
// a reader sees.
func CellValue(row *TableRow, column int) string {
	cells := CellNodes(row)
	if column < 0 || column >= len(cells) {
		return ""
	}
	return cells[column].Value.Get()
}

// AlignMode resolves the alignment a cell uses: its own, else its column's,
// else end for a numeric column and start otherwise.
func (c *TableCell) AlignMode() string {
	if a := c.Align.Get(); a != "" {
		return a
	}
	col := ColumnOf(c)
	if col == nil {
		return "start"
	}
	if a := col.Align.Get(); a != "" {
		return a
	}
	if col.Numeric.Get() {
		return "end"
	}
	return "start"
}

// ColumnOf returns the column that owns a cell, by the cell's position in its
// row, or nil.
func ColumnOf(cell *TableCell) *TableColumn {
	p := cell.Base().Parent()
	if p == nil {
		return nil
	}
	row, ok := p.(*TableRow)
	if !ok {
		return nil
	}
	gp := row.Base().Parent()
	if gp == nil {
		return nil
	}
	t, ok := gp.(*Table)
	if !ok {
		return nil
	}
	for i, c := range CellNodes(row) {
		if c == cell {
			if cols := t.TableColumns(); i < len(cols) {
				return cols[i]
			}
			return nil
		}
	}
	return nil
}

// RowDisabled reports whether the row holding the cell is disabled, which dims
// its content.
func (c *TableCell) RowDisabled() bool {
	p := c.Base().Parent()
	if p == nil {
		return false
	}
	row, ok := p.(*TableRow)
	return ok && row.Disabled.Get()
}

// numberIn reads the first number in s, so "12 items" sorts like 12.
func numberIn(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f, true
	}
	fields := strings.Fields(s)
	for _, f := range fields {
		trimmed := strings.Trim(f, "$€₺£¥,()%")
		if v, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return v, true
		}
	}
	return 0, false
}
