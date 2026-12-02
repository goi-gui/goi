package paint

import "testing"

// TestTranslateOpsMovesGeometryNotTheScissor checks the in/out paint offset:
// the shape, its text origin and its rounded clip move together, while the
// ancestor scissor that cuts the content stays in window space.
func TestTranslateOpsMovesGeometryNotTheScissor(t *testing.T) {
	l := &List{Ops: []Op{{
		Rect:       [4]float32{10, 20, 100, 40},
		TextX:      12,
		TextY:      30,
		Clip:       [4]float32{0, 0, 400, 300},
		ClipBox:    [4]float32{10, 20, 100, 40},
		ClipRadius: 8,
		PivotX:     60,
		PivotY:     40,
	}}}
	l.translateOps(0, 15, -5)
	op := l.Ops[0]
	if op.Rect != [4]float32{25, 15, 100, 40} {
		t.Fatalf("rect = %v", op.Rect)
	}
	if op.TextX != 27 || op.TextY != 25 {
		t.Fatalf("text origin = %v,%v", op.TextX, op.TextY)
	}
	if op.ClipBox != [4]float32{25, 15, 100, 40} {
		t.Fatalf("clip box = %v", op.ClipBox)
	}
	if op.PivotX != 75 || op.PivotY != 35 {
		t.Fatalf("pivot = %v,%v", op.PivotX, op.PivotY)
	}
	if op.Clip != [4]float32{0, 0, 400, 300} {
		t.Fatalf("the scissor moved: %v", op.Clip)
	}
}
