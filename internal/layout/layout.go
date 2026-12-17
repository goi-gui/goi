// Package layout computes a rectangle for every node. It is pure: no GPU, no
// windowing, no globals, so it runs in headless tests.
//
// The model is a small subset of flexbox: Column stacks vertically, Row lays out
// horizontally, Stack and Window overlay. Children may declare a fixed size, a
// flex grow factor, or nothing (auto). Material 3 components report their own
// intrinsic size through m3.MetricsFor.
package layout

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// Measurer supplies text sizes. Layout never shapes glyphs itself.
type Measurer interface {
	// Measure returns the size of text at the given font size, wrapping at
	// maxWidth (use a negative value for no wrapping).
	Measure(text string, fontSize, maxWidth float64) (w, h float64)
	// MeasureWeight is the weight-aware form used by Material components.
	MeasureWeight(text string, fontSize float64, weight int) (w, h float64)
}

// FamilyMeasurer is a Measurer that also knows the app's font families. A
// measurer that does not implement it still works: layout then measures every
// run in the built-in face, which is what `fontFamily` never set means.
type FamilyMeasurer interface {
	MeasureFamily(text string, fontSize float64, weight int, family string) (w, h float64)
}

// FakeMeasurer approximates text as half the font size per character and 1.2
// font sizes per line, so layout tests need no font files.
type FakeMeasurer struct{}

// Measure implements Measurer.
func (FakeMeasurer) Measure(text string, fontSize, maxWidth float64) (float64, float64) {
	return fakeMeasure(text, fontSize, maxWidth)
}

// MeasureWeight implements Measurer.
func (FakeMeasurer) MeasureWeight(text string, fontSize float64, weight int) (float64, float64) {
	return fakeMeasure(text, fontSize, -1)
}

func fakeMeasure(text string, fontSize, maxWidth float64) (float64, float64) {
	if text == "" {
		return 0, fontSize * 1.2
	}
	w := float64(len([]rune(text))) * fontSize * 0.55
	h := fontSize * 1.2
	// shortcut: FakeMeasurer is line-agnostic, so wrapped text gets a single-line
	// height. Real measuring (internal/text) handles wrapping.
	if maxWidth > 0 && w > maxWidth {
		w = maxWidth
	}
	return w, h
}

// Engine runs layout for one tree with one measurer.
type Engine struct {
	Measurer Measurer
	// view is scratch for componentOf, so reading a component's properties
	// during a pass does not allocate one view per call.
	view m3.ComponentView
	// metrics caches each component's M3 metrics for the pass. A component is
	// measured once while its parent asks for a natural size, again while it is
	// laid out, and once more for the fill flags; the answer depends only on its
	// properties and the measurer, both constant in a pass.
	metrics map[*tree.NodeBase]m3.Metrics
	// memo caches intrinsic sizes for the current pass. A parent asks a child
	// for its natural size while measuring itself and again while sizing it, and
	// each ask recurses into the whole subtree, so without this a deep tree is
	// measured once per level. Cleared at the start of every Layout.
	memo map[naturalKey]naturalSize
	// wraps caches how many lines a run wraps to, which is all layout needs from
	// a paragraph. A resize lays out every frame, and re-walking every word of
	// every visible paragraph is otherwise the most expensive part of it.
	wraps map[wrapKey]int
	// rtl mirrors horizontal flow: rows run from the right and a column's
	// cross-axis start is its right edge.
	rtl bool
}

// wrapKey identifies a wrapped run: text, column, size and weight. The break
// points depend on nothing else, so a hit is exact.
type wrapKey struct {
	s      string
	width  float64
	size   float64
	weight int
	family string
}

// maxWrapCounts bounds the wrap cache; past it the map is dropped and the
// visible runs wrap once more.
const maxWrapCounts = 1024

// naturalKey is one intrinsic-size question: which node, offered how much room.
type naturalKey struct {
	node           *tree.NodeBase
	availW, availH float64
}

type naturalSize struct{ w, h float64 }

// New returns an engine; a nil measurer falls back to FakeMeasurer.
func New(m Measurer) *Engine {
	if m == nil {
		m = FakeMeasurer{}
	}
	return &Engine{Measurer: m}
}

// Layout arranges root inside a client area of width w and height h.
func (e *Engine) Layout(root *tree.Window, w, h float64) tree.Rect {
	e.rtl = root.Direction.Get() == "rtl"
	tr := root.Base().TreeRef()
	if tr != nil {
		tr.BeginLayout()
		defer tr.EndLayout()
	}
	// The keyboard takes the bottom of the client area without moving the
	// window itself, so the design's own background still reaches the screen
	// edge: the children end above the keyboard, the window box stays whole.
	kb := root.Keyboard()
	root.Base().SetViewport(w, maxf(h-kb, 0))
	r := tree.Rect{W: w, H: h}
	// A virtual loop needs the sizes layout gives its first window before it can
	// choose the next one. Settle that in the same pass, so the frame paints the
	// rows the viewport actually shows instead of the probe window.
	settled := true
	for pass := 0; ; pass++ {
		if tr != nil {
			tr.PrepareVirtual()
		}
		// Intrinsic sizes are per pass: a pass is where a property change lands,
		// so nothing from the previous one can still be true.
		clear(e.memo)
		clear(e.metrics)
		root.Base().ApplyExpressions()
		root.Base().SetBounds(r)
		// A window overlays its children, so a dialog can sit on top of content.
		e.stackChildren(root.Base(), w, h-kb, 0, 0, 0, 0)
		if tr == nil {
			break
		}
		settled = !tr.FinishVirtual()
		if settled || pass >= 2 {
			break
		}
	}
	if !settled {
		// Three passes did not settle the window; ask for the frame that will.
		root.Base().MarkDirty(tree.DirtyLayout)
	}
	return r
}

// children sizes and positions the visible children of b. w and h are b's outer
// size; b's own padding and border are applied here, in one place. A plain
// container that was measured too short then grows to the height its children
// took, so an auto-height column never clips the end of its own content.
func (e *Engine) children(b *tree.NodeBase, w, h float64) {
	e.placeChildren(b, w, h)
	e.growAutoHeight(b, h)
}

// growAutoHeight stretches a plain container with no declared height to its
// laid-out content. The parent reserved the measured height; a wrapped line or
// a padded child can make the real content a little taller, and without this
// the last row is unreachable inside the scroll viewport above.
func (e *Engine) growAutoHeight(b *tree.NodeBase, h float64) {
	// A Stack (and the Window, which overlays the same way) stretched this
	// undeclared child to the box it sits in. That box is the viewport; growing
	// the child to its content would remove the overflow it should scroll.
	if b.Height() < 0 && b.Flex() <= 0 && b.StretchedByOverlay() {
		return
	}
	if b.Height() >= 0 || b.Flex() > 0 {
		// A height or a flex share is a viewport the parent chose; the
		// container scrolls its content instead of growing past it.
		return
	}
	if b.ScrollSet() && b.ScrollAxis() != tree.AxisNone {
		// An explicit `scroll: true` asks for a viewport even at auto size.
		return
	}
	switch b.Node().Kind() {
	case "Column", "Row", "Flex", "Wrap", "Grid", "TreeView", "Stack", "ClipRRect", "Draggable", "DropTarget", "Dismissible", "RefreshIndicator", "DrawerWrapper", "Form":
	default:
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	bottom := 0.0
	for _, k := range b.Kids() {
		if !k.TakesSpace() {
			continue
		}
		kb := k.Bounds()
		if e := kb.Y + kb.H + k.MarginEdges().Bottom; e > bottom {
			bottom = e
		}
	}
	bottom += pe.Bottom + be.Bottom
	if bottom > h+0.5 {
		r := b.Bounds()
		r.H = bottom
		b.SetBounds(r)
	}
}

func (e *Engine) placeChildren(b *tree.NodeBase, w, h float64) {
	if nf, ok := b.Node().(*tree.NumberField); ok {
		nf.SyncText()
	}
	if of, ok := b.Node().(*tree.OTPField); ok {
		of.SyncValue()
	}
	kids := visibleChildren(b)
	// A table places its own header and rows; the generic flow would treat a
	// column as a child box.
	if b.Node().Kind() == "Table" {
		e.tableChildren(b, w, h)
		return
	}
	if _, ok := b.Node().(*tree.TreeTable); ok {
		e.treeTableChildren(b, w, h)
		return
	}
	if b.Node().Kind() == "SplitView" {
		e.splitChildren(b, kids, w, h)
		return
	}
	if dw, ok := b.Node().(*tree.DrawerWrapper); ok {
		e.drawerChildren(b, dw, kids, w, h)
		return
	}
	if cm, ok := b.Node().(*tree.ContextMenu); ok {
		e.contextMenuChildren(b, cm, kids, w, h)
		return
	}
	if r, ok := b.Node().(*tree.Router); ok {
		e.routerChildren(b, r, w, h)
		return
	}
	// A cell's content is one aligned run inside its inset box.
	if b.Node().Kind() == "TableCell" {
		e.cellChildren(b, visibleChildren(b), w, h)
		return
	}
	// A FAB menu stacks its actions above the FAB, and has none while closed;
	// it must still visit an empty child list, so a menu that just closed can
	// clear the bounds its actions had.
	if b.Node().Kind() == "FABMenu" {
		e.fabMenuChildren(b, kids, w, h)
		return
	}
	if mb, ok := b.Node().(*tree.MenuButton); ok {
		e.menuButtonChildren(b, mb, w, h)
		return
	}
	if mi, ok := b.Node().(*tree.MenuItem); ok {
		if mi.Panel != nil {
			e.menuItemChildren(b, mi, w, h)
		}
		return
	}
	if sel, ok := b.Node().(*tree.Select); ok {
		isOpen := sel.Shown.Get()
		if isOpen != sel.PinnedOpen() {
			sel.SetPinnedOpen(isOpen)
			b.TreeRef().SyncPinned()
		}
		return
	}
	if len(kids) == 0 {
		return
	}
	// A map's children are overlays on the map, not content in its padding.
	if b.Node().Kind() == "Map" {
		e.mapChildren(b, kids, w, h)
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	cw := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	ch := maxf(h-pe.Top-pe.Bottom-be.Top-be.Bottom, 0)

	// Material components declare their own content inset.
	if cv, ok := e.componentOf(b); ok {
		mt := e.metricsFor(b, cv)
		insetL, insetT := pe.Left+be.Left+mt.Left, pe.Top+be.Top+mt.Top
		cw = maxf(w-insetL-pe.Right-be.Right-mt.Right, 0)
		ch = maxf(h-insetT-pe.Bottom-be.Bottom-mt.Bottom, 0)
		switch b.Node().Kind() {
		case "NavigationBar", "Tabs":
			e.equalRow(b, kids, cw, ch, insetL, insetT)
		case "CircularProgress":
			// A ring's children are a label or an icon inside it, so each one
			// keeps its own size and sits in the middle.
			e.centeredChildren(b, kids, cw, ch, insetL, insetT)
		case "NavigationRail", "NavigationDrawer":
			e.linear(b, kids, cw, ch, insetL, false, insetT)
		case "Popover":
			e.popoverChildren(b, kids, cw, ch, insetL, insetT)
		case "Menubar":
			e.linear(b, kids, cw, ch, insetL, true, insetT)
		case "ListItem":
			e.listItemSlots(b, kids, cw, ch, insetL, insetT)
		case "TextField":
			e.textFieldSlots(b, kids, cw, ch, insetL, insetT)
		case "SearchBar":
			e.searchBarSlots(b, kids, cw, ch, insetL, insetT)
		case "Button":
			e.buttonChildren(b, kids, cw, ch, insetL, insetT)
		case "ButtonGroup", "Row", "Toolbar", "Breadcrumb":
			e.linear(b, kids, cw, ch, insetL, true, insetT)
		case "Stepper":
			e.stepperChildren(b, kids, cw, ch, insetL, insetT)
		case "Timeline":
			e.timelineChildren(b, kids, cw, ch, insetL, insetT)
		case "TreeItem":
			e.treeItemChildren(b, kids, w, h, insetL, insetT)
		case "Accordion":
			if a, ok := b.Node().(*tree.Accordion); ok && a.EffectiveProgress() <= 0.001 {
				for _, k := range kids {
					zeroBounds(k)
				}
				return
			}
			e.linear(b, kids, cw, ch, insetL, false, insetT)
		case "Carousel":
			e.carouselChildren(b, kids, cw, ch, insetL, insetT)
		case "CarouselItem":
			// A card's image or overlay fills it; a Positioned child still
			// anchors itself.
			e.stackChildren(b, w, h, pe.Left+be.Left, pe.Top+be.Top, pe.Right+be.Right, pe.Bottom+be.Bottom)
		default:
			e.linear(b, kids, cw, ch, insetL, false, insetT)
		}
		return
	}

	switch b.Node().Kind() {
	case "Row", "TitleBar":
		e.linear(b, kids, cw, ch, pe.Left+be.Left, true, pe.Top+be.Top)
	case "Flex":
		e.linear(b, kids, cw, ch, pe.Left+be.Left, flowHorizontal(b), pe.Top+be.Top)
	case "Stack", "ClipRRect", "Positioned", "AspectRatio", "GestureDetector", "Hero", "Draggable", "DropTarget", "Dismissible", "RefreshIndicator":
		e.stackChildren(b, w, h, pe.Left+be.Left, pe.Top+be.Top, pe.Right+be.Right, pe.Bottom+be.Bottom)
	case "Wrap":
		e.wrap(b, kids, cw, ch, pe.Left+be.Left, pe.Top+be.Top)
	case "Grid":
		e.grid(b, kids, cw, ch, pe.Left+be.Left, pe.Top+be.Top)
	default: // Window, Column
		e.linear(b, kids, cw, ch, pe.Left+be.Left, false, pe.Top+be.Top)
	}
}

// carouselChildren lays a carousel out from its scroll offset: every card before
// the leading one keeps the full width, the leading one is full, the next grows
// from shrink to full as the strip scrolls, and the rest stay shrunk. That is
// what makes the incoming card widen while the outgoing card leaves.
func (e *Engine) carouselChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	c, ok := b.Node().(*tree.Carousel)
	if !ok {
		e.linear(b, kids, w, h, insetL, true, insetT)
		return
	}
	shrink := c.Shrink.Get()
	if shrink < 0 {
		shrink = 0
	}
	if shrink > 1 {
		shrink = 1
	}
	spacing := c.Spacing.Get()
	offset := b.ScrollOffsetFor(tree.AxisX)
	align := c.CrossAlign.Get()

	large := func(k *tree.NodeBase) float64 {
		if v := k.Width(); v >= 0 {
			return v
		}
		mw, _ := e.natural(k, w, h)
		if mw < 0 {
			mw = 0
		}
		return mw
	}

	// The items before the leading one are full width, so their starts are
	// independent of the animated cards. Find the last start the leading edge
	// has passed.
	lead, leadStart := 0, 0.0
	x := 0.0
	for i, k := range kids {
		if x <= offset+0.5 {
			lead, leadStart = i, x
		}
		x += large(k) + spacing
	}
	progress := 0.0
	if lead < len(kids) {
		if pitch := large(kids[lead]) + spacing; pitch > 0 {
			progress = (offset - leadStart) / pitch
			progress = maxf(0, minf(1, progress))
		}
	}

	type slot struct {
		x, w, h, top float64
	}
	var slotBuf [16]slot
	var slots []slot
	if len(kids) <= len(slotBuf) {
		slots = slotBuf[:len(kids)]
	} else {
		slots = make([]slot, len(kids))
	}
	x = 0
	for i, k := range kids {
		width := large(k)
		if i > lead {
			small := width * shrink
			width = small
			if i == lead+1 {
				width = small + (large(k)-small)*progress
			}
		}
		height := k.Height()
		if height < 0 {
			if align == "stretch" {
				height = h
			} else {
				_, height = e.natural(k, width, h)
			}
		}
		me := k.MarginEdges()
		y := insetT + crossAlign(align, h, height)
		slots[i] = slot{x: x + me.Left, w: maxf(width, 0), h: maxf(height, 0), top: y + me.Top}
		x += me.Left + maxf(width, 0) + me.Right + spacing
	}
	contentW := x - spacing
	if contentW < 0 {
		contentW = 0
	}
	for i, k := range kids {
		s := slots[i]
		rx := insetL + s.x
		if e.rtl {
			// A right-to-left carousel mirrors the whole strip inside its content
			// width, so the leading card starts at the right edge.
			rx = insetL + contentW - (s.x + s.w)
		}
		r := tree.Rect{X: rx, Y: s.top, W: s.w, H: s.h}
		k.SetBounds(r)
		e.children(k, r.W, r.H)
	}
}

// listItemSlots places a row's $leading and $trailing bodies in the icon squares
// the built-in icons occupy, centred. An explicit icon property wins over the
// slot, so while it is set the slot keeps no bounds: nothing of it paints or
// takes a press.
func (e *Engine) listItemSlots(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	li, ok := b.Node().(*tree.ListItem)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	place := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, h)
		if size < 0 {
			size = 0
		}
		x += insetL
		if x < insetL {
			x = insetL
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-size)/2, W: 40, H: size})
		e.children(n.Base(), 40, size)
	}
	if e.rtl {
		if li.Icon.Get() == "" {
			place(li.LeadingNode, w-40)
		}
		if li.Trailing.Get() == "" {
			place(li.TrailingNode, 0)
		}
		return
	}
	if li.Icon.Get() == "" {
		place(li.LeadingNode, 0)
	}
	if li.Trailing.Get() == "" {
		place(li.TrailingNode, w-40)
	}
}

// textFieldSlots puts a field's $leading and $trailing bodies in the 40dp
// columns its icons take, centred in the box the field draws (the supporting
// line is not part of it). An explicit icon wins over the slot, so while it is
// set the slot keeps no bounds: nothing of it paints or takes a press.
func (e *Engine) textFieldSlots(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	tf, ok := b.Node().(*tree.TextField)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	if tf.Supporting.Get() != "" && h > 20 {
		h -= 20
	}
	place := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, h)
		if size < 0 {
			size = 0
		}
		x += insetL
		if x < insetL {
			x = insetL
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-size)/2, W: 40, H: size})
		e.children(n.Base(), 40, size)
	}
	if e.rtl {
		if tf.Icon.Get() == "" {
			place(tf.LeadingNode, w-48)
		}
		if tf.Trailing.Get() == "" {
			place(tf.TrailingNode, 8)
		}
		return
	}
	if tf.Icon.Get() == "" {
		place(tf.LeadingNode, 8)
	}
	if tf.Trailing.Get() == "" {
		place(tf.TrailingNode, w-48)
	}
}

// searchBarSlots places the bar's $leading and $trailing bodies in the same
// icon squares the built-in glyphs use. A $leading body replaces the search
// glyph, and a trailingIcon wins over the trailing body.
func (e *Engine) searchBarSlots(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	sb, ok := b.Node().(*tree.SearchBar)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	place := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, h)
		if size < 0 {
			size = 0
		}
		x += insetL
		if x < insetL {
			x = insetL
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-size)/2, W: 40, H: size})
		e.children(n.Base(), 40, size)
	}
	if e.rtl {
		place(sb.LeadingNode, w-48)
		if sb.Trailing.Get() == "" {
			place(sb.TrailingNode, 8)
		}
		return
	}
	place(sb.LeadingNode, 8)
	if sb.Trailing.Get() == "" {
		place(sb.TrailingNode, w-48)
	}
}

// buttonChildren places a button's end slots and centres the default children
// between them. An explicit leading or trailing icon wins over its slot, which
// keeps no bounds while the icon is set. The children are one horizontal run,
// centred as a group; a design that needs another arrangement wraps them in a
// Row or Column of its own.
func (e *Engine) buttonChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	btn, ok := b.Node().(*tree.Button)
	if !ok || btn.LabelText == nil {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	const (
		side = 16.0
		slot = 24.0
	)
	gap := maxf(btn.Gap.Get(), 0)
	if btn.LeadingNode != nil {
		btn.LeadingNode.Base().SetVisible(btn.Icon.Get() == "")
	}
	if btn.TrailingNode != nil {
		btn.TrailingNode.Base().SetVisible(btn.Trailing.Get() == "")
	}

	iconSize := func(v float64) float64 {
		if v <= 0 {
			return 18
		}
		return v
	}
	leadSize, trailSize := 0.0, 0.0
	if btn.Icon.Get() != "" {
		leadSize = iconSize(btn.LeadingIconSize.Get())
	} else if btn.LeadingNode != nil {
		leadSize = minf(slot, h)
	}
	if btn.Trailing.Get() != "" {
		trailSize = iconSize(btn.TrailingIconSize.Get())
	} else if btn.TrailingNode != nil {
		trailSize = minf(slot, h)
	}
	leadZone, trailZone := 0.0, 0.0
	if leadSize > 0 {
		leadZone = leadSize + gap
	}
	if trailSize > 0 {
		trailZone = trailSize + gap
	}

	// Slots only take bounds when they are the visible side; the icon is drawn
	// by paint and the slot must not paint over it.
	if btn.Icon.Get() == "" && btn.LeadingNode != nil && leadSize > 0 {
		n := btn.LeadingNode
		x := insetL + side
		if e.rtl {
			x = insetL + w - side - leadSize
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-leadSize)/2, W: leadSize, H: leadSize})
		e.children(n.Base(), leadSize, leadSize)
	}
	if btn.Trailing.Get() == "" && btn.TrailingNode != nil && trailSize > 0 {
		n := btn.TrailingNode
		x := insetL + w - side - trailSize
		if e.rtl {
			x = insetL + side
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-trailSize)/2, W: trailSize, H: trailSize})
		e.children(n.Base(), trailSize, trailSize)
	}

	var content []*tree.NodeBase
	for _, k := range kids {
		if btn.LeadingNode != nil && k == btn.LeadingNode.Base() {
			continue
		}
		if btn.TrailingNode != nil && k == btn.TrailingNode.Base() {
			continue
		}
		content = append(content, k)
	}
	if len(content) == 0 {
		return
	}
	contentX, contentW := insetL, w
	if leadZone > 0 || trailZone > 0 {
		contentX = insetL + side + leadZone
		if e.rtl {
			contentX = insetL + side + trailZone
		}
		contentW = w - 2*side - leadZone - trailZone
		contentW = maxf(contentW, 0)
	}

	type item struct {
		k    *tree.NodeBase
		w, h float64
	}
	items := make([]item, 0, len(content))
	total, tallest := 0.0, 0.0
	for _, k := range content {
		cw, ch := e.natural(k, contentW, h)
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		cw = minf(cw, contentW)
		if ch > tallest {
			tallest = ch
		}
		total += cw
		items = append(items, item{k: k, w: cw, h: ch})
	}
	if len(items) > 1 {
		total += gap * float64(len(items)-1)
	}
	x := contentX + (contentW-total)/2
	if x < contentX {
		x = contentX
	}
	y := insetT + (h-tallest)/2
	for _, it := range items {
		ix := x
		if e.rtl {
			ix = contentX + contentW - (x - contentX) - it.w
		}
		it.k.SetBounds(tree.Rect{X: ix, Y: y + (tallest-it.h)/2, W: it.w, H: it.h})
		e.children(it.k, it.w, it.h)
		x += it.w + gap
	}
}

func visibleChildren(b *tree.NodeBase) []*tree.NodeBase {
	return b.VisibleKids()
}

// linear is the Column (vertical) and Row (horizontal) algorithm.
func (e *Engine) linear(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX float64, horizontal bool, offsetY float64) {
	spacing := e.containerSpacing(b)
	align := e.containerCrossAlign(b)
	mainAlign := e.containerMainAlign(b)

	main, cross := availH, availW
	if horizontal {
		main, cross = availW, availH
	}

	// Most rows and columns have a few children; the inline buffer keeps their
	// sizes off the heap without capping a large container.
	var sizeBuf [16]float64
	var sizes []float64
	if len(kids) <= len(sizeBuf) {
		sizes = sizeBuf[:len(kids)]
	} else {
		sizes = make([]float64, len(kids))
	}
	var totalFlex, used float64
	for i, k := range kids {
		mw, mh := e.natural(k, availW, availH)
		s := mw
		if !horizontal {
			s = mh
		}
		if declared := declaredMain(k, horizontal); declared >= 0 {
			s = declared
		}
		s = clampSize(s, minSize(k, horizontal), maxSize(k, horizontal))
		sizes[i] = s
		me := k.MarginEdges()
		if horizontal {
			used += s + me.Left + me.Right
		} else {
			used += s + me.Top + me.Bottom
		}
		// The gap after a child belongs to it, so it opens and closes with the
		// child's space instead of leaving the rows below one gap ahead.
		if i < len(kids)-1 {
			used += spacing * k.LayoutSpace()
		}
		totalFlex += k.Flex()
	}

	// Flex children take the leftover space, and give space back when the
	// content overflows, so a flex scroll container stays bounded by its parent.
	if totalFlex > 0 {
		delta := (main - used) / totalFlex
		for i, k := range kids {
			if f := k.Flex(); f > 0 {
				sizes[i] = clampSize(sizes[i]+delta*f, minSize(k, horizontal), maxSize(k, horizontal))
			}
		}
	}

	// The leftover along the main axis is what mainAxisAlign distributes: a
	// flex child already took it, and an overflowing scroller has none.
	var occupied float64
	for i, k := range kids {
		me := k.MarginEdges()
		// An enter/exit effect may still be opening or closing the room this
		// child takes; the main-axis alignment has to see that room.
		size := sizes[i] * k.LayoutSpace()
		if horizontal {
			occupied += size + me.Left + me.Right
		} else {
			occupied += size + me.Top + me.Bottom
		}
		if i < len(kids)-1 {
			occupied += spacing * k.LayoutSpace()
		}
	}
	lead, extra := distribute(mainAlign, main-occupied, len(kids))

	pos := offsetY + lead
	if horizontal {
		pos = offsetX + lead
	}
	for i, k := range kids {
		sz := sizes[i]
		// A row's child wraps its text at the width the flex share gives it, so
		// its cross size has to be measured at that width, not the whole row.
		measureW := availW
		if horizontal {
			measureW = sz
		}
		mw, mh := e.natural(k, measureW, availH)
		cs := mw
		if horizontal {
			cs = mh
		}
		if declared := declaredCross(k, horizontal); declared >= 0 {
			cs = declared
		}
		a := k.AlignSelf()
		if a == "" {
			a = align
		}
		fill := false
		if cv, ok := e.componentOf(k); ok {
			mt := e.metricsFor(k, cv)
			if horizontal && mt.FillH || !horizontal && mt.FillW {
				fill = true
			}
			// A flex child already took its share of the row, so a component
			// that fills must not be reset to the whole row: that is what a
			// chart or a list with `flex: 1` in a Row asks for.
			if k.Flex() <= 0 && declaredMain(k, horizontal) < 0 {
				if horizontal && mt.FillW {
					sz = availW
				}
				if !horizontal && mt.FillH {
					sz = availH
				}
			}
		}
		if (a == "stretch" || isContainer(k) || fill) && declaredCross(k, horizontal) < 0 {
			cs = cross
		}
		cs = clampSize(cs, minSize(k, !horizontal), maxSize(k, !horizontal))
		// A wrapped Text takes the column's width instead of keeping its
		// unwrapped one: a block that overflows a narrow column would paint
		// outside it and reserve a height for the wrong line count.
		if !horizontal && k.Height() < 0 {
			if tx, ok := k.Node().(*tree.Text); ok && tx.Width() < 0 &&
				(tx.Wrap.Get() || tx.MaxLines.Get() > 0) && cs > cross {
				cs = maxf(cross, 0)
				_, sz = e.textSize(tx.Text.Get(), tx, cs)
				sz = clampSize(sz, minSize(k, horizontal), maxSize(k, horizontal))
			}
		}
		// An AspectRatio takes its width from the parent and derives its height,
		// or its height in a Row and derives its width. A declared dimension
		// still wins for its own axis, and the other follows the ratio.
		if k.Node().Kind() == "AspectRatio" {
			r := aspectRatio(k)
			if horizontal {
				h := cs
				if v := k.Height(); v >= 0 {
					h = v
				}
				w := h * r
				if v := k.Width(); v >= 0 {
					w = v
				}
				sz, cs = w, h
			} else {
				w := cs
				if v := k.Width(); v >= 0 {
					w = v
				}
				h := w / r
				if v := k.Height(); v >= 0 {
					h = v
				}
				cs, sz = w, h
			}
		}
		// A Wrap or Grid wraps to the width it actually gets, which may be a
		// declared one rather than the parent's, so its height follows cs.
		if !horizontal && k.Height() < 0 && (k.Node().Kind() == "Wrap" || k.Node().Kind() == "Grid") {
			pe, be := k.PaddingEdges(), k.BorderEdges()
			inner := maxf(cs-pe.Left-pe.Right-be.Left-be.Right, 0)
			insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
			switch {
			case k.Node().Kind() == "Wrap":
				sz = e.wrapHeight(visibleChildren(k), inner, containerOf(k).Spacing.Get()) + insetH
			case gridVariant(k) == "masonry":
				sz = e.masonryHeight(visibleChildren(k), inner, gridColumns(k), containerOf(k).Spacing.Get()) + insetH
			default:
				sz = e.gridHeight(visibleChildren(k), inner, gridColumns(k), containerOf(k).Spacing.Get()) + insetH
			}
		}
		if !horizontal && e.rtl {
			// A column's cross axis is horizontal, so its start is the right
			// edge. Main-axis placement needs no swap: the lead mirror is what
			// puts "end" on the left.
			switch a {
			case "start":
				a = "end"
			case "end":
				a = "start"
			}
		}
		crossPos := 0.0
		if horizontal {
			crossPos = offsetY + crossAlign(a, availH, cs)
		} else {
			crossPos = offsetX + crossAlign(a, availW, cs)
		}

		me := k.MarginEdges()
		space := k.LayoutSpace()
		var r tree.Rect
		if horizontal {
			r = tree.Rect{X: pos + me.Left, Y: crossPos + me.Top, W: sz, H: cs}
		} else {
			r = tree.Rect{X: crossPos + me.Left, Y: pos + me.Top, W: cs, H: sz}
		}
		// Lay the content out in the full box, then expose only the share of
		// it the space animation has opened. The paint pass clips the rest.
		full := r
		if e.rtl && horizontal {
			span := availW
			ax := b.ScrollAxis()
			if (ax == tree.AxisX || ax == tree.AxisBoth) && used > span {
				span = used
			}
			r.X = offsetX + span - (r.X - offsetX) - r.W
		}
		k.SetBounds(r)
		e.children(k, r.W, r.H)
		shown := sz * space
		if horizontal {
			if e.rtl {
				span := availW
				ax := b.ScrollAxis()
				if (ax == tree.AxisX || ax == tree.AxisBoth) && used > span {
					span = used
				}
				r.X = offsetX + span - (full.X - offsetX) - full.W + full.W - shown
			}
			r.W = shown
			pos += me.Left + shown + me.Right + spacing*space + extra
		} else {
			r.H = shown
			pos += me.Top + shown + me.Bottom + spacing*space + extra
		}
		k.SetBounds(r)
	}
}

// treeItemNatural is a tree item's header plus the nested rows it shows. The
// row's own width comes from the tree, which stretches it; a declared width
// still wins.
func (e *Engine) treeItemNatural(k *tree.NodeBase, ti *tree.TreeItem, availW float64) (float64, float64) {
	h := tree.TreeItemHeader
	if ti.Expanded.Get() {
		ti.EachItemChild(func(c tree.Node) {
			_, ch := e.natural(c.Base(), maxf(availW-tree.TreeIndent, 0), 0)
			me := c.Base().MarginEdges()
			h += ch + me.Top + me.Bottom
		})
	}
	w := 0.0
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	return w, h
}

// treeItemChildren places the leading and trailing slots in the header band and
// the nested rows under it, indented one level. A closed item clears the whole
// nested subtree so none of it paints.
func (e *Engine) treeItemChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	ti, ok := b.Node().(*tree.TreeItem)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	header := tree.TreeItemHeader
	padRight := b.PaddingEdges().Right + b.BorderEdges().Right
	placeSlot := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, header)
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (header-size)/2, W: size, H: size})
		e.children(n.Base(), size, size)
	}
	if e.rtl {
		if ti.Icon.Get() == "" {
			placeSlot(ti.LeadingNode, w-padRight-80)
		}
		if ti.Trailing.Get() == "" {
			placeSlot(ti.TrailingNode, insetL)
		}
	} else {
		if ti.Icon.Get() == "" {
			placeSlot(ti.LeadingNode, insetL+40)
		}
		if ti.Trailing.Get() == "" {
			placeSlot(ti.TrailingNode, w-padRight-40)
		}
	}
	if !ti.Expanded.Get() {
		ti.EachItemChild(func(c tree.Node) { zeroBounds(c.Base()) })
		return
	}
	innerW := maxf(w-insetL-padRight-tree.TreeIndent, 0)
	x := insetL + tree.TreeIndent
	if e.rtl {
		x = insetL
	}
	y := insetT + header
	ti.EachItemChild(func(c tree.Node) {
		cb := c.Base()
		me := cb.MarginEdges()
		_, ch := e.natural(cb, maxf(innerW-me.Left-me.Right, 0), 0)
		if v := cb.Height(); v >= 0 {
			ch = v
		}
		cb.SetBounds(tree.Rect{X: x + me.Left, Y: y + me.Top, W: maxf(innerW-me.Left-me.Right, 0), H: ch})
		e.children(cb, maxf(innerW-me.Left-me.Right, 0), ch)
		y += me.Top + ch + me.Bottom
	})
}

// zeroBounds clears a subtree's boxes, so a closed accordion paints none of its
// body: paint still walks the children of a zero-size node, so the descendant
// boxes have to be cleared too.
func zeroBounds(b *tree.NodeBase) {
	b.SetBounds(tree.Rect{})
	for _, k := range b.Kids() {
		zeroBounds(k)
	}
}

// drawerNatural measures the content only: the drawer floats over it and takes
// no room in the flow.
func (e *Engine) drawerNatural(k *tree.NodeBase, dw *tree.DrawerWrapper, availW, availH float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	innerW := maxf(availW-pe.Left-pe.Right-be.Left-be.Right, 0)
	innerH := maxf(availH-pe.Top-pe.Bottom-be.Top-be.Bottom, 0)
	var w, h float64
	for _, c := range visibleChildren(k) {
		if dw.SideOf(c) != "" {
			continue
		}
		cw, ch := e.natural(c, innerW, innerH)
		if v := c.Width(); v >= 0 {
			cw = v
		}
		if v := c.Height(); v >= 0 {
			ch = v
		}
		me := c.MarginEdges()
		w = maxf(w, cw+me.Left+me.Right)
		h = maxf(h, ch+me.Top+me.Bottom)
	}
	return w + pe.Left + pe.Right + be.Left + be.Right,
		h + pe.Top + pe.Bottom + be.Top + be.Bottom
}

// drawerChildren lays the content like a Stack and stretches the drawer over
// the wrapper's full height. Its width comes from the slot content's declared
// or natural width, clamped to the wrapper.
func (e *Engine) drawerChildren(b *tree.NodeBase, dw *tree.DrawerWrapper, kids []*tree.NodeBase, w, h float64) {
	pe, be := b.PaddingEdges(), b.BorderEdges()
	innerX, innerY := pe.Left+be.Left, pe.Top+be.Top
	innerW := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	innerH := maxf(h-pe.Top-pe.Bottom-be.Top-be.Bottom, 0)
	dw.SetRTL(e.rtl)
	cross, main := "start", "start"
	if c, ok := containerKind(b); ok {
		cross, main = c.CrossAlign.Get(), c.MainAlign.Get()
	}
	if e.rtl {
		switch cross {
		case "start":
			cross = "end"
		case "end":
			cross = "start"
		}
	}
	type drawerPanel struct {
		side string
		b    *tree.NodeBase
		w    float64
	}
	var panels []drawerPanel
	for _, side := range []string{tree.DrawerSideLeading, tree.DrawerSideTrailing} {
		p := dw.PanelBase(side)
		pw := 0.0
		if p != nil && p.TakesSpace() {
			pw, _ = e.natural(p, innerW, innerH)
			if v := p.Width(); v >= 0 {
				pw = v
			}
			if pw > innerW {
				pw = innerW
			}
			if pw < 0 {
				pw = 0
			}
			panels = append(panels, drawerPanel{side: side, b: p, w: pw})
		}
		dw.SetPanelWidth(side, pw)
	}
	dw.MarkMeasured()
	progress := dw.EffectiveProgress()
	contentX, contentW := innerX, innerW
	if dw.IsResize() {
		side := dw.ActiveSide()
		for _, p := range panels {
			if p.side == side && p.w > 0 {
				visible := minf(maxf(progress, 0), 1) * p.w
				contentW = maxf(innerW-visible, 0)
				if dw.PanelOnLeft(side) {
					contentX = innerX + visible
				}
				break
			}
		}
	}
	for _, k := range kids {
		if dw.SideOf(k) != "" {
			continue
		}
		mw, mh := e.natural(k, contentW, innerH)
		cw, ch := mw, mh
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		if k.Width() < 0 {
			cw = contentW
		}
		if k.Height() < 0 {
			ch = innerH
		}
		a, b2 := k.AlignSelf(), k.AlignSelf()
		if a == "" {
			a, b2 = cross, main
		}
		me := k.MarginEdges()
		r := tree.Rect{
			X: contentX + crossAlign(a, contentW, cw) + me.Left,
			Y: innerY + crossAlign(b2, innerH, ch) + me.Top,
			W: cw, H: ch,
		}
		k.SetBounds(r)
		e.children(k, cw, ch)
	}
	for _, p := range panels {
		x := innerX
		if !dw.PanelOnLeft(p.side) {
			x = innerX + innerW - p.w
		}
		p.b.SetBounds(tree.Rect{X: x, Y: innerY, W: p.w, H: innerH})
		e.children(p.b, p.w, innerH)
	}
}

// splitChildren lays a split view's two panes and the divider between them. A
// child fills its pane, so a scrolled list or a canvas sits exactly in it.
func (e *Engine) splitChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h float64) {
	sv, ok := b.Node().(*tree.SplitView)
	if !ok {
		e.linear(b, kids, w, h, 0, false, 0)
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	inner := tree.Rect{
		X: pe.Left + be.Left,
		Y: pe.Top + be.Top,
		W: maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0),
		H: maxf(h-pe.Top-pe.Bottom-be.Top-be.Bottom, 0),
	}
	sv.SetRTL(e.rtl)
	start, _, end := sv.Panes(inner)
	for i, k := range kids {
		pane := start
		if i == 1 {
			pane = end
		} else if i > 1 {
			k.SetBounds(tree.Rect{})
			continue
		}
		if pane.W <= 0 || pane.H <= 0 {
			k.SetBounds(tree.Rect{})
			continue
		}
		k.SetBounds(pane)
		e.children(k, pane.W, pane.H)
	}
}

// mapChildren places a map's overlays: a Geom or Path covers the map so its
// painter can project anywhere, while a Point keeps the size of its children
// and is moved to its coordinate at paint time.
func (e *Engine) mapChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h float64) {
	for _, k := range kids {
		if k.Node().Kind() == "Geom" || k.Node().Kind() == "Path" {
			k.SetBounds(tree.Rect{W: w, H: h})
			e.children(k, w, h)
			continue
		}
		cw, ch := e.natural(k, w, h)
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		k.SetBounds(tree.Rect{W: cw, H: ch})
		e.children(k, cw, ch)
	}
}

// wrap flows children left to right and starts a new run when the next child
// would cross the right edge. spacing separates children in a run and runs from
// each other; align places shorter children inside their run.
func (e *Engine) wrap(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX, offsetY float64) {
	c := containerOf(b)
	spacing := c.Spacing.Get()
	align := e.containerCrossAlign(b)
	mainAlign := e.containerMainAlign(b)

	type item struct {
		k        *tree.NodeBase
		x, w, h  float64
		fw, fh   float64
		run, idx int
	}
	// Most Wrap containers hold a handful of children. Keeping the working
	// slices on the stack until they outgrow the inline capacity avoids one
	// heap allocation per wrap per frame.
	const inline = 16
	var itemBuf [inline]item
	items := itemBuf[:0]
	var runBuf, runWBuf [inline]float64
	var runNBuf [inline]int
	runs, runW, runN := runBuf[:0], runWBuf[:0], runNBuf[:0]
	x := 0.0
	for _, k := range kids {
		mw, mh := e.natural(k, availW, availH)
		if v := k.Width(); v >= 0 {
			mw = v
		}
		if v := k.Height(); v >= 0 {
			mh = v
		}
		if mw > availW {
			mw = availW
		}
		fw, fh := mw, mh
		space := k.LayoutSpace()
		mw *= space
		mh *= space
		if x > 0 && x+mw > availW {
			x = 0
		}
		if x == 0 {
			runs = append(runs, 0)
			runW = append(runW, 0)
			runN = append(runN, 0)
		}
		run := len(runs) - 1
		if mh > runs[run] {
			runs[run] = mh
		}
		runW[run] = x + mw
		items = append(items, item{k: k, x: x, w: mw, h: mh, fw: fw, fh: fh, run: run, idx: runN[run]})
		runN[run]++
		x += mw + spacing*space
	}

	y, run := offsetY, 0
	for _, it := range items {
		for run < it.run {
			y += runs[run] + spacing
			run++
		}
		a := it.k.AlignSelf()
		if a == "" {
			a = align
		}
		h := it.h
		if a == "stretch" && it.k.Height() < 0 {
			h = runs[it.run]
		}
		// A run is usually narrower than the row, so mainAxisAlign can centre
		// it or spread it out, the same set a Row offers.
		lead, extra := distribute(mainAlign, availW-runW[it.run], runN[it.run])
		me := it.k.MarginEdges()
		yy := y + crossAlign(a, runs[it.run], h)
		xx := offsetX + lead + it.x + float64(it.idx)*extra + me.Left
		if e.rtl {
			xx = offsetX + availW - (xx - offsetX) - it.w
		}
		// The cell content keeps its full size; only the exposed box shrinks.
		it.k.SetBounds(tree.Rect{X: xx, Y: yy + me.Top, W: it.fw, H: it.fh})
		e.children(it.k, it.fw, it.fh)
		it.k.SetBounds(tree.Rect{X: xx, Y: yy + me.Top, W: it.w, H: h})
	}
}

// grid places children in equal-width columns; each row is as tall as its
// tallest child. A container child fills the cell, a sized one is aligned in it.
func (e *Engine) grid(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX, offsetY float64) {
	if gridVariant(b) == "masonry" {
		e.masonry(b, kids, availW, offsetX, offsetY)
		return
	}
	c := containerOf(b)
	cols := gridColumns(b)
	spacing := c.Spacing.Get()
	align := e.containerCrossAlign(b)
	mainAlign := e.containerMainAlign(b)
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	slots, rowH := e.gridSlots(kids, availW, availH, cols, spacing)
	var gridH float64
	for _, h := range rowH {
		gridH += h + spacing
	}
	if len(rowH) > 0 {
		gridH -= spacing
	}
	lead, extra := distribute(mainAlign, availH-gridH, len(rowH))
	rowTop := make([]float64, len(rowH))
	y := offsetY + lead
	for r, h := range rowH {
		rowTop[r] = y
		y += h + spacing + extra
	}
	for i, k := range kids {
		s := slots[i]
		a := k.AlignSelf()
		if a == "" {
			a = align
		}
		h := s.height
		if a == "stretch" && k.Height() < 0 {
			if s.rowSpan == 1 {
				h = rowH[s.row]
			} else {
				h = 0
				for r := s.row; r < s.row+s.rowSpan; r++ {
					h += rowH[r]
				}
				h += float64(s.rowSpan-1) * (spacing + extra)
			}
		}
		if e.rtl {
			switch a {
			case "start":
				a = "end"
			case "end":
				a = "start"
			}
		}
		me := k.MarginEdges()
		spanW := float64(s.colSpan)*cellW + float64(s.colSpan-1)*spacing
		x := offsetX + float64(s.col)*(cellW+spacing) + crossAlign(a, spanW, s.width)
		if e.rtl {
			x = offsetX + availW - (x - offsetX) - s.width
		}
		k.SetBounds(tree.Rect{X: x + me.Left, Y: rowTop[s.row] + me.Top, W: s.width, H: h})
		e.children(k, s.width, h)
	}
}

// gridSlot is where one Grid child lands, including its span.
type gridSlot struct {
	row, col, rowSpan, colSpan int
	width, height              float64
}

// gridSlots places children in row-major order, skipping cells occupied by
// earlier spans, and returns the row heights needed for the result. A child
// spanning rows taller than the rows it covers grows its last row.
func (e *Engine) gridSlots(kids []*tree.NodeBase, availW, availH float64, cols int, spacing float64) ([]gridSlot, []float64) {
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	// A bitset avoids the per-cell map entries and growth allocations of a
	// map[[2]int]bool for the common small grids; large grids grow a slice.
	var occSmall [16]uint64
	occ := occSmall[:]
	ensureOcc := func(cell int) {
		need := cell/64 + 1
		for len(occ) < need {
			occ = append(occ, 0)
		}
	}
	isOcc := func(r, c int) bool {
		cell := r*cols + c
		if cell/64 >= len(occ) {
			return false
		}
		return occ[cell/64]&(uint64(1)<<uint(cell%64)) != 0
	}
	setOcc := func(r, c int) {
		cell := r*cols + c
		ensureOcc(cell)
		occ[cell/64] |= uint64(1) << uint(cell%64)
	}
	free := func(r, c, rs, cs int) bool {
		for rr := r; rr < r+rs; rr++ {
			for cc := c; cc < c+cs; cc++ {
				if isOcc(rr, cc) {
					return false
				}
			}
		}
		return true
	}
	slots := make([]gridSlot, len(kids))
	row, col := 0, 0
	maxRow := 0
	for i, k := range kids {
		cs := k.ColSpan()
		if cs > cols {
			cs = cols
		}
		rs := k.RowSpan()
		for {
			if col+cs > cols {
				row++
				col = 0
				continue
			}
			if free(row, col, rs, cs) {
				break
			}
			col++
		}
		for rr := row; rr < row+rs; rr++ {
			for cc := col; cc < col+cs; cc++ {
				setOcc(rr, cc)
			}
		}
		if end := row + rs; end > maxRow {
			maxRow = end
		}
		spanW := float64(cs)*cellW + float64(cs-1)*spacing
		mw := spanW
		if v := k.Width(); v >= 0 {
			mw = minf(v, spanW)
		}
		_, mh := e.natural(k, spanW, availH)
		if v := k.Height(); v >= 0 {
			mh = v
		}
		slots[i] = gridSlot{row: row, col: col, rowSpan: rs, colSpan: cs, width: mw, height: mh}
		col += cs
		if col >= cols {
			row++
			col = 0
		}
	}
	rowH := make([]float64, maxRow)
	for _, s := range slots {
		if s.rowSpan == 1 && s.height > rowH[s.row] {
			rowH[s.row] = s.height
		}
	}
	for _, s := range slots {
		if s.rowSpan <= 1 {
			continue
		}
		sum := float64(s.rowSpan-1) * spacing
		for r := s.row; r < s.row+s.rowSpan; r++ {
			sum += rowH[r]
		}
		if s.height > sum {
			rowH[s.row+s.rowSpan-1] += s.height - sum
		}
	}
	return slots, rowH
}

// gridColumns reads the column count, defaulting to one for a bad value.
// aspectRatio is the ratio an AspectRatio node asks for; anything else, or a
// ratio the design left at zero, reads as 1.
func aspectRatio(b *tree.NodeBase) float64 {
	if a, ok := b.Node().(*tree.AspectRatio); ok {
		if r := a.Ratio.Get(); r > 0 {
			return r
		}
	}
	return 1
}

// aspectNatural is the intrinsic size of an AspectRatio: the declared axis wins,
// and the other follows the ratio. With neither declared, the parent's width
// decides; a width-unbounded context falls back to the height.
func (e *Engine) aspectNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	r := aspectRatio(k)
	w, h := k.Width(), k.Height()
	switch {
	case w >= 0 && h < 0:
		h = w / r
	case h >= 0 && w < 0:
		w = h * r
	case w < 0 && h < 0:
		if availW > 0 {
			w, h = availW, availW/r
		} else if availH > 0 {
			w, h = availH*r, availH
		}
	}
	return clampSize(w, minSize(k, true), maxSize(k, true)),
		clampSize(h, minSize(k, false), maxSize(k, false))
}

// gridVariant reads a Grid's layout style: "normal" unless the design asks for
// masonry.
func gridVariant(b *tree.NodeBase) string {
	g, ok := b.Node().(*tree.Grid)
	if !ok || g.Variant.Get() == "" {
		return "normal"
	}
	return g.Variant.Get()
}

func gridColumns(b *tree.NodeBase) int {
	g, ok := b.Node().(*tree.Grid)
	if !ok {
		return 1
	}
	if n := int(g.Columns.Get()); n > 0 {
		return n
	}
	return 1
}

// wrapHeight is the height of a wrapped run of children at the given width.
func (e *Engine) wrapHeight(kids []*tree.NodeBase, availW, spacing float64) float64 {
	x, total, run := 0.0, 0.0, 0.0
	for _, k := range kids {
		mw, mh := e.natural(k, availW, 0)
		if v := k.Width(); v >= 0 {
			mw = v
		}
		if v := k.Height(); v >= 0 {
			mh = v
		}
		mw = minf(mw, availW)
		if x > 0 && x+mw > availW {
			total += run + spacing
			x, run = 0, 0
		}
		run = maxf(run, mh)
		x += mw + spacing
	}
	if len(kids) > 0 {
		total += run
	}
	return total
}

// masonry places each child in the shortest column top to bottom, so boxes of
// mixed heights pack without the ragged rows a normal grid forces. A child keeps
// its natural height at the column width; the columns share the width and the
// gap between them.
func (e *Engine) masonry(b *tree.NodeBase, kids []*tree.NodeBase, availW, offsetX, offsetY float64) {
	c := containerOf(b)
	cols := gridColumns(b)
	spacing := c.Spacing.Get()
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	colH := make([]float64, cols)
	for _, k := range kids {
		col := 0
		for i := 1; i < cols; i++ {
			if colH[i] < colH[col] {
				col = i
			}
		}
		w := cellW
		if v := k.Width(); v >= 0 {
			w = minf(v, cellW)
		}
		_, h := e.natural(k, w, 0)
		if v := k.Height(); v >= 0 {
			h = v
		}
		me := k.MarginEdges()
		x := offsetX + float64(col)*(cellW+spacing)
		if e.rtl {
			x = offsetX + availW - (x - offsetX) - w
		}
		y := offsetY + colH[col]
		k.SetBounds(tree.Rect{X: x + me.Left, Y: y + me.Top, W: w, H: h})
		e.children(k, w, h)
		colH[col] += h + me.Top + me.Bottom + spacing
	}
}

// masonryHeight is the tallest column, which is the height a masonry grid needs
// at the given width.
func (e *Engine) masonryHeight(kids []*tree.NodeBase, availW float64, cols int, spacing float64) float64 {
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	colH := make([]float64, cols)
	for _, k := range kids {
		col := 0
		for i := 1; i < cols; i++ {
			if colH[i] < colH[col] {
				col = i
			}
		}
		w := cellW
		if v := k.Width(); v >= 0 {
			w = minf(v, cellW)
		}
		_, h := e.natural(k, w, 0)
		if v := k.Height(); v >= 0 {
			h = v
		}
		me := k.MarginEdges()
		colH[col] += h + me.Top + me.Bottom + spacing
	}
	tallest := 0.0
	for _, h := range colH {
		tallest = maxf(tallest, h-spacing)
	}
	return maxf(tallest, 0)
}

// gridHeight is the total height of the grid rows at the given width.
func (e *Engine) gridHeight(kids []*tree.NodeBase, availW float64, cols int, spacing float64) float64 {
	_, rowH := e.gridSlots(kids, availW, 0, cols, spacing)
	total := 0.0
	for i, h := range rowH {
		if i > 0 {
			total += spacing
		}
		total += h
	}
	return total
}

// gridNaturalWidth is the sum of the widest child in each column.
func (e *Engine) gridNaturalWidth(kids []*tree.NodeBase, availW float64, cols int, spacing float64) float64 {
	colW := make([]float64, cols)
	col := 0
	for _, k := range kids {
		w, _ := e.natural(k, availW, 0)
		if v := k.Width(); v >= 0 {
			w = v
		}
		cs := k.ColSpan()
		if cs > cols {
			cs = cols
		}
		share := maxf((w-spacing*float64(cs-1))/float64(cs), 0)
		for j := 0; j < cs && col+j < cols; j++ {
			colW[col+j] = maxf(colW[col+j], share)
		}
		col += cs
		if col >= cols {
			col = 0
		}
	}
	total := spacing * float64(cols-1)
	for _, w := range colW {
		total += w
	}
	return total
}

// centeredChildren places every child at its own size in the middle of the box,
// which is what a progress ring's icon or label wants.
func (e *Engine) centeredChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	for _, k := range kids {
		mw, mh := e.natural(k, w, h)
		if v := k.Width(); v >= 0 {
			mw = v
		}
		if v := k.Height(); v >= 0 {
			mh = v
		}
		x := insetL + (w-mw)/2
		y := insetT + (h-mh)/2
		k.SetBounds(tree.Rect{X: x, Y: y, W: mw, H: mh})
		e.children(k, mw, mh)
	}
}

// equalRow gives each child an equal share of the row, which is what
// navigation bars and tab bars do.
func (e *Engine) equalRow(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX, offsetY float64) {
	n := float64(len(kids))
	if n == 0 {
		return
	}
	w := availW / n
	start := offsetX
	for _, k := range kids {
		k.ResolveSize(availW, availH)
		if v := k.Width(); v >= 0 {
			w = v
		}
		h := availH
		if v := k.Height(); v >= 0 {
			h = v
		}
		x := offsetX
		if e.rtl {
			x = start + availW - (x - start) - w
		}
		k.SetBounds(tree.Rect{X: x, Y: offsetY, W: w, H: h})
		e.children(k, w, h)
		offsetX += w
	}
}

// stackChildren overlays every visible child, defaulting each to fill the
// parent. Window uses it so a dialog can cover the content.
func (e *Engine) stackChildren(b *tree.NodeBase, w, h, insetL, insetT, insetR, insetB float64) {
	// An overlay has no flow direction of its own, so it borrows the Column
	// convention: the main axis runs down, the cross axis across.
	cross, main := "start", "start"
	if c, ok := containerKind(b); ok {
		cross, main = c.CrossAlign.Get(), c.MainAlign.Get()
	}
	if e.rtl {
		switch cross {
		case "start":
			cross = "end"
		case "end":
			cross = "start"
		}
	}
	for _, k := range b.Kids() {
		if !k.TakesSpace() {
			continue
		}
		innerW, innerH := maxf(w-insetL-insetR, 0), maxf(h-insetT-insetB, 0)
		if k.Node().Kind() == "Positioned" {
			r := e.positionedFrame(k, innerW, innerH, insetL, insetT, cross, main)
			k.SetBounds(r)
			e.children(k, r.W, r.H)
			continue
		}
		mw, mh := e.natural(k, innerW, innerH)
		cw, ch := mw, mh
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		// Stack and Window overlay: an undeclared child fills the area, which
		// is what a background or a dialog expects.
		if k.Width() < 0 {
			cw = innerW
		}
		if k.Height() < 0 {
			ch = innerH
		}
		a, b2 := k.AlignSelf(), k.AlignSelf()
		if a == "" {
			a, b2 = cross, main
		}
		me := k.MarginEdges()
		r := tree.Rect{
			X: insetL + crossAlign(a, innerW, cw) + me.Left,
			Y: insetT + crossAlign(b2, innerH, ch) + me.Top,
			W: cw,
			H: ch,
		}
		k.SetBounds(r)
		e.children(k, cw, ch)
	}
}

// positionedFrame places a Positioned child in a Stack content box. A negative
// offset is auto: the declared or intrinsic size is used and the Stack's align
// decides where the box sits. left+right (or top+bottom) without a declared
// size stretches the box between the two edges.
func (e *Engine) positionedFrame(k *tree.NodeBase, availW, availH, offsetX, offsetY float64, cross, main string) tree.Rect {
	p, ok := k.Node().(*tree.Positioned)
	if !ok {
		return tree.Rect{X: offsetX, Y: offsetY, W: availW, H: availH}
	}
	w, h := e.natural(k, availW, availH)
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	left, top, right, bottom := p.Left.Get(), p.Top.Get(), p.Right.Get(), p.Bottom.Get()
	hasLeft, hasTop := p.Left.Written(), p.Top.Written()
	hasRight, hasBottom := p.Right.Written(), p.Bottom.Written()

	x := 0.0
	switch {
	case hasLeft && hasRight && k.Width() < 0:
		w = maxf(availW-left-right, 0)
		x = left
	case hasLeft:
		x = left
	case hasRight:
		x = availW - right - w
	default:
		if cross == "stretch" && k.Width() < 0 {
			w = availW
		} else {
			x = crossAlign(cross, availW, w)
		}
	}

	y := 0.0
	switch {
	case hasTop && hasBottom && k.Height() < 0:
		h = maxf(availH-top-bottom, 0)
		y = top
	case hasTop:
		y = top
	case hasBottom:
		y = availH - bottom - h
	default:
		if main == "stretch" && k.Height() < 0 {
			h = availH
		} else {
			y = crossAlign(main, availH, h)
		}
	}

	// A translate is the enter/exit animation offset, applied after anchoring.
	if v := p.TranslateX.Get(); v != 0 {
		x += v
	}
	if v := p.TranslateY.Get(); v != 0 {
		y += v
	}

	// Margin shrinks the box and shifts it inward, like everywhere else.
	me := k.MarginEdges()
	return tree.Rect{
		X: offsetX + x + me.Left,
		Y: offsetY + y + me.Top,
		W: maxf(w-me.Left-me.Right, 0),
		H: maxf(h-me.Top-me.Bottom, 0),
	}
}

// positionedExtent is how much room a Positioned child takes from its Stack's
// auto size: the anchored edges plus its own size.
func (e *Engine) positionedExtent(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	p, ok := k.Node().(*tree.Positioned)
	if !ok {
		return e.natural(k, availW, availH)
	}
	w, h := e.natural(k, availW, availH)
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	left, top, right, bottom := p.Left.Get(), p.Top.Get(), p.Right.Get(), p.Bottom.Get()
	switch {
	case p.Left.Written() && p.Right.Written() && k.Width() < 0:
		w = left + right
	case p.Left.Written():
		w += left
	case p.Right.Written():
		w += right
	}
	switch {
	case p.Top.Written() && p.Bottom.Written() && k.Height() < 0:
		h = top + bottom
	case p.Top.Written():
		h += top
	case p.Bottom.Written():
		h += bottom
	}
	me := k.MarginEdges()
	return w + me.Left + me.Right, h + me.Top + me.Bottom
}

// natural returns the intrinsic size of a node, memoized for the current pass.
//
// A leaf is cheap to measure and most trees are wide rather than deep, so only a
// subtree is worth a map slot: the lookup on a flat row of 10k children would
// cost more than the answers it saves.
func (e *Engine) natural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	if len(k.Kids()) == 0 {
		return e.naturalSize(k, availW, availH)
	}
	key := naturalKey{node: k, availW: availW, availH: availH}
	if got, ok := e.memo[key]; ok {
		return got.w, got.h
	}
	w, h := e.naturalSize(k, availW, availH)
	if e.memo == nil {
		e.memo = make(map[naturalKey]naturalSize, 64)
	}
	e.memo[key] = naturalSize{w, h}
	return w, h
}

// naturalSize is natural without the cache. It only reads properties, padding,
// margins and children's intrinsic sizes, never bounds, so a cached answer stays
// valid for the rest of the pass.
func (e *Engine) naturalSize(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	k.ResolveSize(availW, availH)
	if m, ok := k.Node().(*tree.Mermaid); ok {
		w, h := m.IntrinsicW, m.IntrinsicH
		if w <= 0 || h <= 0 {
			// Before the first render (headless layout or an empty source) a
			// 16:9 placeholder keeps the box measurable.
			w, h = 320, 180
		}
		dw, dh := k.Width(), k.Height()
		switch {
		case dw >= 0 && dh >= 0:
			w, h = dw, dh
		case dw >= 0:
			h = dw * h / w
			w = dw
		case dh >= 0:
			w = dh * w / h
			h = dh
		case availW > 0 && w > availW:
			// Without a declared size, a diagram wider than its column shrinks
			// to fit and its height follows.
			h = availW * h / w
			w = availW
		}
		return w, h
	}
	if r, ok := k.Node().(*tree.Router); ok {
		r.Sync()
	}
	if k.Node().Kind() == "FABMenu" {
		return e.fabMenuNatural(k, availW, availH)
	}
	if k.Node().Kind() == "Table" {
		return e.tableNatural(k, availW, availH)
	}
	if _, ok := k.Node().(*tree.TreeTable); ok {
		return e.treeTableNatural(k, availW, availH)
	}
	if k.Node().Kind() == "AspectRatio" {
		return e.aspectNatural(k, availW, availH)
	}
	if ti, ok := k.Node().(*tree.TreeItem); ok {
		return e.treeItemNatural(k, ti, availW)
	}
	if _, ok := k.Node().(*tree.Stepper); ok {
		return e.stepperNatural(k, availW, availH)
	}
	if tl, ok := k.Node().(*tree.TransferList); ok {
		return e.transferListNatural(k, tl, availW)
	}
	if _, ok := k.Node().(*tree.QRCode); ok {
		return e.qrCodeNatural(k)
	}
	if _, ok := k.Node().(*tree.Barcode); ok {
		return e.barcodeNatural(k)
	}
	if _, ok := k.Node().(*tree.Timeline); ok {
		return e.timelineNatural(k, availW)
	}
	if it, ok := k.Node().(*tree.TimelineItem); ok {
		pe, be := k.PaddingEdges(), k.BorderEdges()
		w, h := 200.0, it.BoxHeight()
		if v := k.Width(); v >= 0 {
			w = v
		}
		if v := k.Height(); v >= 0 {
			h = v
		}
		return w + pe.Left + pe.Right + be.Left + be.Right,
			h + pe.Top + pe.Bottom + be.Top + be.Bottom
	}
	if st, ok := k.Node().(*tree.Step); ok {
		pe, be := k.PaddingEdges(), k.BorderEdges()
		w, h := 120.0, st.BoxHeight(false)
		if v := k.Width(); v >= 0 {
			w = v
		}
		if v := k.Height(); v >= 0 {
			h = v
		}
		return w + pe.Left + pe.Right + be.Left + be.Right,
			h + pe.Top + pe.Bottom + be.Top + be.Bottom
	}
	if dw, ok := k.Node().(*tree.DrawerWrapper); ok {
		return e.drawerNatural(k, dw, availW, availH)
	}
	if k.Node().Kind() == "Popover" {
		return e.popoverNatural(k, availW, availH)
	}
	if cm, ok := k.Node().(*tree.ContextMenu); ok {
		return e.contextMenuNatural(k, cm, availW, availH)
	}
	if otp, ok := k.Node().(*tree.OTPField); ok {
		w, h := otp.Natural()
		if v := k.Width(); v >= 0 {
			w = v
		}
		if v := k.Height(); v >= 0 {
			h = v
		}
		return w, h
	}
	if cv, ok := e.componentOf(k); ok {
		mt := e.metricsFor(k, cv)
		w, h := mt.W, mt.H
		if mt.FillW {
			w = availW
		}
		if mt.FillH {
			h = availH
		}
		// Components with children and no declared height hug their content.
		if h == 0 && len(k.Kids()) > 0 {
			if acc, ok := k.Node().(*tree.Accordion); ok {
				// The header is always there; the body reserves its share of the
				// animation, so the rows below move with the motion.
				body := e.contentHeight(k, availW, m3.Metrics{})
				h = mt.Top + mt.Bottom + body*acc.EffectiveProgress()
			} else {
				h = e.contentHeight(k, availW, mt)
			}
		}
		if w == 0 && len(k.Kids()) > 0 {
			w = e.contentWidth(k, availW, h, mt)
		}
		// The component's own metrics do not know the design's padding, so an
		// auto-sized box grows around its content, the way a padded Text does.
		pe, be := k.PaddingEdges(), k.BorderEdges()
		if !mt.FillW && k.Width() < 0 {
			w += pe.Left + pe.Right + be.Left + be.Right
		}
		if !mt.FillH && k.Height() < 0 {
			h += pe.Top + pe.Bottom + be.Top + be.Bottom
		}
		return w, h
	}
	switch n := k.Node().(type) {
	case *tree.Text:
		return e.textSize(n.Text.Get(), n, availW)
	case *tree.RichText:
		return e.richTextSize(n, availW)
	case *tree.SVG:
		// An SVG knows its own viewBox size, so width and height can be left out.
		return n.IntrinsicW, n.IntrinsicH
	}
	if k.Node().Kind() == "Window" {
		return availW, availH
	}
	return e.containerNatural(k, availW, availH)
}

// flowHorizontal reports containers whose children run left to right. A Flex
// asks its own direction, since that is a property rather than a kind.
func flowHorizontal(b *tree.NodeBase) bool {
	switch b.Node().Kind() {
	case "Row", "TitleBar", "ButtonGroup", "Toolbar", "Carousel", "Tabs", "NavigationBar", "Breadcrumb":
		return true
	case "Flex":
		return b.Node().(*tree.Flex).Direction.Get() != "column"
	}
	return false
}

// contentHeight is the intrinsic height: the sum for a column, the tallest
// child for a row.
func (e *Engine) contentHeight(k *tree.NodeBase, availW float64, mt m3.Metrics) float64 {
	spacing := e.containerSpacing(k)
	total := mt.Top + mt.Bottom
	horizontal := flowHorizontal(k)
	first, prev := true, 1.0
	for _, c := range visibleChildren(k) {
		_, h := e.natural(c, availW-mt.Left-mt.Right, 0)
		if v := c.Height(); v >= 0 {
			h = v
		}
		me := c.MarginEdges()
		if horizontal {
			total = maxf(total, h+mt.Top+mt.Bottom+me.Top+me.Bottom)
			continue
		}
		space := c.LayoutSpace()
		if !first {
			total += spacing * prev
		}
		// An enter/exit space animation shrinks the room the row reserves, and
		// a hugging parent must follow it or the content behind it jumps when
		// the animation ends.
		total += h*space + me.Top + me.Bottom
		prev, first = space, false
	}
	return total
}

// contentWidth is the intrinsic width: the widest child for a column, the sum
// for a row.
func (e *Engine) contentWidth(k *tree.NodeBase, availW, h float64, mt m3.Metrics) float64 {
	spacing := e.containerSpacing(k)
	total := mt.Left + mt.Right
	horizontal := flowHorizontal(k)
	first, prev := true, 1.0
	for _, c := range visibleChildren(k) {
		w, _ := e.natural(c, availW-mt.Left-mt.Right, h)
		if v := c.Width(); v >= 0 {
			w = v
		}
		// Placement lays a child out inside its margins, so the intrinsic width
		// must include them or the last child of a row hangs past its parent.
		me := c.MarginEdges()
		if !horizontal {
			total = maxf(total, w+mt.Left+mt.Right+me.Left+me.Right)
			continue
		}
		space := c.LayoutSpace()
		if !first {
			total += spacing * prev
		}
		total += w*space + me.Left + me.Right
		prev, first = space, false
	}
	return total
}

// containerCrossAlign reads a flow container's cross-axis alignment. A component
// keeps it in its own cell, so reading only the plain Container would always say
// "start".
func (e *Engine) containerCrossAlign(k *tree.NodeBase) string {
	if c, ok := e.componentOf(k); ok && c.CrossAlign != "" {
		return c.CrossAlign
	}
	return containerOf(k).CrossAlign.Get()
}

// containerMainAlign reads the main-axis alignment, which places the whole run
// along the container's own direction.
func (e *Engine) containerMainAlign(k *tree.NodeBase) string {
	if c, ok := e.componentOf(k); ok && c.MainAlign != "" {
		return c.MainAlign
	}
	return containerOf(k).MainAlign.Get()
}

// containerSpacing reads spacing from a component or a Container.
func (e *Engine) containerSpacing(k *tree.NodeBase) float64 {
	if c, ok := e.componentOf(k); ok {
		return c.Spacing
	}
	return containerOf(k).Spacing.Get()
}

// textSize measures a Text node, honouring fontSize, role and wrap. availW is
// the space the parent offers, which is the wrap column when the node declares
// no width of its own.
func (e *Engine) textSize(s string, t *tree.Text, availW float64) (float64, float64) {
	st := m3.RoleStyle(t.Role.Get())
	size := t.FontSize.Get()
	lineHeight := 0.0
	if size <= 0 {
		// Role-based size: the metrics helper knows the type scale.
		size, lineHeight = st.Size, st.LineHeight
	}
	// The role's weight is the base even when fontSize overrides the size, and
	// both layout and paint resolve fontWeight through WeightFor.
	weight := t.WeightFor(st.Weight)
	if lineHeight <= 0 {
		lineHeight = size * 1.2
	}
	family := t.FontFamily()
	// A Text's padding and border are part of its box; the glyphs live inside,
	// so the wrap column is the box minus those insets.
	padX, padY := textInsets(t)
	maxLines := int(t.MaxLines.Get())
	if maxLines < 0 {
		maxLines = 0
	}
	if t.Truncate.Get() {
		// One line, cut to the box: the glyphs beyond it are never drawn, so the
		// reserved size stops at the edge.
		w, _ := e.measureFamily(s, size, weight, family)
		boxW := textLimit(t, availW)
		inner := boxW - padX
		if inner > 0 {
			if w > inner {
				w = inner
			}
			if t.Width() >= 0 {
				w = boxW
			} else {
				w += padX
			}
		}
		return w, lineHeight + padY
	}
	if !t.Wrap.Get() && maxLines == 0 {
		w, _ := e.measureFamily(s, size, weight, family)
		return w + padX, lineHeight + padY
	}
	limit := textLimit(t, availW)
	inner := limit - padX
	if limit <= 0 || inner <= 0 {
		// No column yet: reserve one line at the line height paint will draw
		// with, not the measurer's ascent+descent, which is a few pixels less and
		// left a wrapped card short by that much per line.
		w, _ := e.measureFamily(s, size, weight, family)
		return w + padX, lineHeight + padY
	}
	// Layout and paint must break in the same places or the reserved height is
	// wrong, so both use the shared greedy wrap with the same advances.
	key := wrapKey{s: s, width: inner, size: size, weight: weight, family: family}
	n, ok := e.wraps[key]
	if !ok {
		n = len(text.WrapRanges(s, inner, func(run string) float64 {
			w, _ := e.measureFamily(run, size, weight, key.family)
			return w
		}))
		if e.wraps == nil || len(e.wraps) >= maxWrapCounts {
			e.wraps = make(map[wrapKey]int, maxWrapCounts)
		}
		e.wraps[key] = n
	}
	if maxLines > 0 && n > maxLines {
		n = maxLines
	}
	return limit, float64(n)*lineHeight + padY
}

// textInsets is the horizontal and vertical room a Text's padding and border
// take from its box.
func textInsets(t *tree.Text) (x, y float64) {
	pe, be := t.PaddingEdges(), t.BorderEdges()
	return pe.Left + pe.Right + be.Left + be.Right, pe.Top + pe.Bottom + be.Top + be.Bottom
}

// textLimit is the column a wrapped or truncated Text measures against: its own
// width when the design pins one, the space the parent offers otherwise.
func textLimit(t *tree.Text, availW float64) float64 {
	if v := t.Width(); v >= 0 {
		return v
	}
	return availW
}

// measureFamily measures one run in a design's font family, falling back to the
// measured face when the app registered none or the measurer cannot ask.
func (e *Engine) measureFamily(s string, size float64, weight int, family string) (float64, float64) {
	if family != "" {
		if fm, ok := e.Measurer.(FamilyMeasurer); ok {
			return fm.MeasureFamily(s, size, weight, family)
		}
	}
	return e.Measurer.MeasureWeight(s, size, weight)
}

// containerOf returns the Container embedded in a Column/Row/Stack, or an empty
// one so callers never need a nil check.
func containerOf(b *tree.NodeBase) *tree.Container {
	switch n := b.Node().(type) {
	case *tree.Column:
		return &n.Container
	case *tree.Row:
		return &n.Container
	case *tree.Flex:
		return &n.Container
	case *tree.TitleBar:
		return &n.Container
	case *tree.Stack:
		return &n.Container
	case *tree.Wrap:
		return &n.Container
	case *tree.Grid:
		return &n.Container
	case *tree.AspectRatio:
		return &n.Container
	case *tree.GestureDetector:
		return &n.Container
	case *tree.Dismissible:
		return &n.Container
	case *tree.Form:
		return &n.Container
	case *tree.RefreshIndicator:
		return &n.Container
	case *tree.Hero:
		return &n.Container
	case *tree.TreeView:
		return &n.Container
	case *tree.ContextMenu:
		return &n.Container
	}
	// A node that is not a container has no spacing or alignment of its own.
	// Its zero value answers both questions; sharing one avoids an allocation
	// per call, which happens for every component in the tree.
	return &zeroContainer
}

// zeroContainer is the read-only answer for nodes without a Container. Nothing
// ever writes through it.
var zeroContainer tree.Container

// containerKind reports whether the node has a Container with alignment.
func containerKind(b *tree.NodeBase) (*tree.Container, bool) {
	switch n := b.Node().(type) {
	case *tree.Column:
		return &n.Container, true
	case *tree.Row:
		return &n.Container, true
	case *tree.Flex:
		return &n.Container, true
	case *tree.TitleBar:
		return &n.Container, true
	case *tree.Stack:
		return &n.Container, true
	case *tree.Wrap:
		return &n.Container, true
	case *tree.Grid:
		return &n.Container, true
	case *tree.AspectRatio:
		return &n.Container, true
	case *tree.GestureDetector:
		return &n.Container, true
	case *tree.Dismissible:
		return &n.Container, true
	case *tree.Form:
		return &n.Container, true
	case *tree.RefreshIndicator:
		return &n.Container, true
	case *tree.Hero:
		return &n.Container, true
	}
	return nil, false
}

// componentOf fills the engine's scratch view with the Material component state
// behind a node and returns it. The result is only valid until the next call and
// must not be held across one: it exists so a layout pass does not allocate a
// view per component per pass, which was most of its garbage.
func (e *Engine) componentOf(b *tree.NodeBase) (*m3.ComponentView, bool) {
	type m3er interface{ M3() *tree.Component }
	m, ok := b.Node().(m3er)
	if !ok {
		return nil, false
	}
	c := m.M3()
	cv := &e.view
	*cv = m3.ComponentView{
		Label:       c.Label.Get(),
		Supporting:  c.Supporting.Get(),
		Action:      c.Action.Get(),
		Text:        c.Text.Get(),
		Placeholder: c.Placeholder.Get(),
		Icon:        c.Icon.Get(),
		Trailing:    c.Trailing.Get(),
		Variant:     c.Variant.Get(),
		Thickness:   c.Thickness.Get(),
		Disabled:    c.Disabled.Get(),
		Checked:     c.Checked.Get(),
		Selected:    c.Selected.Get(),
		Expanded:    c.Expanded.Get(),
		Value:       c.Value.Get(),
		Min:         c.Min.Get(),
		Max:         c.Max.Get(),
		Step:        c.Step.Get(),
		Spacing:     c.Spacing.Get(),
		CrossAlign:  c.CrossAlign.Get(),
		MainAlign:   c.MainAlign.Get(),
	}
	if s, ok := b.Node().(*tree.Slider); ok {
		cv.Orientation = s.Orientation.Get()
	}
	if pg, ok := b.Node().(*tree.Pagination); ok {
		cv.Page = pg.Page.Get()
		cv.Pages = pg.Pages.Get()
	}
	if rt, ok := b.Node().(*tree.Rating); ok {
		cv.Stars = rt.Stars.Get()
	}
	if btn, ok := b.Node().(*tree.Button); ok && btn.LabelText != nil {
		lt := btn.LabelText
		cv.LabelRole = lt.Role.Get()
		cv.LabelFontSize = lt.FontSize.Get()
		cv.LabelWeight = lt.Weight.Get()
		cv.LeadingIconSize = btn.LeadingIconSize.Get()
		cv.TrailingIconSize = btn.TrailingIconSize.Get()
		cv.Gap = btn.Gap.Get()
		cv.LeadingSlot = btn.LeadingNode != nil
		cv.TrailingSlot = btn.TrailingNode != nil
	}
	if sw, ok := b.Node().(*tree.Switch); ok && sw.LabelText != nil {
		lt := sw.LabelText
		cv.LabelRole = lt.Role.Get()
		cv.LabelFontSize = lt.FontSize.Get()
		cv.LabelWeight = lt.Weight.Get()
	}
	return cv, true
}

// metricsFor returns a component's M3 metrics, once per pass.
func (e *Engine) metricsFor(k *tree.NodeBase, cv *m3.ComponentView) m3.Metrics {
	if mt, ok := e.metrics[k]; ok {
		return mt
	}
	family := k.FontFamily()
	mt := m3.MetricsFor(k.Node().Kind(), cv, func(s string, size float64, weight int) (float64, float64) {
		return e.measureFamily(s, size, weight, family)
	})
	if e.metrics == nil {
		e.metrics = make(map[*tree.NodeBase]m3.Metrics, 32)
	}
	e.metrics[k] = mt
	return mt
}

// A FAB menu is a 56dp FAB with its actions stacked above it, 16dp apart.
const (
	fabSize = 56.0
	fabGap  = 16.0
)

// fabMenuNatural is the size of a FAB menu: the FAB alone while closed, and the
// FAB plus every action while open.
func (e *Engine) fabMenuNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	cv, ok := e.componentOf(k)
	if !ok || !cv.Expanded {
		return fabSize, fabSize
	}
	w, h := fabSize, fabSize
	for _, kid := range visibleChildren(k) {
		kw, kh := e.natural(kid, availW, availH)
		if v := kid.Width(); v >= 0 {
			kw = v
		}
		if v := kid.Height(); v >= 0 {
			kh = v
		}
		w = maxf(w, kw)
		h += fabGap + kh
	}
	return w, h
}

// fabMenuChildren stacks the actions above the FAB, right-aligned, with the
// first declared action closest to the FAB. A closed menu gives its actions no
// bounds at all, so they neither draw nor take a click.
func (e *Engine) fabMenuChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h float64) {
	cv, ok := e.componentOf(b)
	if !ok || !cv.Expanded {
		for _, k := range kids {
			k.SetBounds(tree.Rect{})
			e.children(k, 0, 0)
		}
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	innerW := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	right := pe.Left + be.Left + innerW
	y := h - pe.Bottom - be.Bottom - fabSize
	for _, k := range kids {
		kw, kh := e.natural(k, innerW, y)
		if v := k.Width(); v >= 0 {
			kw = v
		}
		if v := k.Height(); v >= 0 {
			kh = v
		}
		y -= fabGap + kh
		k.SetBounds(tree.Rect{X: right - kw, Y: y, W: kw, H: kh})
		e.children(k, kw, kh)
	}
}

// popoverNatural is the anchor's own size: the panel floats over the page and
// takes no room in the flow, exactly like a tooltip's bubble.
func (e *Engine) popoverNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	p, ok := k.Node().(*tree.Popover)
	if !ok {
		return 0, 0
	}
	pe, be := k.PaddingEdges(), k.BorderEdges()
	innerW := maxf(availW-pe.Left-pe.Right-be.Left-be.Right, 0)
	innerH := maxf(availH-pe.Top-pe.Bottom-be.Top-be.Bottom, 0)
	spacing := e.containerSpacing(k)
	var sumW, maxH float64
	n := 0
	for _, c := range visibleChildren(k) {
		if p.Panel != nil && c == p.Panel.Base() {
			continue
		}
		cw, ch := e.natural(c, innerW, innerH)
		if v := c.Width(); v >= 0 {
			cw = v
		}
		if v := c.Height(); v >= 0 {
			ch = v
		}
		me := c.MarginEdges()
		if n > 0 {
			sumW += spacing
		}
		sumW += cw + me.Left + me.Right
		maxH = maxf(maxH, ch+me.Top+me.Bottom)
		n++
	}
	return sumW + pe.Left + pe.Right + be.Left + be.Right,
		maxH + pe.Top + pe.Bottom + be.Top + be.Bottom
}

// popoverChildren lays the anchor out as a row and hangs the panel under it,
// lined up with the anchor's own box rather than with the popover's.
func (e *Engine) popoverChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, offsetX, offsetY float64) {
	p, ok := b.Node().(*tree.Popover)
	if !ok || p.Panel == nil {
		e.linear(b, kids, w, h, offsetX, true, offsetY)
		return
	}
	panel := p.Panel.Base()
	// The `show` property is the single state: a design expression and the Go
	// Show/Toggle methods both land here, and paint and hit-testing follow the
	// panel's own visibility.
	panel.SetVisible(p.Shown.Get())
	anchors := make([]*tree.NodeBase, 0, len(kids))
	for _, k := range kids {
		if k != panel {
			anchors = append(anchors, k)
		}
	}
	area := tree.Rect{X: offsetX, Y: offsetY}
	if len(anchors) > 0 {
		e.linear(b, anchors, w, h, offsetX, true, offsetY)
		first := anchors[0].Bounds()
		area = tree.Rect{X: first.X, Y: first.Y, W: first.W, H: first.H}
		for _, k := range anchors[1:] {
			kb := k.Bounds()
			area.W = maxf(area.W, kb.Right()-area.X)
			area.H = maxf(area.H, kb.Bottom()-area.Y)
		}
	}
	pw, ph := e.natural(panel, maxf(w, area.W), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	x := area.X
	switch p.Align.Get() {
	case "center":
		x = area.X + (area.W-pw)/2
	case "end":
		x = area.X + area.W - pw
	}
	if e.rtl {
		switch p.Align.Get() {
		case "start":
			x = area.X + area.W - pw
		case "end":
			x = area.X
		}
	}
	y := area.Y + area.H + tree.PopoverGap
	panel.SetBounds(tree.Rect{X: x, Y: y, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// menuButtonChildren hides or shows the $menu panel and hangs it under the
// button. The panel takes no room: the button's box is the bar title.
func (e *Engine) menuButtonChildren(b *tree.NodeBase, mb *tree.MenuButton, w, h float64) {
	if mb.Panel == nil {
		return
	}
	panel := mb.Panel.Base()
	isOpen := mb.Open.Get()
	if isOpen != mb.PinnedOpen() {
		mb.SetPinnedOpen(isOpen)
		b.TreeRef().SyncPinned()
	}
	panel.SetVisible(isOpen)
	pe, be := b.PaddingEdges(), b.BorderEdges()
	innerW := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	pw, ph := e.natural(panel, maxf(innerW, 112), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	x := 0.0
	if e.rtl {
		x = b.Bounds().W - pw
	}
	panel.SetBounds(tree.Rect{X: x, Y: b.Bounds().H + tree.MenuGap, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// menuItemChildren hides or shows a submenu panel and hangs it beside the row:
// on the trailing side, mirrored in a right-to-left window. Paint and
// hit-testing shift it back inside the window when it would leave an edge.
func (e *Engine) menuItemChildren(b *tree.NodeBase, mi *tree.MenuItem, w, h float64) {
	panel := mi.Panel.Base()
	isOpen := mi.Open.Get()
	if isOpen != mi.PinnedOpen() {
		mi.SetPinnedOpen(isOpen)
		b.TreeRef().SyncPinned()
	}
	panel.SetVisible(isOpen)
	pw, ph := e.natural(panel, maxf(w, 112), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	x := b.Bounds().W + tree.MenuGap
	if e.rtl {
		x = -pw - tree.MenuGap
	}
	panel.SetBounds(tree.Rect{X: x, Y: 0, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// routerChildren shows the matched Route and gives it the router's content
// box. The routes themselves lay their page out as a Column.
func (e *Engine) routerChildren(b *tree.NodeBase, r *tree.Router, w, h float64) {
	r.Sync()
	pe, be := b.PaddingEdges(), b.BorderEdges()
	box := tree.Rect{
		X: pe.Left + be.Left,
		Y: pe.Top + be.Top,
		W: maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0),
		H: maxf(h-pe.Top-pe.Bottom-be.Top-be.Bottom, 0),
	}
	// Both pages of a running transition take the box: the outgoing route is
	// no longer Visible, but still paints until its effect ends.
	for _, k := range b.Kids() {
		if !k.TakesSpace() {
			continue
		}
		k.SetBounds(box)
		e.children(k, box.W, box.H)
	}
}

// contextMenuNatural is the wrapper's content: the menu floats and takes no
// room in the page, so the panel is not measured.
func (e *Engine) contextMenuNatural(k *tree.NodeBase, cm *tree.ContextMenu, availW, availH float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	innerW := maxf(availW-pe.Left-pe.Right-be.Left-be.Right, 0)
	spacing := e.containerSpacing(k)
	var maxW, sumH float64
	n := 0
	for _, c := range visibleChildren(k) {
		if cm.Panel != nil && c == cm.Panel.Base() {
			continue
		}
		cw, ch := e.natural(c, innerW, availH)
		if v := c.Width(); v >= 0 {
			cw = v
		}
		if v := c.Height(); v >= 0 {
			ch = v
		}
		me := c.MarginEdges()
		maxW = maxf(maxW, cw+me.Left+me.Right)
		if n > 0 {
			sumH += spacing
		}
		sumH += ch + me.Top + me.Bottom
		n++
	}
	return maxW + pe.Left + pe.Right + be.Left + be.Right,
		sumH + pe.Top + pe.Bottom + be.Top + be.Bottom
}

// contextMenuChildren lays the wrapper's content out as a column and places
// the menu where the press landed. Paint and hit-testing slide the panel into
// the window, so layout keeps the preferred point.
func (e *Engine) contextMenuChildren(b *tree.NodeBase, cm *tree.ContextMenu, kids []*tree.NodeBase, w, h float64) {
	pe, be := b.PaddingEdges(), b.BorderEdges()
	insetL, insetT := pe.Left+be.Left, pe.Top+be.Top
	cw := maxf(w-insetL-pe.Right-be.Right, 0)
	ch := maxf(h-insetT-pe.Bottom-be.Bottom, 0)
	content := make([]*tree.NodeBase, 0, len(kids))
	for _, k := range kids {
		if cm.Panel == nil || k != cm.Panel.Base() {
			content = append(content, k)
		}
	}
	e.linear(b, content, cw, ch, insetL, false, insetT)
	if cm.Panel == nil {
		return
	}
	panel := cm.Panel.Base()
	isOpen := cm.Open.Get()
	if isOpen != cm.PinnedOpen() {
		cm.SetPinnedOpen(isOpen)
		b.TreeRef().SyncPinned()
	}
	panel.SetVisible(isOpen)
	pw, ph := e.natural(panel, maxf(w, 112), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	ox, oy := cm.OpenPoint()
	if e.rtl {
		ox -= pw
	}
	panel.SetBounds(tree.Rect{X: ox, Y: oy, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// containerNatural is the auto size of Column, Row and Stack.
// timelineNatural measures a vertical Timeline: items stack their time, label
// and supporting lines; the Timeline fills the offered width.
func (e *Engine) timelineNatural(k *tree.NodeBase, availW float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	w := availW
	if v := k.Width(); v >= 0 {
		w = v
	}
	if availW <= 0 && k.Width() < 0 {
		w = 240
	}
	h := 0.0
	for _, kid := range visibleChildren(k) {
		it, ok := kid.Node().(*tree.TimelineItem)
		if !ok {
			continue
		}
		ih := it.BoxHeight()
		if v := kid.Height(); v >= 0 {
			ih = v
		}
		h += ih
	}
	return w, h + insetH
}

// timelineChildren stacks TimelineItem children full-width, each at its own
// content height.
func (e *Engine) timelineChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, offsetX, offsetY float64) {
	y := offsetY
	for _, k := range kids {
		it, ok := k.Node().(*tree.TimelineItem)
		if !ok {
			continue
		}
		ih := it.BoxHeight()
		if v := k.Height(); v >= 0 {
			ih = v
		}
		k.SetBounds(tree.Rect{X: offsetX, Y: y, W: w, H: ih})
		e.children(k, w, ih)
		y += ih
	}
}

// qrCodeNatural keeps a QR Code square: an undeclared box is 200dp and one
// declared side makes the other follow unless both are set.
func (e *Engine) qrCodeNatural(k *tree.NodeBase) (float64, float64) {
	w, h := 200.0, 200.0
	dw, dh := k.Width(), k.Height()
	switch {
	case dw >= 0 && dh >= 0:
		w, h = dw, dh
	case dw >= 0:
		w, h = dw, dw
	case dh >= 0:
		w, h = dh, dh
	}
	return w, h
}

// barcodeNatural reserves a 320x80 box by default; a declared width or height
// overrides its own side.
func (e *Engine) barcodeNatural(k *tree.NodeBase) (float64, float64) {
	w, h := 320.0, 80.0
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	return w, h
}

// transferListNatural measures a dual-list selector: it fills the offered
// width and reserves a header plus up to five rows by default, unless the
// design declares a height.
func (e *Engine) transferListNatural(k *tree.NodeBase, tl *tree.TransferList, availW float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	w := availW
	if v := k.Width(); v >= 0 {
		w = v
	}
	if availW <= 0 && k.Width() < 0 {
		w = 360
	}
	rows := len(tl.Options.Get())
	if rows < 1 {
		rows = 1
	}
	if rows > tree.TransferDefaultRows {
		rows = tree.TransferDefaultRows
	}
	h := tree.TransferHeader + float64(rows)*tree.TransferRow
	if v := k.Height(); v >= 0 {
		h = v
	}
	return w, h + insetH
}

// stepperNatural measures a Stepper: horizontal steps share one height, while
// vertical steps stack their own heights. A Stepper fills the width offered,
// like a chart or a bar.
func (e *Engine) stepperNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	st, ok := k.Node().(*tree.Stepper)
	if !ok {
		return 0, 0
	}
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	n := 0
	maxH, sumH := 0.0, 0.0
	for _, kid := range visibleChildren(k) {
		s, ok := kid.Node().(*tree.Step)
		if !ok {
			continue
		}
		n++
		h := s.BoxHeight(st.Vertical())
		if v := kid.Height(); v >= 0 {
			h = v
		}
		if h > maxH {
			maxH = h
		}
		sumH += h
	}
	w := availW
	if v := k.Width(); v >= 0 {
		w = v
	}
	if availW <= 0 && k.Width() < 0 {
		if st.Vertical() {
			w = 180
		} else {
			w = float64(max(n, 1)) * 120
		}
	}
	h := maxH
	if st.Vertical() {
		h = sumH
	}
	return w, h + insetH
}

// stepperChildren places steps: equal-width columns horizontally, full-width
// rows vertically. The step content paints its own indicator and label.
func (e *Engine) stepperChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, offsetX, offsetY float64) {
	st, ok := b.Node().(*tree.Stepper)
	if !ok {
		return
	}
	steps := make([]*tree.NodeBase, 0, len(kids))
	for _, k := range kids {
		if _, ok := k.Node().(*tree.Step); ok {
			steps = append(steps, k)
		}
	}
	if len(steps) == 0 {
		return
	}
	if st.Vertical() {
		y := offsetY
		for _, k := range steps {
			s := k.Node().(*tree.Step)
			sh := s.BoxHeight(true)
			if v := k.Height(); v >= 0 {
				sh = v
			}
			k.SetBounds(tree.Rect{X: offsetX, Y: y, W: w, H: sh})
			e.children(k, w, sh)
			y += sh
		}
		return
	}
	colW := w / float64(len(steps))
	maxH := 0.0
	for _, k := range steps {
		s := k.Node().(*tree.Step)
		sh := s.BoxHeight(false)
		if v := k.Height(); v >= 0 {
			sh = v
		}
		if sh > maxH {
			maxH = sh
		}
	}
	for i, k := range steps {
		x := offsetX + float64(i)*colW
		if e.rtl {
			x = offsetX + w - float64(i+1)*colW
		}
		k.SetBounds(tree.Rect{X: x, Y: offsetY, W: colW, H: maxH})
		e.children(k, colW, maxH)
	}
}

func (e *Engine) containerNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	kids := visibleChildren(k)
	spacing := containerOf(k).Spacing.Get()
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetW := pe.Left + pe.Right + be.Left + be.Right
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	kind := k.Node().Kind()
	// The content is measured at the width the box will have, not the width
	// offered by the parent. A column with `maxWidth` laid its wrapped rows at
	// the smaller width while they were measured at the full one, so the saved
	// height was short by the extra lines.
	boxW := availW
	if dw := k.Width(); dw >= 0 {
		boxW = dw
	}
	if mx := k.MaxWidth(); mx >= 0 && boxW > mx {
		boxW = mx
	}
	if boxW < k.MinWidth() {
		boxW = k.MinWidth()
	}
	innerW := maxf(boxW-insetW, 0)

	switch kind {
	case "Positioned":
		var maxW, maxH float64
		innerH := maxf(availH-insetH, 0)
		for _, c := range kids {
			cw, ch := e.natural(c, innerW, innerH)
			if v := c.Width(); v >= 0 {
				cw = v
			}
			if v := c.Height(); v >= 0 {
				ch = v
			}
			maxW, maxH = maxf(maxW, cw), maxf(maxH, ch)
		}
		return maxW + insetW, maxH + insetH
	case "Wrap":
		total := 0.0
		for i, c := range kids {
			w, _ := e.natural(c, innerW, 0)
			if v := c.Width(); v >= 0 {
				w = v
			}
			if i > 0 {
				total += spacing
			}
			total += w
		}
		return minf(total, innerW) + insetW, e.wrapHeight(kids, innerW, spacing) + insetH
	case "Grid":
		cols := gridColumns(k)
		if gridVariant(k) == "masonry" {
			return minf(e.gridNaturalWidth(kids, innerW, cols, spacing), innerW) + insetW,
				e.masonryHeight(kids, innerW, cols, spacing) + insetH
		}
		return minf(e.gridNaturalWidth(kids, innerW, cols, spacing), innerW) + insetW,
			e.gridHeight(kids, innerW, cols, spacing) + insetH
	}

	horizontal := flowHorizontal(k)
	stack := kind == "Stack" || kind == "Hero" || kind == "GestureDetector" || kind == "Point" ||
		kind == "Draggable" || kind == "DropTarget" || kind == "Dismissible" || kind == "RefreshIndicator"
	innerH := maxf(availH-insetH, 0)
	var mainSum, maxW, maxH float64
	widths := make([]float64, len(kids))
	var usedMain, totalFlex, prev float64
	prev = 1
	for i, c := range kids {
		var cw, ch float64
		if stack && c.Node().Kind() == "Positioned" {
			cw, ch = e.positionedExtent(c, innerW, innerH)
		} else {
			// Children are measured inside this box's padding and border, the
			// same width they are laid out at. Measuring at the outer width made
			// a padded card reserve the wrong number of wrapped lines.
			cw, ch = e.natural(c, innerW, innerH)
			if v := c.Width(); v >= 0 {
				cw = clampSize(v, minSize(c, true), maxSize(c, true))
				// A declared width changes where the text wraps, so the height
				// has to be measured at that width too.
				_, ch = e.natural(c, cw, innerH)
			}
			if v := c.Height(); v >= 0 {
				ch = v
			}
		}
		widths[i] = cw
		// Margins take room in the flow, so a column with no declared height
		// must reserve them; without them its measured box was shorter than
		// the children it then laid out, and it chose to scroll instead of
		// hugging its content.
		me := c.MarginEdges()
		// Only the main axis opens or closes; the cross axis keeps its size.
		space := c.LayoutSpace()
		switch {
		case horizontal:
			mainSum += cw*space + me.Left + me.Right
			usedMain += cw + me.Left + me.Right
			totalFlex += c.Flex()
		case stack:
			mainSum = maxf(mainSum, cw)
		default:
			mainSum += ch*space + me.Top + me.Bottom
		}
		if stack {
			maxW = maxf(maxW, cw)
			maxH = maxf(maxH, ch)
		} else {
			maxW = maxf(maxW, cw+me.Left+me.Right)
			maxH = maxf(maxH, ch+me.Top+me.Bottom)
		}
		if i > 0 && !stack {
			if horizontal {
				mainSum += spacing * prev
				usedMain += spacing
			} else {
				mainSum += spacing * prev
			}
		}
		prev = space
	}
	if horizontal {
		// A flex child's width is its share, not the whole row. Measuring every
		// child at the full width undercounted a wrapped column's height, so a
		// row laid out taller than the box the parent reserved and the parent
		// chose to scroll instead of hugging its content.
		if totalFlex > 0 && !stack {
			delta := (innerW - usedMain) / totalFlex
			for i, c := range kids {
				if f := c.Flex(); f > 0 {
					widths[i] = clampSize(widths[i]+delta*f, minSize(c, true), maxSize(c, true))
				}
			}
			maxH = 0
			for i, c := range kids {
				_, ch := e.natural(c, widths[i], innerH)
				if v := c.Height(); v >= 0 {
					ch = v
				}
				me := c.MarginEdges()
				maxH = maxf(maxH, ch+me.Top+me.Bottom)
			}
		}
		return mainSum + insetW, maxH + insetH
	}
	if stack {
		return maxW + insetW, maxH + insetH
	}
	return maxW + insetW, mainSum + insetH
}

// isContainer reports whether a child fills its parent's cross axis. It lists
// the containers that are meant to span the space they are given: a Column or a
// page body, a sheet, a bar. A floating Toolbar is deliberately absent — it is a
// pill that hugs its actions, like a FAB menu.
func isContainer(k *tree.NodeBase) bool {
	switch k.Node().Kind() {
	case "Window", "Column", "Row", "Flex", "TreeView", "ContextMenu", "Menubar", "TitleBar", "Stack", "Positioned", "Wrap", "Grid",
		"AspectRatio", "GestureDetector", "Draggable", "DropTarget", "Dismissible", "RefreshIndicator", "Form",
		"Card", "Dialog", "BottomSheet", "SideSheet", "List", "Menu",
		"NavigationDrawer", "NavigationBar", "NavigationRail", "Tabs",
		"ButtonGroup", "Carousel":
		return true
	}
	return false
}

func declaredMain(k *tree.NodeBase, horizontal bool) float64 {
	if horizontal {
		return k.Width()
	}
	return k.Height()
}

func declaredCross(k *tree.NodeBase, horizontal bool) float64 {
	if horizontal {
		return k.Height()
	}
	return k.Width()
}

// distribute splits a free main-axis amount into a leading offset and an extra
// gap between children, which is what Flutter's MainAxisAlignment does. It is
// used by the row/column algorithm, by a wrap run and by a grid's rows, so the
// six names mean the same thing everywhere.
func distribute(a string, free float64, n int) (lead, gap float64) {
	if n <= 0 || free <= 0 {
		return 0, 0
	}
	switch a {
	case "center":
		return free / 2, 0
	case "end":
		return free, 0
	case "spaceBetween":
		if n == 1 {
			return 0, 0
		}
		return 0, free / float64(n-1)
	case "spaceAround":
		g := free / float64(n)
		return g / 2, g
	case "spaceEvenly":
		g := free / float64(n+1)
		return g, g
	}
	return 0, 0
}

func crossAlign(a string, avail, size float64) float64 {
	switch a {
	case "center":
		return (avail - size) / 2
	case "end":
		return avail - size
	default: // start, stretch
		return 0
	}
}

func minSize(b *tree.NodeBase, horizontal bool) float64 {
	if horizontal {
		return b.MinWidth()
	}
	return b.MinHeight()
}

func maxSize(b *tree.NodeBase, horizontal bool) float64 {
	m := b.MaxWidth()
	if !horizontal {
		m = b.MaxHeight()
	}
	if m >= 0 {
		return m
	}
	return 1e9
}

func clampSize(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
