//go:build js

package platform

import (
	"math"
	"testing"
)

// TestCursorCSS pins the mapping a design's `cursor` reaches: every framework
// name has to become a CSS cursor, and an unknown one must not blank it.
func TestCursorCSS(t *testing.T) {
	cases := map[Cursor]string{
		CursorArrow:      "default",
		CursorPointer:    "pointer",
		CursorText:       "text",
		CursorMove:       "move",
		CursorNotAllowed: "not-allowed",
		CursorNone:       "none",
	}
	for c, want := range cases {
		if got := cursorCSS(c); got != want {
			t.Errorf("cursorCSS(%v) = %q, want %q", c, got, want)
		}
	}
}

// TestKeyFor pins the keyboard bridge: the named keys a design reacts to, the
// Ctrl chords it knows, and a printable key arriving as text.
func TestKeyFor(t *testing.T) {
	cases := []struct {
		name string
		ctrl bool
		key  Key
		text string
	}{
		{"Backspace", false, KeyBackspace, ""},
		{"ArrowLeft", false, KeyLeft, ""},
		{"Enter", false, KeyEnter, ""},
		{" ", false, KeySpace, ""},
		{"a", false, KeyA, ""},
		{"A", false, KeyA, ""},
		{"v", true, KeyV, ""},
		{"x", true, KeyX, ""},
		{"Escape", false, KeyEscape, ""},
		{"F5", false, KeyNone, ""},
	}
	for _, c := range cases {
		key, text, _ := keyFor(c.name, c.ctrl)
		if key != c.key || text != c.text {
			t.Errorf("keyFor(%q, ctrl=%v) = (%v, %q), want (%v, %q)",
				c.name, c.ctrl, key, text, c.key, c.text)
		}
	}
}

// TestKeyForStateLeavesAltGrText: Ctrl+Alt letters and AltGraph are typed
// characters on many layouts, not shortcuts.
func TestKeyForStateLeavesAltGrText(t *testing.T) {
	if k, _, ok := keyForState("e", true, false, true, false); k != KeyE || ok {
		t.Fatalf("Ctrl+Alt+E decoded as %v handled=%v, want KeyE for text", k, ok)
	}
	if k, _, ok := keyForState("e", true, false, false, true); k != KeyE || ok {
		t.Fatalf("AltGraph+E decoded as %v handled=%v, want KeyE for text", k, ok)
	}
	if k, _, ok := keyForState("E", true, false, false, false); k != KeyE || !ok {
		t.Fatalf("Ctrl+Shift+E = %v handled=%v, want KeyE", k, ok)
	}
	if k, _, ok := keyForState("c", false, true, true, false); k != KeyC || !ok {
		t.Fatalf("Meta+Alt+C = %v handled=%v, want KeyC", k, ok)
	}
	if k, _, ok := keyForState("a", false, false, false, false); k != KeyA || ok {
		t.Fatalf("plain a = %v handled=%v, want KeyA without consuming text", k, ok)
	}
}

// TestWheelInput normalizes line/page wheel deltas and maps Ctrl+wheel to a
// pinch scale instead of scrolling.
func TestWheelInput(t *testing.T) {
	sx, sy, _, pinch := wheelInput(0, 100, 0, 800, false)
	if pinch || sx != 0 || sy != -1 {
		t.Fatalf("pixel wheel = (%v,%v) pinch=%v, want (0,-1) scroll", sx, sy, pinch)
	}
	_, sy2, _, _ := wheelInput(0, 3, 1, 800, false)
	if math.Abs(sy2-(-0.99)) > 1e-9 {
		t.Fatalf("line wheel sy = %v, want -0.99", sy2)
	}
	_, _, scale, isPinch := wheelInput(0, -10, 0, 800, true)
	if !isPinch || scale <= 1 {
		t.Fatalf("ctrl+wheel = scale %v pinch=%v, want zoom in", scale, isPinch)
	}
	_, _, scaleOut, _ := wheelInput(0, 10, 0, 800, true)
	if scaleOut >= 1 {
		t.Fatalf("ctrl+wheel down = scale %v, want zoom out", scaleOut)
	}
}
