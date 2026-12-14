package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestTimelineLayout(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Timeline {
			id:     feed
			width:  280
			TimelineItem { id: a time: "09:00" label: "Build started" }
			TimelineItem { id: b label: "Tests passed" supporting: "128 tests" }
			TimelineItem { id: c label: "Deployed" }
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
	if a.H != 52 || b.H != 52 || c.H != 36 {
		t.Fatalf("heights = %v %v %v, want 52/52/36", a.H, b.H, c.H)
	}
	if a.Y != 0 || b.Y != 52 || c.Y != 104 {
		t.Fatalf("y = %v %v %v, want 0/52/104", a.Y, b.Y, c.Y)
	}
	for _, r := range []tree.Rect{a, b, c} {
		if r.W != 280 {
			t.Fatalf("width = %v, want 280", r.W)
		}
	}
}
