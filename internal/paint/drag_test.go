package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestDragGhostIsTheSourceAtThePointer(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Draggable {
			id:     d
			data:   "x"
			width:  100
			height: 40

			Rectangle {
				width:      100
				height:     40
				background: #ff0000
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	src, ok := tr.ByID("d")
	if !ok {
		t.Fatal("no draggable")
	}
	d := tr.Drag()
	d.Active = true
	d.Source = src
	d.Data = "x"
	d.X, d.Y = 180, 180
	d.GrabX, d.GrabY = 10, 10

	l := &List{}
	l.Build(tr, 300, 300)

	var ghosts, faded int
	for _, op := range l.Ops {
		if op.Kind != Fill || op.Rect[2] != 100 || op.Rect[3] != 40 {
			continue
		}
		switch {
		case op.Color == 0xFF0000FF && op.Rect[0] == 170 && op.Rect[1] == 170:
			ghosts++
		case op.Color == scaleAlpha(0xFF0000FF, 0.35):
			faded++
		}
	}
	if ghosts != 1 {
		t.Fatalf("ghost ops = %d, want 1:\n%s", ghosts, l.Dump())
	}
	if faded != 1 {
		t.Fatalf("faded source ops = %d, want 1:\n%s", faded, l.Dump())
	}
}
