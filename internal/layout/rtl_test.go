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

// TestRTLWrapAndGridStartOnTheRight: wrap runs and grid columns begin at the
// right edge, and a cell's start/end alignment swaps with them.
func TestRTLWrapAndGrid(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		width: 300
		Wrap {
			width: 300
			Rectangle { id: a width: 80 height: 20 }
			Rectangle { id: b width: 80 height: 20 }
			Rectangle { id: c width: 80 height: 20 }
		}
		Grid {
			width: 300
			columns: 2
			spacing: 10
			Rectangle { id: d width: 40 height: 20 }
			Rectangle { id: e width: 40 height: 20 }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 400)
	x := func(id string) float64 {
		n, _ := tr.ByID(id)
		return n.Base().Bounds().X
	}
	if a, b, c := x("a"), x("b"), x("c"); a != 220 || b != 140 || c != 60 {
		t.Fatalf("wrap x = %v, %v, %v; want 220, 140, 60", a, b, c)
	}
	if d, e := x("d"), x("e"); !(d > e) || d > 260 {
		t.Fatalf("grid x = %v, %v; want the first cell right of the second", d, e)
	}
}

// TestRTLTableColumnsStartOnTheRight: the first column and its cells take the
// right edge, and a cell's content is mirrored inside its own box.
func TestRTLTableColumnsStartOnTheRight(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Table {
		width: 300
		TableColumn { id: c1 label: "One" width: 100 }
		TableColumn { id: c2 label: "Two" width: 100 }
		TableRow {
			TableCell { id: cell1 Text { id: txt1 text: "A" } }
			TableCell { id: cell2 Text { id: txt2 text: "B" } }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 300)
	box := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	if c1, c2 := box("c1"), box("c2"); c1.X <= c2.X {
		t.Fatalf("columns: first %+v, second %+v", c1, c2)
	}
	if a, b := box("cell1"), box("cell2"); a.X <= b.X {
		t.Fatalf("cells: first %+v, second %+v", a, b)
	}
	txt := box("txt1")
	if txt.X < 50 || txt.X+txt.W > 100 {
		t.Fatalf("cell text %+v is not on the trailing side of its 100dp cell", txt)
	}
}

// TestRTLHorizontalScrollStartsAtTheRight: an overflowing row keeps its first
// child at the right of the content, and offset zero shows that end.
func TestRTLHorizontalScrollStartsAtTheRight(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		Row {
			id: r
			width: 100
			height: 40
			scroll: true
			Button { id: a width: 80 height: 40 label: "A" }
			Button { id: b width: 80 height: 40 label: "B" }
			Button { id: c width: 80 height: 40 label: "C" }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 200, 200)
	n, _ := tr.ByID("r")
	row := n.(*tree.Row)
	x := func(id string) float64 {
		n, _ := tr.ByID(id)
		return n.Base().Bounds().X
	}
	if a, b, c := x("a"), x("b"), x("c"); a != 160 || b != 80 || c != 0 {
		t.Fatalf("row x = %v, %v, %v; want 160, 80, 0", a, b, c)
	}
	if max := row.Base().ScrollMaxFor(tree.AxisX); max != 140 {
		t.Fatalf("scroll max = %v, want 140", max)
	}
	sx, _ := row.Base().ScrollShift()
	if sx != -140 {
		t.Fatalf("scroll shift at offset 0 = %v, want -140", sx)
	}
	if thumb, ok := row.Base().ScrollbarThumbFor(row.Bounds(), tree.AxisX); !ok || thumb.X <= 0 {
		t.Fatalf("thumb = %+v, %v; want it on the right", thumb, ok)
	}
}

// TestRTLCarouselStartsOnTheRight: the first carousel card sits at the right
// edge and later cards run leftwards, with the RTL scroll shift showing the
// right end at offset zero.
func TestRTLCarouselStartsOnTheRight(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Carousel {
		id:      c
		width:   300
		height:  100
		spacing: 0
		shrink:  0.8
		CarouselItem { id: a width: 200 height: 100 }
		CarouselItem { id: b width: 200 height: 100 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	na, _ := tr.ByID("a")
	nb, _ := tr.ByID("b")
	nc, _ := tr.ByID("c")
	a, b, c := na.Base().Bounds(), nb.Base().Bounds(), nc.Base()
	if a.X <= b.X {
		t.Fatalf("RTL carousel: first card at %v is not right of the second at %v", a.X, b.X)
	}
	if b.X < 0 {
		t.Fatalf("the second card starts at %v, before the content origin", b.X)
	}
	shiftX, _ := c.ScrollShift()
	if shiftX >= 0 {
		t.Fatalf("RTL carousel scroll shift = %v, want the right edge shown at offset 0", shiftX)
	}
}

func TestRTLGridStartAlignment(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Grid {
		width: 300
		columns: 2
		spacing: 10
		Rectangle { id: narrow width: 40 height: 20 alignSelf: start }
		Rectangle { id: other width: 40 height: 20 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 100)
	n, _ := tr.ByID("narrow")
	got := n.Base().Bounds()
	if got.X != 260 {
		t.Fatalf("RTL grid start cell x = %v, want the right edge of its 145dp cell (260)", got.X)
	}
}
