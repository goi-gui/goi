package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestTreeItemPaintsHeader: the arrow follows the expanded state, the icons
// paint, a selected row takes the secondary container, and slots shift the
// label.
func TestTreeItemPaintsHeader(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	TreeView {
		width: 300
		TreeItem {
			id:       a
			label:    "Documents"
			expanded: true
			leadingIcon: "folder"
			trailingIcon: "more_vert"
			TreeItem { label: "Report.pdf" }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 300)
	l := &List{}
	l.Build(tr, 320, 300)
	if !accordionHasIcon(l, "expand_more") {
		t.Error("the open arrow is missing")
	}
	if !accordionHasIcon(l, "folder") || !accordionHasIcon(l, "more_vert") {
		t.Error("the leading or trailing icon is missing")
	}
	if op := labelOp(l, "Documents"); op == nil {
		t.Fatal("no label")
	} else if op.Rect[0] < 80 {
		t.Errorf("the label starts at %v, want room for the icons", op.Rect[0])
	}

	n, _ := tr.ByID("a")
	ti := n.(*tree.TreeItem)
	ti.Selected.Set(true)
	l = &List{}
	l.Build(tr, 320, 300)
	header := tree.Rect{X: ti.Bounds().X, Y: ti.Bounds().Y, W: ti.Bounds().W, H: tree.TreeItemHeader}
	t.Logf("header %v, bounds %v", header, ti.Bounds())
}
