package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestAccordionHeaderToggles: a press on the header opens and closes the body,
// and onToggle reports the new state.
func TestAccordionHeaderToggles(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		Accordion { id: a label: "Details" width: 240
			Rectangle { height: 40 background: #336699 }
		}
	}
}`, 300, 300)
	n, _ := win.tree.ByID("a")
	acc := n.(*tree.Accordion)
	var states []bool
	acc.Toggle.On(func(on bool) { states = append(states, on) })

	box := absoluteRect(n)
	if box.H != tree.AccordionHeader {
		t.Fatalf("collapsed height = %v, want %v", box.H, tree.AccordionHeader)
	}
	clickAt(in, box.X+20, box.Y+20)
	if !acc.Expanded.Get() {
		t.Fatal("the header press did not open the body")
	}
	clickAt(in, box.X+20, box.Y+20)
	if acc.Expanded.Get() {
		t.Fatal("the second press did not close the body")
	}
	if len(states) != 2 || !states[0] || states[1] {
		t.Fatalf("onToggle = %v, want [true false]", states)
	}
}

// TestAccordionBodyDoesNotToggle: once open, a press in the body belongs to the
// body, not the header.
func TestAccordionBodyDoesNotToggle(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		Accordion { id: a label: "Details" expanded: true width: 240
			Rectangle { height: 40 background: #336699 }
		}
	}
}`, 300, 300)
	n, _ := win.tree.ByID("a")
	acc := n.(*tree.Accordion)
	box := absoluteRect(n)
	if box.H <= tree.AccordionHeader {
		t.Fatalf("open height = %v, want header + body", box.H)
	}
	clickAt(in, box.X+20, box.Y+tree.AccordionHeader+10)
	if !acc.Expanded.Get() {
		t.Fatal("a body press closed the accordion")
	}
}

// TestAccordionAnimatesOpen: the body's room grows over a few frames instead of
// jumping, and the box lands on the full height.
func TestAccordionAnimatesOpen(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Accordion { id: a label: "Details" width: 240
			Rectangle { height: 40 }
		}
	}
}`, 300, 300)
	n, _ := win.tree.ByID("a")
	acc := n.(*tree.Accordion)
	const full = tree.AccordionHeader + 40

	acc.Expanded.Set(true)
	if win.tree.AdvanceAccordions(0.05) != true {
		t.Fatal("the first step reported no animation")
	}
	layout.New(nil).Layout(win.tree.Root, 300, 300)
	mid := acc.Bounds().H
	if mid <= tree.AccordionHeader || mid >= full {
		t.Fatalf("halfway height = %v, want between %v and %v", mid, tree.AccordionHeader, full)
	}
	for i := 0; i < 10; i++ {
		win.tree.AdvanceAccordions(0.05)
	}
	layout.New(nil).Layout(win.tree.Root, 300, 300)
	if got := acc.Bounds().H; got != full {
		t.Fatalf("open height = %v, want %v", got, full)
	}

	// Closing is the same motion the other way.
	acc.Expanded.Set(false)
	win.tree.AdvanceAccordions(0.05)
	layout.New(nil).Layout(win.tree.Root, 300, 300)
	if got := acc.Bounds().H; got <= tree.AccordionHeader || got >= full {
		t.Fatalf("closing height = %v, want between %v and %v", got, tree.AccordionHeader, full)
	}
	for i := 0; i < 10; i++ {
		win.tree.AdvanceAccordions(0.05)
	}
	layout.New(nil).Layout(win.tree.Root, 300, 300)
	if got := acc.Bounds().H; got != tree.AccordionHeader {
		t.Fatalf("closed height = %v, want %v", got, tree.AccordionHeader)
	}
}

// TestAccordionRetargetsMidway: a press before the motion ends turns around
// from the share already open.
func TestAccordionRetargetsMidway(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Accordion { id: a label: "Details" width: 240
			Rectangle { height: 40 }
		}
	}
}`, 300, 300)
	n, _ := win.tree.ByID("a")
	acc := n.(*tree.Accordion)
	acc.Expanded.Set(true)
	win.tree.AdvanceAccordions(0.1)
	layout.New(nil).Layout(win.tree.Root, 300, 300)
	half := acc.Bounds().H
	acc.Expanded.Set(false)
	win.tree.AdvanceAccordions(0.02)
	layout.New(nil).Layout(win.tree.Root, 300, 300)
	if got := acc.Bounds().H; got >= half {
		t.Fatalf("after turning around height = %v, want less than %v", got, half)
	}
}

// TestAccordionStartsAtItsState: a design that loads open does not play an
// opening animation.
func TestAccordionStartsAtItsState(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Accordion { id: a label: "Details" expanded: true width: 240
			Rectangle { height: 40 }
		}
	}
}`, 300, 300)
	n, _ := win.tree.ByID("a")
	acc := n.(*tree.Accordion)
	if got := acc.Bounds().H; got != tree.AccordionHeader+40 {
		t.Fatalf("loading height = %v, want the full %v", got, tree.AccordionHeader+40)
	}
	if win.tree.AdvanceAccordions(0.05) {
		t.Fatal("a loaded-open accordion animated on the first frame")
	}
}
