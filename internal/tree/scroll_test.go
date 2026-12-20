package tree_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// scrollTree lays out a 200x200 scrolling column holding ten 40dp rows, so the
// content is twice the viewport.
func scrollTree(t *testing.T) (*tree.Tree, *tree.NodeBase) {
	t.Helper()
	tr, diag := tree.BuildSource([]byte(`Window {
		Column {
			id:             scroller
			width:          200
			height:         200
			scroll:         true
			for i := range 10 {
				Text { key: i text: "row" height: 40 }
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 400)
	n, ok := tr.ByID("scroller")
	if !ok {
		t.Fatal("no scroller")
	}
	return tr, n.Base()
}

func TestScrollOffsetsClampToTheContent(t *testing.T) {
	_, s := scrollTree(t)
	if got := s.ScrollMax(); got != 200 {
		t.Fatalf("scroll max = %v, want 200", got)
	}
	s.SetScrollOffset(50)
	if got := s.ScrollOffset(); got != 50 {
		t.Fatalf("offset = %v, want 50", got)
	}
	s.SetScrollOffset(1000)
	if got := s.ScrollOffset(); got != 200 {
		t.Fatalf("offset = %v, want it clamped to the max", got)
	}
	s.SetScrollOffset(-5)
	if got := s.ScrollOffset(); got != 0 {
		t.Fatalf("offset = %v, want it clamped to zero", got)
	}
}

func TestScrollEdgesAndProgress(t *testing.T) {
	_, s := scrollTree(t)
	if !s.ScrollAtStart() || s.ScrollAtEnd() {
		t.Fatalf("at start: start=%v end=%v", s.ScrollAtStart(), s.ScrollAtEnd())
	}
	s.SetScrollOffset(s.ScrollMax())
	if s.ScrollAtStart() || !s.ScrollAtEnd() {
		t.Fatalf("at end: start=%v end=%v", s.ScrollAtStart(), s.ScrollAtEnd())
	}
}

func TestScrollOverscrollRoundTrip(t *testing.T) {
	_, s := scrollTree(t)
	s.SetOverscroll(tree.AxisY, 12)
	if v, axis := s.Overscroll(); v != 12 || axis != tree.AxisY {
		t.Fatalf("overscroll = (%v, %v)", v, axis)
	}
	s.ClearOverscroll()
	if v, _ := s.Overscroll(); v != 0 {
		t.Fatalf("overscroll = %v after clear", v)
	}
}

func TestScrollToNthChild(t *testing.T) {
	_, s := scrollTree(t)
	// Child indexes are 1-based.
	if !s.ScrollToNthChild(6) {
		t.Fatal("could not scroll to the sixth row")
	}
	if got := s.ScrollOffset(); got <= 0 || got > s.ScrollMax() {
		t.Fatalf("offset = %v, want it inside the content", got)
	}
	if !s.ScrollToNthChild(1) {
		t.Fatal("could not scroll back to the first row")
	}
	if got := s.ScrollOffset(); got != 0 {
		t.Fatalf("offset = %v after scrolling to the first row", got)
	}
	if s.ScrollToNthChild(0) || s.ScrollToNthChild(99) {
		t.Fatal("scrolled to a row that does not exist")
	}
}

func TestAutoScrollFollowsTheContent(t *testing.T) {
	tr, s := scrollTree(t)
	s.AutoScroll(true)
	if !s.AutoScrollEnabled() {
		t.Fatal("auto scroll did not turn on")
	}
	tr.ApplyAutoScroll()
	if !s.ScrollAtEnd() {
		t.Fatalf("offset = %v, want the end after auto scroll", s.ScrollOffset())
	}
	s.AutoScroll(false)
	if s.AutoScrollEnabled() {
		t.Fatal("auto scroll did not turn off")
	}
}
