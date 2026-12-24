package ui

import (
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/tree"
)

// TestTouchpadFlingCoasts checks that a touchpad gesture keeps scrolling for a
// moment and then stops on its own, so the loop can sleep. A wheel notch does
// not coast; that is TestWheelNotchDoesNotFling.
func TestTouchpadFlingCoasts(t *testing.T) {
	_, _, in := inputFixture(t, `Window { Column {
		scroll: true
		width: 100
		height: 60
		Rectangle { width: 100 height: 600 background: #ff0000 }
	} }`, 200, 200)
	in.cursorX, in.cursorY = 10, 10
	in.Scroll(0, -0.4, false) // a fraction of a notch: a touchpad, not a wheel
	n := in.flingNode
	if n == nil {
		t.Fatal("a touchpad step did not start a fling")
	}
	time.Sleep(10 * time.Millisecond)
	before := n.Base().ScrollOffset()
	if !in.tickFling(0.016) {
		t.Fatal("the fling did not ask for a frame")
	}
	if n.Base().ScrollOffset() <= before {
		t.Fatalf("offset did not advance: %v", n.Base().ScrollOffset())
	}
	for k := 0; k < 200 && in.tickFling(0.016); k++ {
	}
	if in.flingNode != nil {
		t.Fatal("the fling never stopped")
	}
}

// TestScrollbarDragMovesThePage checks that grabbing the thumb and pulling it
// down scrolls the area, and that hideScrollbar removes the grab target.
func TestScrollbarDragMovesThePage(t *testing.T) {
	src := `Window { Column {
		id: page
		scroll: true
		autoHideScrollbar: false
		width: 100
		height: 100
		Rectangle { width: 100 height: 400 background: #ff0000 }
	} }`
	_, win, in := inputFixture(t, src, 100, 100)
	page := MustByID[*Column](win, "page")
	b := page.Base()
	inner := tree.Rect{X: 0, Y: 0, W: 100, H: 100}
	thumb, ok := b.ScrollbarThumb(inner)
	if !ok {
		t.Fatal("no thumb")
	}
	// Press the middle of the thumb and pull it to the bottom of the track.
	grabY := thumb.Y + thumb.H/2
	in.MouseDown(thumb.X+2, grabY, 0, false)
	if in.scrollbar == nil {
		t.Fatalf("press on the thumb did not grab it (thumb %+v)", thumb)
	}
	trackBottom := inner.Bottom() - thumb.H/2
	in.MouseMove(thumb.X+2, trackBottom)
	in.MouseUp(thumb.X+2, trackBottom, 0)
	if got, want := b.ScrollOffset(), b.ScrollMax(); got != want {
		t.Fatalf("offset = %v, want the end %v", got, want)
	}

	// A hidden bar is not a grab target.
	hidden := `Window { Column {
		id: page
		scroll: true
		autoHideScrollbar: false
		hideScrollbar: true
		width: 100
		height: 100
		Rectangle { width: 100 height: 400 background: #ff0000 }
	} }`
	_, win2, in2 := inputFixture(t, hidden, 100, 100)
	page2 := MustByID[*Column](win2, "page")
	if _, ok := page2.Base().ScrollbarThumb(inner); !ok {
		t.Fatal("geometry should still exist")
	}
	in2.MouseDown(96, 10, 0, false)
	if in2.scrollbar != nil {
		t.Fatal("a hidden bar still grabbed the press")
	}
}

// TestTouchScrollbarShowsWhileScrolling: a touch tap does not mark hover, so
// the bar stays down until a drag scrolls, and a real mouse restores hover.
func TestTouchScrollbarShowsWhileScrolling(t *testing.T) {
	src := `Window { Column {
		id: page
		scroll: true
		width: 100
		height: 100
		Rectangle { width: 100 height: 400 background: #ff0000 }
	} }`
	_, win, in := inputFixture(t, src, 100, 100)
	page := MustByID[*Column](win, "page")
	b := page.Base()
	in.PointerTouch(true)
	in.MouseMove(50, 50)
	if b.ScrollbarHover() || b.ScrollbarVisible() {
		t.Fatal("a touch move marked the scrollbar hovered")
	}
	in.MouseDown(50, 50, 0, false)
	in.MouseUp(50, 50, 0)
	if b.ScrollbarVisible() {
		t.Fatal("a touch tap left the scrollbar visible")
	}
	in.MouseDown(50, 80, 0, false)
	in.MouseMove(50, 40)
	if b.ScrollOffset() == 0 {
		t.Fatal("touch drag did not scroll")
	}
	if !b.ScrollbarVisible() || b.ScrollbarHover() {
		t.Fatal("touch drag did not show the bar without hover")
	}
	in.MouseUp(50, 40, 0)
	in.PointerTouch(false)
	in.MouseMove(50, 50)
	if !b.ScrollbarHover() || !b.ScrollbarVisible() {
		t.Fatal("real mouse hover did not show the bar")
	}
}

// TestScrollbarAutohideFollowsPointer pins the default: the bar is down until
// the pointer enters the area or the area scrolls.
func TestScrollbarAutohideFollowsPointer(t *testing.T) {
	src := `Window { Column {
		id: page
		scroll: true
		width: 100
		height: 100
		Rectangle { width: 100 height: 400 background: #ff0000 }
	} }`
	_, win, in := inputFixture(t, src, 100, 100)
	page := MustByID[*Column](win, "page")
	b := page.Base()
	if b.ScrollbarVisible() {
		t.Fatal("bar visible before the pointer arrived")
	}
	in.MouseMove(50, 50)
	if !b.ScrollbarHover() || !b.ScrollbarVisible() {
		t.Fatal("bar not visible while the pointer is inside")
	}
	in.MouseLeave()
	if b.ScrollbarHover() {
		t.Fatal("hover survived the pointer leaving the window")
	}
	// A scroll re-shows it for the grace period even with the pointer outside.
	b.ShowScrollbar()
	if !b.ScrollbarVisible() {
		t.Fatal("a scroll did not show the bar")
	}
}

// TestOpacityPercent checks that a percentage is accepted for opacity and
// resolves against the 0..1 range during layout.
func TestOpacityPercent(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
		Column {
			id: page
			opacity: 50%
		}
	}`, 100, 100)
	if got := MustByID[*Column](win, "page").Base().Opacity(); got != 0.5 {
		t.Fatalf("opacity = %v, want 0.5", got)
	}
}

// TestScrollHitReachesTheEndEdge checks hit-testing uses the same clip as
// paint: the end padding is not a dead band, so a point in the bottom gutter
// still belongs to the overflowing content.
func TestScrollHitReachesTheEndEdge(t *testing.T) {
	_, _, in := inputFixture(t, `Window { Column {
		id: page
		scroll: true
		padding: 10
		width: 100
		height: 100
		Rectangle { id: body width: 80 height: 300 background: #ff0000 }
	} }`, 100, 100)
	if got := in.hit(50, 95); got == nil || got.Kind() != "Rectangle" {
		t.Fatalf("hit at the bottom edge = %v, want the scrolled body", got)
	}
	if got := in.hit(5, 50); got == nil || got.Kind() != "Column" {
		t.Fatalf("hit in the left padding = %v, want the page", got)
	}
}

// inTableRow reports whether n sits inside a TableRow.
func inTableRow(n tree.Node) bool {
	for ; n != nil; n = n.Base().Parent() {
		if n.Kind() == "TableRow" {
			return true
		}
	}
	return false
}

// TestStickyHeaderKeepsRowsOutOfTheBand guards the clip the paint and hit tests
// share: a row scrolled under a sticky header must not take a press meant for
// the header, while a row below the band stays clickable.
func TestStickyHeaderKeepsRowsOutOfTheBand(t *testing.T) {
	_, win, in := inputFixture(t, `Window { Table {
		id: t
		width: 200
		height: 100
		scroll: true
		stickyHeader: true
		TableColumn { label: "Name" width: 200 }
		TableRow { TableCell { value: "a" Text { text: "a" } } }
		TableRow { TableCell { value: "b" Text { text: "b" } } }
		TableRow { TableCell { value: "c" Text { text: "c" } } }
	} }`, 200, 200)
	table := MustByID[*Table](win, "t")
	table.Base().SetScrollOffsetFor(tree.AxisY, 60)
	if got := in.hit(100, 20); inTableRow(got) {
		t.Fatalf("hit %s: a row took a press inside the sticky header", got.Kind())
	}
	if got := in.hit(100, 50); !inTableRow(got) {
		t.Fatalf("hit %v, want a row below the header", got)
	}
}

// TestSidewaysDragDoesNotScrollThePage is the carousel drift: a horizontal drag
// carries a few pixels of vertical movement, and without an axis lock those
// pixels walked the page the strip sits in.
func TestSidewaysDragDoesNotScrollThePage(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
		Column {
			id:     page
			scroll: true
			width:  400
			height: 300

			Row {
				id:     strip
				scroll: true
				width:  300
				height: 100

				Rectangle { width: 900 height: 90 background: #00ff00 }
			}

			Rectangle { width: 300 height: 800 background: #ff0000 }
		}
	}`, 400, 300)
	page := MustByID[*Column](win, "page").Base()
	strip := MustByID[*Row](win, "strip").Base()

	// Mostly sideways, with the few pixels down a hand always adds.
	in.MouseDown(200, 40, 0, false)
	in.MouseMove(120, 34)
	in.MouseMove(60, 32)
	in.MouseUp(60, 32, 0)

	if got := page.ScrollOffset(); got != 0 {
		t.Fatalf("the page scrolled to %v during a sideways drag", got)
	}
	if got := strip.ScrollOffset(); got <= 0 {
		t.Fatalf("the strip did not scroll: %v", got)
	}

	// A vertical drag still moves the page, and leaves the strip alone.
	in.MouseDown(380, 280, 0, false)
	in.MouseMove(384, 200)
	in.MouseUp(384, 200, 0)
	if got := page.ScrollOffset(); got <= 0 {
		t.Fatalf("a vertical drag did not scroll the page: %v", got)
	}
}

// TestDragScrollCoasts checks that releasing a touch-style drag keeps the
// scroll moving with decaying momentum instead of stopping under the finger.
func TestDragScrollCoasts(t *testing.T) {
	_, win, in := inputFixture(t, `Window { Column {
		id: page
		scroll: true
		autoHideScrollbar: false
		width: 100
		height: 100
		Rectangle { width: 100 height: 2000 background: #ff0000 }
	} }`, 100, 100)
	page := MustByID[*Column](win, "page")
	b := page.Base()
	in.MouseDown(50, 80, 0, false)
	in.MouseMove(50, 70)
	in.MouseMove(50, 40)
	in.MouseMove(50, 10)
	atRelease := b.ScrollOffset()
	if atRelease <= 0 {
		t.Fatalf("drag did not scroll: offset=%v", atRelease)
	}
	in.MouseUp(50, 10, 0)
	if in.flingNode == nil {
		t.Fatal("releasing a drag did not start a coast")
	}
	prev := atRelease
	haveDelta := false
	lastDelta := 0.0
	for k := 0; k < 200 && in.tickFling(0.016); k++ {
		cur := b.ScrollOffset()
		delta := cur - prev
		if delta <= 0 {
			continue
		}
		if haveDelta && delta > lastDelta+0.01 {
			t.Fatalf("coast sped up: delta=%v last=%v", delta, lastDelta)
		}
		lastDelta, haveDelta, prev = delta, true, cur
	}
	if in.flingNode != nil {
		t.Fatal("drag coast never stopped")
	}
	if b.ScrollOffset() <= atRelease {
		t.Fatalf("coast did not advance beyond release offset %v (now %v)", atRelease, b.ScrollOffset())
	}
}

// TestDragScrollPauseKillsCoast checks that holding still before lifting does
// not fling the content after the finger stops.
func TestDragScrollPauseKillsCoast(t *testing.T) {
	_, win, in := inputFixture(t, `Window { Column {
		id: page
		scroll: true
		width: 100
		height: 100
		Rectangle { width: 100 height: 2000 background: #ff0000 }
	} }`, 100, 100)
	page := MustByID[*Column](win, "page")
	in.MouseDown(50, 80, 0, false)
	in.MouseMove(50, 60)
	in.MouseMove(50, 30)
	time.Sleep(130 * time.Millisecond)
	in.MouseUp(50, 30, 0)
	if in.flingNode != nil {
		t.Fatal("a paused drag still flung")
	}
	if page.Base().ScrollOffset() <= 0 {
		t.Fatal("the paused drag did not keep its position")
	}
}
