package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// TestDragPastTheEdgeGlows: pulling down at the top of a scroll area cannot
// move it, so it leaves the edge pull that paints the glow, and the pull eases
// back to zero on its own.
func TestDragPastTheEdgeGlows(t *testing.T) {
	_, win, in := inputFixture(t, `Window { Column {
		id: col
		scroll: true
		padding: 10
		Text { id: a text: "top" }
		Text { id: b text: "more" }
	} }`, 300, 200)
	col, ok := win.tree.ByID("col")
	if !ok {
		t.Fatal("no column")
	}
	in.cursorX, in.cursorY = 150, 60
	in.MouseDown(150, 60, 0, false)
	in.MouseMove(150, 140)
	v, axis := col.Base().Overscroll()
	if v <= 0 || axis != tree.AxisY {
		t.Fatalf("overscroll = %v %v, want a pull at the top", v, axis)
	}
	in.MouseUp(150, 140, 0)
	if !in.tickOverscroll(0.05) {
		t.Fatal("the pull does not ask for a frame")
	}
	for k := 0; k < 100 && in.overscrollNode != nil; k++ {
		in.tickOverscroll(0.05)
	}
	if v, _ := col.Base().Overscroll(); v != 0 {
		t.Fatalf("the pull settled at %v, want 0", v)
	}
}
