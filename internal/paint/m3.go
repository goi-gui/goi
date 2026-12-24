package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// Material 3 component painting is grouped by family across the m3*.go files.
// Every number comes from the M3 specs (dp for sizes, colors from the theme),
// so the whole app follows one system.

// style resolves a type-scale role name to a text style.
func (l *List) style(role string) m3.TextStyle { return m3.RoleStyle(role) }

// weightOf maps a declared weight to the face the library actually has, so a
// weight of 600 draws with bold exactly as layout measured it.
func weightOf(w int) float32 { return float32(text.NearestWeight(text.Weight(w))) }

// scaleAlpha multiplies a colour's existing alpha, so a node's opacity fades a
// bitmap that is already crossfading instead of overwriting the blend.
func scaleAlpha(c uint32, a float64) uint32 {
	if a <= 0 {
		return c & 0xFFFFFF00
	}
	if a > 1 {
		a = 1
	}
	return c&0xFFFFFF00 | uint32(float64(c&0xFF)*a+0.5)
}

// withAlpha returns c with its alpha multiplied by a.
func withAlpha(c uint32, a float64) uint32 {
	if a <= 0 {
		// Keep the colour and drop only the alpha: a gradient resamples its
		// stops by mixing colours, so a transparent end written as black would
		// drag the band it fades into towards black.
		return c & 0xFFFFFF00
	}
	if a > 1 {
		a = 1
	}
	alpha := float64(c&0xFF) * a
	return c&0xFFFFFF00 | uint32(alpha+0.5)
}

// blend mixes two opaque colors, for state layers that should not reveal what
// is underneath.
func blend(under, over uint32, a float64) uint32 {
	mix := func(shift uint) uint32 {
		u := float64((under >> shift) & 0xFF)
		o := float64((over >> shift) & 0xFF)
		return uint32(u + (o-u)*a + 0.5)
	}
	return mix(24)<<24 | mix(16)<<16 | mix(8)<<8 | 0xFF
}

// Baseline offsets from the vertical centre of a line, in em. Centering a line
// box means putting its baseline at centre + (ascent - descent) / 2. The values
// are Roboto's and Material Symbols' hhea metrics.
const (
	textBaseline = 0.342 // (0.9277 - 0.2441) / 2
	iconBaseline = 0.5   // (1.1 - 0.1) / 2
)

// textIn appends a text op centered vertically in box.
func (l *List) textIn(s string, st m3.TextStyle, color uint32, box tree.Rect, align Align, clip tree.Rect) {
	if s == "" {
		return
	}
	baseline := box.Y + box.H/2 + st.Size*textBaseline
	l.Ops = append(l.Ops, Op{
		Kind:       Text,
		Rect:       rectArr(box),
		Color:      color,
		Clip:       clipArr(clip),
		Text:       s,
		FontSize:   float32(st.Size),
		Weight:     weightOf(st.Weight),
		FontFamily: l.family,
		Align:      align,
		TextX:      float32(box.X),
		TextY:      float32(baseline),
		BoxW:       float32(box.W),
	})
}

// iconIn appends an icon op centered at cx, cy, in the face the component's
// `filledIcon` picks.
func (l *List) iconIn(name string, size float64, color uint32, cx, cy float64, clip tree.Rect) {
	l.iconInFilled(name, size, color, cx, cy, clip, l.filledIcons)
}

// leadingIconIn is iconIn for the glyph in a component's leading slot, which
// `filledLeadingIcon` fills on its own.
func (l *List) leadingIconIn(name string, size float64, color uint32, cx, cy float64, clip tree.Rect) {
	l.iconInFilled(name, size, color, cx, cy, clip, l.filledIcons || l.filledLeading)
}

// trailingIconIn is leadingIconIn for the trailing slot.
func (l *List) trailingIconIn(name string, size float64, color uint32, cx, cy float64, clip tree.Rect) {
	l.iconInFilled(name, size, color, cx, cy, clip, l.filledIcons || l.filledTrailing)
}

func (l *List) iconInFilled(name string, size float64, color uint32, cx, cy float64, clip tree.Rect, filled bool) {
	if name == "" {
		return
	}
	box := tree.Rect{X: cx - size/2, Y: cy - size/2, W: size, H: size}
	l.Ops = append(l.Ops, Op{
		Kind:       Text,
		Rect:       rectArr(box),
		Color:      color,
		Clip:       clipArr(clip),
		Text:       name,
		FontSize:   float32(size),
		Weight:     400,
		Icon:       true,
		FilledIcon: filled,
		Align:      AlignCenter,
		TextX:      float32(box.X),
		TextY:      float32(cy + size*iconBaseline),
		BoxW:       float32(size),
	})
}

// shadow appends an elevation shadow behind a rounded rect.
func (l *List) shadow(r tree.Rect, radius float64, dp int) {
	rad := float32(radius)
	l.shadowRadii(r, [4]float32{rad, rad, rad, rad}, dp)
}

// shadowRadii is shadow for a shape whose corners differ, like a split button.
// The op uses the node's shadow clip, not the content clip: a component surface
// must not cut the shadow that belongs outside it.
func (l *List) shadowRadii(r tree.Rect, radii [4]float32, dp int) {
	// An explicit `shadow` on the node stands in for the component's elevation,
	// including `shadow: none`, which drops it.
	if dp <= 0 || l.suppressElev {
		return
	}
	blur := float64(dp) * 2.0
	off := float64(dp) * 0.5
	sr := tree.Rect{X: r.X - blur, Y: r.Y - blur + off, W: r.W + 2*blur, H: r.H + 2*blur}
	b := float32(blur)
	l.Ops = append(l.Ops, Op{
		Kind:   Shadow,
		Rect:   rectArr(sr),
		Radius: [4]float32{radii[0] + b, radii[1] + b, radii[2] + b, radii[3] + b},
		Blur:   b,
		Color:  withAlpha(l.Theme.Colors.Shadow, 0.22),
		Clip:   clipArr(l.shadowClip),
	})
}

// stateLayer overlays the M3 interaction tint and the press ripple on a shape.
// componentRadii is the corner radius a component draws with: the design's
// per-corner radii when it declared one, else the M3 shape's uniform radius.
func componentRadii(b *tree.NodeBase, fallback float64) [4]float64 {
	if b.RadiusSet() {
		return b.Radii()
	}
	return [4]float64{fallback, fallback, fallback, fallback}
}

// radii32 is the renderer's form of the per-corner radii.
func radii32(r [4]float64) [4]float32 {
	return [4]float32{float32(r[0]), float32(r[1]), float32(r[2]), float32(r[3])}
}

// componentFill is the colour and gradient a component fills with: the design's
// background when it set one, else the component's own container.
func componentFill(b *tree.NodeBase, fill uint32) (uint32, *tree.Gradient) {
	if g := b.Gradient("background"); g != nil {
		return 0, g
	}
	if v := b.Background(); v != 0 {
		return v, nil
	}
	return fill, nil
}

// componentBorder is the border a component draws itself: its own M3 outline.
// A design border is paintComponentBorder's job, because it belongs above the
// content and not on the surface the component painted first.
func componentBorder(b *tree.NodeBase, color uint32, width float64) (uint32, float64) {
	if b.BorderSet() {
		return 0, 0
	}
	// A colour alone recolours the outline the component already draws; only a
	// thickness hands the border to paintComponentBorder. This is what lets an
	// outlined button or field take borderColor without naming a width.
	if b.BorderColorSet() {
		color = b.BorderColor()
	}
	return color, width
}

// componentColor is the `color` a component with its own foreground cell was
// given, zero when the design left it to the component.
func componentColor(c *tree.Component) uint32 {
	switch n := c.Node().(type) {
	case *tree.Button:
		return n.Color.Get()
	case *tree.TextField:
		return n.Color.Get()
	}
	return 0
}

func (l *List) stateLayer(c *tree.Component, r tree.Rect, radius float64, color uint32, clip tree.Rect) {
	if c.Disabled.Get() {
		return
	}
	l.ripple(c, r, radius, color, clip)
	rad := float32(radius)
	l.tint(c, r, [4]float32{rad, rad, rad, rad}, color, clip)
}

// tint draws only the interaction overlay, for shapes whose corners differ.
func (l *List) tint(c *tree.Component, r tree.Rect, radii [4]float32, color uint32, clip tree.Rect) {
	a := 0.0
	if c.Pressed {
		a = m3.StatePressed
	} else if c.Hover {
		a = m3.StateHover
	} else if c.Focused {
		a = m3.StateFocus
	}
	if a <= 0 {
		return
	}
	l.Ops = append(l.Ops, Op{
		Kind:   Fill,
		Shape:  RoundedRect,
		Rect:   rectArr(r),
		Radius: radii,
		Color:  withAlpha(color, a),
		Clip:   clipArr(clip),
	})
}

// ripple expands a circle from the press point over the component's shape. The
// interactor owns the clock; paint only maps progress to geometry.
func (l *List) ripple(c *tree.Component, r tree.Rect, radius float64, color uint32, clip tree.Rect) {
	l.rippleNode(c.Base(), r, radius, color, clip)
}

// rippleNode is ripple for any element, which is what `ripple: true` on a plain
// box needs. A design that wrote `ripple: false` keeps a component from drawing
// the press feedback it would otherwise show.
func (l *List) rippleNode(b *tree.NodeBase, r tree.Rect, radius float64, color uint32, clip tree.Rect) {
	if l.ReducedMotion {
		return
	}
	if b.RippleSet() && !b.WantsRipple() {
		return
	}
	if !b.RippleOn || b.Ripple <= 0 {
		return
	}
	// Expand over the first 60% of the life, then fade out.
	p := b.Ripple
	grow := p / 0.6
	if grow > 1 {
		grow = 1
	}
	grow = 1 - (1-grow)*(1-grow) // ease out
	reach := math.Hypot(
		maxf(b.RippleX-r.X, r.Right()-b.RippleX),
		maxf(b.RippleY-r.Y, r.Bottom()-b.RippleY),
	)
	size := 2 * reach * grow
	fade := 1.0
	if p > 0.6 {
		fade = 1 - (p-0.6)/0.4
	}
	// The disc is only clipped to its ancestors, so cut it to the element's own
	// box and round that with the shape radius: otherwise it spills past a pill
	// or a chip. ClipBox carries the whole box, so a scrolling ancestor that
	// cuts the element leaves a straight edge instead of rounding the cut.
	cr := intersect(clip, r)
	l.rippleDrawn = true
	l.Ops = append(l.Ops, Op{
		Kind:       Fill,
		Shape:      Circle,
		Rect:       [4]float32{float32(b.RippleX - size/2), float32(b.RippleY - size/2), float32(size), float32(size)},
		Color:      withAlpha(color, m3.StatePressed*fade),
		ClipRadius: float32(radius),
		ClipBox:    rectArr(r),
		Clip:       clipArr(cr),
	})
}

// rippleRadius is the corner a generic ripple is clipped to: the radius of the
// surface the element painted (a Card's M3 shape included), the design's own
// radius when it covers the box, or square corners when the four differ.
func (l *List) rippleRadius(b *tree.NodeBase, r tree.Rect, from int) float64 {
	if i := surfaceOp(l.Ops, from, r); i >= 0 {
		rad := l.Ops[i].Radius
		if rad[0] == rad[1] && rad[1] == rad[2] && rad[2] == rad[3] {
			return float64(rad[0])
		}
		return 0
	}
	radii := b.Radii()
	if radii[0] == radii[1] && radii[1] == radii[2] && radii[2] == radii[3] {
		return radii[0]
	}
	return 0
}

// textShift keeps the caret inside a text box: the value text is moved left by
// this many pixels so the caret sits at most caretPad from the right edge, and
// never before the left edge. caretX is the caret's distance from the text
// start, IME composition included.
func textShift(caretX, width float64) float64 {
	if width <= 0 || caretX <= 0 {
		return 0
	}
	const caretPad = 2.0 // the caret itself is 2dp wide
	if caretX <= width-caretPad {
		return 0
	}
	return caretX - (width - caretPad)
}

// lineMeasure adapts textWidth to the measure callback bidi caret helpers use.
func lineMeasure(l *List, st m3.TextStyle) func(string) float64 {
	return func(s string) float64 { return textWidth(l, s, st) }
}

// shapedMapFor returns the cluster-exact caret map when the UI supplied a font
// library; nil means tests/headless builds fall back to measured bidi runs.
func shapedMapFor(l *List, s string, st m3.TextStyle) *text.ShapedCaretMap {
	if l.CaretFace == nil || s == "" {
		return nil
	}
	face := l.CaretFace(st.Size, st.Weight, l.family)
	if face == nil {
		return nil
	}
	return face.CaretMap(s)
}

// textCaretX returns the visual caret x for a byte index and the line width.
func textCaretX(l *List, s string, index int, st m3.TextStyle) (x, lineW float64) {
	if m := shapedMapFor(l, s, st); m != nil {
		return m.CaretX(clampInt(index, 0, len(s))), m.LineWidth()
	}
	return text.CaretX(s, clampInt(index, 0, len(s)), lineMeasure(l, st))
}

// textSelectionSpans returns the visual highlight spans for a byte range.
func textSelectionSpans(l *List, s string, a, b int, st m3.TextStyle) [][2]float64 {
	if m := shapedMapFor(l, s, st); m != nil {
		return m.SelectionRanges(a, b)
	}
	return text.SelectionRanges(s, a, b, lineMeasure(l, st))
}

// fieldBaseCaretX is the caret position inside a field's value text, without
// any IME composition, in line-local pixels. Mixed right-to-left runs follow
// their shaped visual order.
func fieldBaseCaretX(l *List, c *tree.Component, st m3.TextStyle) float64 {
	obscure := c.Obscured()
	s := c.Text.Get()
	n := tree.FieldIndex(s, minInt(c.Caret, len(s)), obscure)
	x, _ := textCaretX(l, tree.FieldText(s, obscure), n, st)
	return x
}

// fieldCaretX is where the caret sits inside a field's value, composition
// included, in pixels from the line's visual start.
func fieldCaretX(l *List, c *tree.Component, st m3.TextStyle) float64 {
	x := fieldBaseCaretX(l, c, st)
	obscure := c.Obscured()
	if p := c.Preedit; p != "" {
		m := tree.FieldIndex(p, minInt(c.PreeditCaret, len(p)), obscure)
		shown := tree.FieldText(p, obscure)
		if cm := shapedMapFor(l, shown, st); cm != nil {
			x += cm.CaretX(m)
		} else {
			px, _ := text.CaretX(shown, clampInt(m, 0, len(shown)), lineMeasure(l, st))
			x += px
		}
	}
	return x
}

// fieldValueCaret is the caret's offset from the value box's left in a right-
// to-left window. Lines are right-aligned there, so their visual left edge is
// boxW-lineW and every bidi run keeps its own internal order.
func fieldValueCaret(l *List, c *tree.Component, st m3.TextStyle, boxW float64, index int) float64 {
	s := tree.FieldText(c.Text.Get(), c.Obscured())
	x, lineW := textCaretX(l, s, clampInt(index, 0, len(s)), st)
	return boxW - lineW + x
}

// preedit draws IME composition text at x, top y, with an underline under it.
// underlineY is the baseline of that rule. Underlining the whole run is enough
// to read as provisional; per-clause styling (the protocol's cursor range) is
// not drawn yet.
func (l *List) preedit(text string, x, y float64, st m3.TextStyle, color uint32, underlineY float64, clip tree.Rect) {
	if text == "" {
		return
	}
	w := textWidth(l, text, st)
	l.textIn(text, st, color, tree.Rect{X: x, Y: y, W: w, H: 26}, AlignStart, clip)
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect,
		Rect:  [4]float32{float32(x), float32(underlineY), float32(w), 1},
		Color: color, Clip: clipArr(clip),
	})
}

// radiusFor resolves a shape scale value; ShapeFull becomes half the short side.
func radiusFor(v float64, r tree.Rect) float64 {
	if v == m3.ShapeFull || v < 0 {
		return minf(r.W, r.H) / 2
	}
	return v
}

// variant returns the component variant, falling back to def.
func variant(c *tree.Component, def string) string {
	if v := c.Variant.Get(); v != "" {
		return v
	}
	return def
}

// disabledAlpha applies the M3 disabled treatment to a foreground color.
func disabledAlpha(c *tree.Component, color uint32) uint32 {
	if c.Disabled.Get() {
		return withAlpha(color, m3.DisabledOpacity)
	}
	return color
}

// paintComponent dispatches to the per-component painter.
func (l *List) paintComponent(c *tree.Component, r tree.Rect, clip tree.Rect) {
	switch c.Node().Kind() {
	case "Button":
		l.paintButton(c, r, clip)
	case "IconButton":
		l.paintIconButton(c, r, clip)
	case "FAB":
		l.paintFAB(c, r, clip)
	case "FABMenu":
		l.paintFABMenu(c, r, clip)
	case "ButtonGroup":
		l.paintButtonGroup(c, r, clip)
	case "SplitButton":
		l.paintSplitButton(c, r, clip)
	case "SegmentedButton":
		l.paintSegmentedButton(c, r, clip)
	case "Chip":
		l.paintChip(c, r, clip)
	case "Badge":
		l.paintBadge(c, r, clip)
	case "Kbd":
		l.paintKbd(c, r, clip)
	case "Checkbox":
		l.paintCheckbox(c, r, clip)
	case "RadioButton":
		l.paintRadio(c, r, clip)
	case "Switch":
		l.paintSwitch(c, r, clip)
	case "Slider":
		l.paintSlider(c, r, clip)
	case "TextField":
		l.paintTextField(c, r, clip)
		l.paintSelectionMenu(c, r, clip)
	case "NumberField":
		l.paintTextField(c, r, clip)
		l.paintSelectionMenu(c, r, clip)
	case "OTPField":
		l.paintOTPField(c, r, clip)
	case "SearchBar":
		l.paintSearchBar(c, r, clip)
		l.paintSelectionMenu(c, r, clip)
	case "Select":
		l.paintSelect(c, r, clip)
	case "Banner":
		l.paintBanner(c, r, clip)
	case "Accordion":
		l.paintAccordion(c, r, clip)
	case "Pagination":
		l.paintPagination(c, r, clip)
	case "TransferList":
		l.paintTransferList(c, r, clip)
	case "TreeTable":
		l.paintTreeTable(c, r, clip)
	case "QRCode":
		l.paintQRCode(c, r, clip)
	case "Barcode":
		l.paintBarcode(c, r, clip)
	case "Stepper":
		l.paintStepper(c, r, clip)
	case "Step":
		l.paintStep(c, r, clip)
	case "Timeline":
		l.paintTimeline(c, r, clip)
	case "TimelineItem":
		l.paintTimelineItem(c, r, clip)
	case "Rating":
		l.paintRating(c, r, clip)
	case "TreeItem":
		l.paintTreeItem(c, r, clip)
	case "Tooltip":
		l.queueTooltip(c, r, clip)
	case "Card":
		l.paintCard(c, r, clip)
	case "Dialog":
		l.paintDialog(c, r, clip)
	case "BottomSheet":
		l.paintBottomSheet(c, r, clip)
	case "SideSheet":
		l.paintSideSheet(c, r, clip)
	case "Divider":
		l.paintDivider(c, r, clip)
	case "List":
		l.paintList(c, r, clip)
	case "ListItem":
		l.paintListItem(c, r, clip)
	case "Table":
		if t, ok := c.Node().(*tree.Table); ok {
			l.paintTable(t, r, clip)
		}
	case "LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart", "GaugeChart",
		"CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart":
		if ch, ok := c.Node().(interface{ ChartCore() *tree.Chart }); ok {
			l.paintChart(ch.ChartCore(), r, clip)
		}
	case "SankeyChart":
		l.paintSankey(c, r, clip)
	case "Map":
		if m, ok := c.Node().(*tree.Map); ok {
			l.paintMap(m, r, clip)
		}
	case "TableColumn":
		l.paintTableColumn(c, r, clip)
	case "TableRow":
		// The table paints the bands; a row's own box goes on top of them, so
		// `background` on a row wins over striped and selected.
		l.paintBox(c.Base(), r, clip)
	case "TableCell":
		l.paintTableCell(c, r, clip)
	case "Menu":
		l.paintMenu(c, r, clip)
	case "MenuItem":
		l.paintMenuItem(c, r, clip)
	case "Menubar":
		l.paintMenuBar(c, r, clip)
	case "MenuButton":
		l.paintMenuButton(c, r, clip)
	case "Snackbar":
		l.paintSnackbar(c, r, clip)
	case "TopAppBar":
		l.paintTopAppBar(c, r, clip)
	case "NavigationBar":
		l.paintNavigationBar(c, r, clip)
	case "NavigationRail":
		l.paintNavigationRail(c, r, clip)
	case "NavigationDrawer":
		l.paintNavigationDrawer(c, r, clip)
	case "NavigationItem":
		l.paintNavigationItem(c, r, clip)
	case "Breadcrumb":
		l.paintBreadcrumb(c, r, clip)
	case "Tabs":
		l.paintTabs(c, r, clip)
	case "Tab":
		l.paintTab(c, r, clip)
	case "LinearProgress":
		l.paintLinearProgress(c, r, clip)
	case "CircularProgress":
		l.paintCircularProgress(c, r, clip)
	case "LoadingIndicator":
		l.paintLoadingIndicator(c, r, clip)
	case "Icon":
		l.paintIcon(c, r, clip)
	case "Skeleton":
		l.paintSkeleton(c, r, clip)
	case "DatePicker":
		l.paintDatePicker(c, r, clip)
	case "DateRangePicker":
		l.paintDateRangePicker(c, r, clip)
	case "TimePicker":
		l.paintTimePicker(c, r, clip)
	case "ColorPicker":
		l.paintColorPicker(c, r, clip)
	case "TextArea":
		l.paintTextArea(c, r, clip)
		l.paintSelectionMenu(c, r, clip)
	case "RichTextEditor":
		l.paintRichTextEditor(c, r, clip)
	case "Code":
		l.paintCode(c, r, clip)
	case "Terminal":
		l.paintTerminal(c, r, clip)
	case "WebView":
		l.paintWebView(c, r, clip)
	case "Mermaid":
		l.paintMermaid(c, r, clip)
	case "Carousel":
		l.paintCarousel(c, r, clip)
	case "CarouselItem":
		l.paintCarouselItem(c, r, clip)
	case "Toolbar":
		l.paintToolbar(c, r, clip)
	}
	// Keyboard focus gets an M3 outline. A text field draws its own focus
	// border, so it is the one kind that skips this. A pointer press focuses the
	// node too but does not set FocusRing, so clicking never draws the outline.
	if c.FocusRing {
		switch c.Node().Kind() {
		case "TextField", "SearchBar":
		default:
			l.focusRing(c, r, clip)
		}
	}
}

// focusRing draws the 2dp outline just outside the node, following its corner
// radius. M3 offsets the indicator by 3dp.
func (l *List) focusRing(c *tree.Component, r tree.Rect, clip tree.Rect) {
	const gap, width = 3.0, 2.0
	rad := l.shapeRadius(c.Base(), r)
	l.fillRect(
		tree.Rect{X: r.X - gap, Y: r.Y - gap, W: r.W + 2*gap, H: r.H + 2*gap},
		0, rad+gap, l.Theme.Colors.Primary, width, clip,
	)
}
