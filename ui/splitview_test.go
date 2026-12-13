package ui

import (
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// splitFixture builds a 400x300 split view with two empty panes.
func splitFixture(t *testing.T, extra string) (*interactor, *tree.SplitView) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	SplitView {
		id:     s
		width:  400
		height: 300
		`+extra+`
		Column { }
		Column { }
	}
}`, 400, 300)
	n, ok := win.tree.ByID("s")
	if !ok {
		t.Fatal("no split view")
	}
	return in, n.(*tree.SplitView)
}

// TestSplitViewPanes: the ratio and the divider decide the two panes, and each
// child fills its own.
func TestSplitViewPanes(t *testing.T) {
	_, sv := splitFixture(t, "ratio: 0.5 divider: 8")
	box := absoluteRect(sv.Node())
	start, divider, end := sv.Panes(box)
	if start.W != 196 || divider.W != 8 || end.W != 196 {
		t.Fatalf("panes = %v / %v / %v, want 196 / 8 / 196", start.W, divider.W, end.W)
	}
	kids := sv.Node().Base().Kids()
	if got := kids[0].Bounds(); got.X != 0 || got.W != 196 || got.H != 300 {
		t.Errorf("start pane = %+v", got)
	}
	if got := kids[1].Bounds(); got.X != 204 || got.W != 196 || got.H != 300 {
		t.Errorf("end pane = %+v", got)
	}
}

// TestSplitViewDrag: dragging the divider writes the ratio and moves the pane.
func TestSplitViewDrag(t *testing.T) {
	in, sv := splitFixture(t, "ratio: 0.5 divider: 8")
	box := absoluteRect(sv.Node())
	_, divider, _ := sv.Panes(box)
	in.MouseDown(divider.X+divider.W/2, box.Y+20, 0, false)
	in.MouseMove(box.X+300, box.Y+20)
	in.MouseUp(box.X+300, box.Y+20, 0)
	if got := sv.Ratio.Get(); math.Abs(got-0.755) > 0.01 {
		t.Fatalf("ratio = %v, want about 0.755", got)
	}
	start, _, _ := sv.Panes(box)
	if math.Abs(start.W-296) > 1 {
		t.Fatalf("start width = %v, want 296", start.W)
	}
}

// TestSplitViewVertical: the same geometry rotated.
func TestSplitViewVertical(t *testing.T) {
	_, sv := splitFixture(t, "orientation: vertical ratio: 0.25 divider: 8")
	box := absoluteRect(sv.Node())
	start, divider, end := sv.Panes(box)
	if start.H != 73 || divider.H != 8 || end.H != 219 {
		t.Fatalf("panes = %v / %v / %v, want 73 / 8 / 219", start.H, divider.H, end.H)
	}
}
