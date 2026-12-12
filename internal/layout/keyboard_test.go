package layout

import "testing"

// TestKeyboardEndsTheClientAreaAboveIt: the keyboard shortens what the design
// lays out into, while the window box stays the size of the surface, so its own
// background still reaches the screen edge behind the keyboard.
func TestKeyboardEndsTheClientAreaAboveIt(t *testing.T) {
	tr := build(t, `Window {
		Column {
			id:     sheet
			height: 100%
			Rectangle { id: foot width: 10 height: 10 }
		}
		Rectangle { id: fill }
	}`)
	tr.Root.SetKeyboard(200)
	New(nil).Layout(tr.Root, 300, 800)

	if r := tr.Root.Bounds(); r.W != 300 || r.H != 800 {
		t.Fatalf("window box = %v, want the whole surface", r)
	}
	want(t, bounds(t, tr, "sheet"), 0, 0, 300, 600)
	// The undeclared child of a Window fills the client area too.
	want(t, bounds(t, tr, "fill"), 0, 0, 300, 600)

	// `window.height` reports the same area the design has.
	if _, h := tr.Viewport(); h != 600 {
		t.Fatalf("window.height = %v, want 600", h)
	}

	// A keyboard that goes away gives the whole window back.
	tr.Root.SetKeyboard(0)
	New(nil).Layout(tr.Root, 300, 800)
	want(t, bounds(t, tr, "sheet"), 0, 0, 300, 800)
}
