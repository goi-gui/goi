package ui

import (
	"reflect"
	"testing"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

func lineChartWithData(t *testing.T, extra string) (*interactor, *tree.Chart, *tree.Tree) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
		LineChart {
			id:      c
			width:   400
			height:  240
			`+extra+`
		}
	}`, 420, 280)
	n, ok := win.tree.ByID("c")
	if !ok {
		t.Fatal("no chart")
	}
	c := chartCore(n)
	cats := []string{"c0", "c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9"}
	vals := []float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	c.SetData(tree.ChartData{Categories: cats, Series: []tree.Series{{Values: vals}}})
	return in, c, win.tree
}

func TestChartWheelZoomAndPan(t *testing.T) {
	in, c, tr := lineChartWithData(t, "zoomable: true")
	var node tree.Node
	for _, n := range tr.All() {
		if n.Base().ID() == "c" {
			node = n
		}
	}
	r := absoluteRect(node)
	lay := paint.ChartLayoutOf(c, r)
	cx, cy := lay.Plot.X+lay.Plot.W/2, lay.Plot.Y+lay.Plot.H/2
	in.MouseMove(cx, cy)
	in.Scroll(0, 1, false) // zoom in around the middle
	lo, hi := c.ZoomRange()
	if !c.Zoomed() || hi-lo >= 10 || lo > 5 || hi <= 5 {
		t.Fatalf("zoom after wheel = %d..%d, want a range around c5", lo, hi)
	}

	// Panning left/right shifts the visible window.
	c.SetZoomRange(2, 6)
	r = absoluteRect(node)
	lay = paint.ChartLayoutOf(c, r)
	cx, cy = lay.Plot.X+lay.Plot.W/2, lay.Plot.Y+lay.Plot.H/2
	in.MouseDown(cx, cy, 0, false)
	in.MouseMove(cx+90, cy)
	in.MouseUp(cx+90, cy, 0)
	plo, phi := c.ZoomRange()
	if plo >= 2 || phi >= 6 || phi-plo != 4 || plo < 0 {
		t.Fatalf("pan range = %d..%d, want shifted left from 2..6", plo, phi)
	}
	c.ResetZoom()
}

func TestChartBrushDragAndClick(t *testing.T) {
	in, c, tr := lineChartWithData(t, "brushable: true")
	var node tree.Node
	for _, n := range tr.All() {
		if n.Base().ID() == "c" {
			node = n
		}
	}
	var brushed [2]int
	c.OnBrush(func(lo, hi int) { brushed = [2]int{lo, hi} })
	r := absoluteRect(node)
	lay := paint.ChartLayoutOf(c, r)
	y := lay.Plot.Y + lay.Plot.H/2
	in.MouseDown(lay.CatPos[2], y, 0, false)
	in.MouseMove(lay.CatPos[6], y)
	in.MouseUp(lay.CatPos[6], y, 0)
	if lo, hi, ok := c.BrushSelection(); !ok || lo != 2 || hi != 6 {
		t.Fatalf("brush selection = %d..%d ok=%v, want 2..6", lo, hi, ok)
	}
	if !reflect.DeepEqual(brushed, [2]int{2, 6}) {
		t.Fatalf("OnBrush = %v, want [2 6]", brushed)
	}

	// A click without movement still selects the category under the pointer.
	picked := -1
	c.OnSelect(func(i int) { picked = i })
	in.MouseDown(lay.CatPos[4], y, 0, false)
	in.MouseUp(lay.CatPos[4], y, 0)
	if picked != 4 || c.SelectedIndex != 4 {
		t.Fatalf("click selection = %d / %d, want 4", picked, c.SelectedIndex)
	}
}
