package layout

import (
	"testing"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

func build(t *testing.T, src string) *tree.Tree {
	t.Helper()
	f, diag := syntax.Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	return tr
}

// bounds returns the rect of the node with the given id.
func bounds(t *testing.T, tr *tree.Tree, id string) tree.Rect {
	t.Helper()
	n, ok := tr.ByID(id)
	if !ok {
		t.Fatalf("no node %q", id)
	}
	return n.Base().Bounds()
}

func want(t *testing.T, got tree.Rect, x, y, w, h float64) {
	t.Helper()
	const eps = 0.001
	if abs(got.X-x) > eps || abs(got.Y-y) > eps || abs(got.W-w) > eps || abs(got.H-h) > eps {
		t.Fatalf("rect = %+v, want {%v %v %v %v}", got, x, y, w, h)
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func TestComponentVisible(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Button { id: b label: "hidden" visible: false }
			Text { id: t text: "shown" }
		}
	}`)
	e := New(nil)
	e.Layout(tr.Root, 400, 300)
	b, _ := tr.ByID("b")
	if b.Base().Visible() {
		t.Fatal("button should be hidden")
	}
	if got := bounds(t, tr, "t").Y; got != 0 {
		t.Fatalf("visible text y = %v, want 0", got)
	}

	b.Base().SetVisible(true)
	if _, dirty := b.Base().Dirty(); !dirty {
		t.Fatal("SetVisible should mark the tree dirty")
	}
	e.Layout(tr.Root, 400, 300)
	if !b.Base().Visible() {
		t.Fatal("button should be visible")
	}
	if got := bounds(t, tr, "t").Y; got != 40 {
		t.Fatalf("text y = %v, want 40 below the button", got)
	}
}

func TestResponsiveVisibleOnComponent(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Button { id: b label: "md" visible: { base: true, md: false } }
		}
	}`)
	e := New(nil)
	b, _ := tr.ByID("b")

	tr.ApplyBreakpoints(500)
	e.Layout(tr.Root, 400, 300)
	if !b.Base().Visible() {
		t.Fatal("button should be visible below md")
	}

	tr.ApplyBreakpoints(800)
	e.Layout(tr.Root, 400, 300)
	if b.Base().Visible() {
		t.Fatal("button should be hidden from md up")
	}
}

func TestPercentAndReferenceWidth(t *testing.T) {
	tr := build(t, `Window {
		Column {
			id: col
			padding: 10
			Rectangle { id: a width: 100 height: 10 }
			Rectangle { id: half width: 50% height: 10 }
			Rectangle { id: b width: a.width / 2 height: 10 }
			Rectangle { id: c width: (a.width + b.width) / 3 height: 10 }
			Rectangle { id: d width: a.width-8 height: 10 }
			Rectangle { id: e width: 50% - 10 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 200, 200)
	// Column content width is 180, so 50% is 90.
	want(t, bounds(t, tr, "half"), 10, 20, 90, 10)
	want(t, bounds(t, tr, "b"), 10, 30, 50, 10)
	want(t, bounds(t, tr, "c"), 10, 40, 50, 10)
	want(t, bounds(t, tr, "d"), 10, 50, 92, 10)
	want(t, bounds(t, tr, "e"), 10, 60, 80, 10)
}

// TestParentWidthInLayout: a child reads the box it lives in, including a
// parent whose own width is a percentage, in the pass that places it.
func TestParentWidthInLayout(t *testing.T) {
	tr := build(t, `Window {
		Column {
			id:    col
			width: 50%
			Row {
				id:     row
				width:  200
				height: 20
				Rectangle { id: half width: parent.parent.width / 2 height: 10 }
				Rectangle { id: quarter width: parent.width / 2 height: 10 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 400, 300)
	// col is 200 wide and the row is 200 too, so each half is 100.
	want(t, bounds(t, tr, "half"), 0, 0, 100, 10)
	want(t, bounds(t, tr, "quarter"), 100, 0, 100, 10)
}

func TestPercentHeight(t *testing.T) {
	tr := build(t, `Window {
		Rectangle { id: r width: 10 height: 25% }
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "r"), 0, 0, 10, 50)
}

func TestExpressionFollowsReferenceChange(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Rectangle { id: a width: 100 height: 10 }
			Rectangle { id: b width: a.width / 2 height: 10 }
		}
	}`)
	e := New(nil)
	e.Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "b"), 0, 10, 50, 10)

	a, _ := tr.ByID("a")
	a.Base().SetPropLiteral("width", &syntax.Number{Val: 80})
	e.Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "b"), 0, 10, 40, 10)
}

func TestReferenceCycleDoesNotHang(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Rectangle { id: a width: b.width height: 10 }
			Rectangle { id: b width: a.width height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
}

func TestResponsiveExpressionTier(t *testing.T) {
	tr := build(t, `Window {
		Rectangle { id: a width: 100 height: 10 }
		Rectangle { id: b width: { base: 40, md: a.width / 2 } height: 10 }
	}`)
	e := New(nil)
	tr.ApplyBreakpoints(800)
	e.Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "b"), 0, 0, 50, 10)

	tr.ApplyBreakpoints(500)
	e.Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "b"), 0, 0, 40, 10)
}

func TestColumnStacking(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Text { id: a width: 100 height: 10 }
			Text { id: b width: 50  height: 20 }
			Text { id: c width: 10  height: 30 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 100, 10)
	want(t, bounds(t, tr, "b"), 0, 10, 50, 20)
	want(t, bounds(t, tr, "c"), 0, 30, 10, 30)
}

func TestColumnSpacingAndPadding(t *testing.T) {
	tr := build(t, `Window {
		Column {
			padding: 10
			spacing: 4
			Text { id: a width: 100 height: 10 }
			Text { id: b width: 100 height: 20 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 10, 10, 100, 10)
	want(t, bounds(t, tr, "b"), 10, 24, 100, 20)
}

func TestRowHorizontal(t *testing.T) {
	tr := build(t, `Window {
		Row {
			spacing: 5
			Text { id: a width: 40 height: 10 }
			Text { id: b width: 60 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 40, 10)
	want(t, bounds(t, tr, "b"), 45, 0, 60, 10)
}

func TestCrossAxisAlignment(t *testing.T) {
	tr := build(t, `Window {
		Column {
			crossAxisAlign: center
			Text { id: a width: 100 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 100, 0, 100, 10)

	tr2 := build(t, `Window {
		Column {
			crossAxisAlign: end
			Text { id: a width: 100 height: 10 }
		}
	}`)
	New(nil).Layout(tr2.Root, 300, 200)
	want(t, bounds(t, tr2, "a"), 200, 0, 100, 10)
}

func TestAlignSelfOverridesParent(t *testing.T) {
	tr := build(t, `Window {
		Column {
			crossAxisAlign: end
			Text { id: a width: 100 height: 10 }
			Text { id: b width: 100 height: 10 alignSelf: start }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 200, 0, 100, 10)
	want(t, bounds(t, tr, "b"), 0, 10, 100, 10)
}

func TestFlexGrow(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Text { id: fixed width: 10 height: 20 }
			Text { id: grow  width: 10 height: 0 flex: 1 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "fixed"), 0, 0, 10, 20)
	want(t, bounds(t, tr, "grow"), 0, 20, 10, 180)
}

func TestFlexSharesRemainingSpace(t *testing.T) {
	tr := build(t, `Window {
		Row {
			Text { id: a width: 0 height: 10 flex: 1 }
			Text { id: b width: 0 height: 10 flex: 3 }
		}
	}`)
	New(nil).Layout(tr.Root, 400, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 100, 10)
	want(t, bounds(t, tr, "b"), 100, 0, 300, 10)
}

func TestMinMaxWidth(t *testing.T) {
	tr := build(t, `Window {
		Row {
			Text { id: a width: 0 height: 10 flex: 1 minWidth: 200 }
		}
	}`)
	New(nil).Layout(tr.Root, 100, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 200, 10)

	tr2 := build(t, `Window {
		Column {
			Text { id: a width: 900 height: 10 maxWidth: 250 }
		}
	}`)
	New(nil).Layout(tr2.Root, 1000, 200)
	want(t, bounds(t, tr2, "a"), 0, 0, 250, 10)
}

func TestMargin(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Text { id: a width: 100 height: 10 margin: 7 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 7, 7, 100, 10)
}

func TestStackOverlays(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			Rectangle { id: back }
			Rectangle { id: front width: 50 height: 50 }
		}
	}`)
	New(nil).Layout(tr.Root, 200, 100)
	want(t, bounds(t, tr, "back"), 0, 0, 200, 100)
	want(t, bounds(t, tr, "front"), 0, 0, 50, 50)
}

func TestStackCenter(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			crossAxisAlign: center
			mainAxisAlign: center
			Rectangle { id: box width: 40 height: 20 }
		}
	}`)
	New(nil).Layout(tr.Root, 200, 100)
	want(t, bounds(t, tr, "box"), 80, 40, 40, 20)
}

func TestInvisibleExcludedFromLayout(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Text { id: hidden width: 10 height: 100 visible: false }
			Text { id: shown  width: 10 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "shown"), 0, 0, 10, 10)
}

func TestNestedLayout(t *testing.T) {
	tr := build(t, `Window {
		Column {
			padding: 5
			Row {
				id: row
				height: 50
				padding: 2
				Text { id: a width: 20 height: 10 }
				Text { id: b width: 20 height: 10 }
			}
			Text { id: after width: 100 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "row"), 5, 5, 290, 50)
	want(t, bounds(t, tr, "a"), 2, 2, 20, 10)
	want(t, bounds(t, tr, "b"), 22, 2, 20, 10)
	want(t, bounds(t, tr, "after"), 5, 55, 100, 10)
}

func TestAutoSizeUsesMeasurer(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Text { id: a text: "hello" fontSize: 10 }
		}
	}`)
	// FakeMeasurer: width = len*fontSize*0.55 = 27.5, height = 12.
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 27.5, 12)
}

func TestZeroVisibleChildren(t *testing.T) {
	tr := build(t, `Window { Column { id: c } }`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "c"), 0, 0, 300, 200)
}

func TestRootFillsClientArea(t *testing.T) {
	tr := build(t, `Window { }`)
	r := New(nil).Layout(tr.Root, 640, 480)
	want(t, r, 0, 0, 640, 480)
	want(t, tr.Root.Base().Bounds(), 0, 0, 640, 480)
}

func TestGoldenTreeLayout(t *testing.T) {
	tr := build(t, `Window {
		Column {
			padding: 12
			spacing: 8
			Text   { id: title text: "Counter" fontSize: 24 }
			Button { id: inc   label: "Increase" }
			Row    { id: toolbar spacing: 6 crossAxisAlign: center
				Text { id: left  width: 30 height: 10 }
				Text { id: right width: 30 height: 10 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 480, 320)

	type snap struct {
		ID string
		R  tree.Rect
	}
	var got []snap
	for _, n := range tr.All() {
		got = append(got, snap{n.Base().ID(), n.Base().Bounds()})
	}
	w := map[string]tree.Rect{}
	for _, s := range got {
		if s.ID != "" {
			w[s.ID] = s.R
		}
	}
	want(t, w["title"], 12, 12, 92.4, 28.8)
	want(t, w["inc"], 12, 48.8, 109.6, 40)
	want(t, w["toolbar"], 12, 96.8, 456, 10)
	want(t, w["left"], 0, 0, 30, 10)
	want(t, w["right"], 36, 0, 30, 10)
}

func BenchmarkLayout10k(b *testing.B) {
	var src string
	src = "Window { Column { spacing: 1"
	for i := 0; i < 10000; i++ {
		src += ` Text { width: 10 height: 10 }`
	}
	src += " } }"
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		b.Fatal(diag)
	}
	e := New(nil)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Layout(tr.Root, 1024, 768)
	}
}

// TestScrollExtentIsContentPastBox guards the wheel/drag clamp: a scrolling
// column may only move as far as its children reach past the content box.
func TestScrollExtentIsContentPastBox(t *testing.T) {
	tr := build(t, `Window {
		Column {
			id: page
			height: 100
			padding: 10
			scroll: true
			Column { id: content height: 300 }
		}
	}`)
	New(nil).Layout(tr.Root, 400, 400)
	n, _ := tr.ByID("page")
	b := n.Base()
	// Content starts at y=10 and is 300 tall, so it ends at 310; the visible
	// bottom of the content box is 100-10=90.
	if got := b.ScrollMax(); got != 220 {
		t.Fatalf("ScrollMax = %v, want 220", got)
	}
	b.SetScrollOffset(1000)
	if got := b.ScrollOffset(); got != 220 {
		t.Fatalf("clamped offset = %v, want 220", got)
	}
	b.SetScrollOffset(-5)
	if got := b.ScrollOffset(); got != 0 {
		t.Fatalf("negative offset = %v, want 0", got)
	}
}

// TestRowScrollsHorizontally checks the axis follows the container's flow.
func TestRowScrollsHorizontally(t *testing.T) {
	tr := build(t, `Window {
		Row {
			id: strip
			width: 100
			scroll: true
			Chip { label: "one" }
			Chip { label: "two" }
		}
	}`)
	New(nil).Layout(tr.Root, 400, 100)
	n, _ := tr.ByID("strip")
	b := n.Base()
	if b.ScrollAxis() != tree.AxisX {
		t.Fatalf("axis = %v, want AxisX", b.ScrollAxis())
	}
	if b.ScrollMax() <= 0 {
		t.Fatalf("ScrollMax = %v, want the chips to overflow", b.ScrollMax())
	}
}

// TestFlexShrinksForScroll guards the bounded scroll container: flex: 1 on a
// page whose content does not fit must clamp the page to the space left, or it
// grows to its content and has nothing to scroll.
func TestFlexShrinksForScroll(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Text { id: head width: 10 height: 20 }
			Column {
				id: page
				flex: 1
				scroll: true
				Column { id: tall height: 500 }
			}
			Text { id: foot width: 10 height: 20 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "head"), 0, 0, 10, 20)
	want(t, bounds(t, tr, "page"), 0, 20, 300, 160)
	want(t, bounds(t, tr, "foot"), 0, 180, 10, 20)
	if n, _ := tr.ByID("page"); n.Base().ScrollMax() <= 0 {
		t.Fatal("page has nothing to scroll")
	}
}

// TestTableScrollsBothWaysAndSticksItsHeader guards the table's two-axis
// scroll: the columns may run past the right edge while the rows run past the
// bottom, and a sticky header ignores the vertical offset while still moving
// sideways with its columns.
func TestTableScrollsBothWaysAndSticksItsHeader(t *testing.T) {
	tr := build(t, `Window {
		Table {
			id: t
			width: 250
			height: 100
			scroll: true
			stickyHeader: true
			rowHeight: 48
			TableColumn { id: c1 label: "One" width: 200 }
			TableColumn { id: c2 label: "Two" width: 200 }
			TableRow {
				id: r1
				TableCell { value: "a1" }
				TableCell { value: "b1" }
			}
			TableRow {
				TableCell { value: "a2" }
				TableCell { value: "b2" }
			}
			TableRow {
				TableCell { value: "a3" }
				TableCell { value: "b3" }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("t")
	b := n.Base()
	if b.ScrollAxis() != tree.AxisBoth {
		t.Fatalf("axis = %v, want AxisBoth", b.ScrollAxis())
	}
	if got := b.ScrollMaxFor(tree.AxisX); got != 150 {
		t.Fatalf("horizontal max = %v, want 150", got)
	}
	// Header 40 + three 48dp rows - the 100dp box.
	if got := b.ScrollMaxFor(tree.AxisY); got != 84 {
		t.Fatalf("vertical max = %v, want 84", got)
	}

	b.SetScrollOffsetFor(tree.AxisY, 40)
	b.SetScrollOffsetFor(tree.AxisX, 30)
	col, _ := tr.ByID("c1")
	if _, y := b.ChildScrollShift(col.Base()); y != 0 {
		t.Fatalf("sticky header moved %v vertically", y)
	}
	if x, y := b.ChildScrollShift(col.Base()); x != -30 || y != 0 {
		t.Fatalf("header shift = (%v, %v), want (-30, 0)", x, y)
	}
	row, _ := tr.ByID("r1")
	if x, y := b.ChildScrollShift(row.Base()); x != -30 || y != -40 {
		t.Fatalf("row shift = (%v, %v), want (-30, -40)", x, y)
	}
}

func TestWrapStartsNewRun(t *testing.T) {
	tr := build(t, `Window {
		Wrap {
			spacing: 10
			Text { id: a width: 40 height: 10 }
			Text { id: b width: 40 height: 20 }
			Text { id: c width: 40 height: 10 }
			Text { id: d width: 40 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 100, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 40, 10)
	want(t, bounds(t, tr, "b"), 50, 0, 40, 20)
	// 50+40+10 = 100, so c cannot fit and starts the second run.
	want(t, bounds(t, tr, "c"), 0, 30, 40, 10)
	want(t, bounds(t, tr, "d"), 50, 30, 40, 10)
}

func TestWrapAlignsInsideRun(t *testing.T) {
	tr := build(t, `Window {
		Wrap {
			spacing: 10
			crossAxisAlign: center
			Text { id: a width: 40 height: 10 }
			Text { id: b width: 40 height: 20 }
		}
	}`)
	New(nil).Layout(tr.Root, 100, 200)
	// Run height is 20, so the 10dp child sits 5dp down.
	want(t, bounds(t, tr, "a"), 0, 5, 40, 10)
	want(t, bounds(t, tr, "b"), 50, 0, 40, 20)
}

func TestWrapStretchFillsRun(t *testing.T) {
	tr := build(t, `Window {
		Wrap {
			spacing: 10
			crossAxisAlign: stretch
			Text { id: a width: 40 }
			Text { id: b width: 40 fontSize: 32 }
		}
	}`)
	New(nil).Layout(tr.Root, 100, 200)
	// The short child stretches to the run height set by the tall one.
	want(t, bounds(t, tr, "a"), 0, 0, 40, 38.4)
}

func TestWrapHugsItsContentHeight(t *testing.T) {
	tr := build(t, `Window {
		Column {
			crossAxisAlign: start
			Wrap {
				width: 100
				spacing: 10
				Text { width: 40 height: 10 }
				Text { width: 40 height: 10 }
				Text { width: 40 height: 10 }
			}
			Text { id: below width: 10 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	// Two runs of 10dp plus the 10dp gap: the text below starts at 30.
	want(t, bounds(t, tr, "below"), 0, 30, 10, 10)
}

func TestGridColumnsAndSpacing(t *testing.T) {
	tr := build(t, `Window {
		Grid {
			columns: 3
			spacing: 10
			Text { id: a height: 20 }
			Text { id: b height: 30 }
			Text { id: c height: 10 }
			Text { id: d height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	// Cells are (300-20)/3 = 93.333 wide; row height is the tallest child.
	want(t, bounds(t, tr, "a"), 0, 0, 93.333, 20)
	want(t, bounds(t, tr, "b"), 103.333, 0, 93.333, 30)
	want(t, bounds(t, tr, "c"), 206.666, 0, 93.333, 10)
	want(t, bounds(t, tr, "d"), 0, 40, 93.333, 10)
}

func TestGridContainerChildFillsCell(t *testing.T) {
	tr := build(t, `Window {
		Column {
			crossAxisAlign: start
			Grid {
				columns: 2
				spacing: 8
				Column { id: a padding: 4 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 208, 200)
	// The grid stretches to the column, so each cell is (208-8)/2 = 100.
	want(t, bounds(t, tr, "a"), 0, 0, 100, 8)
}

func TestResponsiveGridColumns(t *testing.T) {
	tr := build(t, `Window {
		Grid {
			width: 300
			spacing: 10
			columns: { base: 1, md: 3 }
			Text { id: a height: 10 }
			Text { id: b height: 10 }
			Text { id: c height: 10 }
		}
	}`)
	e := New(nil)

	tr.ApplyBreakpoints(500)
	e.Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 300, 10)
	want(t, bounds(t, tr, "b"), 0, 20, 300, 10)
	want(t, bounds(t, tr, "c"), 0, 40, 300, 10)

	tr.ApplyBreakpoints(800)
	e.Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 0, 0, 93.333, 10)
	want(t, bounds(t, tr, "b"), 103.333, 0, 93.333, 10)
	want(t, bounds(t, tr, "c"), 206.666, 0, 93.333, 10)
}

func TestPositionedLeftTop(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			width: 300
			height: 200
			Rectangle { id: bg }
			Positioned { id: box left: 10 top: 20 width: 40 height: 30 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	// A plain Stack child still fills.
	want(t, bounds(t, tr, "bg"), 0, 0, 300, 200)
	want(t, bounds(t, tr, "box"), 10, 20, 40, 30)
}

func TestPositionedStretchesBetweenEdges(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			width: 300
			height: 200
			Positioned {
				id: box
				left: 10
				right: 10
				top: 20
				bottom: 30
				Text { text: "x" }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "box"), 10, 20, 280, 150)
}

func TestPositionedRightBottom(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			width: 300
			height: 200
			Positioned { id: box right: 15 bottom: 25 width: 50 height: 20 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "box"), 235, 155, 50, 20)
}

func TestPositionedUsesStackAlign(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			width: 300
			height: 200
			crossAxisAlign: center
			mainAxisAlign: center
			Positioned { id: box width: 40 height: 20 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "box"), 130, 90, 40, 20)
}

func TestPositionedHugsChild(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			width: 300
			height: 200
			Positioned {
				id: box
				left: 12
				top: 8
				Rectangle { width: 60 height: 24 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "box"), 12, 8, 60, 24)
}

func TestStackSizesToPositionedExtent(t *testing.T) {
	tr := build(t, `Window {
		Column {
			crossAxisAlign: start
			Stack {
				Positioned { left: 10 top: 5 width: 40 height: 20 }
			}
			Text { id: below width: 10 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "below"), 0, 25, 10, 10)
}

// TestPassCacheIsPerPass guards the memoization added for speed: intrinsic sizes
// and component metrics are cached for one Layout call, so a property that
// changes between two calls must show up in the second one.
func TestPassCacheIsPerPass(t *testing.T) {
	tr := build(t, `Window { Column { Text { id: label text: "a" } Chip { id: chip label: "x" } } }`)
	e := New(nil)
	e.Layout(tr.Root, 400, 300)

	label, _ := tr.ByID("label")
	chip, _ := tr.ByID("chip")
	narrow, chipNarrow := label.Base().Bounds().W, chip.Base().Bounds().W

	label.(*tree.Text).Text.Set("a much longer line of text")
	chip.(*tree.Chip).Label.Set("a much longer chip label")
	e.Layout(tr.Root, 400, 300)

	if got := label.Base().Bounds().W; got <= narrow {
		t.Fatalf("text stayed %v after growing, the pass cache leaked", got)
	}
	if got := chip.Base().Bounds().W; got <= chipNarrow {
		t.Fatalf("chip stayed %v after growing, the metrics cache leaked", got)
	}

	// And back down again, so a shrinking value is not pinned either.
	label.(*tree.Text).Text.Set("a")
	chip.(*tree.Chip).Label.Set("x")
	e.Layout(tr.Root, 400, 300)
	if got := label.Base().Bounds().W; got != narrow {
		t.Fatalf("text = %v after shrinking, want %v", got, narrow)
	}
	if got := chip.Base().Bounds().W; got != chipNarrow {
		t.Fatalf("chip = %v after shrinking, want %v", got, chipNarrow)
	}
}

// TestMainAxisAlignment pins the six Flutter modes: the leftover along the main
// axis moves the run, or spreads it out.
func TestMainAxisAlignment(t *testing.T) {
	cases := map[string][3]float64{
		// child x, and the second child's x (two 20-wide boxes in 100).
		"start":        {0, 20, 0},
		"center":       {30, 50, 0},
		"end":          {60, 80, 0},
		"spaceBetween": {0, 80, 0},
		"spaceAround":  {15, 65, 0},
		"spaceEvenly":  {20, 60, 0},
	}
	for mode, want := range cases {
		tr := build(t, `Window {
			Row {
				width: 100
				height: 20
				mainAxisAlign: `+mode+`
				Rectangle { id: a width: 20 height: 20 }
				Rectangle { id: b width: 20 height: 20 }
			}
		}`)
		New(nil).Layout(tr.Root, 100, 20)
		a := bounds(t, tr, "a")
		b := bounds(t, tr, "b")
		if a.X != want[0] || b.X != want[1] {
			t.Errorf("%s: a.X=%v b.X=%v, want %v %v", mode, a.X, b.X, want[0], want[1])
		}
	}
}

// A full run has no leftover, so the space-* modes stay put instead of dividing
// zero or squeezing the children.
func TestMainAxisAlignmentIgnoresAFullRun(t *testing.T) {
	tr := build(t, `Window {
		Row {
			width: 40
			mainAxisAlign: spaceBetween
			Rectangle { width: 20 height: 10 }
			Rectangle { id: b width: 20 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 40, 100)
	if got := bounds(t, tr, "b").X; got != 20 {
		t.Fatalf("b.X = %v, want 20", got)
	}
}

// Column's main axis is vertical, and the cross axis is the width.
func TestColumnAxisNames(t *testing.T) {
	tr := build(t, `Window {
		Column {
			width: 100
			height: 100
			crossAxisAlign: center
			mainAxisAlign: end
			Rectangle { id: box width: 20 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 100, 100)
	want(t, bounds(t, tr, "box"), 40, 90, 20, 10)
}

// A Wrap's middle axis runs down, so its mainAxisAlign spreads each run across
// the width.
func TestWrapMainAxisAlignPerRun(t *testing.T) {
	tr := build(t, `Window {
		Wrap {
			width: 100
			mainAxisAlign: spaceBetween
			Rectangle { id: a width: 20 height: 10 }
			Rectangle { id: b width: 20 height: 10 }
			Rectangle { id: c width: 70 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 100, 100)
	if got := bounds(t, tr, "a").X; got != 0 {
		t.Fatalf("a.X = %v, want 0", got)
	}
	if got := bounds(t, tr, "b").X; got != 80 {
		t.Fatalf("b.X = %v, want the run spread to the right edge", got)
	}
	// The third child does not fit next to the first two, so it starts a run.
	if got := bounds(t, tr, "c").X; got != 0 {
		t.Fatalf("c.X = %v, want the start of its own run", got)
	}
}

// TestMasonryPacksTheShortestColumn is the pinboard rule: each child goes to the
// column with the least height so far, and keeps its own height at the column
// width instead of stretching to its row's tallest box.
func TestMasonryPacksTheShortestColumn(t *testing.T) {
	tr := build(t, `Window {
		Grid {
			columns: 2
			spacing: 10
			variant: masonry
			Rectangle { id: a height: 100 }
			Rectangle { id: b height: 40 }
			Rectangle { id: c height: 60 }
			Rectangle { id: d height: 20 }
		}
	}`)
	New(nil).Layout(tr.Root, 210, 400)
	// Columns are (210-10)/2 = 100 wide.
	want(t, bounds(t, tr, "a"), 0, 0, 100, 100)
	want(t, bounds(t, tr, "b"), 110, 0, 100, 40)
	// c goes under b, because that column is the shorter one (40 < 100).
	want(t, bounds(t, tr, "c"), 110, 50, 100, 60)
	// d goes under a (100 + 10 > 110), so the left column is the short one again.
	want(t, bounds(t, tr, "d"), 0, 110, 100, 20)
}

// TestMasonryHeightFollowsTheTallestColumn guards a masonry grid inside a
// Column: its auto height is the tallest column, not the sum of every box.
func TestMasonryHeightFollowsTheTallestColumn(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Grid {
				id: g
				columns: 2
				spacing: 10
				variant: masonry
				Rectangle { id: a height: 100 }
				Rectangle { id: b height: 40 }
				Rectangle { id: c height: 30 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 210, 400)
	// Left column: 100. Right column: 40 + 10 + 30 = 80. The grid is 100 tall.
	if got := bounds(t, tr, "g").H; got != 100 {
		t.Fatalf("masonry height = %v, want the tallest column 100", got)
	}
}

// TestAspectRatioDerivesTheOtherAxis is the Flutter contract: the width comes
// from the parent and the height follows the ratio, a declared axis wins, and a
// child fills the box.
func TestAspectRatioDerivesTheOtherAxis(t *testing.T) {
	tr := build(t, `Window {
		Column {
			AspectRatio {
				id: half
				aspectRatio: 2
				Rectangle { id: fill }
			}
			AspectRatio {
				id: fixed
				aspectRatio: 1.5
				width: 300
				Rectangle {}
			}
		}
	}`)
	New(nil).Layout(tr.Root, 200, 400)
	want(t, bounds(t, tr, "half"), 0, 0, 200, 100)
	want(t, bounds(t, tr, "fill"), 0, 0, 200, 100)
	want(t, bounds(t, tr, "fixed"), 0, 100, 300, 200)
}

// TestAspectRatioInARowDerivesItsWidth is the other direction: the row's height
// is the cross axis, so the width follows from it.
func TestAspectRatioInARowDerivesItsWidth(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Row {
				height: 90
				AspectRatio {
					id: wide
					height: 60
					aspectRatio: 2
				}
			}
		}
	}`)
	New(nil).Layout(tr.Root, 400, 400)
	want(t, bounds(t, tr, "wide"), 0, 0, 120, 60)
}

// TestCircularProgressCentresItsChild is why the ring takes children: a label or
// an icon inside it keeps its own size and sits in the middle, not at the top.
func TestCircularProgressCentresItsChild(t *testing.T) {
	tr := build(t, `Window {
		Column {
			CircularProgress {
				id:     ring
				value:  0.6
				width:  64
				height: 64
				Rectangle { id: dot width: 20 height: 20 }
				Text { id: label text: "60" }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "dot"), 22, 22, 20, 20)
	// The text keeps its own line height and is centred on both axes.
	lb := bounds(t, tr, "label")
	if lb.X+lb.W/2 < 31 || lb.X+lb.W/2 > 33 || lb.Y < 20 || lb.Y > 34 {
		t.Fatalf("label = %v, want it centred in the 64dp ring", lb)
	}
}

// TestTimePickerMetricsFollowTheVariant: the clock needs room below the fields;
// the input variant is only the header, the labels and the actions.
func TestTimePickerMetricsFollowTheVariant(t *testing.T) {
	tr := build(t, `Window {
		Column {
			TimePicker { id: dial text: "07:00" }
			TimePicker { id: input variant: input text: "07:00" }
		}
	}`)
	New(nil).Layout(tr.Root, 480, 900)
	want(t, bounds(t, tr, "dial"), 0, 0, 328, 420)
	want(t, bounds(t, tr, "input"), 0, 420, 328, 188)
}

// TestTextFieldSupportingReservesItsLine: the field draws supporting text under
// its 56dp box, so its natural height has to include that line or the next
// field in a column starts over it.
func TestTextFieldSupportingReservesItsLine(t *testing.T) {
	tr := build(t, `Window { Column { spacing: 10
		TextField { id: with supporting: "Shown under the field" }
		TextField { id: without }
		TextArea { id: area supporting: "Shown under the field" }
		TextField { id: after }
	} }`)
	New(nil).Layout(tr.Root, 480, 400)
	a, b := bounds(t, tr, "with"), bounds(t, tr, "without")
	if a.H != 76 {
		t.Fatalf("field with supporting text = %g high, want 76", a.H)
	}
	if b.Y < a.Y+a.H+10 {
		t.Fatalf("next field starts at %g, supporting field ends at %g", b.Y, a.Y+a.H)
	}
	if b.H != 56 {
		t.Fatalf("plain field = %g high, want 56", b.H)
	}
	area, after := bounds(t, tr, "area"), bounds(t, tr, "after")
	if area.H != 152 {
		t.Fatalf("area with supporting text = %g high, want 152", area.H)
	}
	if after.Y < area.Y+area.H+10 {
		t.Fatalf("field after area starts at %g, area ends at %g", after.Y, area.Y+area.H)
	}
}

// TestNaturalSizeCountsChildMargins: a column or row with no declared size
// hugs its children including their margins. Measuring without them made the
// box shorter than the content it then laid out, so a default scroll container
// clipped and scrolled a box that should have fit.
func TestNaturalSizeCountsChildMargins(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Column {
				id: inner
				Rectangle { id: a width: 50 height: 10 marginTop: 20 marginBottom: 5 }
				Rectangle { id: b width: 50 height: 10 marginTop: 5 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "a"), 0, 20, 50, 10)
	want(t, bounds(t, tr, "b"), 0, 40, 50, 10)
	if got := bounds(t, tr, "inner").H; got != 50 {
		t.Fatalf("column height = %v, want 50 (children plus margins)", got)
	}
	inner, _ := tr.ByID("inner")
	if inner.Base().ScrollMax() != 0 || inner.Base().ClipsChildren() {
		t.Fatalf("the column scrolls %v and clips %v, want a box that fits its content",
			inner.Base().ScrollMax(), inner.Base().ClipsChildren())
	}

	tr = build(t, `Window {
		Column {
			crossAxisAlign: start
			Row {
				height: 10
				Row {
					id: row
					Rectangle { width: 10 height: 10 marginLeft: 7 marginRight: 3 }
					Rectangle { id: second width: 10 height: 10 marginLeft: 5 }
				}
			}
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	want(t, bounds(t, tr, "second"), 25, 0, 10, 10)
	if got := bounds(t, tr, "row").W; got != 35 {
		t.Fatalf("row width = %v, want 35 (children plus margins)", got)
	}
	row, _ := tr.ByID("row")
	if row.Base().ScrollMax() != 0 {
		t.Fatalf("the row scrolls %v, want a box that fits its content", row.Base().ScrollMax())
	}
}

// TestHeroHugsItsChild keeps the wrapper from taking the parent's width as its
// height: in a Column, a Hero is as tall as the child it wraps.
func TestHeroHugsItsChild(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Hero {
				id:  pic
				tag: "cover"
				Image { width: 200 height: 80 }
			}
			Hero {
				id:  next
				tag: "other"
				Image { width: 200 height: 80 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 400, 300)
	want(t, bounds(t, tr, "pic"), 0, 0, 200, 80)
	want(t, bounds(t, tr, "next"), 0, 80, 200, 80)
}

// TestAutoSizeTransitionStartsFromTheRenderedSize is the hover-width case: a
// state block without `default` leaves width auto, so the transition has to
// start from the width layout gave the button, not from the -1 sentinel.
func TestAutoSizeTransitionStartsFromTheRenderedSize(t *testing.T) {
	tr := build(t, `Window {
		Row {
			Button {
				id:         b
				label:      "selam"
				width:      state { hover: 300 }
				transition: width 100ms
			}
		}
	}`)
	e := New(nil)
	e.Layout(tr.Root, 640, 480)
	n, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no button")
	}
	btn := n.(*tree.Button)
	base := btn.Base()
	rest := base.Bounds().W
	if rest <= 0 || rest >= 300 {
		t.Fatalf("resting width = %v", rest)
	}

	btn.Hover = true
	tr.ApplyExpressions()
	e.Layout(tr.Root, 640, 480)
	tr.AdvanceTransitions(0.05)
	if w := base.Width(); w <= rest || w >= 300 {
		t.Fatalf("halfway width = %v, want between %v and 300", w, rest)
	}
	tr.AdvanceTransitions(0.06)
	e.Layout(tr.Root, 640, 480)
	if w := base.Bounds().W; w != 300 {
		t.Fatalf("hover width = %v, want 300", w)
	}

	btn.Hover = false
	tr.ApplyExpressions()
	e.Layout(tr.Root, 640, 480)
	tr.AdvanceTransitions(0.05)
	if w := base.Width(); w < rest || w >= 300 {
		t.Fatalf("returning width = %v, want between %v and 300", w, rest)
	}
	tr.AdvanceTransitions(0.06)
	e.Layout(tr.Root, 640, 480)
	if w := base.Width(); w != -1 {
		t.Fatalf("restored cell = %v, want auto (-1)", w)
	}
	if w := base.Bounds().W; w != rest {
		t.Fatalf("restored width = %v, want %v", w, rest)
	}
}

type changingText struct{ text string }

func (c *changingText) Value(string) (any, bool) { return nil, false }

func (c *changingText) HasFunc(name string) bool { return name == "label" }

func (c *changingText) Call(string, []any) (any, bool, error) { return c.text, true, nil }

func (c *changingText) Inline(*syntax.FuncLit, []any, map[string]any) (any, error) {
	return nil, nil
}

// TestTextRelayoutsWhenExpressionChanges is the counter's two-digit value: a
// changing text must ask for layout, or an auto-width Text keeps its old box.
func TestTextRelayoutsWhenExpressionChanges(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`Window {
	Row {
		Text { id: n text: label() role: displayLarge }
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	text := &changingText{text: "1"}
	tr, err := tree.Build(f, &tree.Hooks{Setup: func(src, scope string) tree.SetupScope {
		return text
	}})
	if err != nil {
		t.Fatal(err)
	}
	tr.ApplyExpressions()
	n, ok := tr.ByID("n")
	if !ok {
		t.Fatal("no text")
	}
	label, ok := n.(*tree.Text)
	if !ok {
		t.Fatalf("node = %T", n)
	}
	e := New(nil)
	e.Layout(tr.Root, 600, 300)
	before := label.Base().Bounds().W
	label.Base().ClearDirty()
	text.text = "14"
	tr.ApplyExpressions()
	if got := label.Text.Get(); got != "14" {
		t.Fatalf("text = %q", got)
	}
	kind, dirty := label.Base().Dirty()
	if !dirty || kind != tree.DirtyLayout {
		t.Fatalf("dirty = %v, %v; want layout", kind, dirty)
	}
	e.Layout(tr.Root, 600, 300)
	if after := label.Base().Bounds().W; after <= before {
		t.Fatalf("text width = %v, was %v", after, before)
	}
}

// TestNegativeEdges: a negative margin pulls a box back, and a negative
// Positioned edge places it outside the stack, because nil is what means auto.
func TestNegativeEdges(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			Positioned { id: p left: -10 top: -4 width: 20 height: 20 }
		}
		Column {
			Rectangle { id: a width: 10 height: 10 marginBottom: -5 }
			Rectangle { id: b width: 10 height: 10 }
		}
	}`)
	New(nil).Layout(tr.Root, 200, 200)
	want(t, bounds(t, tr, "p"), -10, -4, 20, 20)
	want(t, bounds(t, tr, "b"), 0, 5, 10, 10)
}

// TestStackChildScrolls: an undeclared child of a Stack fills the stack, so it
// keeps that box as its viewport and scrolls its taller content instead of
// growing to it.
func TestStackChildScrolls(t *testing.T) {
	tr := build(t, `Window {
		Stack {
			Column {
				id:      page
				spacing: 10
				Rectangle { width: 10 height: 200 }
				Rectangle { width: 10 height: 200 }
				Rectangle { width: 10 height: 200 }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 300, 200)
	n, _ := tr.ByID("page")
	page := n.Base()
	if got := page.ScrollAxis(); got != tree.AxisY {
		t.Fatalf("axis = %v, want Y", got)
	}
	if got := page.Bounds(); got.W != 300 || got.H != 200 {
		t.Fatalf("page box = %+v, want the stack viewport", got)
	}
	if got := page.ScrollMax(); got <= 0 {
		t.Fatalf("scroll max = %v, want the overflow", got)
	}
}

// TestButtonGapWidensAutoSize: the gap is part of the button's intrinsic width,
// so an auto-sized button grows instead of letting the label run past its pill.
func TestButtonGapWidensAutoSize(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Button {
				id:     tight
				label:  "Continue with Google"
				gap:    0
				$leading { Rectangle { width: 20 height: 20 } }
			}
			Button {
				id:     loose
				label:  "Continue with Google"
				gap:    20
				$leading { Rectangle { width: 20 height: 20 } }
			}
		}
	}`)
	New(nil).Layout(tr.Root, 800, 400)
	tight, loose := bounds(t, tr, "tight"), bounds(t, tr, "loose")
	if diff := loose.W - tight.W; diff != 20 {
		t.Fatalf("gap 20 changed width by %v, want 20 (tight=%v loose=%v)", diff, tight.W, loose.W)
	}
}

// TestNewButtonAndSwitchPropsAreGoSettable: the property fields added for gap
// and the Switch label are ordinary Prop cells, so Go can Set and read them and
// the next layout follows.
func TestNewButtonAndSwitchPropsAreGoSettable(t *testing.T) {
	tr := build(t, `Window {
		Column {
			Button {
				id:     b
				label:  "Continue with Google"
				gap:    0
				$leading { Rectangle { width: 20 height: 20 } }
			}
			Switch { id: s label: "Keep me logged in" }
		}
	}`)
	New(nil).Layout(tr.Root, 800, 400)
	bn, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no button")
	}
	btn := bn.(*tree.Button)
	sn, ok := tr.ByID("s")
	if !ok {
		t.Fatal("no switch")
	}
	sw := sn.(*tree.Switch)

	tight := btn.Base().Bounds().W
	btn.Gap.Set(20)
	if got := btn.Gap.Get(); got != 20 {
		t.Fatalf("Button.Gap = %v, want 20", got)
	}
	New(nil).Layout(tr.Root, 800, 400)
	if diff := btn.Base().Bounds().W - tight; diff != 20 {
		t.Fatalf("Go gap changed width by %v, want 20", diff)
	}

	narrow := sw.Base().Bounds().W
	sw.LabelColor.Set(0xFF0000FF)
	sw.LabelText.FontSize.Set(24)
	New(nil).Layout(tr.Root, 800, 400)
	if sw.LabelColor.Get() != 0xFF0000FF || sw.LabelText.FontSize.Get() != 24 {
		t.Fatal("Switch label props did not keep their Go writes")
	}
	if sw.Base().Bounds().W <= narrow {
		t.Fatalf("larger Switch label width = %v, want above %v", sw.Base().Bounds().W, narrow)
	}
}
