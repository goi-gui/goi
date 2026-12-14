package tree

import (
	"reflect"
	"testing"
)

func TestTreeTableRowsAndSelection(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		TreeTable {
			id:         tt
			selectable: single
			TableColumn { label: "Name" width: 200 }
			TableColumn { label: "Kind" }
			TableRow {
				id:       root
				expanded: true
				TableCell { id: rootCell value: "Root" }
				TableCell { id: rootKind value: "Folder" }
				TableRow {
					id: child
					TableCell { value: "Child" }
					TableCell { value: "File" }
				}
			}
			TableRow {
				id: other
				TableCell { value: "Other" }
				TableCell { value: "File" }
				TableRow {
					id: hidden
					TableCell { value: "Hidden" }
					TableCell { value: "File" }
				}
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	get := func(id string) Node {
		n, ok := tr.ByID(id)
		if !ok {
			t.Fatalf("missing %s", id)
		}
		return n
	}
	tt := get("tt").(*TreeTable)
	root := get("root").(*TableRow)
	child := get("child").(*TableRow)
	other := get("other").(*TableRow)
	rootCell := get("rootCell").(*TableCell)

	rows := tt.Rows()
	if len(rows) != 3 || rows[0].Row != root || rows[0].Depth != 0 ||
		rows[1].Row != child || rows[1].Depth != 1 ||
		rows[2].Row != other || rows[2].Depth != 0 {
		t.Fatalf("visible rows = %+v", rows)
	}
	if got := TreeCellLead(rootCell); got != TreeArrow {
		t.Fatalf("root cell lead = %v, want %v", got, TreeArrow)
	}
	childCell := CellNodes(child)[0]
	if got := TreeCellLead(childCell); got != TreeIndent+TreeArrow {
		t.Fatalf("child cell lead = %v, want %v", got, TreeIndent+TreeArrow)
	}
	if got := TreeCellLead(CellNodes(root)[1]); got != 0 {
		t.Fatalf("second cell lead = %v, want 0", got)
	}
	box := Rect{X: 0, Y: 0, W: 200, H: 48}
	if got := tt.ArrowRect(root, box, false); got.X != TreeCellInset || got.W != TreeArrow {
		t.Fatalf("LTR root arrow = %+v", got)
	}
	if got := tt.ArrowRect(child, box, true); got.X != 200-TreeCellInset-TreeIndent-TreeArrow {
		t.Fatalf("RTL child arrow = %+v", got)
	}

	var toggled []bool
	tt.OnToggle(func(v bool) { toggled = append(toggled, v) })
	if !tt.ToggleExpanded(other) {
		t.Fatal("collapsed parent did not expand")
	}
	if got := len(tt.Rows()); got != 4 {
		t.Fatalf("rows after expanding other = %d, want 4", got)
	}
	if !reflect.DeepEqual(toggled, []bool{true}) {
		t.Fatalf("toggle events = %v", toggled)
	}

	tt.SetSelectedRow(1)
	if got := tt.SelectedIndex(); got != 1 {
		t.Fatalf("selected = %d, want 1", got)
	}
	if !child.Selected.Get() || root.Selected.Get() {
		t.Fatal("row selection flags not updated")
	}
	// Collapsing the branch hides the selected child; expanding restores it
	// to the same row instead of moving the selection to a neighbour.
	tt.ToggleExpanded(root)
	if got := tt.SelectedIndex(); got != -1 {
		t.Fatalf("hidden selection = %d, want -1", got)
	}
	tt.ToggleExpanded(root)
	if got := tt.SelectedIndex(); got != 1 {
		t.Fatalf("selection after re-expanding = %d, want 1", got)
	}

	tt.Selectable.Set(SelectMultiple)
	tt.SetSelectedRows()
	if !tt.ToggleRow(0) || !tt.ToggleRow(2) {
		t.Fatal("multiple toggle refused")
	}
	if got := tt.SelectedRows(); !reflect.DeepEqual(got, []int{0, 2}) {
		t.Fatalf("multiple selected = %v, want [0 2]", got)
	}
}
