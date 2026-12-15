package tree

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// Series is one line, one group of bars, or the slices of one pie ring.
type Series struct {
	Label string
	// Values is one number per category. A pie reads the first series only.
	Values []float64
	// Color paints the whole series. Colors overrides it per value, which is
	// how a pie colours each slice.
	Color  uint32
	Colors []uint32
	// ColorRoles is Colors with a theme role per index, where a design named
	// one, so a per-slice colour follows the scheme. An empty entry means the
	// point takes Colors at that index.
	ColorRoles []string
	// ColorRole names a theme role for the series, such as "primary". It wins
	// over Color and follows the scheme, so a role written on a ChartSeries
	// keeps changing colour with the theme. ColorAlpha and ColorAlphaSet carry
	// its `/ 0-100` opacity.
	ColorRole     string
	ColorAlpha    uint8
	ColorAlphaSet bool
	// ColorAlphas is ColorRoles' opacity, 255 for an opaque role. A literal
	// colour already carries its alpha in Colors.
	ColorAlphas []uint8
}

// ChartData is what a chart draws: the category labels along the value axis and
// one series per line, bar group or ring.
//
// A design writes it as children, one ChartSeries per line:
//
//	BarChart {
//		categories: "Jan, Feb, Mar"
//		ChartSeries { label: "2026" values: "12, 18, 9" }
//		ChartSeries { label: "2027" values: "10, 14, 20" color: theme.tertiary }
//	}
//
// From Go, SetData replaces the whole picture:
//
//	chart := w.MustByID[*ui.BarChart]("sales")
//	chart.SetData(ui.ChartData{
//		Categories: []string{"Jan", "Feb", "Mar"},
//		Series: []ui.Series{{Label: "2026", Values: []float64{12, 18, 9}}},
//	})
type ChartData struct {
	Categories []string
	Series     []Series
}

// Chart is the state every chart shares: its data, the properties that shape
// it, and the point the pointer is over. A concrete kind embeds it and declares
// only the properties that kind draws.
type Chart struct {
	Component

	Data ChartData
	// dataVersion increments whenever Data is replaced, so caches built from
	// the chart geometry know when to recompute.
	dataVersion uint64

	// Categories is the design's category labels. The builder copies it into
	// Data, so a chart written in the file needs no Go.
	Categories ListProp[string]

	// sources are the ChartSeries children the design declared, detached from
	// the tree but kept alive: their cells may read a store field, and
	// syncData is what turns a changed cell into data. A chart filled from Go
	// has none.
	sources []*ChartSeries

	// Appearance.
	Grid   Prop[bool] // value grid lines
	Axis   Prop[bool] // value and category labels
	Legend Prop[bool] // a key for the series
	Values Prop[bool] // the value written next to each point, bar or slice
	// TextColor paints every label the chart writes: the axis ticks, the
	// categories, the value labels, the legend and the gauge's number. 0 keeps
	// the scheme's own role, which is what an untouched chart draws.
	TextColor Prop[uint32]
	// GridColor paints the value lines, a radar's rings and spokes, and a
	// gauge's track. 0 keeps the scheme's own role.
	GridColor Prop[uint32]

	// Shape.
	Stacked     Prop[bool]    // area and bar: add the series instead of grouping
	Horizontal  Prop[bool]    // bar: run the bars left to right
	Smooth      Prop[bool]    // line and area: curve between the points
	Points      Prop[bool]    // line and scatter: a dot at each value
	InnerRadius Prop[float64] // pie: 0 is a pie, above it a donut
	StartAngle  Prop[float64] // pie: degrees, 0 at 12 o'clock
	// Bar shape, on a bar chart. BarRadius rounds one bar; -1 follows the
	// node's own radius, so a design that set `radius` for the bars keeps the
	// look it asked for. The border outlines the bar inside its box, and BarGap
	// separates the bars of one group, which only a vertical chart has room for.
	BarRadius          Prop[float64]
	BarBorderThickness Prop[float64]
	BarBorderColor     Prop[uint32]
	BarGap             Prop[float64]
	Min                Prop[float64] // 0 means "from the data"
	Max                Prop[float64]
	// Zoomable enables wheel zoom and drag panning on the category axis;
	// Brushable turns a drag across the plot into a category range selection.
	Zoomable  Prop[bool]
	Brushable Prop[bool]
	// viewLo and viewHi are the visible original category indexes; zero means
	// the whole data range. BrushLo and BrushHi are an inclusive original
	// category range selected by a brush drag, or -1 when none is set.
	viewLo, viewHi   int
	BrushLo, BrushHi int
	// BrushEvent fires when a brush drag finishes, with original category
	// indexes low..high.
	BrushEvent Event[[2]int]

	// HoverSeries and HoverIndex are the point under the pointer, or -1. The
	// input layer writes them and paint reads them.
	HoverSeries, HoverIndex int
	// SelectedSeries and SelectedIndex are the last clicked point.
	SelectedSeries, SelectedIndex int
	// Hidden turns a series off from its legend entry. A pie hides a slice,
	// every other kind a series. Paint skips it and the value scale follows
	// what is left.
	Hidden []bool
	// LegendHits is the clickable box of each legend entry, in window
	// coordinates. Paint writes it and input reads it, the same way a text
	// field's scroll is shared.
	LegendHits []Rect
}

// listParse is the item reader a list cell gets from the schema, so a list is
// read the way the checker checked it.
func listParse[T comparable](elem schema.ValueType) func([]syntax.Value) ([]T, error) {
	return func(items []syntax.Value) ([]T, error) {
		return ListItems[T](elem, items)
	}
}

// ChartCore exposes the shared state to paint, which cannot type-assert five
// concrete kinds.
func (c *Chart) ChartCore() *Chart { return c }

// SetData replaces the chart's data. It is safe to call from Bind.
func (c *Chart) SetData(d ChartData) {
	c.Data = d
	c.dataVersion++
	c.HoverSeries, c.HoverIndex = -1, -1
	c.Hidden = nil
	c.Base().MarkDirty(DirtyLayout)
}

// DataRevision changes whenever SetData replaces the chart data.
func (c *Chart) DataRevision() uint64 {
	if c == nil {
		return 0
	}
	return c.dataVersion
}

// ChartSeries is one series of a chart, written in the design. It is a way to
// author data, not a node: the builder turns it into a Series and detaches it,
// because a chart draws its data, not its children.
type ChartSeries struct {
	NodeBase
	Label  Prop[string]
	Values ListProp[float64]
	Color  Prop[uint32]
	// Colors is the per-slice list: `[theme.primary, theme.tertiary, #c62828]`.
	// A pie colours one slice per entry; every other kind colours one point.
	Colors ListProp[schema.ListColor]
}

// Kind implements Node.
func (*ChartSeries) Kind() string { return "ChartSeries" }

func (s *ChartSeries) namedProps() []NamedProp {
	return append(commonProps(&s.NodeBase, 4),
		LayoutStringProp(&s.NodeBase, "label", &s.Label),
		ListPropOf(&s.NodeBase, "values", DirtyLayout, &s.Values),
		ListPropOf(&s.NodeBase, "colors", DirtyPaint, &s.Colors),
		ColorProp(&s.NodeBase, "color", DirtyPaint, &s.Color),
	)
}

// adopt turns the ChartSeries children a design declared into the chart's data
// and detaches them, so layout, paint and lookups never see them. The children
// stay reachable through sources, because an item may be a store field that
// changes after the build.
func (c *Chart) adopt(t *Tree) error {
	for _, k := range c.kids {
		cs, ok := k.Node().(*ChartSeries)
		if !ok {
			return fmt.Errorf("chart children must be ChartSeries, not %s", k.Node().Kind())
		}
		cs.Values.onChange = c.syncData
		cs.Colors.onChange = c.syncData
		c.sources = append(c.sources, cs)
	}
	c.Categories.onChange = c.syncData
	for _, k := range append([]*NodeBase(nil), c.kids...) {
		t.Remove(k.node)
	}
	c.syncData()
	if t != nil {
		if c.dynamic() {
			t.dynamicCharts = append(t.dynamicCharts, c)
		}
		if c.hasListRoles() {
			t.roleCharts = append(t.roleCharts, c)
		}
	}
	return nil
}

// hasListRoles reports whether a series colour list names a role, which the
// colour pass has to resolve.
func (c *Chart) hasListRoles() bool {
	for _, cs := range c.sources {
		for _, col := range cs.Colors.Get() {
			if col.Role != "" {
				return true
			}
		}
	}
	return false
}

// dynamic reports whether any cell the data reads is an expression, so the
// chart has to rebuild its data as the frame loop resolves it.
func (c *Chart) dynamic() bool {
	if _, ok := c.Base().exprSpecFor("categories"); ok {
		return true
	}
	for _, cs := range c.sources {
		for _, name := range []string{"label", "values", "colors"} {
			if _, ok := cs.Base().exprSpecFor(name); ok {
				return true
			}
		}
	}
	return false
}

// syncData rebuilds Data from the series children and the category list. It is
// called when a cell changed and once per frame for a chart whose cells are
// expressions; an unchanged rebuild costs one comparison and no relayout.
func (c *Chart) syncData() {
	cats := c.Categories.Get()
	series := make([]Series, 0, len(c.sources))
	for _, cs := range c.sources {
		s := Series{Label: cs.Label.Get(), Values: cs.Values.Get(), Color: cs.Color.Get()}
		for _, col := range cs.Colors.Get() {
			s.Colors = append(s.Colors, col.Color)
			s.ColorRoles = append(s.ColorRoles, col.Role)
			alpha := uint8(255)
			if col.HasAlpha {
				alpha = col.Alpha
			}
			s.ColorAlphas = append(s.ColorAlphas, alpha)
		}
		// A role outlives the child: the painter resolves it from the current
		// scheme, which a colour copied now could not do.
		if role := cs.colorRoleFor("color"); role != "" && !strings.HasPrefix(role, "custom:") {
			s.ColorRole, s.Color = strings.TrimPrefix(role, "theme:"), 0
			s.ColorAlpha, s.ColorAlphaSet = cs.colorAlphaFor("color")
		}
		series = append(series, s)
	}
	if len(series) == 0 && len(cats) == 0 {
		return
	}
	if sameChartData(c.Data, cats, series) {
		return
	}
	c.SetData(ChartData{Categories: cats, Series: series})
}

// sameChartData reports whether a rebuilt data set matches what the chart
// already draws, which is what keeps a per-frame expression pass free.
func sameChartData(cur ChartData, cats []string, series []Series) bool {
	if len(cur.Categories) != len(cats) || len(cur.Series) != len(series) {
		return false
	}
	for i := range cats {
		if cur.Categories[i] != cats[i] {
			return false
		}
	}
	for i := range series {
		a, b := cur.Series[i], series[i]
		if a.Label != b.Label || a.Color != b.Color || a.ColorRole != b.ColorRole ||
			a.ColorAlpha != b.ColorAlpha || a.ColorAlphaSet != b.ColorAlphaSet {
			return false
		}
		if !slices.Equal(a.Values, b.Values) || !slices.Equal(a.Colors, b.Colors) ||
			!slices.Equal(a.ColorRoles, b.ColorRoles) || !slices.Equal(a.ColorAlphas, b.ColorAlphas) {
			return false
		}
	}
	return true
}

// SeriesHidden reports whether the legend turned an entry off.
func (c *Chart) SeriesHidden(i int) bool {
	return i >= 0 && i < len(c.Hidden) && c.Hidden[i]
}

// ToggleHidden flips one entry, resizing the slice the first time. A chart
// whose every entry is hidden keeps the last one on, so a click can never
// leave an empty plot with no way back.
func (c *Chart) ToggleHidden(i int) {
	n := len(c.Data.Series)
	if c.Node().Kind() == "PieChart" {
		n = len(c.Data.Categories)
	}
	if i < 0 || i >= n {
		return
	}
	for len(c.Hidden) < n {
		c.Hidden = append(c.Hidden, false)
	}
	c.Hidden[i] = !c.Hidden[i]
	shown := 0
	for _, h := range c.Hidden[:n] {
		if !h {
			shown++
		}
	}
	if shown == 0 {
		c.Hidden[i] = false
	}
	c.HoverSeries, c.HoverIndex = -1, -1
	c.Base().MarkDirty(DirtyLayout)
}

// TotalCategories is how many points the widest series has before zooming.
func (c *Chart) TotalCategories() int {
	n := len(c.Data.Categories)
	for _, s := range c.Data.Series {
		if len(s.Values) > n {
			n = len(s.Values)
		}
	}
	return n
}

// zoomableKind reports whether a chart kind has a category axis that zoom and
// brush apply to.
func (c *Chart) zoomableKind() bool {
	switch c.Node().Kind() {
	case "LineChart", "AreaChart", "BarChart", "ScatterChart", "CandlestickChart", "HeatmapChart":
		return true
	}
	return false
}

// ViewRange returns the visible original category range [start,end). A chart
// with no zoom returns the whole data range.
func (c *Chart) ViewRange() (int, int) {
	total := c.TotalCategories()
	if total == 0 {
		return 0, 0
	}
	if !c.zoomableKind() || c.viewHi <= c.viewLo {
		return 0, total
	}
	lo, hi := c.viewLo, c.viewHi
	if lo < 0 {
		lo = 0
	}
	if hi > total {
		hi = total
	}
	if hi <= lo {
		return 0, total
	}
	return lo, hi
}

// ZoomRange is ViewRange's alias for callers that ask about zoom state.
func (c *Chart) ZoomRange() (int, int) { return c.ViewRange() }

// Zoomed reports whether the category view is narrower than the data.
func (c *Chart) Zoomed() bool {
	lo, hi := c.ViewRange()
	return lo > 0 || hi < c.TotalCategories()
}

// SetZoomRange narrows the visible category range to [lo,hi), clamped to the
// data. A range covering everything clears the zoom. It marks the chart dirty;
// chart click and brush indexes are visible indexes, while OnBrush reports
// original category indexes.
func (c *Chart) SetZoomRange(lo, hi int) {
	if c == nil || !c.zoomableKind() {
		return
	}
	total := c.TotalCategories()
	if total == 0 {
		return
	}
	if lo < 0 {
		lo = 0
	}
	if hi > total {
		hi = total
	}
	if hi <= lo || (lo == 0 && hi == total) {
		if lo == 0 && hi == total {
			c.viewLo, c.viewHi = 0, 0
			c.Base().MarkDirty(DirtyPaint)
		}
		return
	}
	c.viewLo, c.viewHi = lo, hi
	c.Base().MarkDirty(DirtyPaint)
}

// ResetZoom shows every category again.
func (c *Chart) ResetZoom() {
	if c == nil {
		return
	}
	if c.viewLo == 0 && c.viewHi == 0 {
		return
	}
	c.viewLo, c.viewHi = 0, 0
	c.Base().MarkDirty(DirtyPaint)
}

// OriginalCategory maps a visible category index to its index in Categories.
func (c *Chart) OriginalCategory(i int) int {
	total := c.TotalCategories()
	if total == 0 {
		return i
	}
	lo, hi := c.ViewRange()
	if !c.zoomableKind() || (lo == 0 && hi == total) {
		return i
	}
	j := lo + i
	if j < 0 {
		j = 0
	}
	if j >= total {
		j = total - 1
	}
	return j
}

// BrushSelection returns the selected original category range, inclusive.
func (c *Chart) BrushSelection() (lo, hi int, ok bool) {
	if c == nil || c.BrushLo < 0 || c.BrushHi < c.BrushLo {
		return 0, 0, false
	}
	total := c.TotalCategories()
	if total == 0 {
		return 0, 0, false
	}
	lo, hi = c.BrushLo, c.BrushHi
	if hi >= total {
		hi = total - 1
	}
	if lo >= total {
		return 0, 0, false
	}
	return lo, hi, true
}

// SetBrushRange selects an inclusive original category range, or clears it
// when lo > hi. It does not emit BrushEvent.
func (c *Chart) SetBrushRange(lo, hi int) {
	if c == nil {
		return
	}
	total := c.TotalCategories()
	if total == 0 || lo > hi || hi < 0 || lo >= total {
		c.BrushLo, c.BrushHi = -1, -1
		c.Base().MarkDirty(DirtyPaint)
		return
	}
	if lo < 0 {
		lo = 0
	}
	if hi >= total {
		hi = total - 1
	}
	c.BrushLo, c.BrushHi = lo, hi
	c.Base().MarkDirty(DirtyPaint)
}

// ClearBrush removes the brush selection.
func (c *Chart) ClearBrush() { c.SetBrushRange(0, -1) }

// OnBrush subscribes to finished brush drags, with original category indexes
// low..high inclusive.
func (c *Chart) OnBrush(fn func(lo, hi int)) (off func()) {
	if c == nil || fn == nil {
		return func() {}
	}
	return c.BrushEvent.On(func(r [2]int) { fn(r[0], r[1]) })
}

// CategoryCount is how many visible points the widest series has. While zoomed
// this is the visible category count, and DataAt/CategoryLabel map through the
// view.
func (c *Chart) CategoryCount() int {
	total := c.TotalCategories()
	if !c.zoomableKind() {
		return total
	}
	lo, hi := c.ViewRange()
	return hi - lo
}

// CategoryLabel returns the label for one visible point, falling back to its
// original index so a short Categories list still reads.
func (c *Chart) CategoryLabel(i int) string {
	j := c.OriginalCategory(i)
	if j >= 0 && j < len(c.Data.Categories) && c.Data.Categories[j] != "" {
		return c.Data.Categories[j]
	}
	return strconv.Itoa(j + 1)
}

// DataAt returns the value at one visible point and whether it exists.
func (c *Chart) DataAt(series, i int) (float64, bool) {
	if series < 0 || series >= len(c.Data.Series) {
		return 0, false
	}
	v := c.Data.Series[series].Values
	j := c.OriginalCategory(i)
	if j < 0 || j >= len(v) {
		return 0, false
	}
	return v[j], true
}

// chartProps builds the property table of a chart kind: the shared cells this
// kind draws, plus the common ones every element has.
func chartProps(c *Chart, kind string, own ...NamedProp) []NamedProp {
	return append(c.propsExcept(kind,
		"grid", "axis", "legend", "values", "categories", "textColor", "gridColor",
		"stacked", "horizontal", "smooth", "points", "zoomable", "brushable",
		"innerRadius", "startAngle", "min", "max",
		"barRadius", "barGap", "barBorderThickness", "barBorderColor",
	), own...)
}

// gridProps is the run of properties every chart kind shares.
func gridProps(c *Chart) []NamedProp {
	return []NamedProp{
		BoolProp(&c.NodeBase, "grid", DirtyPaint, &c.Grid),
		BoolProp(&c.NodeBase, "axis", DirtyPaint, &c.Axis),
		BoolProp(&c.NodeBase, "legend", DirtyLayout, &c.Legend),
		BoolProp(&c.NodeBase, "values", DirtyPaint, &c.Values),
		ListPropOf(&c.NodeBase, "categories", DirtyLayout, &c.Categories),
		ColorProp(&c.NodeBase, "textColor", DirtyPaint, &c.TextColor),
		ColorProp(&c.NodeBase, "gridColor", DirtyPaint, &c.GridColor),
		NumberProp(&c.NodeBase, "min", DirtyPaint, &c.Min),
		NumberProp(&c.NodeBase, "max", DirtyPaint, &c.Max),
	}
}

// zoomProps is the optional category-axis zoom/brush pair shared by cartesian
// chart kinds.
func zoomProps(c *Chart) []NamedProp {
	return []NamedProp{
		BoolProp(&c.NodeBase, "zoomable", DirtyPaint, &c.Zoomable),
		BoolProp(&c.NodeBase, "brushable", DirtyPaint, &c.Brushable),
	}
}

// LineChart draws one line per series through the points.
type LineChart struct{ Chart }

func (*LineChart) Kind() string     { return "LineChart" }
func (c *LineChart) M3() *Component { return &c.Component }
func (c *LineChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "LineChart",
		append(append(gridProps(&c.Chart), zoomProps(&c.Chart)...),
			BoolProp(&c.NodeBase, "smooth", DirtyPaint, &c.Smooth),
			BoolProp(&c.NodeBase, "points", DirtyPaint, &c.Points),
		)...)
}

// AreaChart fills the space under each line.
type AreaChart struct{ Chart }

func (*AreaChart) Kind() string     { return "AreaChart" }
func (c *AreaChart) M3() *Component { return &c.Component }
func (c *AreaChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "AreaChart",
		append(append(gridProps(&c.Chart), zoomProps(&c.Chart)...),
			BoolProp(&c.NodeBase, "smooth", DirtyPaint, &c.Smooth),
			BoolProp(&c.NodeBase, "points", DirtyPaint, &c.Points),
			BoolProp(&c.NodeBase, "stacked", DirtyPaint, &c.Stacked),
		)...)
}

// BarChart draws one bar per point, grouped or stacked by series.
type BarChart struct{ Chart }

func (*BarChart) Kind() string     { return "BarChart" }
func (c *BarChart) M3() *Component { return &c.Component }
func (c *BarChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "BarChart",
		append(append(gridProps(&c.Chart), zoomProps(&c.Chart)...),
			BoolProp(&c.NodeBase, "stacked", DirtyPaint, &c.Stacked),
			BoolProp(&c.NodeBase, "horizontal", DirtyPaint, &c.Horizontal),
			NumberProp(&c.NodeBase, "barRadius", DirtyPaint, &c.BarRadius),
			NumberProp(&c.NodeBase, "barGap", DirtyPaint, &c.BarGap),
			NumberProp(&c.NodeBase, "barBorderThickness", DirtyPaint, &c.BarBorderThickness),
			ColorProp(&c.NodeBase, "barBorderColor", DirtyPaint, &c.BarBorderColor),
		)...)
}

// PieChart draws one slice per value of the first series.
type PieChart struct{ Chart }

func (*PieChart) Kind() string     { return "PieChart" }
func (c *PieChart) M3() *Component { return &c.Component }
func (c *PieChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "PieChart",
		append(gridProps(&c.Chart),
			NumberProp(&c.NodeBase, "innerRadius", DirtyPaint, &c.InnerRadius),
			NumberProp(&c.NodeBase, "startAngle", DirtyPaint, &c.StartAngle),
		)...)
}

// ScatterChart draws one dot per value, with no line between them.
type ScatterChart struct{ Chart }

func (*ScatterChart) Kind() string     { return "ScatterChart" }
func (c *ScatterChart) M3() *Component { return &c.Component }
func (c *ScatterChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "ScatterChart",
		append(append(gridProps(&c.Chart), zoomProps(&c.Chart)...),
			BoolProp(&c.NodeBase, "points", DirtyPaint, &c.Points),
		)...)
}

// RadarChart draws every series as a polygon over one spoke per category.
type RadarChart struct{ Chart }

func (*RadarChart) Kind() string     { return "RadarChart" }
func (c *RadarChart) M3() *Component { return &c.Component }
func (c *RadarChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "RadarChart",
		append(gridProps(&c.Chart),
			BoolProp(&c.NodeBase, "points", DirtyPaint, &c.Points),
		)...)
}

// GaugeChart shows one value as an arc against its range, with the number in
// the middle.
type GaugeChart struct{ Chart }

func (*GaugeChart) Kind() string     { return "GaugeChart" }
func (c *GaugeChart) M3() *Component { return &c.Component }
func (c *GaugeChart) namedProps() []NamedProp {
	// A gauge has no axes or legend to speak of: one arc, one number.
	return chartProps(&c.Chart, "GaugeChart",
		ColorProp(&c.NodeBase, "textColor", DirtyPaint, &c.TextColor),
		ColorProp(&c.NodeBase, "gridColor", DirtyPaint, &c.GridColor),
		NumberProp(&c.NodeBase, "min", DirtyPaint, &c.Min),
		NumberProp(&c.NodeBase, "max", DirtyPaint, &c.Max),
		NumberProp(&c.NodeBase, "startAngle", DirtyPaint, &c.StartAngle),
	)
}

// CandlestickChart draws Open, High, Low and Close series as candles, one
// category per candle. The four series are read in that order; missing values
// fall back to the open so partial data still draws.
type CandlestickChart struct{ Chart }

func (*CandlestickChart) Kind() string     { return "CandlestickChart" }
func (c *CandlestickChart) M3() *Component { return &c.Component }
func (c *CandlestickChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "CandlestickChart",
		BoolProp(&c.NodeBase, "grid", DirtyPaint, &c.Grid),
		BoolProp(&c.NodeBase, "axis", DirtyPaint, &c.Axis),
		ListPropOf(&c.NodeBase, "categories", DirtyLayout, &c.Categories),
		ColorProp(&c.NodeBase, "textColor", DirtyPaint, &c.TextColor),
		ColorProp(&c.NodeBase, "gridColor", DirtyPaint, &c.GridColor),
		NumberProp(&c.NodeBase, "min", DirtyPaint, &c.Min),
		NumberProp(&c.NodeBase, "max", DirtyPaint, &c.Max),
		BoolProp(&c.NodeBase, "zoomable", DirtyPaint, &c.Zoomable),
		BoolProp(&c.NodeBase, "brushable", DirtyPaint, &c.Brushable),
	)
}

// HeatmapChart draws one cell per (series row, category column) value on a
// sequential colour scale. Categories name the columns and each series' label
// names its row; Min and Max, when non-zero, pin the colour scale.
type HeatmapChart struct{ Chart }

func (*HeatmapChart) Kind() string     { return "HeatmapChart" }
func (c *HeatmapChart) M3() *Component { return &c.Component }
func (c *HeatmapChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "HeatmapChart",
		BoolProp(&c.NodeBase, "grid", DirtyPaint, &c.Grid),
		BoolProp(&c.NodeBase, "axis", DirtyPaint, &c.Axis),
		BoolProp(&c.NodeBase, "values", DirtyPaint, &c.Values),
		ListPropOf(&c.NodeBase, "categories", DirtyLayout, &c.Categories),
		ColorProp(&c.NodeBase, "textColor", DirtyPaint, &c.TextColor),
		ColorProp(&c.NodeBase, "gridColor", DirtyPaint, &c.GridColor),
		NumberProp(&c.NodeBase, "min", DirtyPaint, &c.Min),
		NumberProp(&c.NodeBase, "max", DirtyPaint, &c.Max),
		BoolProp(&c.NodeBase, "zoomable", DirtyPaint, &c.Zoomable),
		BoolProp(&c.NodeBase, "brushable", DirtyPaint, &c.Brushable),
	)
}

// FunnelChart draws the first series' values as stacked, centred stages whose
// width follows each value. Categories name the stages; per-category colours
// come from the first series' colors list, as on a pie chart.
type FunnelChart struct{ Chart }

func (*FunnelChart) Kind() string     { return "FunnelChart" }
func (c *FunnelChart) M3() *Component { return &c.Component }
func (c *FunnelChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "FunnelChart",
		BoolProp(&c.NodeBase, "values", DirtyPaint, &c.Values),
		ListPropOf(&c.NodeBase, "categories", DirtyLayout, &c.Categories),
		ColorProp(&c.NodeBase, "textColor", DirtyPaint, &c.TextColor),
	)
}

// TreemapChart draws the first series' positive values as rectangles sized by
// share, squarified for readable aspect ratios. Categories name the tiles;
// per-tile colours come from the first series' colors list, as on a pie chart.
type TreemapChart struct{ Chart }

func (*TreemapChart) Kind() string     { return "TreemapChart" }
func (c *TreemapChart) M3() *Component { return &c.Component }
func (c *TreemapChart) namedProps() []NamedProp {
	return chartProps(&c.Chart, "TreemapChart",
		BoolProp(&c.NodeBase, "grid", DirtyPaint, &c.Grid),
		BoolProp(&c.NodeBase, "values", DirtyPaint, &c.Values),
		ListPropOf(&c.NodeBase, "categories", DirtyLayout, &c.Categories),
		ColorProp(&c.NodeBase, "textColor", DirtyPaint, &c.TextColor),
	)
}

// newChart is the zero value of a chart: the props a design may write, and the
// runtime point set to "none".
func newChart() Chart {
	return Chart{
		Component:          newComponent(),
		Categories:         ListProp[string]{parse: listParse[string](schema.TypeString)},
		TextColor:          newProp(nil, "textColor", DirtyPaint, uint32(0)),
		GridColor:          newProp(nil, "gridColor", DirtyPaint, uint32(0)),
		Grid:               newProp(nil, "grid", DirtyPaint, true),
		Axis:               newProp(nil, "axis", DirtyPaint, true),
		Legend:             newProp(nil, "legend", DirtyLayout, false),
		Values:             newProp(nil, "values", DirtyPaint, false),
		Stacked:            newProp(nil, "stacked", DirtyPaint, false),
		Horizontal:         newProp(nil, "horizontal", DirtyPaint, false),
		Zoomable:           newProp(nil, "zoomable", DirtyPaint, false),
		Brushable:          newProp(nil, "brushable", DirtyPaint, false),
		BrushLo:            -1,
		BrushHi:            -1,
		Smooth:             newProp(nil, "smooth", DirtyPaint, false),
		Points:             newProp(nil, "points", DirtyPaint, true),
		InnerRadius:        newProp(nil, "innerRadius", DirtyPaint, 0.0),
		StartAngle:         newProp(nil, "startAngle", DirtyPaint, 0.0),
		BarRadius:          newProp(nil, "barRadius", DirtyPaint, -1.0),
		BarGap:             newProp(nil, "barGap", DirtyPaint, 0.0),
		BarBorderThickness: newProp(nil, "barBorderThickness", DirtyPaint, 0.0),
		BarBorderColor:     newProp(nil, "barBorderColor", DirtyPaint, uint32(0)),
		Min:                newProp(nil, "min", DirtyPaint, 0.0),
		Max:                newProp(nil, "max", DirtyPaint, 0.0),
		HoverSeries:        -1,
		HoverIndex:         -1,
		SelectedSeries:     -1,
		SelectedIndex:      -1,
	}
}

// resolveListRoles writes the colours a series list named as roles, and reports
// whether one changed. A theme role is resolved here as well as in paint, so a
// custom colour, which paint cannot reach, lands in the same place.
func (c *Chart) resolveListRoles(lookup func(string) (uint32, bool)) bool {
	changed := false
	for si := range c.Data.Series {
		s := &c.Data.Series[si]
		for i, role := range s.ColorRoles {
			if role == "" {
				continue
			}
			name := role
			if !strings.Contains(name, ":") {
				name = "theme:" + name
			}
			rgba, ok := lookup(name)
			if !ok {
				continue
			}
			for len(s.Colors) <= i {
				s.Colors = append(s.Colors, 0)
			}
			if i < len(s.ColorAlphas) && s.ColorAlphas[i] != 255 {
				rgba = withAlphaByte(rgba, s.ColorAlphas[i])
			}
			if s.Colors[i] == rgba {
				continue
			}
			s.Colors[i] = rgba
			changed = true
		}
	}
	return changed
}
