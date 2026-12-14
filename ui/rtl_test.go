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

// TestRTLSliderRunsFromTheRight: the minimum sits at the right edge, so a press
// on the left raises the value and a press on the right lowers it.
func TestRTLSliderRunsFromTheRight(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column {
		Slider { id: s width: 240 min: 0 max: 10 value: 5 }
	}
}`, 320, 200)
	n, _ := win.tree.ByID("s")
	sl := n.(*tree.Slider)
	r := absoluteRect(sl)
	clickAt(in, r.X+20, r.Y+r.H/2)
	if got := sl.Value.Get(); got < 8 {
		t.Fatalf("left press value = %v, want near the maximum", got)
	}
	clickAt(in, r.Right()-20, r.Y+r.H/2)
	if got := sl.Value.Get(); got > 2 {
		t.Fatalf("right press value = %v, want near the minimum", got)
	}
}

// TestRTLRatingFillsFromTheRight: the first star is on the right, so the
// leftmost star is the highest score.
func TestRTLRatingFillsFromTheRight(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column {
		Rating { id: r value: 2 stars: 5 }
	}
}`, 320, 200)
	n, _ := win.tree.ByID("r")
	rt := n.(*tree.Rating)
	r := absoluteRect(rt)
	leftmost := r.X + tree.RatingStar/2
	clickAt(in, leftmost, r.Y+tree.RatingStar/2)
	if got := rt.RatingValue(); got != 5 {
		t.Fatalf("leftmost star set %d, want 5", got)
	}
	rightmost := r.Right() - tree.RatingStar/2
	clickAt(in, rightmost, r.Y+tree.RatingStar/2)
	if got := rt.RatingValue(); got != 1 {
		t.Fatalf("rightmost star set %d, want 1", got)
	}
}
