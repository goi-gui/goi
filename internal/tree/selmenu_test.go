package tree

import "testing"

// TestSelectionMenuRects: the bar floats above the field, drops below it when
// the field starts at the top, and splits into three equal buttons.
func TestSelectionMenuRects(t *testing.T) {
	box := Rect{X: 20, Y: 300, W: 300, H: 40}
	bar, buttons := SelectionMenuRects(box)
	if bar.Y+bar.H > box.Y || bar.X < 0 {
		t.Fatalf("bar = %v, want it above the field", bar)
	}
	if buttons[0].X != bar.X || buttons[2].X+buttons[2].W > bar.X+bar.W+0.001 {
		t.Fatalf("buttons = %v, want three inside the bar", buttons)
	}
	if buttons[1].Contains(bar.X+bar.W/2, bar.Y+1) == false {
		t.Fatal("the middle button does not cover the middle of the bar")
	}

	// A field at the very top pushes the bar below.
	top := Rect{X: 0, Y: 4, W: 200, H: 40}
	bar, _ = SelectionMenuRects(top)
	if bar.Y < top.Y+top.H {
		t.Fatalf("bar = %v, want it below a field at the top", bar)
	}
}
