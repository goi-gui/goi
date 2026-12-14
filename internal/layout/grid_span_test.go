package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestGridColSpan(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Grid {
		id:      g
		width:   320
		columns: 3
		spacing: 10
		Rectangle { id: a colSpan: 2 height: 40 }
		Rectangle { id: b height: 40 }
		Rectangle { id: c colSpan: 3 height: 50 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	get := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	a, b, c := get("a"), get("b"), get("c")
	if a.W != 210 || a.X != 0 {
		t.Fatalf("colSpan 2 cell = %+v, want x=0 w=210", a)
	}
	if b.X != 220 || b.W != 100 {
		t.Fatalf("third column = %+v, want x=220 w=100", b)
	}
	if c.Y != 50 || c.W != 320 {
		t.Fatalf("full row = %+v, want y=50 w=320", c)
	}
}

func TestGridRowSpanOccupiesCells(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Grid {
		id:      g
		width:   220
		columns: 2
		spacing: 10
		Rectangle { id: a rowSpan: 2 height: 100 }
		Rectangle { id: b height: 30 }
		Rectangle { id: c height: 30 }
		Rectangle { id: d height: 30 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	get := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	a, b, c, d := get("a"), get("b"), get("c"), get("d")
	if a.X != 0 || a.H != 100 {
		t.Fatalf("row-span cell = %+v", a)
	}
	if b.X != 115 || b.Y != 0 {
		t.Fatalf("second column = %+v", b)
	}
	if c.X != 115 || c.Y != 40 {
		t.Fatalf("c should skip the occupied cell: %+v", c)
	}
	if d.X != 0 || d.Y != 110 {
		t.Fatalf("d should land on row 3: %+v", d)
	}
}
