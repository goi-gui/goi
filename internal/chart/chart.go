// Package chart computes the geometry of a chart: where its bars, points,
// slices and cells sit, and what lies under a pointer. It draws nothing, so it
// stays testable without a canvas, and paint renders the result.
package chart

import (
	"math"
	"strconv"
	"sync"

	"github.com/goi-gui/goi/internal/tree"
)

// Chart metrics in dp. The gutters are fixed rather than measured from the
// labels, so paint and hit-testing agree without both holding a text measurer.
const (
	pad     = 8.0
	AxisL   = 44.0 // room for the value labels on the left
	axisB   = 22.0 // room for the category labels below
	CatL    = 64.0 // room for the category labels on a horizontal bar
	legendH = 22.0
	ticks   = 4 // intervals between the value labels
	DotR    = 3.0
	LineW   = 2.0
)

// Point is a position in window space; the chart keeps its own so the
// geometry does not depend on a layout type that may change.
type Point struct{ X, Y float64 }

// Layout is where a chart draws. It is a pure function of the box, the
// data and the properties, so paint and hit-testing cannot drift apart.
type Layout struct {
	Box    tree.Rect // the whole element
	Plot   tree.Rect // the data area, excluding the axis labels
	Legend tree.Rect // the key strip, empty when the legend is off

	Min, Max float64
	// Baseline is the position of value 0: a y for a vertical chart, an x for a
	// horizontal bar.
	Baseline float64
	// Ticks is the value scale, bottom to top.
	Ticks []Tick
	// CatPos is the centre of each category along the main axis.
	CatPos []float64
	// Points holds each series' point positions: [series][category].
	Points [][]Point
	// Bars holds each bar: [series][category].
	Bars [][]tree.Rect
	// Slices holds the pie geometry, in data order.
	Slices []Slice
	// Horizontal is a bar chart that runs left to right.
	Horizontal bool

	// Radar is the centre and radius of a radar chart, and Spokes the outer
	// end of each category axis.
	CX, CY, Radius float64
	Spokes         []Point
	// Gauge is the arc of a gauge: its box, sweep and the value it shows.
	Gauge Gauge

	// Candles holds one OHLC candle geometry per category.
	Candles []Candle
	// Cells holds one heatmap cell per [row/series][column/category].
	Cells [][]tree.Rect
	// Funnel holds one bounding rect per stage, with the top and bottom widths
	// of its trapezoid.
	Funnel                  []tree.Rect
	FunnelTop, FunnelBottom []float64
	// Tiles holds one treemap tile per category; empty for zero values.
	Tiles []tree.Rect
}

// Gauge is where a GaugeChart draws: a ring arc around a centre, with
// the number inside.
type Gauge struct {
	CX, CY, Radius, Thickness float64
	Start, End                float64
	Value, Min, Max           float64
}

// Tick is one value label and the grid line it sits on.
type Tick struct {
	Value float64
	Label string
	Pos   float64
}

// Candle is one candlestick: its vertical prices mapped to the plot and
// the body rectangle between open and close.
type Candle struct {
	Index                         int
	X, OpenY, HighY, LowY, CloseY float64
	Body                          tree.Rect
	Up                            bool
}

// Slice is one wedge: angles in radians, 0 at 12 o'clock and growing
// clockwise, the way the painter's arc reads them.
type Slice struct {
	Series, Index     int
	Start, End        float64
	CX, CY, Outer, In float64
}

type chartLayoutKey struct {
	chart      *tree.Chart
	rect       tree.Rect
	version    uint64
	lo, hi     int
	hiddenHash uint64
	grid       bool
	legend     bool
	axis       bool
	stacked    bool
	horizontal bool
	min, max   float64
	inner      float64
	start      float64
	barGap     float64
}

type chartLayoutEntry struct {
	key    chartLayoutKey
	layout Layout
}

var (
	chartLayoutMu    sync.Mutex
	chartLayoutCache = map[*tree.Chart]chartLayoutEntry{}
)

func chartLayoutKeyFor(c *tree.Chart, r tree.Rect) chartLayoutKey {
	lo, hi := c.ViewRange()
	var hh uint64 = 1469598103934665603
	for _, h := range c.Hidden {
		hh *= 1099511628211
		if h {
			hh ^= 1
		}
	}
	return chartLayoutKey{
		chart: c, rect: r, version: c.DataRevision(), lo: lo, hi: hi, hiddenHash: hh,
		grid: c.Grid.Get(), legend: c.Legend.Get(), axis: c.Axis.Get(), stacked: c.Stacked.Get(),
		horizontal: c.Horizontal.Get(), min: c.Min.Get(), max: c.Max.Get(),
		inner: c.InnerRadius.Get(), start: c.StartAngle.Get(), barGap: c.BarGap.Get(),
	}
}

// LayoutOf computes the geometry of one chart. A chart with no data still
// gets a box, so a design can lay out before Go hands the values over. Results
// are cached per chart until data, zoom, visibility or geometry changes, so
// hover/selection repaints do not rebuild the whole layout.
func LayoutOf(c *tree.Chart, r tree.Rect) Layout {
	if c == nil {
		return Layout{Box: r}
	}
	key := chartLayoutKeyFor(c, r)
	chartLayoutMu.Lock()
	if e, ok := chartLayoutCache[c]; ok && e.key == key {
		lay := e.layout
		chartLayoutMu.Unlock()
		return lay
	}
	chartLayoutMu.Unlock()
	lay := computeChartLayout(c, r)
	chartLayoutMu.Lock()
	if len(chartLayoutCache) >= 256 {
		clear(chartLayoutCache)
	}
	chartLayoutCache[c] = chartLayoutEntry{key: key, layout: lay}
	chartLayoutMu.Unlock()
	return lay
}

func computeChartLayout(c *tree.Chart, r tree.Rect) Layout {
	l := Layout{Box: r, Horizontal: c.Horizontal.Get()}
	if r.W <= 0 || r.H <= 0 {
		return l
	}
	inner := tree.Rect{X: r.X + pad, Y: r.Y + pad,
		W: max(r.W-2*pad, 0), H: max(r.H-2*pad, 0)}
	pie := c.Node().Kind() == "PieChart"
	keys := len(c.Data.Series)
	if pie {
		keys = len(c.Data.Categories)
	}
	if c.Legend.Get() && keys > 1 {
		l.Legend = tree.Rect{X: inner.X, Y: inner.Y, W: inner.W, H: min(legendH, inner.H/3)}
		inner.Y += l.Legend.H
		inner.H = max(inner.H-l.Legend.H, 0)
	}
	switch c.Node().Kind() {
	case "PieChart":
		l.layoutPie(c, inner)
		return l
	case "GaugeChart":
		l.layoutGauge(c, inner)
		return l
	case "RadarChart":
		l.layoutRadar(c, inner)
		return l
	case "HeatmapChart":
		l.layoutHeatmap(c, inner)
		return l
	case "FunnelChart":
		l.layoutFunnel(c, inner)
		return l
	case "TreemapChart":
		l.layoutTreemap(c, inner)
		return l
	}
	l.Plot = tree.Rect{X: inner.X, Y: inner.Y, W: inner.W, H: inner.H}
	if c.Axis.Get() {
		if l.Horizontal {
			l.Plot.X += CatL
			l.Plot.W = max(l.Plot.W-CatL, 0)
			l.Plot.H = max(l.Plot.H-axisB, 0)
		} else {
			l.Plot.X += AxisL
			l.Plot.W = max(l.Plot.W-AxisL, 0)
			l.Plot.H = max(l.Plot.H-axisB, 0)
		}
	}
	if l.Plot.W <= 0 || l.Plot.H <= 0 {
		return l
	}

	n := c.CategoryCount()
	l.Min, l.Max, l.Baseline = chartRange(c, tree.Rect{X: l.Plot.X, Y: l.Plot.Y, W: l.Plot.W, H: l.Plot.H})
	l.Ticks, l.Min, l.Max = chartScale(l.Min, l.Max, l.Plot, l.Horizontal)
	l.Baseline = Pos(l, 0)

	l.CatPos = make([]float64, n)
	for i := 0; i < n; i++ {
		if l.Horizontal {
			l.CatPos[i] = l.Plot.Y + (float64(i)+0.5)*l.Plot.H/float64(n)
		} else {
			l.CatPos[i] = l.Plot.X + (float64(i)+0.5)*l.Plot.W/float64(n)
		}
	}

	kind := c.Node().Kind()
	if kind == "CandlestickChart" {
		l.layoutCandles(c, n)
		return l
	}
	if kind == "BarChart" {
		l.layoutBars(c, n)
		return l
	}
	l.Points = make([][]Point, len(c.Data.Series))
	stackedArea := c.Stacked.Get() && kind == "AreaChart"
	for s := range c.Data.Series {
		pts := make([]Point, n)
		for i := 0; i < n; i++ {
			v := ValueAt(c, s, i, stackedArea)
			pts[i] = Point{X: l.CatPos[i], Y: Pos(l, v)}
		}
		l.Points[s] = pts
	}
	return l
}

// layoutPie fills in the wedges for a pie or donut.
func (l *Layout) layoutPie(c *tree.Chart, inner tree.Rect) {
	l.Plot = inner
	if len(c.Data.Series) == 0 {
		return
	}
	values := c.Data.Series[0].Values
	total := 0.0
	for i, v := range values {
		if v > 0 && !c.SeriesHidden(i) {
			total += v
		}
	}
	cx, cy := inner.X+inner.W/2, inner.Y+inner.H/2
	outer := min(inner.W, inner.H) / 2
	if outer <= 0 || total <= 0 {
		return
	}
	in := Clamp(c.InnerRadius.Get(), 0, 1) * outer
	angle := c.StartAngle.Get() * math.Pi / 180
	l.Slices = make([]Slice, len(values))
	for i, v := range values {
		frac := 0.0
		if v > 0 && !c.SeriesHidden(i) {
			frac = v / total
		}
		end := angle + frac*2*math.Pi
		l.Slices[i] = Slice{
			Series: 0, Index: i, Start: angle, End: end,
			CX: cx, CY: cy, Outer: outer, In: in,
		}
		angle = end
	}
	l.Min, l.Max = 0, total
}

// layoutRadar places one spoke per category and each series' point along it.
// The spokes start at 12 o'clock and run clockwise, the way the other charts
// read their angles.
func (l *Layout) layoutRadar(c *tree.Chart, inner tree.Rect) {
	l.Plot = inner
	n := c.CategoryCount()
	if n == 0 {
		return
	}
	l.CX, l.CY = inner.X+inner.W/2, inner.Y+inner.H/2
	// Leave room for the category labels at the end of each spoke.
	l.Radius = min(inner.W, inner.H)/2 - 26
	if l.Radius <= 8 {
		return
	}
	l.Spokes = make([]Point, n)
	for i := range l.Spokes {
		a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(n)
		l.Spokes[i] = Point{
			X: l.CX + math.Cos(a)*l.Radius,
			Y: l.CY + math.Sin(a)*l.Radius,
		}
	}
	l.Min, l.Max, l.Baseline = chartRange(c, l.Plot)
	l.Ticks, l.Min, l.Max = chartScale(l.Min, l.Max,
		tree.Rect{X: l.CX - l.Radius, Y: l.CY - l.Radius, W: 2 * l.Radius, H: 2 * l.Radius}, false)
	l.Points = make([][]Point, len(c.Data.Series))
	for s := range c.Data.Series {
		pts := make([]Point, n)
		for i := 0; i < n; i++ {
			v, _ := c.DataAt(s, i)
			frac := 0.0
			if l.Max > l.Min {
				frac = Clamp((v-l.Min)/(l.Max-l.Min), 0, 1)
			}
			pts[i] = Point{
				X: l.CX + (l.Spokes[i].X-l.CX)*frac,
				Y: l.CY + (l.Spokes[i].Y-l.CY)*frac,
			}
		}
		l.Points[s] = pts
	}
}

// CandleValues reads the Open, High, Low and Close values for one candle.
// Missing higher/lower/close values fall back to the open so a short series
// still draws a flat candle.
func CandleValues(c *tree.Chart, i int) (open, high, low, close float64) {
	open, _ = c.DataAt(0, i)
	high, ok := c.DataAt(1, i)
	if !ok {
		high = open
	}
	low, ok = c.DataAt(2, i)
	if !ok {
		low = open
	}
	close, ok = c.DataAt(3, i)
	if !ok {
		close = open
	}
	if high < math.Max(open, close) {
		high = math.Max(open, close)
	}
	if low > math.Min(open, close) {
		low = math.Min(open, close)
	}
	return open, high, low, close
}

// layoutCandles maps the OHLC values onto the category columns and stores each
// candle's wick ends and body rectangle.
func (l *Layout) layoutCandles(c *tree.Chart, n int) {
	l.Candles = make([]Candle, n)
	band := l.Plot.W / float64(max(n, 1))
	bodyW := Clamp(band*0.55, 2, 22)
	for i := 0; i < n; i++ {
		o, h, lo, cl := CandleValues(c, i)
		x := l.CatPos[i]
		cd := Candle{
			Index: i, X: x,
			OpenY: Pos(*l, o), HighY: Pos(*l, h),
			LowY: Pos(*l, lo), CloseY: Pos(*l, cl),
			Up: cl >= o,
		}
		top, bot := math.Min(cd.OpenY, cd.CloseY), math.Max(cd.OpenY, cd.CloseY)
		cd.Body = tree.Rect{
			X: x - bodyW/2,
			Y: top,
			W: bodyW,
			H: math.Max(bot-top, 1.5),
		}
		l.Candles[i] = cd
	}
}

// layoutHeatmap lays the matrix cells across the plot, reserving a left gutter
// for row labels and a bottom strip for column labels when axis is on.
func (l *Layout) layoutHeatmap(c *tree.Chart, inner tree.Rect) {
	l.Plot = inner
	if c.Axis.Get() {
		l.Plot.X += CatL
		l.Plot.W = max(l.Plot.W-CatL, 0)
		l.Plot.H = max(l.Plot.H-axisB, 0)
	}
	rows := len(c.Data.Series)
	cols := c.CategoryCount()
	if rows == 0 || cols == 0 || l.Plot.W <= 0 || l.Plot.H <= 0 {
		return
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for s := range c.Data.Series {
		for i := 0; i < cols; i++ {
			if v, ok := c.DataAt(s, i); ok {
				lo, hi = math.Min(lo, v), math.Max(hi, v)
			}
		}
	}
	if math.IsInf(lo, 1) {
		lo, hi = 0, 1
	}
	if v := c.Min.Get(); v != 0 {
		lo = v
	}
	if v := c.Max.Get(); v != 0 {
		hi = v
	}
	if hi <= lo {
		hi = lo + 1
	}
	l.Min, l.Max = lo, hi
	gap := 0.0
	if c.Grid.Get() {
		gap = 2
	}
	cellW := l.Plot.W / float64(cols)
	cellH := l.Plot.H / float64(rows)
	inset := gap / 2
	l.Cells = make([][]tree.Rect, rows)
	for s := 0; s < rows; s++ {
		l.Cells[s] = make([]tree.Rect, cols)
		for i := 0; i < cols; i++ {
			l.Cells[s][i] = tree.Rect{
				X: l.Plot.X + float64(i)*cellW + inset,
				Y: l.Plot.Y + float64(s)*cellH + inset,
				W: max(cellW-gap, 0),
				H: max(cellH-gap, 0),
			}
		}
	}
}

// layoutFunnel stacks one centred trapezoid per category, wider for larger
// values. The last stage tapers slightly so the funnel closes at the bottom.
func (l *Layout) layoutFunnel(c *tree.Chart, inner tree.Rect) {
	l.Plot = inner
	n := c.CategoryCount()
	if n == 0 || inner.W <= 0 || inner.H <= 0 {
		return
	}
	values := make([]float64, n)
	maxV := 0.0
	for i := 0; i < n; i++ {
		if v, ok := c.DataAt(0, i); ok && v > 0 {
			values[i] = v
			if v > maxV {
				maxV = v
			}
		}
	}
	if maxV <= 0 {
		return
	}
	gap := 4.0
	if n > 1 && gap*float64(n-1) > inner.H*0.5 {
		gap = inner.H * 0.5 / float64(n-1)
	}
	stageH := (inner.H - gap*float64(n-1)) / float64(n)
	if stageH <= 0 {
		return
	}
	l.Min, l.Max = 0, maxV
	l.Funnel = make([]tree.Rect, n)
	l.FunnelTop = make([]float64, n)
	l.FunnelBottom = make([]float64, n)
	cx := inner.X + inner.W/2
	for i := 0; i < n; i++ {
		top := values[i] / maxV * inner.W
		bottom := 0.0
		if i+1 < n {
			bottom = values[i+1] / maxV * inner.W
			if bottom > top {
				bottom = top
			}
		} else {
			bottom = top * 0.82
		}
		w := math.Max(top, bottom)
		l.FunnelTop[i], l.FunnelBottom[i] = top, bottom
		l.Funnel[i] = tree.Rect{
			X: cx - w/2,
			Y: inner.Y + float64(i)*(stageH+gap),
			W: w,
			H: stageH,
		}
	}
}

type treemapItem struct {
	idx  int
	area float64
}

// layoutTreemap lays positive first-series values out with the squarified
// treemap algorithm, then insets each tile for the grid gap.
func (l *Layout) layoutTreemap(c *tree.Chart, inner tree.Rect) {
	l.Plot = inner
	n := c.CategoryCount()
	if n == 0 || inner.W <= 0 || inner.H <= 0 {
		return
	}
	tiles := make([]tree.Rect, n)
	items := make([]treemapItem, 0, n)
	total := 0.0
	maxV := 0.0
	for i := 0; i < n; i++ {
		v, ok := c.DataAt(0, i)
		if !ok || v <= 0 {
			continue
		}
		items = append(items, treemapItem{idx: i, area: v})
		total += v
		if v > maxV {
			maxV = v
		}
	}
	if total <= 0 {
		return
	}
	area := inner.W * inner.H
	for i := range items {
		items[i].area = items[i].area / total * area
	}
	slicesSortTreemap(items)
	squarify(items, inner, tiles)
	gap := 0.0
	if c.Grid.Get() {
		gap = 2
	}
	if gap > 0 {
		for i := range tiles {
			t := &tiles[i]
			if t.W <= 0 || t.H <= 0 {
				continue
			}
			if t.W <= gap || t.H <= gap {
				*t = tree.Rect{}
				continue
			}
			t.X += gap / 2
			t.Y += gap / 2
			t.W -= gap
			t.H -= gap
		}
	}
	l.Min, l.Max = 0, maxV
	l.Tiles = tiles
}

func slicesSortTreemap(items []treemapItem) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].area > items[j-1].area; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func squarify(items []treemapItem, rect tree.Rect, out []tree.Rect) {
	if len(items) == 0 || rect.W <= 0 || rect.H <= 0 {
		return
	}
	if len(items) == 1 {
		out[items[0].idx] = rect
		return
	}
	side := math.Min(rect.W, rect.H)
	rowEnd := 1
	rowSum := items[0].area
	pos := 1
	for pos < len(items) {
		if worstTreemapRatioRange(items, rowEnd+1, rowSum+items[pos].area, side) <= worstTreemapRatioRange(items, rowEnd, rowSum, side) {
			rowEnd++
			rowSum += items[pos].area
			pos++
		} else {
			break
		}
	}
	row := items[:rowEnd]
	if rect.W >= rect.H {
		rowW := rowSum / rect.H
		if rowW > rect.W {
			rowW = rect.W
		}
		y := rect.Y
		for k, it := range row {
			h := it.area / rowW
			if k == len(row)-1 {
				h = rect.Bottom() - y
			}
			out[it.idx] = tree.Rect{X: rect.X, Y: y, W: rowW, H: h}
			y += h
		}
		rest := tree.Rect{X: rect.X + rowW, Y: rect.Y, W: max(rect.W-rowW, 0), H: rect.H}
		squarify(items[pos:], rest, out)
		return
	}
	rowH := rowSum / rect.W
	if rowH > rect.H {
		rowH = rect.H
	}
	x := rect.X
	for k, it := range row {
		w := it.area / rowH
		if k == len(row)-1 {
			w = rect.Right() - x
		}
		out[it.idx] = tree.Rect{X: x, Y: rect.Y, W: w, H: rowH}
		x += w
	}
	rest := tree.Rect{X: rect.X, Y: rect.Y + rowH, W: rect.W, H: max(rect.H-rowH, 0)}
	squarify(items[pos:], rest, out)
}

func worstTreemapRatioRange(items []treemapItem, end int, sum, side float64) float64 {
	if sum <= 0 || side <= 0 || end <= 0 || end > len(items) {
		return math.Inf(1)
	}
	maxA, minA := items[0].area, items[0].area
	for i := 1; i < end; i++ {
		a := items[i].area
		if a > maxA {
			maxA = a
		}
		if a < minA {
			minA = a
		}
	}
	if minA <= 0 {
		return math.Inf(1)
	}
	s2 := side * side
	sum2 := sum * sum
	return math.Max(s2*maxA/sum2, sum2/(s2*minA))
}

// GaugeSweep is how far a gauge arc runs: 240 degrees, leaving the gap at the
// bottom so the ends read as a scale rather than a ring.
const GaugeSweep = 240.0 * math.Pi / 180

// layoutGauge places the arc and reads the single value it shows.
func (l *Layout) layoutGauge(c *tree.Chart, inner tree.Rect) {
	l.Plot = inner
	l.CX, l.CY = inner.X+inner.W/2, inner.Y+inner.H/2
	l.Radius = min(inner.W, inner.H) / 2
	if l.Radius <= 0 {
		return
	}
	l.Gauge = Gauge{
		CX: l.CX, CY: l.CY,
		Radius:    l.Radius,
		Thickness: Clamp(l.Radius*0.18, 6, 24),
		Start:     c.StartAngle.Get()*math.Pi/180 - GaugeSweep/2,
	}
	l.Gauge.End = l.Gauge.Start + GaugeSweep
	v, _ := c.DataAt(0, 0)
	lo, hi := c.Min.Get(), c.Max.Get()
	if lo == 0 && hi == 0 {
		lo, hi = 0, math.Max(v, 1)
	}
	if hi <= lo {
		hi = lo + 1
	}
	l.Gauge.Value, l.Gauge.Min, l.Gauge.Max = v, lo, hi
	l.Min, l.Max = lo, hi
}

// layoutBars places grouped or stacked bars, vertical or horizontal.
func (l *Layout) layoutBars(c *tree.Chart, n int) {
	layout := *l
	ns := len(c.Data.Series)
	l.Bars = make([][]tree.Rect, ns)
	stacked := c.Stacked.Get()
	group := l.Plot.W / float64(max(n, 1))
	if l.Horizontal {
		group = l.Plot.H / float64(max(n, 1))
	}
	for s := range c.Data.Series {
		l.Bars[s] = make([]tree.Rect, n)
	}
	for i := 0; i < n; i++ {
		pos := l.CatPos[i]
		base := l.Baseline
		for s := 0; s < ns; s++ {
			v, _ := c.DataAt(s, i)
			var r tree.Rect
			if stacked {
				end := Pos(layout, ValueAt(c, s, i, true))
				if l.Horizontal {
					r = tree.Rect{X: min(base, end), Y: pos - group*0.4,
						W: math.Abs(end - base), H: group * 0.8}
				} else {
					r = tree.Rect{X: pos - group*0.4, Y: min(base, end),
						W: group * 0.8, H: math.Abs(end - base)}
				}
				base = end
			} else if l.Horizontal {
				w := group * 0.8 / float64(max(ns, 1))
				x := pos - group*0.4 + float64(s)*w
				end := Pos(layout, v)
				r = tree.Rect{X: min(l.Baseline, end), Y: x, W: math.Abs(end - l.Baseline), H: w}
			} else {
				// A vertical chart has room for a gap between the bars of one
				// group; a horizontal one does not, so the property is ignored
				// there. The gap shrinks to nothing before it can eat a bar.
				gap := math.Max(0, c.BarGap.Get())
				w := (group*0.8 - gap*float64(max(ns-1, 0))) / float64(max(ns, 1))
				if w < 1 {
					gap, w = 0, group*0.8/float64(max(ns, 1))
				}
				x := pos - group*0.4 + float64(s)*(w+gap)
				end := Pos(layout, v)
				r = tree.Rect{X: x, Y: min(l.Baseline, end), W: w, H: math.Abs(end - l.Baseline)}
			}
			l.Bars[s][i] = r
		}
	}
}

// ValueAt returns one value, or the running sum up to series s in a stacked
// chart.
func ValueAt(c *tree.Chart, s, i int, stacked bool) float64 {
	if !stacked {
		v, _ := c.DataAt(s, i)
		return v
	}
	sum := 0.0
	for k := 0; k <= s; k++ {
		if c.SeriesHidden(k) {
			continue
		}
		v, _ := c.DataAt(k, i)
		sum += v
	}
	return sum
}

// chartRange is the lowest and highest value the data needs, widened to include
// zero when the drawing is anchored at the baseline.
func chartRange(c *tree.Chart, plot tree.Rect) (lo, hi, baseline float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	kind := c.Node().Kind()
	stacked := c.Stacked.Get() && (kind == "BarChart" || kind == "AreaChart")
	n := c.CategoryCount()
	for i := 0; i < n; i++ {
		if stacked {
			sum := 0.0
			for s := range c.Data.Series {
				if c.SeriesHidden(s) {
					continue
				}
				v, _ := c.DataAt(s, i)
				sum += v
			}
			lo, hi = math.Min(lo, math.Min(sum, 0)), math.Max(hi, math.Max(sum, 0))
			continue
		}
		for s := range c.Data.Series {
			if c.SeriesHidden(s) {
				continue
			}
			v, _ := c.DataAt(s, i)
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}
	if math.IsInf(lo, 1) {
		lo, hi = 0, 1
	}
	if min := c.Min.Get(); min != 0 {
		lo = min
	}
	if max := c.Max.Get(); max != 0 {
		hi = max
	}
	if c.Min.Get() == 0 && c.Max.Get() == 0 {
		// Bars and areas sit on zero; a line may float above it, but a range
		// with no zero in it would magnify noise, so it keeps zero in view.
		switch kind {
		case "BarChart", "AreaChart":
			lo, hi = math.Min(lo, 0), math.Max(hi, 0)
		}
	}
	if kind == "RadarChart" && c.Min.Get() == 0 {
		// A radar's shape is its distance from the centre, so zero belongs on
		// the scale even when a `max` pins the other end.
		lo = math.Min(lo, 0)
	}
	if hi <= lo {
		hi = lo + 1
	}
	_ = plot
	baseline = 0
	return lo, hi, baseline
}

// chartScale rounds the value range out to whole ticks and returns them with
// the range they span.
func chartScale(lo, hi float64, plot tree.Rect, horizontal bool) ([]Tick, float64, float64) {
	step := niceStep((hi - lo) / ticks)
	lo = math.Floor(lo/step) * step
	hi = math.Ceil(hi/step) * step
	if hi <= lo {
		hi = lo + step
	}
	var ticks []Tick
	for v := lo; v <= hi+step/2; v += step {
		var pos float64
		frac := (v - lo) / (hi - lo)
		if horizontal {
			pos = plot.X + frac*plot.W
		} else {
			pos = plot.Bottom() - frac*plot.H
		}
		ticks = append(ticks, Tick{Value: v, Label: ValueLabel(v), Pos: pos})
	}
	return ticks, lo, hi
}

// niceStep rounds a raw step up to 1, 2 or 5 times a power of ten, which is the
// scale ticks people read.
func niceStep(raw float64) float64 {
	if raw <= 0 || math.IsNaN(raw) || math.IsInf(raw, 0) {
		return 1
	}
	pow := math.Pow(10, math.Floor(math.Log10(raw)))
	if pow <= 0 || math.IsInf(pow, 0) || math.IsNaN(pow) {
		return 1
	}
	switch f := raw / pow; {
	case f <= 1:
		return pow
	case f <= 2:
		return 2 * pow
	case f <= 5:
		return 5 * pow
	}
	return 10 * pow
}

// Pos maps a value to its position along the value axis.
func Pos(l Layout, v float64) float64 {
	frac := 0.0
	if l.Max > l.Min {
		frac = (v - l.Min) / (l.Max - l.Min)
	}
	if l.Horizontal {
		return l.Plot.X + frac*l.Plot.W
	}
	return l.Plot.Bottom() - frac*l.Plot.H
}

// ValueLabel formats a tick: whole numbers stay whole, thousands get a k,
// and anything else keeps two decimals at most.
func ValueLabel(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 1_000_000:
		return trimZero(strconv.FormatFloat(v/1_000_000, 'f', 1, 64)) + "M"
	case a >= 1000:
		return trimZero(strconv.FormatFloat(v/1000, 'f', 1, 64)) + "k"
	case v == math.Trunc(v):
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return trimZero(strconv.FormatFloat(v, 'f', 2, 64))
}

// trimZero drops a trailing ".0" a one-decimal format leaves behind.
func trimZero(s string) string {
	for _, suffix := range []string{".0", ".00"} {
		if len(s) > len(suffix) && s[len(s)-len(suffix):] == suffix {
			return s[:len(s)-len(suffix)]
		}
	}
	return s
}

// chartHit finds the point under a position: the slice for a pie, otherwise the
// nearest category and, for bars, the bar that contains the point.
func chartHit(c *tree.Chart, r tree.Rect, x, y float64) (series, index int) {
	l := LayoutOf(c, r)
	if c.Node().Kind() == "PieChart" {
		return pieHit(l, x, y)
	}
	switch c.Node().Kind() {
	case "CandlestickChart":
		if len(l.CatPos) == 0 || !l.Plot.Contains(x, y) {
			return -1, -1
		}
		best, bestD := -1, math.Inf(1)
		for i, p := range l.CatPos {
			if d := math.Abs(p - x); d < bestD {
				best, bestD = i, d
			}
		}
		return 0, best
	case "HeatmapChart":
		for s, row := range l.Cells {
			for i, cell := range row {
				if cell.W > 0 && cell.H > 0 && contains(cell, x, y) {
					return s, i
				}
			}
		}
		return -1, -1
	case "FunnelChart":
		for i, stage := range l.Funnel {
			if stage.W > 0 && stage.H > 0 && contains(stage, x, y) {
				return 0, i
			}
		}
		return -1, -1
	case "TreemapChart":
		for i, tile := range l.Tiles {
			if tile.W > 0 && tile.H > 0 && contains(tile, x, y) {
				return 0, i
			}
		}
		return -1, -1
	case "RadarChart":
		return radarHit(l, c, x, y)
	case "GaugeChart":
		// One value, so any press on the dial picks it.
		if l.Plot.Contains(x, y) {
			return 0, 0
		}
		return -1, -1
	}
	if len(l.CatPos) == 0 {
		return -1, -1
	}
	// The nearest category along the main axis.
	best, bestD := -1, math.Inf(1)
	for i, p := range l.CatPos {
		d := math.Abs(p - x)
		if l.Horizontal {
			d = math.Abs(p - y)
		}
		if d < bestD {
			best, bestD = i, d
		}
	}
	if best < 0 {
		return -1, -1
	}
	if c.Node().Kind() == "BarChart" {
		for s := range l.Bars {
			if s < len(l.Bars) && best < len(l.Bars[s]) && contains(l.Bars[s][best], x, y) {
				return s, best
			}
		}
		// Inside the strip but between the bars: keep the category, and let
		// paint highlight the group.
		if l.Plot.Contains(x, y) {
			return 0, best
		}
		return -1, -1
	}
	// A line, area or scatter chart: the series whose point is closest.
	bs, bd := 0, math.Inf(1)
	for s := range l.Points {
		if best >= len(l.Points[s]) || c.SeriesHidden(s) {
			continue
		}
		p := l.Points[s][best]
		d := math.Hypot(p.X-x, p.Y-y)
		if d < bd {
			bs, bd = s, d
		}
	}
	if !l.Plot.Contains(x, y) {
		return -1, -1
	}
	return bs, best
}

// radarHit picks the spoke the pointer is nearest in angle, then the series'
// point closest to it.
func radarHit(l Layout, c *tree.Chart, x, y float64) (series, index int) {
	if len(l.Spokes) == 0 {
		return -1, -1
	}
	best, bestD := -1, math.Inf(1)
	for i, sp := range l.Spokes {
		d := math.Hypot(sp.X-x, sp.Y-y)
		if d < bestD {
			best, bestD = i, d
		}
	}
	if best < 0 || !l.Plot.Contains(x, y) {
		return -1, -1
	}
	bs, bd := 0, math.Inf(1)
	for s := range l.Points {
		if best >= len(l.Points[s]) || c.SeriesHidden(s) {
			continue
		}
		p := l.Points[s][best]
		if d := math.Hypot(p.X-x, p.Y-y); d < bd {
			bs, bd = s, d
		}
	}
	return bs, best
}

// pieHit finds the wedge under a position, respecting the hole of a donut.
func pieHit(l Layout, x, y float64) (series, index int) {
	for i, s := range l.Slices {
		dx, dy := x-s.CX, y-s.CY
		r := math.Hypot(dx, dy)
		// The very centre is where every wedge meets: leave it out so a press
		// there does not pick one arbitrary slice.
		if r < math.Max(s.In, 6) || r > s.Outer {
			continue
		}
		// atan2 measured from 12 o'clock, growing clockwise.
		angle := math.Atan2(dx, -dy)
		if angle < 0 {
			angle += 2 * math.Pi
		}
		span := s.End - s.Start
		if span >= 2*math.Pi-1e-9 {
			return s.Series, i
		}
		start := math.Mod(s.Start, 2*math.Pi)
		if start < 0 {
			start += 2 * math.Pi
		}
		rel := angle - start
		if rel < 0 {
			rel += 2 * math.Pi
		}
		if rel <= span+1e-9 {
			return s.Series, i
		}
	}
	return -1, -1
}

// Hit is chartHit for the input layer, which must land on the same point
// the painter drew.
func Hit(c *tree.Chart, r tree.Rect, x, y float64) (series, index int) {
	return chartHit(c, r, x, y)
}

// Clamp holds v between lo and hi.
func Clamp(v, lo, hi float64) float64 {
	if hi < lo {
		return lo
	}
	return math.Max(lo, math.Min(hi, v))
}

// contains reports whether a point is inside a rect.
func contains(r tree.Rect, x, y float64) bool {
	return x >= r.X && x <= r.Right() && y >= r.Y && y <= r.Bottom()
}

// ---------------------------------------------------------------- painting

// paintChart draws the surface, the axes, the series and the hover state.
