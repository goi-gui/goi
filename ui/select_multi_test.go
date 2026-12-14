package ui

import (
	"fmt"
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// multiSelectFixture builds an open multiple select with a choice already in
// the design, so the property list is parsed the way a design writes it.
func multiSelectFixture(t *testing.T) (*interactor, *tree.Select) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Row {
		Select {
			id:              m
			label:           "Fruits"
			options:         ["Apple", "Pear", "Plum"]
			multiple:        true
			selectedIndices: [1]
			width:           200
		}
		Button { id: other label: "Other" width: 120 height: 56 }
	}
}`, 400, 400)
	n, ok := win.tree.ByID("m")
	if !ok {
		t.Fatal("no select")
	}
	return in, n.(*tree.Select)
}

// TestSelectMultipleToggles: a row press adds and removes a choice, the list
// stays open, the field joins the values, and the keyboard toggles too.
func TestSelectMultipleToggles(t *testing.T) {
	in, sel := multiSelectFixture(t)
	var picked []int
	sel.Select.On(func(i int) { picked = append(picked, i) })

	if got := sel.Selected(); got != "Pear" {
		t.Fatalf("initial = %q", got)
	}
	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	if !sel.Shown.Get() {
		t.Fatal("the list did not open")
	}
	panel, _ := sel.Panel(field, tree.Rect{W: 400, H: 400})
	clickAt(in, panel.X+60, panel.Y+tree.SelectPanelPad+tree.SelectRowHeight*0.5)
	if !sel.Shown.Get() {
		t.Fatal("a multiple select closed after a pick")
	}
	if got := fmt.Sprint(sel.SelectedIndices()); got != "[0 1]" {
		t.Fatalf("indices = %s", got)
	}
	if got := sel.Selected(); got != "Apple, Pear" {
		t.Fatalf("selected = %q", got)
	}
	// A second press on the same row removes it.
	clickAt(in, panel.X+60, panel.Y+tree.SelectPanelPad+tree.SelectRowHeight*0.5)
	if got := fmt.Sprint(sel.SelectedIndices()); got != "[1]" {
		t.Fatalf("after untoggle = %s", got)
	}
	// Enter toggles the active row, which starts at the first one.
	in.key(tree.KeyEnter, tree.Mods{})
	if got := fmt.Sprint(sel.SelectedIndices()); got != "[0 1]" {
		t.Fatalf("after enter = %s", got)
	}
	if got := fmt.Sprint(picked); got != "[0 0 0]" {
		t.Fatalf("onSelect = %s", got)
	}
	in.key(tree.KeyEscape, tree.Mods{})
	if sel.Shown.Get() {
		t.Fatal("Escape left the list open")
	}
	if got := sel.Selected(); got != "Apple, Pear" {
		t.Fatalf("after close = %q", got)
	}
}

// TestSelectSetSelectedIndices: the Go setter sorts, deduplicates and drops
// indexes the options do not have.
func TestSelectSetSelectedIndices(t *testing.T) {
	_, sel := multiSelectFixture(t)
	sel.SetSelectedIndices([]int{2, 2, -1, 9})
	if got := fmt.Sprint(sel.SelectedIndices()); got != "[2]" {
		t.Fatalf("indices = %s", got)
	}
	if got := sel.SelectedValues(); len(got) != 1 || got[0] != "Plum" {
		t.Fatalf("values = %v", got)
	}
	sel.SetSelectedIndices(nil)
	if got := sel.Selected(); got != "" {
		t.Fatalf("after clear = %q", got)
	}
}
