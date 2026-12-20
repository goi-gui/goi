package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestTableZeroWidthColumnStaysFixed(t *testing.T) {
	for _, width := range []string{"0", "0%"} {
		tr, diag := tree.BuildSource([]byte(`Window {
	Table {
		width: 300
		TableColumn { id: zero label: "Zero" width: `+width+` }
		TableColumn { id: flex label: "Flex" }
	}
}`), nil)
		if !diag.Empty() {
			t.Fatal(width, diag)
		}
		layout.New(nil).Layout(tr.Root, 320, 300)
		box := func(id string) tree.Rect {
			n, _ := tr.ByID(id)
			return n.Base().Bounds()
		}
		zero, flex := box("zero"), box("flex")
		if zero.W != 0 {
			t.Fatalf("width %s: zero column got %v", width, zero.W)
		}
		if flex.W != 300 {
			t.Fatalf("width %s: flex column got %v, want 300", width, flex.W)
		}
	}
}
