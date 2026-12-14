package ui

import (
	"testing"
	"time"
)

// TestTooltipLongPress: a touch long press shows the tooltip and pins it until
// the next press elsewhere; a quick tap does not show it.
func TestTooltipLongPress(t *testing.T) {
	a, win, in := inputFixture(t, `Window { Column {
		padding: 40
		Tooltip { id: tip text: "A hint"
			Text { id: inner text: "Hold me" }
		}
	} }`, 480, 320)
	tip := MustByID[*Tooltip](win, "tip")
	inner := MustByID[*Text](win, "inner")
	r := absoluteRect(inner)
	in.MouseDown(r.X+10, r.Y+10, 0, false)
	time.Sleep(550 * time.Millisecond)
	a.drainPosted()
	if !tip.M3().Hover {
		t.Fatal("a long press did not show the tooltip")
	}
	in.MouseUp(r.X+10, r.Y+10, 0)
	if !tip.M3().Hover {
		t.Fatal("releasing hid the pinned tooltip")
	}
	// A press elsewhere puts it away.
	in.MouseDown(2, 2, 0, false)
	if tip.M3().Hover {
		t.Fatal("a press elsewhere left the tooltip showing")
	}
	in.MouseUp(2, 2, 0)

	in.MouseDown(r.X+10, r.Y+10, 0, false)
	time.Sleep(100 * time.Millisecond)
	a.drainPosted()
	in.MouseUp(r.X+10, r.Y+10, 0)
	if tip.M3().Hover {
		t.Fatal("a quick tap showed the tooltip")
	}
}
