package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestTreeTableLayout(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Column {
			padding: 10
			TreeTable {
				id:          files
				width:       420
				showHeader:  true
				selectable:  single
				TableColumn { label: "Name" width: 200 }
				TableColumn { label: "Kind" width: 120 }
				TableColumn { label: "Size" }
				TableRow {
					id:       root
					expanded: true
					TableCell { value: "Root" Text { text: "Root" } }
					TableCell { value: "Folder" Text { text: "Folder" } }
					TableCell { value: "" Text { text: "" } }
					TableRow {
						id: child
						TableCell { value: "Child" Text { text: "Child" } }
						TableCell { value: "File" Text { text: "File" } }
						TableCell { value: "1 KB" Text { text: "1 KB" } }
					}
				}
				TableRow {
					id:       other
					expanded: false
					TableCell { value: "Other" Text { text: "Other" } }
					TableCell { value: "File" Text { text: "File" } }
					TableCell { value: "2 KB" Text { text: "2 KB" } }
					TableRow {
						id: hidden
						TableCell { value: "Hidden" Text { text: "Hidden" } }
						TableCell { value: "File" Text { text: "File" } }
						TableCell { value: "3 KB" Text { text: "3 KB" } }
					}
				}
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	eng := layout.New(nil)
	eng.Layout(tr.Root, 500, 500)
	get := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	root, child, other, hidden := get("root"), get("child"), get("other"), get("hidden")
	if root.X != 0 || root.Y != 40 || root.W != 420 || root.H != 48 {
		t.Fatalf("root = %+v, want 0,40 420x48", root)
	}
	if child.X != 0 || child.Y != 48 || child.H != 48 {
		t.Fatalf("child relative to root = %+v, want 0,48 H48", child)
	}
	if other.Y != 136 || other.H != 48 {
		t.Fatalf("other = %+v, want Y=136 H=48", other)
	}
	if hidden.W != 0 || hidden.H != 0 {
		t.Fatalf("collapsed child has bounds %+v", hidden)
	}

	// Collapsing root pulls other up and clears the child's bounds.
	n, _ := tr.ByID("root")
	row := n.(*tree.TableRow)
	row.Expanded.Set(false)
	eng.Layout(tr.Root, 500, 500)
	if got := get("child"); got.W != 0 || got.H != 0 {
		t.Fatalf("collapsed child bounds = %+v", got)
	}
	if got := get("other"); got.Y != 88 {
		t.Fatalf("other after collapse Y = %v, want 88", got.Y)
	}
}
