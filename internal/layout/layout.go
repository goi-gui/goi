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
