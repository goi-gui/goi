package tree

// Tree table geometry, in dp. Each depth indents its first cell by TreeIndent;
// TreeArrow is the room every first cell reserves for the expand/collapse
// chevron, including leaves, so labels line up within one depth.
const (
	TreeArrow     = 24.0
	TreeCellInset = 16.0
)

// TreeTableRow is one visible row in a TreeTable's flattened display order.
type TreeTableRow struct {
	Row   *TableRow
	Depth int
	Index int
}

// TreeTable is a hierarchical data grid. TableColumn children declare the
// columns; root TableRow children hold TableCells and may nest further TableRow
// children. A parent row draws a chevron in its first cell and hides its child
// rows while `expanded` is false. Clicks select rows like Table when selectable
// is single or multiple, and emit Select with the visible row index.
type TreeTable struct {
	Component
	Striped      Prop[bool]
	ShowHeader   Prop[bool]
	StickyHeader Prop[bool]
	RowHeight    Prop[float64]
	HeaderHeight Prop[float64]
	Selectable   Prop[string]
	SelectedRow  Prop[float64]
}

// Kind implements Node.
func (*TreeTable) Kind() string { return "TreeTable" }

func (t *TreeTable) namedProps() []NamedProp {
	return append(t.propsExcept("TreeTable",
		"striped", "showHeader", "stickyHeader", "rowHeight", "headerHeight",
		"selectable", "selectedRow"),
		BoolProp(&t.NodeBase, "striped", DirtyPaint, &t.Striped),
		BoolProp(&t.NodeBase, "showHeader", DirtyLayout, &t.ShowHeader),
		BoolProp(&t.NodeBase, "stickyHeader", DirtyLayout, &t.StickyHeader),
		NumberProp(&t.NodeBase, "rowHeight", DirtyLayout, &t.RowHeight),
		NumberProp(&t.NodeBase, "headerHeight", DirtyLayout, &t.HeaderHeight),
		EnumProp(&t.NodeBase, "selectable", DirtyPaint, &t.Selectable, TableSelectableValues),
		NumberProp(&t.NodeBase, "selectedRow", DirtyPaint, &t.SelectedRow),
	)
}

// TreeColumns returns the TableColumn children, in declaration order.
func (t *TreeTable) TreeColumns() []*TableColumn {
	if t == nil {
		return nil
	}
	var out []*TableColumn
	for _, k := range t.Kids() {
		if c, ok := k.Node().(*TableColumn); ok {
			out = append(out, c)
		}
	}
	return out
}

// TreeRoots returns the top-level TableRow children, in declaration order.
func (t *TreeTable) TreeRoots() []*TableRow {
	if t == nil {
		return nil
	}
	var out []*TableRow
	for _, k := range t.Kids() {
		if r, ok := k.Node().(*TableRow); ok {
			out = append(out, r)
		}
	}
	return out
}

// TreeChildRows returns a row's direct TableRow children.
func (r *TableRow) TreeChildRows() []*TableRow {
	if r == nil {
		return nil
	}
	var out []*TableRow
	for _, k := range r.Kids() {
		if c, ok := k.Node().(*TableRow); ok {
			out = append(out, c)
		}
	}
	return out
}

// HasTreeChildren reports whether a row has at least one visible child row.
func (r *TableRow) HasTreeChildren() bool {
	if r == nil {
		return false
	}
	for _, k := range r.Kids() {
		if c, ok := k.Node().(*TableRow); ok && c.Visible() {
			return true
		}
	}
	return false
}

// Rows returns the visible rows in display order: each visible parent followed
// by its children when expanded, depth-first.
func (t *TreeTable) Rows() []TreeTableRow {
	if t == nil {
		return nil
	}
	var out []TreeTableRow
	for _, k := range t.Kids() {
		if root, ok := k.Node().(*TableRow); ok {
			out = appendTreeRows(out, root, 0)
		}
	}
	return out
}

func appendTreeRows(out []TreeTableRow, row *TableRow, depth int) []TreeTableRow {
	if !row.Visible() {
		return out
	}
	out = append(out, TreeTableRow{Row: row, Depth: depth, Index: len(out)})
	if !row.Expanded.Get() {
		return out
	}
	for _, k := range row.Kids() {
		if child, ok := k.Node().(*TableRow); ok {
			out = appendTreeRows(out, child, depth+1)
		}
	}
	return out
}

// TreeTableOfRow returns the TreeTable that owns row, or nil.
func TreeTableOfRow(row *TableRow) *TreeTable {
	for row != nil {
		p := row.Base().Parent()
		if p == nil {
			return nil
		}
		switch n := p.(type) {
		case *TreeTable:
			return n
		case *TableRow:
			row = n
		default:
			return nil
		}
	}
	return nil
}

// TreeTableOfCell returns the owning TreeTable and row of a cell, or nil.
func TreeTableOfCell(cell *TableCell) (*TreeTable, *TableRow) {
	if cell == nil {
		return nil, nil
	}
	p := cell.Base().Parent()
	row, ok := p.(*TableRow)
	if !ok {
		return nil, nil
	}
	return TreeTableOfRow(row), row
}

// RowDepth returns how many parent rows sit above row (root rows are depth 0).
func (t *TreeTable) RowDepth(row *TableRow) int {
	depth := 0
	for row != nil {
		p := row.Base().Parent()
		if p == nil {
			return depth
		}
		switch n := p.(type) {
		case *TreeTable:
			return depth
		case *TableRow:
			depth++
			row = n
		default:
			return depth
		}
	}
	return depth
}

// RowIndex returns row's visible display index, or -1 when it is hidden.
func (t *TreeTable) RowIndex(row *TableRow) int {
	if t == nil || row == nil {
		return -1
	}
	for _, info := range t.Rows() {
		if info.Row == row {
			return info.Index
		}
	}
	return -1
}

// TreeCellIsFirst reports whether cell is the first cell of its row.
func TreeCellIsFirst(cell *TableCell) bool {
	if cell == nil {
		return false
	}
	p := cell.Base().Parent()
	row, ok := p.(*TableRow)
	if !ok {
		return false
	}
	for _, k := range row.Kids() {
		if c, ok := k.Node().(*TableCell); ok {
			return c == cell
		}
	}
	return false
}

// TreeCellLead is the extra leading space the first cell of a TreeTable row
// reserves for indentation and the chevron. Other cells return 0.
func TreeCellLead(cell *TableCell) float64 {
	if !TreeCellIsFirst(cell) {
		return 0
	}
	tt, row := TreeTableOfCell(cell)
	if tt == nil {
		return 0
	}
	return float64(tt.RowDepth(row))*TreeIndent + TreeArrow
}

// ArrowRect returns the chevron box inside cellRect for row, mirrored in RTL.
func (t *TreeTable) ArrowRect(row *TableRow, cellRect Rect, rtl bool) Rect {
	depth := t.RowDepth(row)
	inset := TreeCellInset
	if cellRect.W < inset*2 {
		inset = cellRect.W / 4
	}
	x := cellRect.X + inset + float64(depth)*TreeIndent
	if rtl {
		x = cellRect.Right() - inset - float64(depth)*TreeIndent - TreeArrow
	}
	y := cellRect.Y + (cellRect.H-TreeArrow)/2
	return Rect{X: x, Y: y, W: TreeArrow, H: TreeArrow}
}

// HeaderBand is the header's height, or 0 when the design hides the header.
func (t *TreeTable) HeaderBand() float64 {
	if !t.ShowHeader.Get() {
		return 0
	}
	if h := t.HeaderHeight.Get(); h > 0 {
		return h
	}
	return DefaultHeaderHeight
}

// RowsClip narrows clip to the area rows show in below a sticky header.
func (t *TreeTable) RowsClip(r, clip Rect) Rect {
	hh := t.HeaderBand()
	if hh <= 0 || !t.StickyHeader.Get() {
		return clip
	}
	top := r.Y + hh
	if cols := t.TreeColumns(); len(cols) > 0 {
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

// SelectableMode returns the table's selection mode, defaulting to none.
func (t *TreeTable) SelectableMode() string {
	switch t.Selectable.Get() {
	case SelectSingle, SelectMultiple:
		return t.Selectable.Get()
	}
	return SelectNone
}

// allRows returns every declared row below t, including hidden and collapsed
// descendants, in display order.
func (t *TreeTable) allRows() []*TableRow {
	var out []*TableRow
	for _, k := range t.Kids() {
		if root, ok := k.Node().(*TableRow); ok {
			out = appendAllRows(out, root)
		}
	}
	return out
}

func appendAllRows(out []*TableRow, row *TableRow) []*TableRow {
	out = append(out, row)
	for _, k := range row.Kids() {
		if child, ok := k.Node().(*TableRow); ok {
			out = appendAllRows(out, child)
		}
	}
	return out
}

// SelectedRows returns every selected visible row's display index.
func (t *TreeTable) SelectedRows() []int {
	if t == nil {
		return nil
	}
	rows := t.Rows()
	switch t.SelectableMode() {
	case SelectNone:
		return nil
	case SelectMultiple:
		out := make([]int, 0, len(rows))
		for i, info := range rows {
			if info.Row.Selected.Get() {
				out = append(out, i)
			}
		}
		return out
	default:
		// A click stores the selection on the row's own flag so collapsing and
		// expanding rows above it does not move the selection to a neighbour.
		anyFlag := false
		for _, row := range t.allRows() {
			if row.Selected.Get() {
				anyFlag = true
				break
			}
		}
		for i, info := range rows {
			if info.Row.Selected.Get() {
				return []int{i}
			}
		}
		if anyFlag {
			return nil
		}
		i := int(t.SelectedRow.Get())
		if i < 0 || i >= len(rows) {
			return nil
		}
		return []int{i}
	}
}

// SelectedIndex returns the first selected row, or -1.
func (t *TreeTable) SelectedIndex() int {
	sel := t.SelectedRows()
	if len(sel) == 0 {
		return -1
	}
	return sel[0]
}

// SetSelectedRow selects a visible row by display index; -1 clears it.
func (t *TreeTable) SetSelectedRow(i int) {
	if t == nil {
		return
	}
	rows := t.Rows()
	if i < 0 || i >= len(rows) {
		i = -1
	}
	sel := -1
	if i >= 0 && i < len(rows) {
		sel = i
	}
	t.SelectedRow.Set(float64(sel))
	picked := (*TableRow)(nil)
	if sel >= 0 {
		picked = rows[sel].Row
	}
	for _, row := range t.allRows() {
		row.Selected.Set(row == picked)
	}
	t.MarkDirty(DirtyPaint)
}

// SetSelectedRows replaces the selection with the given visible display
// indexes. Multiple keeps them all, single keeps the last, none clears them.
func (t *TreeTable) SetSelectedRows(indexes ...int) {
	if t == nil {
		return
	}
	rows := t.Rows()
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
	picked := make(map[*TableRow]bool, len(want))
	for i, info := range rows {
		if want[i] {
			picked[info.Row] = true
			t.SelectedRow.Set(float64(i))
		}
	}
	for _, row := range t.allRows() {
		row.Selected.Set(picked[row])
	}
	t.MarkDirty(DirtyPaint)
}

// ToggleRow flips one visible row the way a click does.
func (t *TreeTable) ToggleRow(i int) bool {
	if t == nil {
		return false
	}
	rows := t.Rows()
	if i < 0 || i >= len(rows) {
		return false
	}
	switch t.SelectableMode() {
	case SelectNone:
		return false
	case SelectMultiple:
		row := rows[i].Row
		row.Selected.Set(!row.Selected.Get())
		if row.Selected.Get() {
			t.SelectedRow.Set(float64(i))
		} else {
			if len(t.SelectedRows()) == 0 {
				t.SelectedRow.Set(-1)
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

// ToggleExpanded flips a parent row's expansion, emits Toggle with the new
// state and marks the table for layout so child rows appear or disappear.
func (t *TreeTable) ToggleExpanded(row *TableRow) bool {
	if t == nil || row == nil || !row.HasTreeChildren() {
		return false
	}
	expanded := !row.Expanded.Get()
	row.Expanded.Set(expanded)
	t.Toggle.Emit(expanded)
	t.MarkDirty(DirtyLayout)
	return true
}

func newTreeTable() *TreeTable {
	return &TreeTable{
		Component:    newComponent(),
		Striped:      newProp(nil, "striped", DirtyPaint, false),
		ShowHeader:   newProp(nil, "showHeader", DirtyLayout, true),
		StickyHeader: newProp(nil, "stickyHeader", DirtyLayout, false),
		RowHeight:    newProp(nil, "rowHeight", DirtyLayout, DefaultRowHeight),
		HeaderHeight: newProp(nil, "headerHeight", DirtyLayout, DefaultHeaderHeight),
		Selectable:   newProp(nil, "selectable", DirtyPaint, SelectNone),
		SelectedRow:  newProp(nil, "selectedRow", DirtyPaint, -1.0),
	}
}
