package paint

import (
	"math"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func (l *List) paintChart(c *tree.Chart, r tree.Rect, clip tree.Rect) {
	if c.Background() != 0 || c.BorderThickness() > 0 {
		l.paintBox(c.Base(), r, clip)
	}
	area := chartArea(r)
	cl := intersect(clip, area)
	lay := chart.LayoutOf(c, r)
	col := l.Theme.Colors
	axisStyle := l.style("labelSmall")

	switch c.Node().Kind() {
	case "PieChart":
		l.paintPie(c, lay, cl)
		l.paintLegend(c, lay, cl, axisStyle, pieColors(c, *l.Theme))
		l.paintChartTooltip(c, lay, cl, axisStyle)
		return
	case "GaugeChart":
		l.paintGauge(c, lay, cl)
		return
	case "RadarChart":
		l.paintRadar(c, lay, cl, axisStyle)
		l.paintLegend(c, lay, cl, axisStyle, seriesPalette(*l.Theme))
		l.paintChartTooltip(c, lay, cl, axisStyle)
		return
	case "HeatmapChart":
		l.paintHeatmap(c, lay, cl, axisStyle)
		l.paintChartBrush(c, lay, cl, 0.22)
		l.paintChartTooltip(c, lay, cl, axisStyle)
		return
	case "FunnelChart":
		l.paintFunnel(c, lay, cl, axisStyle)
		l.paintChartTooltip(c, lay, cl, axisStyle)
		return
	case "TreemapChart":
		l.paintTreemap(c, lay, cl, axisStyle)
		l.paintChartTooltip(c, lay, cl, axisStyle)
		return
	}

	// Grid and value labels.
	if c.Grid.Get() {
		for _, t := range lay.Ticks {
			if lay.Horizontal {
				l.vLine(t.Pos, lay.Plot.Y, lay.Plot.H, withAlpha(chartGrid(c, col.OutlineVariant), 0.45), cl)
			} else {
				l.hLine(lay.Plot.X, t.Pos, lay.Plot.W, withAlpha(chartGrid(c, col.OutlineVariant), 0.45), cl)
			}
		}
	}
	if c.Axis.Get() {
		for _, t := range lay.Ticks {
			if lay.Horizontal {
				box := tree.Rect{X: t.Pos - 28, Y: lay.Plot.Bottom() + 2, W: 56, H: 16}
				l.textIn(t.Label, axisStyle, chartText(c, col.OnSurfaceVariant), box, AlignCenter, cl)
			} else {
				// Keep the top and bottom labels inside the plot, so the legend
				// above it does not overwrite one.
				y := chart.Clamp(t.Pos-8, lay.Plot.Y, lay.Plot.Bottom()-16)
				box := tree.Rect{X: lay.Plot.X - chart.AxisL + 2, Y: y, W: chart.AxisL - 10, H: 16}
				l.textIn(t.Label, axisStyle, chartText(c, col.OnSurfaceVariant), box, AlignEnd, cl)
			}
		}
		for i, p := range lay.CatPos {
			label := c.CategoryLabel(i)
			if lay.Horizontal {
				box := tree.Rect{X: lay.Plot.X - chart.CatL + 4, Y: p - 8, W: chart.CatL - 10, H: 16}
				l.textIn(label, axisStyle, chartText(c, col.OnSurfaceVariant), box, AlignEnd, cl)
			} else {
				box := tree.Rect{X: p - 40, Y: lay.Plot.Bottom() + 2, W: 80, H: 16}
				l.textIn(label, axisStyle, chartText(c, col.OnSurfaceVariant), box, AlignCenter, cl)
			}
		}
	}

	pal := seriesPalette(*l.Theme)
	// The baseline is value 0: a y for a vertical chart, an x for a horizontal
	// bar. It is only drawn when zero is in range, so a chart of positive
	// numbers does not grow a line along its own edge.
	if c.Node().Kind() != "CandlestickChart" {
		if lay.Horizontal {
			if lay.Baseline >= lay.Plot.X && lay.Baseline <= lay.Plot.Right() {
				l.vLine(lay.Baseline, lay.Plot.Y, lay.Plot.H, withAlpha(col.Outline, 0.7), cl)
			}
		} else if lay.Baseline >= lay.Plot.Y && lay.Baseline <= lay.Plot.Y+lay.Plot.H {
			l.hLine(lay.Plot.X, lay.Baseline, lay.Plot.W, withAlpha(col.Outline, 0.7), cl)
		}
	}

	l.paintChartBrush(c, lay, cl, 0.16)

	// Hover band behind the series, so the point the tooltip names reads.
	if c.HoverIndex >= 0 && c.HoverIndex < len(lay.CatPos) {
		band := 0.0
		band = 28
		if lay.Horizontal {
			l.fillRect(tree.Rect{X: lay.Plot.X, Y: lay.CatPos[c.HoverIndex] - band/2,
				W: lay.Plot.W, H: band}, withAlpha(col.OnSurface, 0.05), 0, 0, 0, cl)
		} else {
			l.fillRect(tree.Rect{X: lay.CatPos[c.HoverIndex] - band/2, Y: lay.Plot.Y,
				W: band, H: lay.Plot.H}, withAlpha(col.OnSurface, 0.05), 0, 0, 0, cl)
		}
	}

	switch c.Node().Kind() {
	case "BarChart":
		l.paintBars(c, lay, cl, pal)
	case "LineChart", "ScatterChart":
		l.paintLines(c, lay, cl, pal)
	case "AreaChart":
		l.paintAreas(c, lay, cl, pal)
		l.paintLines(c, lay, cl, pal)
	case "CandlestickChart":
		l.paintCandles(c, lay, cl)
	}
	if c.Values.Get() {
		l.paintChartValues(c, lay, cl, axisStyle, pal)
	}
	l.paintLegend(c, lay, cl, axisStyle, pal)
	l.paintChartTooltip(c, lay, cl, axisStyle)
}

// chartArea is the box a chart paints in: its own frame, since the axes live
// inside it.
func chartArea(r tree.Rect) tree.Rect { return r }

// seriesPalette is the chart colour cycle: the scheme's accents first, so a
// chart follows light and dark with no extra configuration.
func seriesPalette(t m3.Theme) []uint32 {
	c := t.Colors
	return []uint32{c.Primary, c.Tertiary, c.Secondary, c.Error, c.PrimaryContainer, c.TertiaryContainer}
}

// chartText is the colour of every label a chart writes, or the scheme's own
// role when the design named none.
func chartText(c *tree.Chart, fallback uint32) uint32 {
	if v := c.TextColor.Get(); v != 0 {
		return v
	}
	return fallback
}

// chartGrid is the colour of the value lines, a radar's rings and spokes, and a
// gauge's track.
func chartGrid(c *tree.Chart, fallback uint32) uint32 {
	if v := c.GridColor.Get(); v != 0 {
		return v
	}
	return fallback
}

// roleName reads one item of a colour list: a theme role resolves from the
// scheme, while a custom colour cannot, because the painter has no access to the
// app's table. The second result says whether the role was one it can resolve.
func roleName(role string) (string, bool) {
	if role == "" || strings.HasPrefix(role, "custom:") {
		return "", false
	}
	return role, true
}

// seriesColor is the colour of one series, or the palette's turn. A role
// written in the design is resolved here, so the series follows the scheme.
func seriesColor(c *tree.Chart, t m3.Theme, pal []uint32, s int) uint32 {
	if s < len(c.Data.Series) {
		ser := c.Data.Series[s]
		if name, ok := roleName(ser.ColorRole); ok {
			if col, ok := t.Colors.Role(name); ok {
				if ser.ColorAlphaSet && ser.ColorAlpha != 255 {
					col = withAlpha(col, float64(ser.ColorAlpha)/255)
				}
				return col
			}
		}
		if c.Data.Series[s].Color != 0 {
			return c.Data.Series[s].Color
		}
	}
	return pal[s%len(pal)]
}

// pointColor is the colour of one point. A pie colours each slice from the
// palette; an explicit series colour or a per-slice colour wins.
func pointColor(c *tree.Chart, t m3.Theme, pal []uint32, s, i int) uint32 {
	if s < len(c.Data.Series) {
		ser := c.Data.Series[s]
		if i < len(ser.ColorRoles) {
			if name, ok := roleName(ser.ColorRoles[i]); ok {
				if col, ok := t.Colors.Role(name); ok {
					if i < len(ser.ColorAlphas) && ser.ColorAlphas[i] != 255 {
						col = withAlpha(col, float64(ser.ColorAlphas[i])/255)
					}
					return col
				}
			}
		}
		if i < len(ser.Colors) && ser.Colors[i] != 0 {
			return ser.Colors[i]
		}
	}
	if c.Node().Kind() == "PieChart" {
		if s < len(c.Data.Series) && (c.Data.Series[s].Color != 0 || c.Data.Series[s].ColorRole != "") {
			return seriesColor(c, t, pal, s)
		}
		return pal[i%len(pal)]
	}
	return seriesColor(c, t, pal, s)
}

// pieColors hands the legend the colours the slices were drawn with.
func pieColors(c *tree.Chart, t m3.Theme) []uint32 {
	pal := seriesPalette(t)
	out := make([]uint32, 0, len(c.Data.Categories))
	for i := range c.Data.Categories {
		out = append(out, pointColor(c, t, pal, 0, i))
	}
	return out
}

// paintRadar draws the rings, the spokes, and one polygon per series.
func (l *List) paintRadar(c *tree.Chart, lay chart.Layout, clip tree.Rect, style m3.TextStyle) {
	if len(lay.Spokes) < 3 || lay.Radius <= 0 {
		return
	}
	col := l.Theme.Colors
	if c.Grid.Get() {
		// A ring per tick, drawn as a closed polygon through the spokes: on a
		// radar the scale is a shape, not a line.
		for _, t := range lay.Ticks {
			frac := 0.0
			if lay.Max > lay.Min {
				frac = (t.Value - lay.Min) / (lay.Max - lay.Min)
			}
			if frac <= 0 {
				continue
			}
			ring := make([]chart.Point, len(lay.Spokes))
			for i, sp := range lay.Spokes {
				ring[i] = chart.Point{X: lay.CX + (sp.X-lay.CX)*frac, Y: lay.CY + (sp.Y-lay.CY)*frac}
			}
			for i := range ring {
				l.chartSegment(ring[i], ring[(i+1)%len(ring)], withAlpha(chartGrid(c, col.OutlineVariant), 0.45), 1, clip)
			}
		}
	}
	if c.Axis.Get() {
		for i, sp := range lay.Spokes {
			l.chartSegment(chart.Point{X: lay.CX, Y: lay.CY}, sp, withAlpha(chartGrid(c, col.OutlineVariant), 0.45), 1, clip)
			dx, dy := sp.X-lay.CX, sp.Y-lay.CY
			d := math.Hypot(dx, dy)
			if d == 0 {
				continue
			}
			bx := sp.X + dx/d*22 - 40
			by := sp.Y + dy/d*12 - 8
			box := tree.Rect{X: bx, Y: by, W: 80, H: 16}
			l.textIn(c.CategoryLabel(i), style, chartText(c, col.OnSurfaceVariant), box, AlignCenter, clip)
		}
	}
	pal := seriesPalette(*l.Theme)
	for s, pts := range lay.Points {
		if c.SeriesHidden(s) || len(pts) < 2 {
			continue
		}
		color := seriesColor(c, *l.Theme, pal, s)
		// The wash inside the polygon is what makes two series read apart.
		for i := range pts {
			l.fillTriangle(chart.Point{X: lay.CX, Y: lay.CY}, pts[i], pts[(i+1)%len(pts)],
				withAlpha(color, 0.16), clip)
		}
		for i := range pts {
			l.chartSegment(pts[i], pts[(i+1)%len(pts)], color, chart.LineW, clip)
		}
		if c.Points.Get() {
			for i, p := range pts {
				radius := chart.DotR
				if c.HoverIndex == i && c.HoverSeries == s {
					radius = chart.DotR + 2
				}
				l.chartDot(p, radius, color, clip)
			}
		}
		if c.Values.Get() {
			for i, p := range pts {
				v, _ := c.DataAt(s, i)
				box := tree.Rect{X: p.X - 20, Y: p.Y - 18, W: 40, H: 16}
				l.textIn(chart.ValueLabel(v), style, chartText(c, col.OnSurfaceVariant), box, AlignCenter, clip)
			}
		}
	}
}

// paintGauge draws the track, the filled part and the number in the middle.
func (l *List) paintGauge(c *tree.Chart, lay chart.Layout, clip tree.Rect) {
	g := lay.Gauge
	if g.Radius <= 0 {
		return
	}
	col := l.Theme.Colors
	box := [4]float32{float32(g.CX - g.Radius), float32(g.CY - g.Radius), float32(2 * g.Radius), float32(2 * g.Radius)}
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Arc, Rect: box,
		Color:      withAlpha(chartGrid(c, col.SurfaceVariant), 1),
		Thickness:  float32(g.Thickness),
		StartAngle: float32(g.Start),
		EndAngle:   float32(g.End),
		Clip:       clipArr(clip),
	})
	frac := chart.Clamp((g.Value-g.Min)/(g.Max-g.Min), 0, 1)
	color := pointColor(c, *l.Theme, seriesPalette(*l.Theme), 0, 0)
	if frac > 0 {
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: Arc, Rect: box,
			Color:      color,
			Thickness:  float32(g.Thickness),
			StartAngle: float32(g.Start),
			EndAngle:   float32(g.Start + (g.End-g.Start)*frac),
			Clip:       clipArr(clip),
		})
	}
	// The number is the point of a gauge, so it is always written.
	style := l.style("headlineSmall")
	label := chart.ValueLabel(g.Value)
	tw := textWidth(l, label, style)
	nbox := tree.Rect{X: g.CX - tw/2 - 4, Y: g.CY - style.Size*0.8, W: tw + 8, H: style.Size * 1.6}
	l.textIn(label, style, chartText(c, col.OnSurface), nbox, AlignCenter, clip)
}

// fillTriangle fills a triangle with the same rounded-rect pipeline, by
// drawing a thin column per device column: a radar's wash needs a polygon no
// shape kind offers.
func (l *List) fillTriangle(a, b, c chart.Point, color uint32, clip tree.Rect) {
	minX := math.Min(a.X, math.Min(b.X, c.X))
	maxX := math.Max(a.X, math.Max(b.X, c.X))
	if maxX-minX < 1 {
		return
	}
	edges := [][2]chart.Point{{a, b}, {b, c}, {c, a}}
	for x := minX; x < maxX; x += 1 {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, e := range edges {
			p, q := e[0], e[1]
			if (p.X <= x) == (q.X <= x) {
				continue
			}
			t := (x - p.X) / (q.X - p.X)
			y := p.Y + (q.Y-p.Y)*t
			lo, hi = math.Min(lo, y), math.Max(hi, y)
		}
		if hi <= lo {
			continue
		}
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect:  [4]float32{float32(x), float32(lo), 1.2, float32(hi - lo)},
			Color: color, Clip: clipArr(clip),
		})
	}
}

// paintBars draws every bar, the hovered one lighter.
func (l *List) paintBars(c *tree.Chart, lay chart.Layout, clip tree.Rect, pal []uint32) {
	// A bar has its own corner and outline; an unset barRadius follows the
	// node's radius, which is where it used to come from.
	rad := c.Base().Radii()[0]
	if r := c.BarRadius.Get(); r >= 0 {
		rad = r
	}
	bw := math.Max(0, c.BarBorderThickness.Get())
	bc := c.BarBorderColor.Get()
	if bw > 0 && bc == 0 {
		bc = l.Theme.Colors.OnSurface
	}
	for s := range lay.Bars {
		if c.SeriesHidden(s) {
			continue
		}
		color := seriesColor(c, *l.Theme, pal, s)
		for i, r := range lay.Bars[s] {
			if r.W <= 0 || r.H <= 0 {
				continue
			}
			col := color
			if c.HoverIndex == i && (c.HoverSeries == s || c.HoverSeries < 0) {
				col = lighten(color, 0.18)
			}
			radius := math.Min(rad, math.Min(r.W, r.H)/2)
			if c.SelectedIndex == i && (c.SelectedSeries == s || c.SelectedSeries < 0) {
				// A selected bar keeps its fill and gains an outline, so the
				// choice reads without another colour.
				l.fillRect(r, col, radius, l.Theme.Colors.OnSurface, math.Max(1.5, bw), clip)
				continue
			}
			l.fillRect(r, col, radius, bc, bw, clip)
		}
	}
}

// paintLines draws the line of each series, its points, and the hovered point.
func (l *List) paintLines(c *tree.Chart, lay chart.Layout, clip tree.Rect, pal []uint32) {
	for s, pts := range lay.Points {
		if c.SeriesHidden(s) {
			continue
		}
		color := seriesColor(c, *l.Theme, pal, s)
		if c.Node().Kind() != "ScatterChart" {
			if c.Smooth.Get() {
				l.paintSmooth(pts, color, clip)
			} else {
				for i := 1; i < len(pts); i++ {
					l.chartSegment(pts[i-1], pts[i], color, chart.LineW, clip)
				}
			}
		}
		if c.Points.Get() {
			for i, p := range pts {
				radius := chart.DotR
				col := color
				if c.HoverIndex == i && c.HoverSeries == s {
					radius, col = chart.DotR+2, lighten(color, 0.2)
				}
				if c.SelectedIndex == i && (c.SelectedSeries == s || c.SelectedSeries < 0) {
					l.chartRing(p, chart.DotR+3, l.Theme.Colors.OnSurface, clip)
				}
				l.chartDot(p, radius, col, clip)
			}
		}
	}
	// The hovered point gets a ring so it reads over a dense line.
	if c.HoverSeries >= 0 && c.HoverSeries < len(lay.Points) {
		pts := lay.Points[c.HoverSeries]
		if c.HoverIndex >= 0 && c.HoverIndex < len(pts) {
			l.chartRing(pts[c.HoverIndex], chart.DotR+4, l.Theme.Colors.OnSurface, clip)
		}
	}
}

// paintSmooth draws a curve through the points with Catmull-Rom segments, which
// reads as a smooth line without overshooting the data.
func (l *List) paintSmooth(pts []chart.Point, color uint32, clip tree.Rect) {
	if len(pts) < 2 {
		return
	}
	// The step follows the curve's own length: two device pixels of chord is
	// past the point where a shorter one changes the drawn shape, so a short
	// segment does not flood the display list and a long one does not read as a
	// polygon. That is what keeps a spline smooth on a HiDPI panel and on a big
	// chart alike.
	scale := l.deviceScale()
	for i := 0; i < len(pts)-1; i++ {
		p0 := pts[max(i-1, 0)]
		p1, p2 := pts[i], pts[i+1]
		p3 := pts[min(i+2, len(pts)-1)]
		chord := math.Hypot(p2.X-p1.X, p2.Y-p1.Y) * scale
		steps := int(math.Ceil(chord / 2))
		if steps < 4 {
			steps = 4
		}
		if steps > 512 {
			steps = 512
		}
		prev := p1
		for k := 1; k <= steps; k++ {
			t := float64(k) / float64(steps)
			t2, t3 := t*t, t*t*t
			x := 0.5 * ((2 * p1.X) + (-p0.X+p2.X)*t + (2*p0.X-5*p1.X+4*p2.X-p3.X)*t2 + (-p0.X+3*p1.X-3*p2.X+p3.X)*t3)
			y := 0.5 * ((2 * p1.Y) + (-p0.Y+p2.Y)*t + (2*p0.Y-5*p1.Y+4*p2.Y-p3.Y)*t2 + (-p0.Y+3*p1.Y-3*p2.Y+p3.Y)*t3)
			next := chart.Point{X: x, Y: y}
			l.chartSegment(prev, next, color, chart.LineW, clip)
			prev = next
		}
	}
}

// paintAreas fills the space under each line with thin columns, which is the
// area a trapezoid would cover at every x.
func (l *List) paintAreas(c *tree.Chart, lay chart.Layout, clip tree.Rect, pal []uint32) {
	for s, pts := range lay.Points {
		if len(pts) < 2 || c.SeriesHidden(s) {
			continue
		}
		color := withAlpha(seriesColor(c, *l.Theme, pal, s), 0.22)
		// A stacked area fills down to the series under it, not to zero, which
		// is what keeps the lower band visible.
		lower := func(i int) float64 {
			if !c.Stacked.Get() || s == 0 {
				return lay.Baseline
			}
			return lay.Points[s-1][i].Y
		}
		for i := 1; i < len(pts); i++ {
			a, b := pts[i-1], pts[i]
			ba, bb := lower(i-1), lower(i)
			steps := int(math.Ceil(math.Abs(b.X - a.X)))
			if steps < 1 {
				steps = 1
			}
			for k := 0; k < steps; k++ {
				t := float64(k) / float64(steps)
				x := a.X + (b.X-a.X)*t
				y := a.Y + (b.Y-a.Y)*t
				base := ba + (bb-ba)*t
				l.Ops = append(l.Ops, Op{
					Kind: Fill, Shape: RoundedRect,
					Rect:  [4]float32{float32(x), float32(math.Min(y, base)), 1.2, float32(math.Abs(base - y))},
					Color: color, Clip: clipArr(clip),
				})
			}
		}
	}
}

// chartSegment draws one line segment as a thin rounded quad turned about its
// start, which the shape shader supports directly.
func (l *List) chartSegment(a, b chart.Point, color uint32, width float64, clip tree.Rect) {
	dx, dy := b.X-a.X, b.Y-a.Y
	length := math.Hypot(dx, dy)
	if length <= 0.01 {
		return
	}
	angle := math.Atan2(dy, dx)
	// The quad reaches half a width past both ends, so the rounded caps of two
	// neighbouring segments overlap by a full width. Without it the anti-aliased
	// caps of a curve add up as a bright seam at every join.
	half := width / 2
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect,
		Rect:   [4]float32{float32(a.X - half), float32(a.Y - half), float32(length + width), float32(width)},
		Radius: [4]float32{float32(half), float32(half), float32(half), float32(half)},
		Color:  color, Clip: clipArr(clip),
		Rotate: float32(angle), PivotX: float32(a.X), PivotY: float32(a.Y),
	})
}

// chartDot is a filled circle at a point.
func (l *List) chartDot(p chart.Point, radius float64, color uint32, clip tree.Rect) {
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Circle,
		Rect:  [4]float32{float32(p.X - radius), float32(p.Y - radius), float32(radius * 2), float32(radius * 2)},
		Color: color, Clip: clipArr(clip),
	})
}

// chartRing is a circle outline at a point, drawn as a slightly larger dot in
// the ring colour with the chart's own colour punched through.
func (l *List) chartRing(p chart.Point, radius float64, color uint32, clip tree.Rect) {
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Arc,
		Rect:       [4]float32{float32(p.X - radius), float32(p.Y - radius), float32(radius * 2), float32(radius * 2)},
		Color:      color,
		Thickness:  1.5,
		StartAngle: 0,
		EndAngle:   2 * math.Pi,
		Clip:       clipArr(clip),
	})
}

// paintPie draws the wedges, the hovered one pulled out by a few dp.
func (l *List) paintPie(c *tree.Chart, lay chart.Layout, clip tree.Rect) {
	pal := seriesPalette(*l.Theme)
	for i, s := range lay.Slices {
		outer, cx, cy := s.Outer, s.CX, s.CY
		if c.HoverIndex == i || c.SelectedIndex == i {
			outer, cx, cy = s.Outer+4, s.CX, s.CY
		}
		rect := [4]float32{float32(cx - outer), float32(cy - outer), float32(outer * 2), float32(outer * 2)}
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: Arc, Rect: rect,
			Color:      pointColor(c, *l.Theme, pal, s.Series, i),
			Thickness:  float32(outer - s.In),
			StartAngle: float32(s.Start),
			EndAngle:   float32(s.End),
			Clip:       clipArr(clip),
		})
	}
	if c.Values.Get() {
		style := l.style("labelSmall")
		for i, s := range lay.Slices {
			if c.SeriesHidden(i) {
				continue
			}
			v, _ := c.DataAt(s.Series, i)
			mid := (s.Start + s.End) / 2
			rr := (s.Outer + s.In) / 2
			label := chart.ValueLabel(v)
			x := s.CX + math.Sin(mid)*rr
			y := s.CY - math.Cos(mid)*rr
			box := tree.Rect{X: x - 24, Y: y - 8, W: 48, H: 16}
			// A slice's own colour carries its number: `onPrimary` is white in
			// the light scheme and near-black in the dark one, which is what
			// reads on the accent fills both schemes use.
			l.textIn(label, style, chartText(c, l.Theme.Colors.OnPrimary), box, AlignCenter, clip)
		}
	}
}

// paintChartValues writes the value beside each bar or point.
func (l *List) paintChartValues(c *tree.Chart, lay chart.Layout, clip tree.Rect, style m3.TextStyle, pal []uint32) {
	col := chartText(c, l.Theme.Colors.OnSurfaceVariant)
	write := func(v float64, r tree.Rect, horizontal bool) {
		label := chart.ValueLabel(v)
		box := tree.Rect{X: r.X - 20, Y: r.Y - 16, W: 80, H: 16}
		align := AlignStart
		if horizontal {
			box = tree.Rect{X: r.Right() + 4, Y: r.Y + r.H/2 - 8, W: 60, H: 16}
		}
		l.textIn(label, style, col, box, align, clip)
	}
	if len(lay.Bars) > 0 {
		// One label per category, above the tallest bar in the group, so two
		// series do not print their numbers on top of each other.
		for i := range lay.CatPos {
			if _, ok := c.DataAt(0, i); !ok {
				continue
			}
			var top tree.Rect
			label, at := 0.0, 0
			for s := range lay.Bars {
				if i >= len(lay.Bars[s]) || c.SeriesHidden(s) {
					continue
				}
				r := lay.Bars[s][i]
				if r.H == 0 && r.W == 0 {
					continue
				}
				if top.H == 0 && top.W == 0 || r.Y < top.Y || (lay.Horizontal && r.Right() > top.Right()) {
					top, at = r, s
				}
			}
			if top.H == 0 && top.W == 0 {
				continue
			}
			// A stack reads as its total, a group as the bar that reaches
			// furthest.
			if c.Stacked.Get() {
				label = chart.ValueAt(c, len(lay.Bars)-1, i, true)
			} else {
				label, _ = c.DataAt(at, i)
			}
			write(label, top, lay.Horizontal)
		}
		return
	}
	for s, pts := range lay.Points {
		if c.SeriesHidden(s) {
			continue
		}
		for i, p := range pts {
			v, _ := c.DataAt(s, i)
			r := tree.Rect{X: p.X - 8, Y: p.Y - 4, W: 16, H: 8}
			write(v, r, false)
		}
		_ = s
	}
}

// paintLegend draws the series key along the top strip.
func (l *List) paintLegend(c *tree.Chart, lay chart.Layout, clip tree.Rect, style m3.TextStyle, colors []uint32) {
	// Recorded every frame: a chart whose legend was turned off must not keep
	// the clickable boxes of the last frame that had one.
	c.LegendHits = c.LegendHits[:0]
	if lay.Legend.H == 0 {
		return
	}
	col := chartText(c, l.Theme.Colors.OnSurfaceVariant)
	x := lay.Legend.X
	y := lay.Legend.Y + lay.Legend.H/2
	for i := range colors {
		if c.Node().Kind() == "PieChart" {
			if i >= len(c.Data.Categories) {
				break
			}
		} else if i >= len(c.Data.Series) {
			break
		}
		label := c.CategoryLabel(i)
		if c.Node().Kind() != "PieChart" {
			label = c.Data.Series[i].Label
		}
		if x > lay.Legend.Right() {
			break
		}
		// A hidden entry stays in place, dimmed, so the click can be undone.
		dim := c.SeriesHidden(i)
		swatch, text := colors[i], col
		if dim {
			swatch, text = withAlpha(swatch, 0.3), withAlpha(col, 0.45)
		}
		tw := textWidth(l, label, style)
		c.LegendHits = append(c.LegendHits, tree.Rect{X: x, Y: y - 10, W: 14 + tw, H: 20})
		l.fillRect(tree.Rect{X: x, Y: y - 5, W: 10, H: 10}, swatch, 3, 0, 0, clip)
		x += 14
		box := tree.Rect{X: x, Y: y - 8, W: tw + 4, H: 16}
		l.textIn(label, style, text, box, AlignStart, clip)
		x += tw + 18
	}
}

// paintChartBrush draws the brush selection band across the plot in either
// orientation, clamped to the current zoom range.
func (l *List) paintChartBrush(c *tree.Chart, lay chart.Layout, clip tree.Rect, alpha float64) {
	blo, bhi, ok := c.BrushSelection()
	if !ok || lay.Plot.W <= 0 || lay.Plot.H <= 0 {
		return
	}
	vlo, vhi := c.ZoomRange()
	n := vhi - vlo
	if n <= 0 {
		return
	}
	a, b := blo-vlo, bhi-vlo
	if a < 0 {
		a = 0
	}
	if b >= n {
		b = n - 1
	}
	if b < a || a >= n {
		return
	}
	band := withAlpha(l.Theme.Colors.Primary, alpha)
	if lay.Horizontal {
		y0 := lay.Plot.Y + float64(a)/float64(n)*lay.Plot.H
		y1 := lay.Plot.Y + float64(b+1)/float64(n)*lay.Plot.H
		l.fillRect(tree.Rect{X: lay.Plot.X, Y: y0, W: lay.Plot.W, H: y1 - y0}, band, 0, 0, 0, clip)
		return
	}
	x0 := lay.Plot.X + float64(a)/float64(n)*lay.Plot.W
	x1 := lay.Plot.X + float64(b+1)/float64(n)*lay.Plot.W
	l.fillRect(tree.Rect{X: x0, Y: lay.Plot.Y, W: x1 - x0, H: lay.Plot.H}, band, 0, 0, 0, clip)
}

// paintCandles draws each candle's wick and body. Rising candles use the
// scheme primary and falling candles the error role.
func (l *List) paintCandles(c *tree.Chart, lay chart.Layout, clip tree.Rect) {
	if len(lay.Candles) == 0 {
		return
	}
	col := l.Theme.Colors
	for _, cd := range lay.Candles {
		color := col.Primary
		if !cd.Up {
			color = col.Error
		}
		if c.HoverIndex == cd.Index {
			color = lighten(color, 0.18)
		}
		top := math.Min(cd.HighY, cd.LowY)
		l.vLine(cd.X, top, math.Abs(cd.LowY-cd.HighY), color, clip)
		border, bw := uint32(0), 0.0
		if c.SelectedIndex == cd.Index {
			border, bw = col.OnSurface, 1.5
		}
		l.fillRect(cd.Body, color, 1.5, border, bw, clip)
	}
}

// mixColor blends two 0xRRGGBBAA colours, t=0 giving a and t=1 giving b.
func mixColor(a, b uint32, t float64) uint32 {
	t = chart.Clamp(t, 0, 1)
	mix := func(x, y uint32) uint32 {
		return uint32(float64(x) + (float64(y)-float64(x))*t)
	}
	return mix((a>>24)&0xFF, (b>>24)&0xFF)<<24 |
		mix((a>>16)&0xFF, (b>>16)&0xFF)<<16 |
		mix((a>>8)&0xFF, (b>>8)&0xFF)<<8 |
		mix(a&0xFF, b&0xFF)
}

// paintHeatmap draws the matrix cells, their optional values and axis labels.
func (l *List) paintHeatmap(c *tree.Chart, lay chart.Layout, clip tree.Rect, style m3.TextStyle) {
	if len(lay.Cells) == 0 {
		return
	}
	col := l.Theme.Colors
	labelColor := chartText(c, col.OnSurfaceVariant)
	if c.Axis.Get() {
		cols := len(lay.Cells[0])
		for i := 0; i < cols; i++ {
			cell := lay.Cells[0][i]
			label := l.ellipsize(c.CategoryLabel(i), maxf(cell.W-4, 20), style)
			box := tree.Rect{X: cell.X + cell.W/2 - 30, Y: lay.Plot.Bottom() + 2, W: 60, H: 16}
			l.textIn(label, style, labelColor, box, AlignCenter, clip)
		}
		for s, row := range lay.Cells {
			if len(row) == 0 {
				continue
			}
			label := strconv.Itoa(s + 1)
			if s < len(c.Data.Series) && c.Data.Series[s].Label != "" {
				label = c.Data.Series[s].Label
			}
			label = l.ellipsize(label, chart.CatL-10, style)
			box := tree.Rect{X: lay.Plot.X - chart.CatL + 4, Y: row[0].Y + row[0].H/2 - 8, W: chart.CatL - 10, H: 16}
			l.textIn(label, style, labelColor, box, AlignEnd, clip)
		}
	}
	span := lay.Max - lay.Min
	if span <= 0 {
		span = 1
	}
	low := chartGrid(c, col.SurfaceContainerHighest)
	high := col.Primary
	for s, row := range lay.Cells {
		if c.SeriesHidden(s) {
			continue
		}
		for i, cell := range row {
			if cell.W <= 0 || cell.H <= 0 {
				continue
			}
			v, _ := c.DataAt(s, i)
			t := chart.Clamp((v-lay.Min)/span, 0, 1)
			fill := mixColor(low, high, t)
			if c.HoverSeries == s && c.HoverIndex == i {
				fill = lighten(fill, 0.18)
			}
			border, bw := uint32(0), 0.0
			if c.SelectedSeries == s && c.SelectedIndex == i {
				border, bw = col.OnSurface, 2
			}
			l.fillRect(cell, fill, 4, border, bw, clip)
			if c.Values.Get() && cell.W >= 18 && cell.H >= 14 {
				text := l.ellipsize(chart.ValueLabel(v), maxf(cell.W-6, 0), style)
				l.textIn(text, style, chartText(c, contrastInk(fill)), cell, AlignCenter, clip)
			}
		}
	}
}

// fillTrapezoid fills a centred trapezoid by drawing one thin horizontal strip
// per dp, matching the top and bottom widths layout computed.
func (l *List) fillTrapezoid(r tree.Rect, topW, bottomW float64, color uint32, clip tree.Rect) {
	if r.H <= 0 || color&0xFF == 0 {
		return
	}
	cx := r.X + r.W/2
	for y := r.Y; y < r.Y+r.H; y++ {
		t := (y - r.Y) / r.H
		w := topW + (bottomW-topW)*t
		if w <= 0 {
			continue
		}
		h := math.Min(1.2, r.Y+r.H-y)
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect:  [4]float32{float32(cx - w/2), float32(y), float32(w), float32(h)},
			Color: color, Clip: clipArr(clip),
		})
	}
}

// paintFunnel draws the stacked stages and their centred labels.
func (l *List) paintFunnel(c *tree.Chart, lay chart.Layout, clip tree.Rect, style m3.TextStyle) {
	if len(lay.Funnel) == 0 {
		return
	}
	pal := seriesPalette(*l.Theme)
	for i, stage := range lay.Funnel {
		if stage.W <= 0 || stage.H <= 0 {
			continue
		}
		color := pointColor(c, *l.Theme, pal, 0, i)
		if c.HoverIndex == i {
			color = lighten(color, 0.18)
		}
		l.fillTrapezoid(stage, lay.FunnelTop[i], lay.FunnelBottom[i], color, clip)
		v, _ := c.DataAt(0, i)
		label := c.CategoryLabel(i)
		if c.Values.Get() && lay.Max > 0 {
			label += "  " + chart.ValueLabel(v) + " (" + strconv.Itoa(int(math.Round(v/lay.Max*100))) + "%)"
		}
		w := math.Max(lay.FunnelTop[i], lay.FunnelBottom[i]) - 8
		if w <= 8 {
			continue
		}
		label = l.ellipsize(label, w, style)
		l.textIn(label, style, chartText(c, contrastInk(color)), stage, AlignCenter, clip)
	}
}

// paintTreemap draws the squarified tiles and their labels.
func (l *List) paintTreemap(c *tree.Chart, lay chart.Layout, clip tree.Rect, style m3.TextStyle) {
	if len(lay.Tiles) == 0 {
		return
	}
	col := l.Theme.Colors
	pal := seriesPalette(*l.Theme)
	for i, tile := range lay.Tiles {
		if tile.W <= 0 || tile.H <= 0 {
			continue
		}
		v, ok := c.DataAt(0, i)
		if !ok || v <= 0 {
			continue
		}
		color := pointColor(c, *l.Theme, pal, 0, i)
		if c.HoverIndex == i {
			color = lighten(color, 0.18)
		}
		border, bw := uint32(0), 0.0
		if c.SelectedIndex == i {
			border, bw = col.OnSurface, 1.5
		}
		l.fillRect(tile, color, 4, border, bw, clip)
		fg := chartText(c, contrastInk(color))
		box := tree.Rect{X: tile.X + 6, Y: tile.Y + 4, W: tile.W - 12, H: tile.H - 8}
		if box.W <= 0 || box.H <= 0 {
			continue
		}
		label := l.ellipsize(c.CategoryLabel(i), box.W, style)
		if box.H >= 32 && c.Values.Get() {
			l.textIn(label, style, fg, tree.Rect{X: box.X, Y: box.Y + 2, W: box.W, H: 16}, AlignStart, clip)
			l.textIn(chart.ValueLabel(v), style, fg, tree.Rect{X: box.X, Y: box.Y + 18, W: box.W, H: 16}, AlignStart, clip)
			continue
		}
		if box.H >= 12 {
			l.textIn(label, style, fg, box, AlignStart, clip)
		}
	}
}

// paintChartTooltip draws the point under the pointer as a small panel: the
// category and the value, or the slice's share.
func (l *List) paintChartTooltip(c *tree.Chart, lay chart.Layout, clip tree.Rect, style m3.TextStyle) {
	if c.HoverIndex < 0 {
		return
	}
	var text string
	var anchor chart.Point
	kind := c.Node().Kind()
	if kind == "PieChart" {
		if c.HoverIndex >= len(lay.Slices) {
			return
		}
		s := lay.Slices[c.HoverIndex]
		v, _ := c.DataAt(s.Series, c.HoverIndex)
		text = c.CategoryLabel(c.HoverIndex) + "  " + chart.ValueLabel(v)
		mid := (s.Start + s.End) / 2
		rr := (s.Outer + s.In) / 2
		anchor = chart.Point{X: s.CX + math.Sin(mid)*rr, Y: s.CY - math.Cos(mid)*rr}
	} else if kind == "HeatmapChart" {
		if c.HoverSeries < 0 || c.HoverSeries >= len(lay.Cells) || c.HoverIndex < 0 || c.HoverIndex >= len(lay.Cells[c.HoverSeries]) {
			return
		}
		cell := lay.Cells[c.HoverSeries][c.HoverIndex]
		anchor = chart.Point{X: cell.X + cell.W/2, Y: cell.Y + cell.H/2}
		text = c.CategoryLabel(c.HoverIndex)
		if c.HoverSeries < len(c.Data.Series) && c.Data.Series[c.HoverSeries].Label != "" {
			text += " · " + c.Data.Series[c.HoverSeries].Label
		}
		if v, ok := c.DataAt(c.HoverSeries, c.HoverIndex); ok {
			text += ": " + chart.ValueLabel(v)
		}
	} else if kind == "CandlestickChart" {
		if c.HoverIndex < 0 || c.HoverIndex >= len(lay.Candles) {
			return
		}
		cd := lay.Candles[c.HoverIndex]
		anchor = chart.Point{X: cd.X, Y: cd.Body.Y}
		o, h, lo, cl := chart.CandleValues(c, cd.Index)
		text = c.CategoryLabel(cd.Index) + "  O " + chart.ValueLabel(o) +
			"  H " + chart.ValueLabel(h) + "  L " + chart.ValueLabel(lo) +
			"  C " + chart.ValueLabel(cl)
	} else if kind == "FunnelChart" || kind == "TreemapChart" {
		if c.HoverIndex < 0 {
			return
		}
		var rect tree.Rect
		if kind == "FunnelChart" {
			if c.HoverIndex >= len(lay.Funnel) {
				return
			}
			rect = lay.Funnel[c.HoverIndex]
		} else {
			if c.HoverIndex >= len(lay.Tiles) {
				return
			}
			rect = lay.Tiles[c.HoverIndex]
		}
		anchor = chart.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
		text = c.CategoryLabel(c.HoverIndex)
		if v, ok := c.DataAt(0, c.HoverIndex); ok {
			text += ": " + chart.ValueLabel(v)
		}
	} else {
		if c.HoverSeries < 0 || c.HoverSeries >= len(lay.Points) {
			return
		}
		pts := lay.Points[c.HoverSeries]
		if c.HoverIndex >= len(pts) {
			return
		}
		anchor = pts[c.HoverIndex]
		if len(lay.Bars) > 0 && c.HoverSeries < len(lay.Bars) && c.HoverIndex < len(lay.Bars[c.HoverSeries]) {
			b := lay.Bars[c.HoverSeries][c.HoverIndex]
			anchor = chart.Point{X: b.X + b.W/2, Y: b.Y}
		}
		text = c.CategoryLabel(c.HoverIndex)
		if s := c.Data.Series; c.HoverSeries < len(s) && s[c.HoverSeries].Label != "" {
			text += " · " + s[c.HoverSeries].Label
		}
		if v, ok := c.DataAt(c.HoverSeries, c.HoverIndex); ok {
			text += ": " + chart.ValueLabel(v)
		}
	}
	tw := textWidth(l, text, style)
	w, h := tw+16, 26.0
	x, y := anchor.X-w/2, anchor.Y-h-10
	// Keep the panel inside the chart box.
	if x < lay.Box.X+2 {
		x = lay.Box.X + 2
	}
	if x+w > lay.Box.Right()-2 {
		x = lay.Box.Right() - 2 - w
	}
	if y < lay.Box.Y+2 {
		y = anchor.Y + 12
	}
	col := l.Theme.Colors
	l.fillRect(tree.Rect{X: x, Y: y, W: w, H: h}, col.InverseSurface, 6, 0, 0, clip)
	box := tree.Rect{X: x + 8, Y: y, W: w - 16, H: h}
	l.textIn(text, style, col.InverseOnSurface, box, AlignCenter, clip)
}

// lighten mixes a colour towards white, which is how a hovered bar or point
// reads without a second palette.
func lighten(c uint32, amount float64) uint32 {
	r := float64((c >> 24) & 0xFF)
	g := float64((c >> 16) & 0xFF)
	b := float64((c >> 8) & 0xFF)
	a := (c & 0xFF)
	mix := func(v float64) uint32 {
		return uint32(v + (255-v)*amount)
	}
	return mix(r)<<24 | mix(g)<<16 | mix(b)<<8 | a
}
