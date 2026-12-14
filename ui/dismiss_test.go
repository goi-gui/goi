package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// swipeAt drags from the given point by dx,dy and releases.
func swipeAt(in *interactor, x, y, dx, dy float64) {
	in.MouseDown(x, y, 0, false)
	in.MouseMove(x+dx*0.25, y+dy*0.25)
	in.MouseMove(x+dx, y+dy)
	in.MouseUp(x+dx, y+dy, 0)
}

// dismissFixture builds a row wrapped in a horizontal Dismissible.
func dismissFixture(t *testing.T) (*interactor, *tree.Dismissible, *tree.Button) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		width: 400 height: 300
		Dismissible {
			id: d
			width: 300 height: 80
			Button { id: row label: "Swipe me" width: 100% height: 80 }
		}
	}
}`, 400, 300)
	d := MustByID[*Dismissible](win, "d")
	row := MustByID[*Button](win, "row")
	return in, d, row
}

// TestDismissibleSwipePastThreshold: a swipe past 40% follows the finger, slides
// off on release, hides the wrapper and reports the direction; the row click is
// suppressed by the swipe.
func TestDismissibleSwipePastThreshold(t *testing.T) {
	in, d, row := dismissFixture(t)
	var dirs []string
	d.OnDismiss(func(dir string) { dirs = append(dirs, dir) })
	var clicks int
	row.OnClick(func(ClickEvent) { clicks++ })
	r := absoluteRect(row)
	in.MouseDown(r.X+100, r.Y+40, 0, false)
	in.MouseMove(r.X+120, r.Y+40)
	in.MouseMove(r.X-40, r.Y+40)
	if d.OffsetX != -140 {
		t.Fatalf("drag offset = %v, want -140", d.OffsetX)
	}
	in.MouseUp(r.X-40, r.Y+40, 0)
	if clicks != 0 {
		t.Fatalf("the swipe clicked the row %d times", clicks)
	}
	if len(dirs) != 0 {
		t.Fatal("Dismiss fired before the slide finished")
	}
	in.tickDismiss(0.25)
	if len(dirs) != 1 || dirs[0] != "left" {
		t.Fatalf("dismissed = %v, want [left]", dirs)
	}
	if d.Visible() || d.OffsetX != 0 {
		t.Fatalf("after dismissal: visible=%v offset=%v", d.Visible(), d.OffsetX)
	}
}

// TestDismissibleShortSwipeSnapsBack: a swipe short of the threshold slides back
// and leaves the row alone.
func TestDismissibleShortSwipeSnapsBack(t *testing.T) {
	in, d, row := dismissFixture(t)
	var dirs []string
	d.OnDismiss(func(dir string) { dirs = append(dirs, dir) })
	r := absoluteRect(row)
	swipeAt(in, r.X+100, r.Y+40, -30, 0)
	in.tickDismiss(0.25)
	if len(dirs) != 0 {
		t.Fatalf("a short swipe dismissed: %v", dirs)
	}
	if !d.Visible() || d.OffsetX != 0 || d.OffsetY != 0 {
		t.Fatalf("after snap back: visible=%v offset=(%v,%v)", d.Visible(), d.OffsetX, d.OffsetY)
	}
}

// TestDismissibleDirectionBlocksOpposite: a direction: left row ignores a swipe
// to the right and never moves.
func TestDismissibleDirectionBlocksOpposite(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		width: 400 height: 300
		Dismissible {
			id: d
			direction: left
			width: 300 height: 80
			Button { id: row label: "Swipe me" width: 100% height: 80 }
		}
	}
}`, 400, 300)
	d := MustByID[*Dismissible](win, "d")
	row := MustByID[*Button](win, "row")
	r := absoluteRect(row)
	swipeAt(in, r.X+100, r.Y+40, 120, 0)
	in.tickDismiss(0.25)
	if d.OffsetX != 0 || !d.Visible() {
		t.Fatalf("an opposite swipe moved the row: offset=%v visible=%v", d.OffsetX, d.Visible())
	}
}

// TestDismissibleReducedMotion: with reduced motion the slide is cut and the
// dismissal lands on release.
func TestDismissibleReducedMotion(t *testing.T) {
	in, d, row := dismissFixture(t)
	in.tree.SetReducedMotion(true)
	var dir string
	d.OnDismiss(func(v string) { dir = v })
	r := absoluteRect(row)
	swipeAt(in, r.X+100, r.Y+40, -160, 0)
	if dir != "left" || d.Visible() {
		t.Fatalf("reduced motion dismiss: dir=%q visible=%v", dir, d.Visible())
	}
}

// refreshFixture builds a scrolling column wrapped in a RefreshIndicator.
func refreshFixture(t *testing.T) (*interactor, *tree.RefreshIndicator, *tree.Column) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	RefreshIndicator {
		id: r
		width: 300 height: 300
		Column {
			id: page
			width: 300 height: 300
			scroll: true
			Text { text: "one" height: 40 }
			Text { text: "two" height: 700 }
		}
	}
}`, 300, 300)
	return in, MustByID[*RefreshIndicator](win, "r"), MustByID[*Column](win, "page")
}

// TestRefreshIndicatorPullAndComplete: pulling past the threshold fires Refresh,
// shows the spinner and spins until the app clears refreshing.
func TestRefreshIndicatorPullAndComplete(t *testing.T) {
	in, ri, _ := refreshFixture(t)
	var refreshes int
	ri.OnRefresh(func() { refreshes++ })
	in.MouseDown(150, 40, 0, false)
	in.MouseMove(150, 90)
	in.MouseMove(150, 200)
	if ri.Pull <= tree.RefreshThreshold {
		t.Fatalf("pull = %v, want past %v", ri.Pull, tree.RefreshThreshold)
	}
	in.MouseUp(150, 200, 0)
	if refreshes != 1 {
		t.Fatalf("refreshes = %d, want 1", refreshes)
	}
	if !ri.Refreshing.Get() || ri.Pull != 0 {
		t.Fatalf("after release: refreshing=%v pull=%v", ri.Refreshing.Get(), ri.Pull)
	}
	ri.Refreshing.Set(false)
	if ri.Refreshing.Get() {
		t.Fatal("refreshing did not clear")
	}
}

// TestRefreshIndicatorShortPull: a pull below the threshold drops back without
// firing Refresh.
func TestRefreshIndicatorShortPull(t *testing.T) {
	in, ri, _ := refreshFixture(t)
	var refreshes int
	ri.OnRefresh(func() { refreshes++ })
	in.MouseDown(150, 40, 0, false)
	in.MouseMove(150, 60)
	in.MouseMove(150, 90)
	if ri.Pull <= 0 || ri.Pull >= tree.RefreshThreshold {
		t.Fatalf("pull = %v, want between 0 and threshold", ri.Pull)
	}
	in.MouseMove(150, 40)
	in.MouseUp(150, 40, 0)
	if refreshes != 0 {
		t.Fatalf("a short pull refreshed %d times", refreshes)
	}
	if ri.Refreshing.Get() || ri.Pull != 0 {
		t.Fatalf("after short pull: refreshing=%v pull=%v", ri.Refreshing.Get(), ri.Pull)
	}
}

// TestRefreshIndicatorScrollsBeforePulling: with the list scrolled down, a
// downward drag scrolls back to the top first instead of pulling immediately.
func TestRefreshIndicatorScrollsBeforePulling(t *testing.T) {
	in, ri, page := refreshFixture(t)
	page.Base().SetScrollOffsetForBy(tree.AxisY, 100, false)
	in.MouseDown(150, 40, 0, false)
	in.MouseMove(150, 70)
	if ri.Pull != 0 {
		t.Fatalf("pull started while the list could still scroll: %v", ri.Pull)
	}
	in.MouseMove(150, 90)
	in.MouseUp(150, 90, 0)
	if ri.Pull != 0 {
		t.Fatalf("pull stuck after scrolling: %v", ri.Pull)
	}
}

// TestRefreshIndicatorClaimsNestedOuterScroll: a pull on the inner list at its
// top starts a refresh instead of scrolling the outer page up.
func TestRefreshIndicatorClaimsNestedOuterScroll(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		id: outer
		width: 300 height: 300
		scroll: true
		Text { text: "above" height: 100 }
		RefreshIndicator {
			id:     r
			height: 200
			Column {
				id: page
				width: 300 height: 200
				scroll: true
				Text { text: "one" height: 600 }
			}
		}
		Text { text: "below" height: 100 }
	}
}`, 300, 300)
	outer := MustByID[*Column](win, "outer")
	ri := MustByID[*RefreshIndicator](win, "r")
	page := MustByID[*Column](win, "page")
	outer.Base().SetScrollOffsetForBy(tree.AxisY, 100, false)
	r := absoluteRect(page)
	in.MouseDown(r.X+100, r.Y+10, 0, false)
	in.MouseMove(r.X+100, r.Y+60)
	in.MouseMove(r.X+100, r.Y+120)
	if ri.Pull <= 0 {
		t.Fatalf("inner pull = %v, want above zero", ri.Pull)
	}
	if got := outer.Base().ScrollOffsetFor(tree.AxisY); got != 100 {
		t.Fatalf("outer page scrolled to %v during a refresh pull", got)
	}
	in.MouseUp(r.X+100, r.Y+120, 0)
}
