package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// ratingFixture builds a five-star row at two stars.
func ratingFixture(t *testing.T, extra string) (*interactor, *tree.Rating) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		Rating { id: r value: 2 stars: 5 `+extra+` }
	}
}`, 300, 200)
	n, ok := win.tree.ByID("r")
	if !ok {
		t.Fatal("no rating")
	}
	return in, n.(*tree.Rating)
}

// TestRatingPicksAStar: a press on a star writes its value and reports it, and
// the arrow keys move by one.
func TestRatingPicksAStar(t *testing.T) {
	in, rt := ratingFixture(t, "")
	var values []float64
	rt.Change.On(func(v float64) { values = append(values, v) })
	box := absoluteRect(rt.Node())

	fourth := box.X + 3*(tree.RatingStar+tree.RatingGap) + tree.RatingStar/2
	clickAt(in, fourth, box.Y+tree.RatingStar/2)
	if got := rt.RatingValue(); got != 4 {
		t.Fatalf("value = %d, want 4", got)
	}
	if len(values) != 1 || values[0] != 4 {
		t.Fatalf("Change = %v, want [4]", values)
	}
	in.key(tree.KeyRight, tree.Mods{})
	if got := rt.RatingValue(); got != 5 {
		t.Fatalf("after Right = %d, want 5", got)
	}
	in.key(tree.KeyLeft, tree.Mods{})
	if got := rt.RatingValue(); got != 4 {
		t.Fatalf("after Left = %d, want 4", got)
	}
	// The row clamps at its ends.
	in.key(tree.KeyRight, tree.Mods{})
	in.key(tree.KeyRight, tree.Mods{})
	if got := rt.RatingValue(); got != 5 {
		t.Fatalf("value past the last star = %d, want 5", got)
	}
}

// TestRatingReadOnly: a read-only row shows the score and refuses changes.
func TestRatingReadOnly(t *testing.T) {
	in, rt := ratingFixture(t, "readOnly: true")
	box := absoluteRect(rt.Node())
	clickAt(in, box.X+tree.RatingStar/2, box.Y+tree.RatingStar/2)
	if got := rt.RatingValue(); got != 2 {
		t.Fatalf("read-only value = %d, want 2", got)
	}
}
