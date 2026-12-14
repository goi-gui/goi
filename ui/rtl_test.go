package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestRTLTreeItemArrowIsOnTheRight: the arrow zone moves to the trailing edge,
// while a press on the label still selects the row.
func TestRTLTreeItemArrowIsOnTheRight(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	TreeView {
		width: 300
		TreeItem {
			id:       a
			label:    "Documents"
			expanded: true
			TreeItem { label: "Report.pdf" }
		}
	}
}`, 320, 300)
	n, _ := win.tree.ByID("a")
	a := n.(*tree.TreeItem)
	r := absoluteRect(a)
	clickAt(in, r.Right()-20, r.Y+20)
	if a.Expanded.Get() {
		t.Fatal("the right arrow did not close the row")
	}
	if a.Selected.Get() {
		t.Fatal("the arrow selected the row")
	}
	clickAt(in, r.Right()-20, r.Y+20)
	clickAt(in, r.X+60, r.Y+20)
	if !a.Selected.Get() {
		t.Fatal("the label press did not select the row")
	}
}

// TestRTLPaginationStartsOnTheRight: the previous button sits at the right and
// the hit test follows the drawn boxes.
func TestRTLPaginationStartsOnTheRight(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	direction: rtl
	Column {
		Pagination { id: pg width: 300 pages: 5 page: 2 }
	}
}`, 320, 200)
	n, _ := win.tree.ByID("pg")
	pg := n.(*tree.Pagination)
	box := absoluteRect(pg)
	buttons := pg.ButtonsDir(box, true)
	if len(buttons) < 2 {
		t.Fatalf("only %d buttons", len(buttons))
	}
	if buttons[0].Rect.X <= buttons[len(buttons)-1].Rect.X {
		t.Fatalf("buttons: first %+v last %+v", buttons[0].Rect, buttons[len(buttons)-1].Rect)
	}
	hit := pg.ButtonAtDir(box, buttons[0].Rect.X+buttons[0].Rect.W/2,
		buttons[0].Rect.Y+buttons[0].Rect.H/2, true)
	if hit == nil || hit.Index != buttons[0].Index {
		t.Fatalf("hit = %+v, want %+v", hit, buttons[0])
	}
	layout.New(nil).Layout(win.tree.Root, 320, 200)
}
