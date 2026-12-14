package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestStepperHorizontalLayout(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Stepper {
			id:      steps
			width:   300
			active:  1
			Step { id: a label: "Account" }
			Step { id: b label: "Profile" supporting: "Tell us who you are" }
			Step { id: c label: "Done" }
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
	if a.W != 100 || b.W != 100 || c.W != 100 {
		t.Fatalf("widths = %v %v %v, want 100 each", a.W, b.W, c.W)
	}
	if a.X != 0 || b.X != 100 || c.X != 200 {
		t.Fatalf("x = %v %v %v", a.X, b.X, c.X)
	}
	if a.H != 72 || b.H != 72 || c.H != 72 {
		t.Fatalf("heights = %v %v %v, want 72 (supporting row)", a.H, b.H, c.H)
	}
}

func TestStepperVerticalLayout(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Stepper {
			id:          steps
			width:       240
			orientation: vertical
			Step { id: a label: "One" }
			Step { id: b label: "Two" supporting: "more" }
			Step { id: c label: "Three" }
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
	if a.H != 40 || b.H != 48 || c.H != 40 {
		t.Fatalf("heights = %v %v %v, want 40/48/40", a.H, b.H, c.H)
	}
	if a.Y != 0 || b.Y != 40 || c.Y != 88 {
		t.Fatalf("y = %v %v %v, want 0/40/88", a.Y, b.Y, c.Y)
	}
	if a.W != 240 || b.W != 240 || c.W != 240 {
		t.Fatalf("widths = %v %v %v", a.W, b.W, c.W)
	}
}
