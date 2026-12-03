package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestCullPaintsOnlyVisibleRows: a scrolling list paints the rows in its frame,
// not the whole list, but the first row is still there.
func TestCullPaintsOnlyVisibleRows(t *testing.T) {
	tr := longListTree(t, 400)
	layout.New(nil).Layout(tr.Root, 1024, 768)
	l := &List{}
	l.Build(tr, 1024, 768)
	visible, far := false, 0
	for _, op := range l.Ops {
		if op.Kind != Text {
			continue
		}
		switch op.Text {
		case "row 0":
			visible = true
		case "row 399":
			far++
		}
	}
	if !visible {
		t.Fatal("the first row was culled")
	}
	if far != 0 {
		t.Fatal("a row far below the frame was painted")
	}
	if n := len(l.Ops); n > 40 {
		t.Fatalf("%d ops for a 400-row list, want only the visible rows", n)
	}
}

// TestCullKeepsAShadowThatReachesIn: a box just outside the clip still paints
// when its shadow falls inside, and a far one does not.
func TestCullKeepsAShadowThatReachesIn(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Stack {
			Positioned {
				top: -30
				width: 100
				height: 20
				shadow: 0 0 40 #000000ff
				Rectangle { width: 100 height: 20 background: #ff0000ff }
			}
			Positioned {
				top: -200
				width: 100
				height: 20
				Rectangle { width: 100 height: 20 background: #00ff00ff }
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 220)
	l := &List{}
	l.Build(tr, 300, 220)
	var nearFill, farFill, shadows int
	for _, op := range l.Ops {
		switch {
		case op.Kind == Fill && op.Color == 0xff0000ff:
			nearFill++
		case op.Kind == Fill && op.Color == 0x00ff00ff:
			farFill++
		case op.Kind == Shadow:
			shadows++
		}
	}
	if nearFill != 1 || shadows != 1 {
		t.Fatalf("near box fill=%d shadows=%d, want the shadow that reaches the frame", nearFill, shadows)
	}
	if farFill != 0 {
		t.Fatal("a box 200dp above the frame was painted")
	}
}
