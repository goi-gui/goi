package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// TestOverscrollPaintsTheEdgeGlow: a pulled scrollable draws the edge fade that
// answers the drag.
func TestOverscrollPaintsTheEdgeGlow(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window { Column {
		id: col
		scroll: true
		padding: 10
		Text { id: a text: "first" }
		Text { id: b text: "second" }
	} }`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 200)
	col, ok := tr.ByID("col")
	if !ok {
		t.Fatal("no column")
	}
	col.Base().SetOverscroll(tree.AxisY, 40)
	l := &List{Theme: m3.Dark()}
	l.Build(tr, 300, 200)
	for _, op := range l.Ops {
		if op.Shape == Gradient && op.StartAngle == gradDown {
			return
		}
	}
	t.Fatalf("no edge glow:\n%s", l.Dump())
}
