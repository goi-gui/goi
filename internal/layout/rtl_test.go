package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestRTLRunsRowsFromTheRight: a right-to-left window puts the first row child
// on the right and mirrors the column's cross-axis start.
func TestRTLRunsRowsFromTheRight(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		Row {
			id:    row
			width: 300
			spacing: 10
			Rectangle { id: a width: 40 height: 20 }
			Rectangle { id: b width: 40 height: 20 }
			Rectangle { id: c width: 40 height: 20 }
		}
		Column {
			id:  col
			width: 300
			Rectangle { id: d width: 40 height: 20 }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	bounds := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	if got := bounds("a"); got.X != 260 {
		t.Fatalf("a.X = %v, want 260", got.X)
	}
	if got := bounds("b"); got.X != 210 {
		t.Fatalf("b.X = %v, want 210", got.X)
	}
	if got := bounds("c"); got.X != 160 {
		t.Fatalf("c.X = %v, want 160", got.X)
	}
	if got := bounds("d"); got.X != 260 {
		t.Fatalf("column start child x = %v, want the right edge 260", got.X)
	}
}

// TestRTLTabsAndSplit: equal columns and a split view start from the right.
func TestRTLTabsAndSplit(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		Tabs {
			id:     tabs
			width:  300
			height: 40
			Tab { id: one label: "One" }
			Tab { id: two label: "Two" }
			Tab { id: three label: "Three" }
		}
		SplitView {
			id:      split
			width:   300
			height:  100
			ratio:   0.5
			Column { id: left width: 100% height: 100% }
			Column { id: right width: 100% height: 100% }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	bounds := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	if got := bounds("one").X; got != 200 {
		t.Fatalf("the first tab is at %v, want the 200 right slot", got)
	}
	// Pane 0 is the sidebar, now on the right of the divider.
	left, right := bounds("left"), bounds("right")
	if left.X <= right.X {
		t.Fatalf("split panes: left %+v, right %+v", left, right)
	}
	n, _ := tr.ByID("split")
	sv := n.(*tree.SplitView)
	start, _, end := sv.Panes(sv.Bounds())
	// Child boxes are relative to the split view, so compare the horizontal
	// frame only.
	if left.X != start.X || left.W != start.W || right.X != end.X || right.W != end.W {
		t.Fatalf("panes: left %+v right %+v, want start %+v end %+v", left, right, start, end)
	}
}

// TestLTRIsUnchanged: the default window direction keeps the old order.
func TestLTRIsUnchanged(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Row {
		width: 300
		Rectangle { id: a width: 40 height: 20 }
		Rectangle { id: b width: 40 height: 20 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	for id, want := range map[string]float64{"a": 0, "b": 40} {
		n, _ := tr.ByID(id)
		if got := n.Base().Bounds().X; got != want {
			t.Fatalf("%s.X = %v, want %v", id, got, want)
		}
	}
}

// TestRTLPanelsHangFromTheRight: a menu panel lines up with its title's right
// edge, and a popover's start is the right edge of its anchor.
func TestRTLPanelsHangFromTheRight(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		Menubar {
			width: 300
			MenuButton {
				id:    file
				label: "File"
				$menu { Menu { MenuItem { label: "New" } } }
			}
		}
		Popover {
			id:    pop
			width: 200
			align: start
			Text { text: "Anchor" }
			$popover { Card { width: 100 height: 40 } }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	n, _ := tr.ByID("file")
	file := n.(*tree.MenuButton)
	if file.Panel == nil {
		t.Fatal("no menu panel")
	}
	pb := file.Panel.Base().Bounds()
	if d := pb.Right() - file.Bounds().W; d > 0.01 || d < -0.01 {
		t.Fatalf("menu panel right = %v, want the title width %v", pb.Right(), file.Bounds().W)
	}
	n, _ = tr.ByID("pop")
	pop := n.(*tree.Popover)
	if pop.Panel == nil {
		t.Fatal("no popover panel")
	}
	pb = pop.Panel.Base().Bounds()
	// The anchor is the popover's first child, and it spans the box.
	if d := pb.Right() - pop.Bounds().W; d > 0.01 || d < -0.01 {
		t.Fatalf("popover panel right = %v, want the anchor right %v", pb.Right(), pop.Bounds().W)
	}
}
