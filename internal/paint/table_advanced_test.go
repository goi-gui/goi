package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestTableFrozenAndGroupedPaint builds a grouped, frozen and horizontally
// scrolled table and checks the frozen overlay still paints its labels.
func TestTableFrozenAndGroupedPaint(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Table {
		id:            t
		width:         220
		height:        200
		scroll:        true
		stickyHeader:  true
		frozenColumns: 1
		groupBy:       "role"
		TableColumn { columnKey: "name" label: "Name" width: 100 }
		TableColumn { columnKey: "role" label: "Role" width: 200 }
		TableRow { TableCell { value: "Ada" Text { text: "Ada" } } TableCell { value: "Math" Text { text: "Math" } } }
		TableRow { TableCell { value: "Kaan" Text { text: "Kaan" } } TableCell { value: "Engineer" Text { text: "Engineer" } } }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("t")
	tb := n.(*tree.Table)
	tb.Base().SetScrollOffsetForBy(tree.AxisX, 60, false)
	l := &List{}
	l.Build(tr, 400, 300)
	if labelOp(l, "Ada") == nil || labelOp(l, "Kaan") == nil {
		t.Fatal("the frozen rows did not paint")
	}
	if labelOp(l, "Engineer") == nil {
		t.Fatal("the group label or cell did not paint")
	}
}
