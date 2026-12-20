package chart

import (
	"math"
	"strconv"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// chartCore builds a chart from a design snippet, fills it with data and lays
// it out, so the geometry tests need no painter, canvas or font.
func chartCore(t *testing.T, kind, props string, data tree.ChartData, w, h float64) *tree.Chart {
	t.Helper()
	ftoa := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	src := "Window { " + kind + " { width: " + ftoa(w) + " height: " + ftoa(h) + " " + props + " } }"
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	var c *tree.Chart
	for _, n := range tr.All() {
		if cc, ok := n.(interface{ ChartCore() *tree.Chart }); ok {
			c = cc.ChartCore()
		}
	}
	if c == nil {
		t.Fatal("no chart in the tree")
	}
	c.SetData(data)
	layout.New(nil).Layout(tr.Root, w+40, h+40)
	return c
}

func barData() tree.ChartData {
	return tree.ChartData{
		Categories: []string{"Jan", "Feb", "Mar"},
		Series:     []tree.Series{{Label: "2026", Values: []float64{10, 20, 5}}},
	}
}

// TestBarChartGeometry pins the bars: one per category, a taller bar for a
// larger value, all starting at the zero baseline.
func TestBarChartGeometry(t *testing.T) {
	c := chartCore(t, "BarChart", "", barData(), 300, 200)
	lay := LayoutOf(c, c.Base().Bounds())
	if len(lay.Bars) != 1 || len(lay.Bars[0]) != 3 {
		t.Fatalf("bars = %v, want 1 series of 3", lay.Bars)
	}
	b := lay.Bars[0]
	if b[1].H <= b[0].H || b[0].H <= b[2].H {
		t.Fatalf("heights = %v, %v, %v; want Feb the tallest and Mar the shortest", b[0].H, b[1].H, b[2].H)
	}
	for i, r := range b {
		if math.Abs(r.Y+r.H-lay.Baseline) > 0.01 {
			t.Fatalf("bar %d bottom = %v, want the baseline %v", i, r.Y+r.H, lay.Baseline)
		}
	}
	// The bars sit left to right in category order.
	if !(b[0].X < b[1].X && b[1].X < b[2].X) {
		t.Fatalf("bars out of order: %v", b)
	}
}

// TestRadarChartGeometry pins the spokes and the series points: a category
// sits at 12 o'clock, the rest run clockwise, and a value at the top of the
// scale reaches the spoke's end.
func TestRadarChartGeometry(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"a", "b", "c", "d"},
		Series:     []tree.Series{{Label: "s", Values: []float64{10, 10, 10, 10}}},
	}
	c := chartCore(t, "RadarChart", "min: 0 max: 10", data, 300, 300)
	lay := LayoutOf(c, c.Base().Bounds())
	if len(lay.Spokes) != 4 {
		t.Fatalf("spokes = %d, want one per category", len(lay.Spokes))
	}
	first := lay.Spokes[0]
	if math.Abs(first.X-lay.CX) > 0.01 || first.Y >= lay.CY {
		t.Fatalf("first spoke = %+v, want straight up from the centre", first)
	}
	if lay.Spokes[1].X <= lay.CX {
		t.Fatalf("second spoke = %+v, want it clockwise to the right", lay.Spokes[1])
	}
	// Every value is at the top of the scale, so each point reaches its spoke.
	for i, p := range lay.Points[0] {
		if math.Hypot(p.X-lay.Spokes[i].X, p.Y-lay.Spokes[i].Y) > 0.01 {
			t.Fatalf("point %d = %+v, want it at the spoke %+v", i, p, lay.Spokes[i])
		}
	}
	if s, i := Hit(c, c.Base().Bounds(), lay.Spokes[2].X-4, lay.Spokes[2].Y-4); s != 0 || i != 2 {
		t.Fatalf("radar hit = (%d, %d), want the third spoke's point", s, i)
	}
}

func TestPieHitFullCircle(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"Only"},
		Series:     []tree.Series{{Label: "One", Values: []float64{10}}},
	}
	c := chartCore(t, "PieChart", "", data, 300, 200)
	r := c.Base().Bounds()
	lay := LayoutOf(c, r)
	if len(lay.Slices) != 1 {
		t.Fatalf("slices = %d", len(lay.Slices))
	}
	s := lay.Slices[0]
	// A point opposite the start angle is still inside the single 100% slice.
	x := s.CX + (s.In+s.Outer)/2*0.5
	y := s.CY - (s.In+s.Outer)/2*0.5
	if series, idx := Hit(c, r, x, y); series != 0 || idx != 0 {
		t.Fatalf("full pie hit = (%d,%d), want (0,0)", series, idx)
	}
}

func TestChartLayoutCachesGridToggle(t *testing.T) {
	c := chartCore(t, "HeatmapChart", "grid: true", tree.ChartData{}, 300, 200)
	r := c.Base().Bounds()
	keyOn := chartLayoutKeyFor(c, r)
	c.Grid.Set(false)
	keyOff := chartLayoutKeyFor(c, r)
	if keyOn == keyOff {
		t.Fatal("chart layout cache key ignored grid")
	}
}

func TestNiceStepGuards(t *testing.T) {
	for _, raw := range []float64{0, -5, 1e-9, 0.37, 7, 1234} {
		got := niceStep(raw)
		if raw > 0 && got <= 0 {
			t.Fatalf("niceStep(%v) = %v, want a positive step", raw, got)
		}
	}
}

func TestValueLabelTrims(t *testing.T) {
	cases := map[float64]string{0: "0", 1: "1", 1.5: "1.50", 1000: "1k", 2500: "2.5k"}
	for v, want := range cases {
		if got := ValueLabel(v); got != want {
			t.Errorf("ValueLabel(%v) = %q, want %q", v, got, want)
		}
	}
}

func TestBarHitAndMiss(t *testing.T) {
	c := chartCore(t, "BarChart", "", barData(), 300, 200)
	r := c.Base().Bounds()
	lay := LayoutOf(c, r)
	b := lay.Bars[0][1]
	if s, i := Hit(c, r, b.X+b.W/2, b.Y+b.H/2); s != 0 || i != 1 {
		t.Fatalf("hit on the second bar = (%d,%d), want (0,1)", s, i)
	}
	if _, i := Hit(c, r, r.X+1, r.Y+1); i != -1 {
		t.Fatalf("hit in the corner = %d, want -1", i)
	}
}

func TestAxisGutterLeavesRoomForLabels(t *testing.T) {
	c := chartCore(t, "BarChart", "", barData(), 300, 200)
	lay := LayoutOf(c, c.Base().Bounds())
	if got := lay.Plot.X - lay.Box.X; math.Abs(got-(AxisL+pad)) > 0.01 {
		t.Fatalf("left gutter = %v, want %v", got, AxisL+pad)
	}
	if lay.Plot.Bottom() >= lay.Box.Bottom() {
		t.Fatalf("plot reaches the bottom edge %v, want room for the category labels", lay.Plot)
	}
	c.Axis.Set(false)
	wide := LayoutOf(c, c.Base().Bounds())
	if wide.Plot.X != lay.Box.X+pad || wide.Plot.W <= lay.Plot.W {
		t.Fatalf("axis off plot = %v, want the full inner width", wide.Plot)
	}
}

func TestLegendShrinksThePlot(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"Jan", "Feb"},
		Series:     []tree.Series{{Label: "a", Values: []float64{1, 2}}, {Label: "b", Values: []float64{3, 4}}},
	}
	c := chartCore(t, "BarChart", "", data, 300, 200)
	plain := LayoutOf(c, c.Base().Bounds())
	c.Legend.Set(true)
	withLegend := LayoutOf(c, c.Base().Bounds())
	if withLegend.Legend.H <= 0 {
		t.Fatalf("legend height = %v, want a strip", withLegend.Legend.H)
	}
	if withLegend.Plot.H >= plain.Plot.H {
		t.Fatalf("plot height %v with a legend, want less than %v", withLegend.Plot.H, plain.Plot.H)
	}
}

func TestHorizontalBarsRunLeftToRight(t *testing.T) {
	c := chartCore(t, "BarChart", "horizontal: true", barData(), 300, 200)
	lay := LayoutOf(c, c.Base().Bounds())
	if !lay.Horizontal {
		t.Fatal("layout is not horizontal")
	}
	b := lay.Bars[0]
	if b[1].W <= b[0].W {
		t.Fatalf("widths = %v, %v; want Feb wider than Jan", b[0].W, b[1].W)
	}
	if !(b[0].Y < b[1].Y && b[1].Y < b[2].Y) {
		t.Fatalf("bars out of order: %v", b)
	}
	for _, r := range b {
		if math.Abs(r.X-lay.Plot.X) > 0.01 {
			t.Fatalf("bar %v does not start at the plot edge %v", r, lay.Plot.X)
		}
	}
}

func TestStackedBarsSitOnEachOther(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"Jan"},
		Series:     []tree.Series{{Values: []float64{10}}, {Values: []float64{20}}},
	}
	c := chartCore(t, "BarChart", "stacked: true", data, 300, 200)
	lay := LayoutOf(c, c.Base().Bounds())
	first, second := lay.Bars[0][0], lay.Bars[1][0]
	if math.Abs(second.Y+second.H-first.Y) > 0.01 {
		t.Fatalf("second bar %v does not sit on the first %v", second, first)
	}
	if second.H <= first.H {
		t.Fatalf("heights %v, %v; want the larger value taller", first.H, second.H)
	}
}

func TestHiddenSeriesLeavesTheScale(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"Jan"},
		Series:     []tree.Series{{Values: []float64{1}}, {Values: []float64{1000}}},
	}
	c := chartCore(t, "BarChart", "", data, 300, 200)
	full := LayoutOf(c, c.Base().Bounds())
	if full.Max < 1000 {
		t.Fatalf("max = %v, want the 1000 series in the scale", full.Max)
	}
	c.ToggleHidden(1)
	hidden := LayoutOf(c, c.Base().Bounds())
	if hidden.Max >= 1000 {
		t.Fatalf("max = %v after hiding the 1000 series", hidden.Max)
	}
}

func TestZoomWindowsTheCategories(t *testing.T) {
	cats := make([]string, 10)
	vals := make([]float64, 10)
	for i := range cats {
		cats[i] = strconv.Itoa(i)
		vals[i] = float64(i)
	}
	c := chartCore(t, "LineChart", "zoomable: true", tree.ChartData{Categories: cats, Series: []tree.Series{{Values: vals}}}, 400, 240)
	c.SetZoomRange(2, 6)
	lay := LayoutOf(c, c.Base().Bounds())
	if len(lay.CatPos) != 4 || len(lay.Points[0]) != 4 {
		t.Fatalf("visible = %d categories, %d points; want 4", len(lay.CatPos), len(lay.Points[0]))
	}
	// The first visible point is category 2, whose value is 2.
	if p := lay.Points[0][0]; math.Abs(p.Y-Pos(lay, 2)) > 0.01 {
		t.Fatalf("first point Y = %v, want the value 2 at %v", p.Y, Pos(lay, 2))
	}
}

func TestPosInvertsForVerticalCharts(t *testing.T) {
	c := chartCore(t, "BarChart", "", barData(), 300, 200)
	lay := LayoutOf(c, c.Base().Bounds())
	if Pos(lay, lay.Min) <= Pos(lay, lay.Max) {
		t.Fatalf("positions %v..%v, want min below max on a vertical chart", Pos(lay, lay.Min), Pos(lay, lay.Max))
	}
}

func TestPieSlicesCoverTheCircle(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"a", "b", "c"},
		Series:     []tree.Series{{Values: []float64{1, 2, 3}}},
	}
	lay := LayoutOf(chartCore(t, "PieChart", "", data, 300, 200), tree.Rect{W: 300, H: 200})
	if len(lay.Slices) != 3 {
		t.Fatalf("slices = %d", len(lay.Slices))
	}
	sum := 0.0
	for i, s := range lay.Slices {
		if i > 0 && math.Abs(s.Start-lay.Slices[i-1].End) > 1e-9 {
			t.Fatalf("slice %d starts at %v, previous ended at %v", i, s.Start, lay.Slices[i-1].End)
		}
		if s.Outer <= s.In {
			t.Fatalf("slice %d = %+v, want Outer > In", i, s)
		}
		sum += s.End - s.Start
	}
	if math.Abs(sum-2*math.Pi) > 1e-6 {
		t.Fatalf("slices cover %v rad, want a full circle", sum)
	}
}

func TestPieInnerRadiusCutsTheHole(t *testing.T) {
	data := tree.ChartData{Categories: []string{"a"}, Series: []tree.Series{{Values: []float64{1}}}}
	lay := LayoutOf(chartCore(t, "PieChart", "innerRadius: 0.5", data, 300, 200), tree.Rect{W: 300, H: 200})
	s := lay.Slices[0]
	if s.In <= 0 || math.Abs(s.In-s.Outer/2) > 0.01 {
		t.Fatalf("hole = %v of %v, want half the radius", s.In, s.Outer)
	}
}

func TestHeatmapCellsTileThePlot(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"a", "b", "c"},
		Series:     []tree.Series{{Values: []float64{1, 2, 3}}, {Values: []float64{4, 5, 6}}},
	}
	c := chartCore(t, "HeatmapChart", "", data, 300, 200)
	lay := LayoutOf(c, c.Base().Bounds())
	if len(lay.Cells) != 2 || len(lay.Cells[0]) != 3 {
		t.Fatalf("cells = %dx%d, want 2x3", len(lay.Cells), len(lay.Cells[0]))
	}
	for _, row := range lay.Cells {
		for _, cell := range row {
			if cell.W <= 0 || cell.H <= 0 {
				t.Fatalf("empty cell %v", cell)
			}
			if !lay.Plot.Contains(cell.X+cell.W/2, cell.Y+cell.H/2) {
				t.Fatalf("cell %v outside the plot %v", cell, lay.Plot)
			}
		}
	}
	if lay.Cells[1][0].Y <= lay.Cells[0][0].Y {
		t.Fatalf("rows %v and %v, want the second below the first", lay.Cells[0][0], lay.Cells[1][0])
	}
}

func TestFunnelStagesNarrowDown(t *testing.T) {
	data := tree.ChartData{Categories: []string{"a", "b"}, Series: []tree.Series{{Values: []float64{10, 5}}}}
	lay := LayoutOf(chartCore(t, "FunnelChart", "", data, 300, 200), tree.Rect{W: 300, H: 200})
	if len(lay.Funnel) != 2 || len(lay.FunnelTop) != 2 {
		t.Fatalf("funnel = %d stages", len(lay.Funnel))
	}
	if lay.FunnelTop[0] <= lay.FunnelTop[1] {
		t.Fatalf("widths %v, %v; want the first stage wider", lay.FunnelTop[0], lay.FunnelTop[1])
	}
}

func TestTreemapTilesFillThePlot(t *testing.T) {
	data := tree.ChartData{Categories: []string{"a", "b", "c"}, Series: []tree.Series{{Values: []float64{1, 2, 3}}}}
	lay := LayoutOf(chartCore(t, "TreemapChart", "grid: false", data, 300, 200), tree.Rect{W: 300, H: 200})
	if len(lay.Tiles) != 3 {
		t.Fatalf("tiles = %d, want one per category", len(lay.Tiles))
	}
	area := 0.0
	for _, r := range lay.Tiles {
		if !lay.Plot.Contains(r.X+r.W/2, r.Y+r.H/2) {
			t.Fatalf("tile %v outside the plot %v", r, lay.Plot)
		}
		area += r.W * r.H
	}
	if math.Abs(area-lay.Plot.W*lay.Plot.H) > lay.Plot.W*lay.Plot.H*0.001 {
		t.Fatalf("tiles cover %v of %v", area, lay.Plot.W*lay.Plot.H)
	}
}

func TestClamp(t *testing.T) {
	for _, tc := range []struct{ v, lo, hi, want float64 }{
		{-1, 0, 1, 0}, {0.5, 0, 1, 0.5}, {2, 0, 1, 1}, {5, 5, 3, 5},
	} {
		if got := Clamp(tc.v, tc.lo, tc.hi); got != tc.want {
			t.Errorf("Clamp(%v, %v, %v) = %v, want %v", tc.v, tc.lo, tc.hi, got, tc.want)
		}
	}
}
