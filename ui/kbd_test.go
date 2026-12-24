package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/paint"
)

// TestKbdHoverTooltip: hovering a symbol key shows its readable name, while a
// text key already names itself and draws no bubble.
func TestKbdHoverTooltip(t *testing.T) {
	_, win, in := inputFixture(t, `Window { Column {
		padding: 40
		Kbd { id: kbd keys: "Command+A+Option" }
	} }`, 480, 320)
	kbd := MustByID[*Kbd](win, "kbd")
	draw := func() *paint.List {
		l := &paint.List{Measure: in.measure}
		l.Build(win.Tree(), 480, 320)
		return l
	}
	bubbles := func(l *paint.List, text string) (int, bool) {
		n, label := 0, false
		for _, op := range l.Ops {
			if op.Kind == paint.Fill && op.Color == M3LightTheme().Colors.InverseSurface {
				n++
			}
			if op.Kind == paint.Text && op.Text == text && op.Color == M3LightTheme().Colors.InverseOnSurface {
				label = true
			}
		}
		return n, label
	}

	draw()
	if len(kbd.KeyRects) != 3 {
		t.Fatalf("key rects = %d, want 3", len(kbd.KeyRects))
	}
	hover := func(idx int) *paint.List {
		r := kbd.KeyRects[idx]
		in.MouseMove(r.X+r.W/2, r.Y+r.H/2)
		if kbd.HoverKey != idx {
			t.Fatalf("hover key = %d, want %d", kbd.HoverKey, idx)
		}
		return draw()
	}

	if n, label := bubbles(hover(0), "Command"); n != 1 || !label {
		t.Fatalf("hovering Command: bubbles=%d label=%v", n, label)
	}
	if n, _ := bubbles(hover(1), "A"); n != 0 {
		t.Fatalf("hovering a text key drew %d bubbles", n)
	}
	if n, label := bubbles(hover(2), "Option"); n != 1 || !label {
		t.Fatalf("hovering Option: bubbles=%d label=%v", n, label)
	}

	in.MouseMove(1, 1)
	if kbd.HoverKey != -1 {
		t.Fatalf("leaving kept hover key %d", kbd.HoverKey)
	}
	if n, _ := bubbles(draw(), "Option"); n != 0 {
		t.Fatalf("leaving still drew %d bubbles", n)
	}
}
