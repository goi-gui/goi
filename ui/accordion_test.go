package ui

import (
	"testing"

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
