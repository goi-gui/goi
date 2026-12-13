package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// clickAt is one full primary click at a point.
func clickAt(in *interactor, x, y float64) {
	in.MouseDown(x, y, 0, false)
	in.MouseUp(x, y, 0)
}

// selectFixture builds a closed select with three options.
func selectFixture(t *testing.T) (*interactor, *tree.Select) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Row {
		Select {
			id:      s
			label:   "Country"
			options: ["Türkiye", "Deutschland", "France"]
			width:   200
		}
		Button { id: other label: "Other" width: 120 height: 56 }
	}
}`, 400, 400)
	n, ok := win.tree.ByID("s")
	if !ok {
		t.Fatal("no select")
	}
	return in, n.(*tree.Select)
}

// TestSelectOpensAndPicks: a click on the field opens the list, a click on a
// row writes the index, fires onSelect and closes the list.
func TestSelectOpensAndPicks(t *testing.T) {
	in, sel := selectFixture(t)
	var picked []int
	sel.Select.On(func(i int) { picked = append(picked, i) })

	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	if !sel.Shown.Get() {
		t.Fatal("the list did not open")
	}
	panel, rows := sel.Panel(field, tree.Rect{W: 400, H: 400})
	if rows != 3 {
		t.Fatalf("rows = %d, want 3", rows)
	}
	rowY := panel.Y + tree.SelectPanelPad + tree.SelectRowHeight*1.5
	clickAt(in, panel.X+20, rowY)
	if got := int(sel.SelectedIndex.Get()); got != 1 {
		t.Fatalf("selectedIndex = %d, want 1", got)
	}
	if len(picked) != 1 || picked[0] != 1 {
		t.Fatalf("onSelect = %v, want [1]", picked)
	}
	if sel.Shown.Get() {
		t.Fatal("the list stayed open after a pick")
	}
}

// TestSelectKeyboard: arrows open and move, Enter picks, Escape closes.
func TestSelectKeyboard(t *testing.T) {
	in, sel := selectFixture(t)
	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	clickAt(in, field.X+field.W/2, field.Y+field.H/2) // close again
	if sel.Shown.Get() {
		t.Fatal("the second click did not close the list")
	}
	in.key(tree.KeyDown, tree.Mods{})
	if !sel.Shown.Get() {
		t.Fatal("ArrowDown did not open the list")
	}
	in.key(tree.KeyDown, tree.Mods{})
	in.key(tree.KeyEnter, tree.Mods{})
	if got := int(sel.SelectedIndex.Get()); got != 1 {
		t.Fatalf("selectedIndex = %d, want the second row", got)
	}
	if sel.Shown.Get() {
		t.Fatal("Enter left the list open")
	}
}

// TestSelectClosesOutside: a press elsewhere dismisses the list and still
// reaches what it hit.
func TestSelectClosesOutside(t *testing.T) {
	in, sel := selectFixture(t)
	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	if !sel.Shown.Get() {
		t.Fatal("the list did not open")
	}
	clicks := 0
	in.tree.Walk(func(n tree.Node) {
		if btn, ok := n.(*tree.Button); ok {
			btn.OnClick(func(ClickEvent) { clicks++ })
		}
	})
	other := absoluteRect(func() tree.Node {
		n, _ := in.tree.ByID("other")
		return n
	}())
	clickAt(in, other.X+other.W/2, other.Y+other.H/2)
	if sel.Shown.Get() {
		t.Fatal("the list stayed open after an outside press")
	}
	if clicks != 1 {
		t.Fatalf("the outside click ran %d handlers, want 1", clicks)
	}
}

// TestSelectDragScrollsALongList: a long list is dragged with the pointer on a
// phone; a drag does not pick a row, and a tap after it still does.
func TestSelectDragScrollsALongList(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		Select {
			id:      s
			label:   "Number"
			options: ["1", "2", "3", "4", "5", "6", "7", "8", "9", "10"]
			width:   300
		}
	}
}`, 400, 400)
	n, _ := win.tree.ByID("s")
	sel := n.(*tree.Select)
	field := absoluteRect(n)
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	if !sel.Shown.Get() {
		t.Fatal("the list did not open")
	}
	panel, rows := sel.Panel(field, tree.Rect{W: 400, H: 400})
	if rows != tree.SelectMaxRows {
		t.Fatalf("rows = %d, want %d", rows, tree.SelectMaxRows)
	}

	startY := panel.Y + panel.H - 8
	in.MouseDown(panel.X+20, startY, 0, false)
	in.MouseMove(panel.X+20, startY-60)
	in.MouseUp(panel.X+20, startY-60, 0)
	if sel.Scroll == 0 {
		t.Fatal("dragging the list did not scroll it")
	}
	if int(sel.SelectedIndex.Get()) != -1 {
		t.Fatalf("a drag picked row %v", sel.SelectedIndex.Get())
	}

	rowY := panel.Y + tree.SelectPanelPad + tree.SelectRowHeight/2
	in.MouseDown(panel.X+20, rowY, 0, false)
	in.MouseUp(panel.X+20, rowY, 0)
	if int(sel.SelectedIndex.Get()) < 0 {
		t.Fatal("a tap on a row after scrolling picked nothing")
	}
}
