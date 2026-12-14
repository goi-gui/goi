package paint

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

func TestInspectorOverlay(t *testing.T) {
	l := list(t, `Window {
		id: main
		background: #ffffffff
		Column {
			Button { id: save label: "Save" width: 120 height: 40 }
		}
	}`, 240, 160)
	l.Inspector = true
	l.InspectRect = tree.Rect{X: 10, Y: 20, W: 120, H: 40}
	l.InspectLabel = "Button #save  120×40"
	l.Ops = l.Ops[:0]
	l.window = tree.Rect{W: 240, H: 160}
	l.paintInspector()
	if len(l.Ops) < 3 {
		t.Fatalf("inspector drew %d ops, want outline, chip and label", len(l.Ops))
	}
	if l.Ops[0].Rect != [4]float32{10, 20, 120, 40} || l.Ops[0].BorderThickness != 2 {
		t.Fatalf("outline = %+v", l.Ops[0])
	}
	box := l.Ops[1].Rect
	if box[0] < 4 || box[0]+box[2] > 236 || box[1] < 4 || box[1]+box[3] > 156 {
		t.Fatalf("label chip outside window: %v", box)
	}
	if l.Ops[2].Kind != Text || !strings.Contains(l.Ops[2].Text, "Button #save") {
		t.Fatalf("label = %+v", l.Ops[2])
	}
}

func TestInspectorLabelClampsAtTopEdge(t *testing.T) {
	l := list(t, `Window { background: #ffffffff }`, 200, 100)
	l.Inspector = true
	l.InspectRect = tree.Rect{X: 190, Y: 0, W: 10, H: 10}
	l.InspectLabel = "Rectangle #edge  10×10"
	l.Ops = l.Ops[:0]
	l.window = tree.Rect{W: 200, H: 100}
	l.paintInspector()
	chip := l.Ops[1].Rect
	if chip[0]+chip[2] > 196 || chip[1] < 4 {
		t.Fatalf("chip not clamped: %v", chip)
	}
}
