package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// paginationFixture builds one row of ten pages on page 2.
func paginationFixture(t *testing.T) (*interactor, *tree.Pagination) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		Pagination { id: p pages: 10 page: 2 width: 400 }
	}
}`, 420, 300)
	n, ok := win.tree.ByID("p")
	if !ok {
		t.Fatal("no pagination")
	}
	return in, n.(*tree.Pagination)
}

// TestPaginationPicksAPage: a press on a number, the arrows, and the keyboard
// all move the page and report it.
func TestPaginationPicksAPage(t *testing.T) {
	in, pg := paginationFixture(t)
	var picked []int
	pg.Select.On(func(i int) { picked = append(picked, i) })
	box := absoluteRect(pg.Node())

	find := func(index int) tree.PaginationButton {
		for _, b := range pg.Buttons(box) {
			if b.Index == index {
				return b
			}
		}
		panic("no button")
	}
	three := find(3)
	clickAt(in, three.Rect.X+three.Rect.W/2, three.Rect.Y+three.Rect.H/2)
	if got := pg.Page.Get(); got != 3 {
		t.Fatalf("page = %v, want 3", got)
	}
	if len(picked) != 1 || picked[0] != 3 {
		t.Fatalf("onSelect = %v, want [3]", picked)
	}

	next := find(tree.NextButton)
	clickAt(in, next.Rect.X+next.Rect.W/2, next.Rect.Y+next.Rect.H/2)
	if got := pg.Page.Get(); got != 4 {
		t.Fatalf("next = %v, want 4", got)
	}
	prev := find(tree.PrevButton)
	clickAt(in, prev.Rect.X+prev.Rect.W/2, prev.Rect.Y+prev.Rect.H/2)
	if got := pg.Page.Get(); got != 3 {
		t.Fatalf("prev = %v, want 3", got)
	}

	// The click focused the row, so the arrow keys work without another press.
	in.key(tree.KeyRight, tree.Mods{})
	if got := pg.Page.Get(); got != 4 {
		t.Fatalf("key right = %v, want 4", got)
	}
	in.key(tree.KeyEnd, tree.Mods{})
	if got := pg.Page.Get(); got != 9 {
		t.Fatalf("key end = %v, want 9", got)
	}
	// The last page disables next: a press there does nothing.
	next = find(tree.NextButton)
	clickAt(in, next.Rect.X+next.Rect.W/2, next.Rect.Y+next.Rect.H/2)
	if got := pg.Page.Get(); got != 9 {
		t.Fatalf("next on the last page = %v, want 9", got)
	}
}

// TestPaginationFitsANarrowWindow: a phone gives the row 320dp, and eight 40dp
// controls need 348; the controls shrink so the next arrow stays on screen.
func TestPaginationFitsANarrowWindow(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Pagination { id: p pages: 20 page: 2 width: 320 }
	}
}`, 320, 300)
	n, _ := win.tree.ByID("p")
	pg := n.(*tree.Pagination)
	box := absoluteRect(pg.Node())
	buttons := pg.Buttons(box)
	if len(buttons) < 2 {
		t.Fatalf("only %d buttons", len(buttons))
	}
	first, last := buttons[0], buttons[len(buttons)-1]
	if first.Rect.X < box.X-0.5 {
		t.Errorf("the first control starts at %v, left of %v", first.Rect.X, box.X)
	}
	if last.Rect.Right() > box.Right()+0.5 {
		t.Errorf("the next arrow ends at %v, past %v", last.Rect.Right(), box.Right())
	}
	if last.Index != tree.NextButton {
		t.Errorf("the last control is %d, not the next arrow", last.Index)
	}
}
