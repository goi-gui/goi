package paint

import (
	"fmt"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func virtualTree(t *testing.T, n int) *tree.Tree {
	t.Helper()
	tr, diag := tree.BuildSource([]byte(`store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		for _, item := range store.Test.items {
			Text { key: item text: item height: 40 }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	items := make([]string, n)
	for i := range items {
		items[i] = fmt.Sprintf("row %d", i)
	}
	tr.SetStoreData("Test", "items", items)
	return tr
}

// TestVirtualListPaintsTheWindow guards the whole promise end to end: a long
// list paints the rows the frame shows, and scrolling changes which rows those
// are without painting the whole list.
func TestVirtualListPaintsTheWindow(t *testing.T) {
	tr := virtualTree(t, 5000)
	layout.New(nil).Layout(tr.Root, 300, 600)
	l := &List{}
	l.Build(tr, 300, 600)
	if len(l.Ops) > 40 {
		t.Fatalf("%d ops for a 5000-row list", len(l.Ops))
	}
	if !hasText(l, "row 0") {
		t.Fatal("the first row did not paint")
	}
	if hasText(l, "row 1000") {
		t.Fatal("a row far below the viewport painted")
	}

	page, _ := tr.ByID("page")
	page.Base().SetScrollOffsetFor(tree.AxisY, 20000)
	layout.New(nil).Layout(tr.Root, 300, 600)
	l = &List{}
	l.Build(tr, 300, 600)
	if !hasText(l, "row 500") {
		t.Fatal("the row at the scroll offset did not paint")
	}
	if hasText(l, "row 0") {
		t.Fatal("a row scrolled far above painted")
	}
}

func hasText(l *List, s string) bool {
	for _, op := range l.Ops {
		if op.Kind == Text && op.Text == s {
			return true
		}
	}
	return false
}

// TestVirtualTableSelectionUsesDataIndex: a windowed table's stripes and
// selected band follow the row's data index, not its slot in the window.
func TestVirtualTableSelectionUsesDataIndex(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`store Test { items []string }
Window {
	Table {
		id:             grid
		scroll:         true
		virtual:        auto
		height:         300
		width:          400
		selectable:     single
		selectedRow:    251
		selectionColor: #ff0000ff
		TableColumn { columnKey: "name" label: "Name" width: 100% }
		for _, item := range store.Test.items {
			TableRow {
				key:    item
				height: 40
				TableCell { value: item }
			}
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	items := make([]string, 500)
	for i := range items {
		items[i] = fmt.Sprintf("row %d", i)
	}
	tr.SetStoreData("Test", "items", items)
	layout.New(nil).Layout(tr.Root, 400, 500)
	grid, _ := tr.ByID("grid")
	grid.Base().SetScrollOffsetFor(tree.AxisY, 10000)
	layout.New(nil).Layout(tr.Root, 400, 500)
	l := &List{}
	l.Build(tr, 400, 500)
	for _, op := range l.Ops {
		if op.Kind == Fill && op.Color == 0xff0000ff {
			if op.Rect[1] != 80 {
				t.Fatalf("selected band y = %v, want 80 (row 251 at the 10000 offset)", op.Rect[1])
			}
			break
		}
	}
	tab := grid.(*tree.Table)
	if got := tab.SelectedRows(); len(got) != 1 || got[0] != 251 {
		t.Fatalf("selected rows = %v, want [251]", got)
	}
	// Leave the window and come back: the data-index selection must survive.
	grid.Base().SetScrollOffsetFor(tree.AxisY, 0)
	layout.New(nil).Layout(tr.Root, 400, 500)
	grid.Base().SetScrollOffsetFor(tree.AxisY, 10000)
	layout.New(nil).Layout(tr.Root, 400, 500)
	if got := tab.SelectedRows(); len(got) != 1 || got[0] != 251 {
		t.Fatalf("selection after scrolling = %v, want [251]", got)
	}
	if !tab.ToggleRow(251) {
		t.Fatal("ToggleRow(251) failed")
	}
	if got := tab.SelectedRows(); len(got) != 0 {
		t.Fatalf("selection after toggling = %v, want none", got)
	}
}
