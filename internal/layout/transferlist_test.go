package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestTransferListLayout(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Column {
			padding: 10
			TransferList {
				id:      short
				width:   300
				options: ["One", "Two", "Three"]
			}
			TransferList {
				id:      long
				width:   300
				options: ["A", "B", "C", "D", "E", "F", "G", "H"]
			}
			TransferList {
				id:      tall
				width:   300
				height:  300
				options: ["A", "B"]
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 420, 600)
	get := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	short := get("short")
	if short.W != 300 || short.H != 156 {
		t.Fatalf("short = %+v, want 300x156", short)
	}
	long := get("long")
	if long.W != 300 || long.H != 236 {
		t.Fatalf("long = %+v, want 300x236 (five default rows)", long)
	}
	tall := get("tall")
	if tall.W != 300 || tall.H != 300 {
		t.Fatalf("tall = %+v, want 300x300", tall)
	}
}
