package ui

import (
	"reflect"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
)

const treeTableFixture = `Window {
	Column {
		padding: 10
		TreeTable {
			id:         tt
			width:      420
			selectable: single
			TableColumn { label: "Name" width: 200 }
			TableColumn { label: "Kind" width: 220 }
			TableRow {
				id:       root
				expanded: true
				TableCell { id: rootCell value: "Root" Text { text: "Root" } }
				TableCell { value: "Folder" Text { text: "Folder" } }
				TableRow {
					id: child
					TableCell { id: childCell value: "Child" Text { text: "Child" } }
					TableCell { value: "File" Text { text: "File" } }
				}
			}
			TableRow {
				id: other
				TableCell { id: otherCell value: "Other" Text { text: "Other" } }
				TableCell { value: "File" Text { text: "File" } }
			}
		}
	}
}`

func TestTreeTableClickExpandAndSelect(t *testing.T) {
	_, win, in := inputFixture(t, treeTableFixture, 480, 400)
	tt := MustByID[*TreeTable](win, "tt")
	root := MustByID[*TableRow](win, "root")
	child := MustByID[*TableRow](win, "child")
	rootCell := MustByID[*TableCell](win, "rootCell")
	childCell := MustByID[*TableCell](win, "childCell")
	otherCell := MustByID[*TableCell](win, "otherCell")

	var picked []int
	tt.OnSelect(func(i int) { picked = append(picked, i) })
	relayout := func() { layout.New(textMeasurer{}).Layout(win.tree.Root, 480, 400) }

	// The chevron toggles the branch without selecting the row.
	arrow := tt.ArrowRect(root, absoluteRect(rootCell), false)
	clickAt(in, arrow.X+arrow.W/2, arrow.Y+arrow.H/2)
	if root.Expanded.Get() {
		t.Fatal("arrow click did not collapse root")
	}
	if len(picked) != 0 {
		t.Fatalf("arrow click emitted selection %v", picked)
	}
	relayout()
	if child.Base().Bounds().W != 0 {
		t.Fatal("collapsed child row still has width")
	}

	// Clicking the row text selects it.
	box := absoluteRect(rootCell)
	clickAt(in, box.X+120, box.Y+box.H/2)
	if tt.SelectedIndex() != 0 || !reflect.DeepEqual(picked, []int{0}) {
		t.Fatalf("root selection = %d / %v, want 0 / [0]", tt.SelectedIndex(), picked)
	}

	// Expand again, select the child, then collapse/expand and check that the
	// child stays the selected row rather than a neighbour taking its index.
	clickAt(in, arrow.X+arrow.W/2, arrow.Y+arrow.H/2)
	relayout()
	cb := absoluteRect(childCell)
	clickAt(in, cb.X+120, cb.Y+cb.H/2)
	if tt.SelectedIndex() != 1 || !reflect.DeepEqual(picked, []int{0, 1}) {
		t.Fatalf("child selection = %d / %v, want 1 / [0 1]", tt.SelectedIndex(), picked)
	}
	clickAt(in, arrow.X+arrow.W/2, arrow.Y+arrow.H/2)
	relayout()
	if tt.SelectedIndex() != -1 {
		t.Fatalf("hidden child still selected at index %d", tt.SelectedIndex())
	}
	clickAt(in, arrow.X+arrow.W/2, arrow.Y+arrow.H/2)
	relayout()
	if tt.SelectedIndex() != 1 {
		t.Fatalf("selection after re-expand = %d, want 1", tt.SelectedIndex())
	}

	// Clicking the other row selects it and clears the previous flag.
	ob := absoluteRect(otherCell)
	clickAt(in, ob.X+120, ob.Y+ob.H/2)
	if tt.SelectedIndex() != 2 || !reflect.DeepEqual(picked, []int{0, 1, 2}) {
		t.Fatalf("other selection = %d / %v, want 2 / [0 1 2]", tt.SelectedIndex(), picked)
	}
	if child.Selected.Get() {
		t.Fatal("previous row flag was not cleared")
	}
}
