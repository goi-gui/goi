package ui

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// interactor turns platform input into tree events. It runs on the UI
// goroutine; every method is called from the platform callback during
// PollEvents, so no locking is needed.
type interactor struct {
	app  *App
	tree *tree.Tree

	hover   tree.Node
	pressed tree.Node
	// mouseNodes are the GestureDetectors under the pointer, innermost first, so
	// a move can tell which one it entered or left.
	mouseNodes []*tree.GestureDetector
	// Code hover state: the block under the pointer and the last text offset
	// reported to it, so OnHover fires only when the token changes.
	hoverCode       *tree.Code
	hoverCodeOffset int
	hoverCodeInside bool
	// pressX/Y remember where the button went down, for sliders.
	pressX, pressY float64
	// dragging marks a slider drag.
	dragging bool
	focus    *tree.Component
	// kbd is the node with keyboard focus. It differs from focus: focus is the
	// text field that receives characters, kbd is whatever Enter would press.
	kbd tree.Node

	// cursor is the last pointer position; the wheel scrolls whatever is under it.
	cursorX, cursorY float64
	// pointerInside is true after the pointer enters or presses the window and
	// false after it leaves, so the inspector does not highlight (0,0) before the
	// pointer has ever visited the window.
	pointerInside bool
	// A press inside a scroll area may turn into a drag, which cancels the click.
	scrollNode           tree.Node
	dragFromX, dragFromY float64 // where the press landed, for the drag slop
	dragLastX, dragLastY float64 // the previous move, so a drag scrolls by steps
	scrolled             bool
	// dragAxis is the one axis a drag scrolls, chosen when the press becomes a
	// gesture. A sideways pull on a carousel must not nudge the page it sits in.
	dragAxis tree.Axis
	// Drag momentum: the last move time and smoothed pan velocity (logical
	// pixels per second), plus the outermost scroller the gesture moved so a
	// release coasts the same chain the drag did.
	dragMoveAt     time.Time
	dragVel        float64
	dragVelAt      time.Time
	scrollLast     tree.Node
	scrollLastAxis tree.Axis

	// resizeCol is the table column whose right border is being dragged;
	// resizeX and resizeW are the press position and the width it started with.
	resizeCol *tree.TableColumn
	resizeX   float64
	resizeW   float64

	// ripples are the live press animations.
	ripples []ripple

	// textField is the field the pointer went down on, and selecting marks a
	// drag that extends its selection. clickCount detects double and triple
	// clicks by time and distance.
	textField *tree.Component
	selecting bool
	// dragX is the x used for caret mapping while dragging a selection. It
	// keeps moving on its own when the pointer sits past the field edge, which
	// is what scrolls a long value instead of stopping at the visible end.
	dragX float64
	// dragY is the vertical half of the same mapping, which a multiline field
	// needs to tell one wrapped line from the next.
	dragY      float64
	clickCount int
	lastClick  time.Time
	lastClickX float64
	lastClickY float64
	lastField  *tree.Component
	// The same counters for a selectable Text, which needs word and paragraph
	// selections but is not a field.
	textClickCount int
	textClickAt    time.Time
	textClickX     float64
	textClickY     float64
	textClickNode  tree.Node
	// A terminal drag selects cells; mouse reporting sends the event to the
	// program instead. They never run at the same time.
	termSel      *tree.Terminal
	termSelOn    bool
	termSelMoved bool
	termMouse    *tree.Terminal
	termMouseBtn int
	termMouseRow int
	termMouseCol int

	// Clipboard hooks; nil uses the platform clipboard.
	getClipboard func() string
	setClipboard func(string)

	// caretFace resolves the shaped face for cluster-exact caret maps; nil falls
	// back to the estimated/measured bidi helper in headless tests.
	caretFace func(size float64, weight int, family string) *text.Face
	// measure shapes a string for caret and selection geometry. The driver sets
	// it to the same measurer the painter uses; nil falls back to an estimate.
	measure func(s string, size float64, weight int) float64

	// open hands a clicked link to the desktop. The driver sets it; a headless
	// test leaves it nil, so a click opens nothing.
	open func(string) error

	// setCursor changes the native pointer shape; nil in headless tests.
	setCursor func(platform.Cursor)

	// resizeEdges reports that the window is borderless, so the outer pixels
	// resize it instead of belonging to the client area.
	resizeEdges bool

	viewportW, viewportH float64

	// textSel is the selectable node the pointer last selected, so Ctrl+C can
	// copy it after the pointer is released.
	textSel tree.Node

	// Fling keeps a wheel or touchpad scroll moving after the gesture ends.
	flingNode tree.Node
	flingV    float64 // logical pixels per second
	flingAxis tree.Axis
	lastWheel time.Time
	// flingLimit is the snap point a `scrollSnapStop: stop` container refuses to
	// coast past, +Inf when there is none.
	flingLimit float64

	// snapNode is a scroll offset easing onto a snap point, with where it
	// started, where it goes and how far it has travelled.
	snapNode tree.Node
	snapAxis tree.Axis
	snapFrom float64
	snapTo   float64
	snapT    float64
	snapDur  float64

	// scrollbar is the node whose bar the pointer grabbed, with the thumb
	// geometry frozen at the press so a resize mid-drag cannot shift it. grab is
	// the distance from the pointer to the thumb's leading edge.
	scrollbar     tree.Node
	scrollbarAxis tree.Axis
	scrollbarIn   tree.Rect
	scrollbarGrab float64
	// hoverScroll is the area the pointer is inside, so its bar follows the
	// pointer; hideTimer asks for one repaint when the grace period ends.
	hoverScroll tree.Node
	hideTimer   *time.Timer

	// Drag state: the Draggable under the press, where the press landed, and
	// the last target so enter/leave fire once per crossing. The tree owns the
	// live state paint reads; these fields are the gesture that drives it.
	dragCandidate *tree.Draggable
	dragNode      tree.Node
	dragStartX    float64
	dragStartY    float64
	dragActive    bool
	dragLast      tree.Node
	fileDrag      bool
	filePaths     []string
	fileX, fileY  float64
	fileText      string

	// GestureDetector state: the detector under the press, where the press went
	// down, whether it became a pan or a long press, and the clock that turns a
	// still press into a long press.
	gesture       *tree.GestureDetector
	gestureNode   tree.Node
	gestureDown   bool
	gesturePanned bool
	gestureLong   bool
	gestureStartX float64
	gestureStartY float64
	gestureLastX  float64
	gestureLastY  float64
	gestureTimer  *time.Timer
	// menuTimer is the long press that opens a ContextMenu under the pointer,
	// and menuNode is the wrapper it was armed on.
	menuTimer *time.Timer
	menuNode  *tree.ContextMenu
	menuDownX float64
	menuDownY float64
	// menuLong marks a long press that opened a context menu, so the release
	// does not also click the content under it.
	menuLong      bool
	lastGesture   tree.Node
	lastGestureAt time.Time

	// seekNode is the player whose scrubber the pointer is dragging. The
	// position follows the pointer and only the release seeks the decoder.
	seekNode tree.Node

	// pickNode is the time picker whose dial the pointer is dragging, and
	// pickField is the field it was on when the drag started.
	pickNode  tree.Node
	pickField int

	// colorNode is the picker whose square, hue bar or alpha bar the pointer
	// drags, and colorMode says which of the three the drag belongs to.
	colorNode tree.Node
	colorMode int

	// splitDrag is the split view whose divider the pointer is dragging, and
	// splitNode is the node it belongs to.
	splitDrag *tree.SplitView
	splitNode tree.Node

	// mapNode is the map the pointer is panning, and mapLastX/Y is the previous
	// move, so a drag hands the map a delta rather than a position. mapClickAt
	// is the last press on a map, which is how a double click zooms.
	mapNode              tree.Node
	mapLastX, mapLastY   float64
	mapClickAt           time.Time
	mapClickX, mapClickY float64

	// modelDrag is the Model3D the pointer is orbiting or panning.
	modelDrag                *tree.Model3D
	modelPan                 bool
	modelMoved               bool
	modelStartX, modelStartY float64
	modelLastX, modelLastY   float64

	// chartDrag tracks a pan or brush drag on a cartesian chart. panLo/panHi
	// are the zoom range at the press and brushAnchor is the original category
	// under the press for a brush drag (-1 when outside the plot).
	chartDrag                        *tree.Chart
	chartDragNode                    tree.Node
	chartDragStartX, chartDragStartY float64
	chartDragLastX                   float64
	chartDragMoved                   bool
	chartPanLo, chartPanHi           int
	chartBrushAnchor                 int

	// overscrollNode is the scrollable a drag is pulling past its edge; the
	// glow lives there and the tick below fades it out.
	overscrollNode tree.Node

	// editingCell is the table cell whose inline editor owns the keyboard.
	editingCell *tree.TableCell

	// Touch tooltip: the long-press timer on a tooltip child, the tooltip it
	// belongs to, and the one currently pinned by a long press.
	tipTimer  *time.Timer
	tipNode   *tree.Tooltip
	tipPinned *tree.Tooltip
	tipX      float64
	tipY      float64

	// Dismissible state: the wrapper under the press, where the press landed,
	// whether it has become a swipe, and the slide running after release.
	dismissNode       *tree.Dismissible
	dismissStartX     float64
	dismissStartY     float64
	dismissMoved      bool
	dismissHorizontal bool
	dismissAnim       *tree.Dismissible
	dismissFrom       float64
	dismissTo         float64
	dismissT          float64
	dismissDir        string
	dismissFire       bool

	// DrawerWrapper state: the wrapper under the press, where the press landed,
	// the progress it started from, the fixed drag direction, the pressed node,
	// and whether the press landed on the scrim.
	drawerNode          *tree.DrawerWrapper
	drawerHit           tree.Node
	drawerStartX        float64
	drawerStartY        float64
	drawerStartProgress float64
	drawerDir           float64
	drawerMoved         bool
	drawerScrim         bool

	// Router swipe state: the router under the press, where it started, the
	// locked direction sign, and the horizontal release velocity.
	routerNode          *tree.Router
	routerHit           tree.Node
	routerStartX        float64
	routerStartY        float64
	routerStartProgress float64
	routerSign          float64
	routerMoved         bool
	routerVel           float64
	routerVelAt         time.Time
	routerLastX         float64
	routerLastAt        time.Time

	// Native system back gesture: whether the platform owns a back gesture
	// and the router whose pages it is scrubbing, if any.
	systemBackActive bool
	systemBackRouter *tree.Router

	// RefreshIndicator state: the wrapper being pulled and the one whose
	// spinner is running after release.
	refreshPull *tree.RefreshIndicator

	// pausedMedia is what a background pause stopped, so the app comes back
	// playing the same things.
	pausedMedia []tree.Node

	// selDrag is the select whose open list the pointer is dragging, with the
	// press point, the row the list started at, and whether the pointer moved
	// far enough to scroll rather than to tap a row.
	selDrag      *tree.Select
	selDragNode  tree.Node
	selDragY     float64
	selDragBase  int
	selDragMoved bool

	// selMenu is the field whose copy/paste bar is open, and the long-press
	// clock that opens it. fieldPressX/Y is where the press landed, so a drag
	// before half a second cancels the word selection.
	selMenu                  *tree.Component
	fieldTimer               *time.Timer
	fieldPressX, fieldPressY float64
}

// Gesture timings, the ones Flutter uses: a press that stays inside the slop for
// half a second is a long press, and a second tap within a third of a second of
// the first is a double tap.
const (
	gestureLongPress = 500 * time.Millisecond
	gestureDoubleTap = 300 * time.Millisecond
	gestureSlop      = 8.0
)

// gestureAt returns the nearest GestureDetector at or above n, and the node the
// pointer actually landed on.
func gestureAt(n tree.Node) (*tree.GestureDetector, tree.Node) {
	for ; n != nil; n = n.Base().Parent() {
		if g, ok := n.(*tree.GestureDetector); ok {
			return g, n
		}
	}
	return nil, nil
}

// armGesture records a press for the detector above it and starts the long-press
// clock. The clock posts to the UI goroutine, which is the only one that reads
// the interactor.
func (i *interactor) armGesture(hit tree.Node, x, y float64) {
	g, n := gestureAt(hit)
	i.stopGestureTimer()
	i.gesture, i.gestureNode = g, n
	i.gestureDown = g != nil
	i.gesturePanned, i.gestureLong = false, false
	if g == nil {
		return
	}
	i.gestureStartX, i.gestureStartY = x, y
	i.gestureLastX, i.gestureLastY = x, y
	i.gestureTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.fireLongPress(g) })
		}
	})
}

func (i *interactor) stopGestureTimer() {
	if i.gestureTimer != nil {
		i.gestureTimer.Stop()
		i.gestureTimer = nil
	}
}

// resetPointerState drops every node the pointer holds, and the timers closure
// over those nodes. A hot reload replaces the tree, so a drag that spans it
// must not keep writing to the nodes it started on.
func (i *interactor) resetPointerState() {
	i.stopGestureTimer()
	i.stopMenuTimer()
	i.stopTooltipTimer()
	i.tipPinned = nil
	i.menuLong = false
	if i.hideTimer != nil {
		i.hideTimer.Stop()
	}
	i.hover, i.pressed = nil, nil
	i.mouseNodes = nil
	i.focus, i.kbd = nil, nil
	i.textSel = nil
	i.ripples = nil
	i.scrollNode, i.scrollbar, i.hoverScroll = nil, nil, nil
	i.dragAxis = tree.AxisNone
	i.dragMoveAt, i.dragVelAt = time.Time{}, time.Time{}
	i.dragVel = 0
	i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
	i.flingNode, i.snapNode = nil, nil
	i.flingV = 0
	i.gesture, i.gestureNode, i.lastGesture = nil, nil, nil
	i.seekNode = nil
	i.pickNode, i.pickField = nil, 0
	i.colorNode, i.colorMode = nil, 0
	i.mapNode = nil
	i.chartDrag, i.chartDragNode = nil, nil
	i.chartBrushAnchor = -1
	i.textField, i.lastField, i.textClickNode = nil, nil, nil
	i.termSel, i.termMouse = nil, nil
	i.termSelOn, i.termSelMoved = false, false
	i.dragging, i.selecting, i.scrolled = false, false, false
	i.stopFieldTimer()
	i.selMenu = nil
	if i.overscrollNode != nil {
		i.overscrollNode.Base().ClearOverscroll()
		i.overscrollNode = nil
	}
	if i.editingCell != nil {
		i.editingCell.CancelEdit()
		i.editingCell = nil
	}
	i.dismissNode, i.dismissAnim = nil, nil
	i.dismissMoved, i.dismissFire = false, false
	i.dismissDir = ""
	if i.drawerNode != nil {
		i.drawerNode.CancelDrag()
	}
	i.drawerNode, i.drawerMoved, i.drawerScrim = nil, false, false
	i.drawerHit, i.drawerDir = nil, 0
	i.routerNode, i.routerHit = nil, nil
	i.routerMoved = false
	i.routerVel, i.routerVelAt = 0, time.Time{}
	i.refreshPull = nil
	i.gestureDown, i.gesturePanned, i.gestureLong = false, false, false
	i.resizeCol = nil
	i.dragCandidate, i.dragNode, i.dragLast = nil, nil, nil
	i.dragActive = false
	i.fileDrag = false
	i.filePaths = nil
	if i.tree != nil {
		*i.tree.Drag() = tree.DragState{}
	}
}

// fireLongPress runs on the UI goroutine once the pointer has rested on the
// detector for half a second without becoming a pan.
func (i *interactor) fireLongPress(g *tree.GestureDetector) {
	if !i.gestureDown || i.gesture != g || i.gesturePanned || i.gestureLong {
		return
	}
	i.gestureLong = true
	g.LongPress.Emit(tree.ClickEvent{X: i.cursorX, Y: i.cursorY})
	i.markDirty()
}

// gestureMove turns a press that has left the slop into a pan and reports
// whether it consumed the move. A pan owns the gesture, so a scroll view under
// the detector does not also scroll.
func (i *interactor) gestureMove(x, y float64) bool {
	if i.gesture == nil || !i.gestureDown {
		return false
	}
	if !i.gesturePanned {
		dx, dy := x-i.gestureStartX, y-i.gestureStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		i.gesturePanned = true
		i.stopGestureTimer()
		// Start carries no movement; the update that follows carries everything
		// since the press, so a handler only ever adds a delta.
		i.gesture.PanStart.Emit(tree.PanEvent{X: x, Y: y})
	}
	i.gesture.PanUpdate.Emit(tree.PanEvent{
		X: x, Y: y, DX: x - i.gestureLastX, DY: y - i.gestureLastY,
	})
	i.gestureLastX, i.gestureLastY = x, y
	i.markDirty()
	return true
}

// gestureRelease ends a gesture and reports whether the click that MouseUp would
// otherwise run belongs to a double tap, which fires instead of the second click.
func (i *interactor) gestureRelease(x, y float64) bool {
	g := i.gesture
	if g == nil || !i.gestureDown {
		return false
	}
	i.gestureDown = false
	i.stopGestureTimer()
	swallow := false
	switch {
	case i.gesturePanned:
		g.PanEnd.Emit(tree.PanEvent{
			X: x, Y: y, DX: x - i.gestureLastX, DY: y - i.gestureLastY,
		})
		i.markDirty()
	case i.gestureLong:
		// The long press already answered this gesture; a click on release
		// would run the action a second time.
		swallow = true
	default:
		now := time.Now()
		if i.lastGesture == i.gestureNode && now.Sub(i.lastGestureAt) < gestureDoubleTap {
			g.DoubleTap.Emit(tree.ClickEvent{X: x, Y: y})
			i.lastGesture = nil
			i.lastGestureAt = time.Time{}
			swallow = true
			i.markDirty()
		} else {
			i.lastGesture, i.lastGestureAt = i.gestureNode, now
		}
	}
	i.gesture, i.gestureNode = nil, nil
	return swallow
}

// comp returns the Material component behind a node, if it has one.
func comp(n tree.Node) *tree.Component {
	if n == nil {
		return nil
	}
	if m, ok := n.(interface{ M3() *tree.Component }); ok {
		return m.M3()
	}
	return nil
}

// readOnly reports whether a component shows its value without letting input
// change it.
func readOnly(c *tree.Component) bool { return c != nil && c.ReadOnly.Get() }

// interactive reports whether a component kind reacts to the pointer.
func interactive(n tree.Node) bool {
	switch n.Kind() {
	case "Button", "IconButton", "FAB", "FABMenu", "SplitButton", "SegmentedButton",
		"Chip", "Checkbox", "RadioButton", "Switch", "Slider", "TextField", "NumberField", "OTPField",
		"SearchBar", "Select", "TransferList", "Pagination", "Rating", "Stepper", "Step", "TreeItem", "ListItem", "MenuItem", "MenuButton", "CommandPalette", "Accordion", "Tab", "Card", "NavigationItem",
		"DatePicker", "DateRangePicker", "TimePicker", "ColorPicker", "Terminal",
		"LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart",
		"GaugeChart", "CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart", "SankeyChart", "Audio", "Video":
		return true
	}
	return false
}

// activatable reports whether a press at x,y on n does something: an
// interactive component, a sortable header or a table cell, a click handler,
// or a link under the pointer. A `ripple: true` box is not included: the
// feedback must not claim the pointing-hand cursor by itself.
func (i *interactor) activatable(n tree.Node, x, y float64) bool {
	if sn, ok := n.(*tree.Snackbar); ok {
		// Only the action is pressable; the message around it is not a button.
		return sn.Action.Get() != "" && sn.ActionRect.Contains(x, y)
	}
	if bn, ok := n.(*tree.Banner); ok {
		return bn.Action.Get() != "" && bn.ActionRect.Contains(x, y)
	}
	if acc, ok := n.(*tree.Accordion); ok {
		if acc.Disabled.Get() {
			return false
		}
		r := absoluteRect(n)
		return y >= r.Y && y < r.Y+acc.HeaderHeight()
	}
	if step, ok := n.(*tree.Step); ok {
		st, idx := step.ParentStepper()
		if st == nil {
			return false
		}
		return st.StepClickable(idx, step.Disabled.Get())
	}
	if ti, ok := n.(*tree.TreeItem); ok {
		if ti.Disabled.Get() {
			return false
		}
		r := absoluteRect(n)
		return y >= r.Y && y < r.Y+tree.TreeItemHeader
	}
	if c := comp(n); c != nil {
		if c.Disabled.Get() {
			return false
		}
		if interactive(n) || tableTarget(n) {
			return true
		}
	}
	if n.Base().Click.Len() > 0 {
		return true
	}
	_, ok := i.linkAt(n, x, y)
	return ok
}

// clickable reports whether a press at x,y on n activates it or answers it with
// press feedback, which is what the press walk needs.
func (i *interactor) clickable(n tree.Node, x, y float64) bool {
	if i.activatable(n, x, y) {
		return true
	}
	// `ripple: true` asks for press feedback, which means the element has to
	// take the press even without a click handler.
	if c := comp(n); c != nil && c.Disabled.Get() {
		return false
	}
	return n.Base().RippleSet() && n.Base().WantsRipple()
}

// tableTarget reports whether a table part reacts to a press: a sortable header
// or a selectable cell. They are deliberately not in `interactive`, so they
// never enter the keyboard focus order.
func tableTarget(n tree.Node) bool {
	switch n.Kind() {
	case "TableColumn":
		if tc, ok := n.(*tree.TableColumn); ok && tc.Sortable.Get() {
			_, isTable := n.Base().Parent().(*tree.Table)
			return isTable
		}
	default:
		if cell := cellAt(n); cell != nil {
			if t := tableOf(cell); t != nil {
				return t.SelectableMode() != tree.SelectNone || cell.Editable.Get()
			}
			if tt, row := tree.TreeTableOfCell(cell); tt != nil {
				if row.Disabled.Get() {
					return false
				}
				return tt.SelectableMode() != tree.SelectNone || row.HasTreeChildren()
			}
		}
	}
	return false
}

// cellAt returns the nearest TableCell at or above n. A cell is a container, so
// a press lands on the Text or icon inside it rather than on the cell itself.
func cellAt(n tree.Node) *tree.TableCell {
	for ; n != nil; n = n.Base().Parent() {
		if c, ok := n.(*tree.TableCell); ok {
			return c
		}
	}
	return nil
}

// tableOf returns the table a cell belongs to, or nil.
func tableOf(cell *tree.TableCell) *tree.Table {
	p := cell.Base().Parent()
	if p == nil {
		return nil
	}
	row, ok := p.(*tree.TableRow)
	if !ok {
		return nil
	}
	gp := row.Base().Parent()
	if gp == nil {
		return nil
	}
	t, _ := gp.(*tree.Table)
	return t
}

// tableResizeMin is the narrowest a column can be dragged; a design can still
// declare something narrower.
const tableResizeMin = 24.0

// tableResizeSlop is how close to a column's right border the pointer must be.
const tableResizeSlop = 4.0

// tableResizeAt reports the column whose right border is under x,y. The header
// columns are the reference when there is a header; otherwise the first row's
// cells are, so a headerless table resizes too. The table's horizontal scroll
// shift is added because the layout bounds do not carry it.
func tableResizeAt(hit tree.Node, x, y float64) (*tree.Table, *tree.TableColumn, float64, bool) {
	var table *tree.Table
	for n := hit; n != nil; n = n.Base().Parent() {
		if t, ok := n.(*tree.Table); ok {
			table = t
			break
		}
	}
	if table == nil || !table.Resizable.Get() {
		return nil, nil, 0, false
	}
	r := absoluteRect(table)
	if x < r.X || x > r.Right() || y < r.Y || y > r.Bottom() {
		return nil, nil, 0, false
	}
	cols := table.TableColumns()
	if len(cols) == 0 {
		return nil, nil, 0, false
	}
	ox, _ := table.Base().ScrollShift()
	rtl := rtlNode(table)
	if table.HeaderBand() > 0 && cols[0].Base().Bounds().W > 0 {
		for _, col := range cols {
			b := col.Base().Bounds()
			edge := r.X + b.X + b.W + ox
			if rtl {
				edge = r.X + b.X + ox
			}
			if math.Abs(x-edge) <= tableResizeSlop {
				return table, col, b.W, true
			}
		}
		return nil, nil, 0, false
	}
	rows := table.TableRows()
	if len(rows) == 0 {
		return nil, nil, 0, false
	}
	row := rows[0]
	rowX := r.X + row.Base().Bounds().X + ox
	for i, cell := range tree.CellNodes(row) {
		if i >= len(cols) {
			break
		}
		b := cell.Base().Bounds()
		edge := rowX + b.X + b.W
		if rtlNode(table) {
			edge = rowX + b.X
		}
		if math.Abs(x-edge) <= tableResizeSlop {
			return table, cols[i], b.W, true
		}
	}
	return nil, nil, 0, false
}

// pressTarget maps a hit inside a table cell to the cell, unless the hit is a
// control of its own: a button in a cell keeps its click, and the cell around it
// does not also select the row.
func pressTarget(hit tree.Node) tree.Node {
	if hit == nil {
		return nil
	}
	cell := cellAt(hit)
	if cell == nil || hit == cell {
		return hit
	}
	if c := comp(hit); c != nil && interactive(hit) {
		return hit
	}
	if hit.Base().Click.Len() > 0 {
		return hit
	}
	if !tableTarget(cell) {
		return hit
	}
	return cell
}

// rippleHost is the nearest node that asked for press feedback, so a press on
// one of its children starts the ripple on the surface that draws it.
func rippleHost(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if b := n.Base(); b.RippleSet() && b.WantsRipple() {
			return n
		}
	}
	return nil
}

// actionAt is the node a click at x,y activates: the hit itself when it has a
// handler or an interactive component, otherwise the nearest ancestor that
// does. A ripple on a child is feedback, not an action, so a label or icon
// inside an onClick row still presses the row. A disabled component stops the
// walk: its own press is swallowed rather than handed to an ancestor.
func (i *interactor) actionAt(n tree.Node, x, y float64) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if c := comp(n); c != nil && c.Disabled.Get() {
			return nil
		}
		if i.activatable(n, x, y) {
			return n
		}
	}
	return nil
}

// dragRegionAt reports whether n or an ancestor moves the window on a press.
func dragRegionAt(n tree.Node) bool {
	for ; n != nil; n = n.Base().Parent() {
		if d, ok := n.(interface{ DragRegion() bool }); ok && d.DragRegion() {
			return true
		}
	}
	return false
}

// resizeMargin is how close to the edge a borderless window starts resizing.
const resizeMargin = 6

// chromeHitTest tells the platform what a press at x,y means. A borderless
// window owns its title bar and edges, so the compositor is asked to move the
// window on a drag area and to resize it on the outer pixels; such a press
// never reaches the input layer, which is why nothing here has to track it.
func (i *interactor) chromeHitTest(x, y float64) platform.HitTest {
	hit := i.hit(x, y)
	// A real control wins over the frame: a window button parked in the corner
	// is still a button.
	if hit != nil && (i.clickable(hit, x, y) || fieldAt(hit) != nil || selectableAt(hit) != nil) {
		return platform.HitTestNormal
	}
	if i.resizeEdges {
		if e := i.resizeEdge(x, y); e != platform.HitTestNormal {
			return e
		}
	}
	if dragRegionAt(hit) {
		return platform.HitTestDrag
	}
	return platform.HitTestNormal
}

// resizeEdge maps a point in the outer ring of the window to the edge it grabs.
func (i *interactor) resizeEdge(x, y float64) platform.HitTest {
	w, h := i.windowW(), i.windowH()
	if w <= 0 || h <= 0 || x < 0 || y < 0 || x >= w || y >= h {
		return platform.HitTestNormal
	}
	left, right := x < resizeMargin, x >= w-resizeMargin
	top, bottom := y < resizeMargin, y >= h-resizeMargin
	switch {
	case top && left:
		return platform.HitTestResizeTopLeft
	case top && right:
		return platform.HitTestResizeTopRight
	case bottom && left:
		return platform.HitTestResizeBottomLeft
	case bottom && right:
		return platform.HitTestResizeBottomRight
	case top:
		return platform.HitTestResizeTop
	case bottom:
		return platform.HitTestResizeBottom
	case left:
		return platform.HitTestResizeLeft
	case right:
		return platform.HitTestResizeRight
	}
	return platform.HitTestNormal
}

// event logs one input event when DEBUG_UI is on. Pointer motion is left out on
// purpose: it fires at the display rate and would drown every other line.
func (i *interactor) event(name string, fields ...any) {
	if i.app == nil || !i.app.debugUI {
		return
	}
	logg().Debug(logCtx, "ui: input", append([]any{"event", name}, fields...)...)
}

func (i *interactor) MouseMove(x, y float64) {
	// The wheel has no position of its own, so it uses the last one seen.
	i.cursorX, i.cursorY = x, y
	i.pointerInside = true
	if i.modelDrag != nil {
		dx, dy := x-i.modelLastX, y-i.modelLastY
		if math.Hypot(x-i.modelStartX, y-i.modelStartY) > 3 {
			i.modelMoved = true
		}
		r := absoluteRect(i.modelDrag)
		if i.modelPan {
			i.modelDrag.PanPixels(dx, dy, r.W, r.H)
		} else {
			i.modelDrag.OrbitPixels(dx, dy)
		}
		i.modelLastX, i.modelLastY = x, y
		i.markDirty()
		return
	}
	if i.tipNode != nil && math.Hypot(x-i.tipX, y-i.tipY) > gestureSlop {
		i.stopTooltipTimer()
	}
	if i.splitDrag != nil {
		r := absoluteRect(i.splitNode)
		thick := i.splitDrag.DividerThickness()
		if i.splitDrag.Orientation.Get() == "vertical" {
			avail := maxf(r.H-thick, 0)
			i.splitDrag.SetRatio((y - r.Y - thick/2) / avail)
			i.pointer(platform.CursorResizeNS)
		} else {
			avail := maxf(r.W-thick, 0)
			ratio := (x - r.X - thick/2) / avail
			if i.splitDrag.RTL() {
				ratio = 1 - ratio
			}
			i.splitDrag.SetRatio(ratio)
			i.pointer(platform.CursorResizeEW)
		}
		return
	}
	if i.selDrag != nil {
		sel := i.selDrag
		if dy := y - i.selDragY; dy > 4 || dy < -4 {
			i.selDragMoved = true
		}
		if i.selDragMoved {
			rows := int(math.Round((i.selDragY - y) / tree.SelectRowHeight))
			scroll := i.selDragBase + rows
			if scroll < 0 {
				scroll = 0
			}
			visible := sel.VisibleRows
			if visible <= 0 {
				visible = tree.SelectMaxRows
			}
			if last := len(sel.Matches()) - visible; scroll > last {
				scroll = max(last, 0)
			}
			if scroll != sel.Scroll {
				sel.Scroll = scroll
				i.markDirty()
			}
		}
		return
	}
	if e := i.app.webviewAt(x, y); e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			e.view.ForwardPointer(platform.PointerMove, x-frame.X, y-frame.Y, 0, 0, 0, false)
		}
		return
	}
	if i.resizeCol != nil {
		w := i.resizeW + (x - i.resizeX)
		if rtlNode(i.resizeCol) {
			w = i.resizeW - (x - i.resizeX)
		}
		if w < tableResizeMin {
			w = tableResizeMin
		}
		i.resizeCol.SetWidthPixels(w)
		i.markDirty()
		i.pointer(platform.CursorResizeEW)
		return
	}
	if i.termSelOn && i.termSel != nil {
		i.termSelMoved = true
		if row, col, ok := i.terminalCellAt(i.termSel, x, y); ok {
			i.termSel.SelectionExtend(row, col)
		}
		return
	}
	if i.termMouse != nil {
		if mode := i.termMouse.MouseMode(); mode == 1002 || mode == 1003 {
			if row, col, ok := i.terminalCellAt(i.termMouse, x, y); ok {
				i.termMouseRow, i.termMouseCol = row, col
			}
			i.termMouse.WriteMouse(i.termMouseBtn, i.termMouseRow, i.termMouseCol, true, true)
		}
		return
	}
	if i.chartDrag != nil {
		c := i.chartDrag
		if math.Abs(x-i.chartDragStartX) >= 4 || math.Abs(y-i.chartDragStartY) >= 4 {
			i.chartDragMoved = true
		}
		if i.chartDragMoved {
			r := absoluteRect(i.chartDragNode)
			if c.Brushable.Get() && i.chartBrushAnchor >= 0 {
				if idx, ok := chartCategoryAt(c, r, x, y); ok {
					orig := c.OriginalCategory(idx)
					lo, hi := i.chartBrushAnchor, orig
					if lo > hi {
						lo, hi = hi, lo
					}
					c.SetBrushRange(lo, hi)
				}
			} else if c.Zoomable.Get() && c.Zoomed() {
				lay := paint.ChartLayoutOf(c, r)
				total := c.TotalCategories()
				n := i.chartPanHi - i.chartPanLo
				if n < 1 {
					n = 1
				}
				if lay.Plot.W > 0 {
					shift := int(math.Round((i.chartDragStartX - x) * float64(n) / lay.Plot.W))
					lo, hi := i.chartPanLo+shift, i.chartPanHi+shift
					if lo < 0 {
						lo, hi = 0, n
					}
					if hi > total {
						hi = total
						lo = total - n
					}
					c.SetZoomRange(lo, hi)
				}
			}
			i.updateChartHover(x, y)
			i.markDirty()
		}
		i.chartDragLastX = x
		return
	}
	if i.mapNode != nil {
		if m, ok := i.mapNode.(*tree.Map); ok {
			dx, dy := x-i.mapLastX, y-i.mapLastY
			if dx != 0 || dy != 0 {
				// A drag is not half of a double click, so a quick second press
				// after moving the map must not zoom.
				i.mapClickAt = time.Time{}
			}
			m.PanBy(dx, dy)
			i.markDirty()
		}
		i.mapLastX, i.mapLastY = x, y
		return
	}
	if i.scrollbar != nil {
		i.dragScrollbar(x, y)
		i.pointer(platform.CursorPointer)
		return
	}
	if i.pickNode != nil {
		if c := comp(i.pickNode); c != nil {
			if tp := timePickerAt(i.pickNode); tp != nil {
				i.pickAt(i.pickNode, c, tp, x, y)
			}
		}
		return
	}
	if i.colorNode != nil {
		i.dragColor(x, y)
		return
	}
	hit := i.hit(x, y)
	i.hoverSubmenus(hit)
	i.trackMouse(hit, x, y)
	i.updateCodeHover(hit, x, y)
	if i.seekNode != nil {
		if m, ok := tree.MediaNode(i.seekNode); ok {
			i.scrubTo(i.seekNode, m, x)
		}
		return
	}
	// Any movement over a player brings its bar back and restarts the clock
	// that hides it again.
	i.showMediaControls(mediaAt(hit))
	i.updateScrollHover(hit)
	i.updateSliderHover(hit, x, y)
	// A chart highlights the point under the pointer, which changes without the
	// hovered node changing.
	i.updateChartHover(x, y)
	if i.selecting && i.textSel != nil {
		i.pointer(platform.CursorText)
		a, _ := selRange(i.textSel)
		setSel(i.textSel, a, i.selIndexAt(i.textSel, x, y))
		i.markDirty()
		return
	}
	i.pointerAt(hit)
	if i.dragMove(x, y) {
		return
	}
	if i.gestureMove(x, y) {
		return
	}
	if i.selecting && i.textField != nil {
		if i.fieldTimer != nil &&
			(math.Abs(x-i.fieldPressX) > gestureSlop || math.Abs(y-i.fieldPressY) > gestureSlop) {
			i.stopFieldTimer()
		}
		// A touch emits a motion event at the press point itself; extending the
		// selection there would collapse the word a long press just selected.
		if x != i.dragX || y != i.dragY {
			i.dragX, i.dragY = x, y
			i.caretFromPoint(i.textField, x, y, true)
		}
		return
	}
	if i.dismissMove(x, y) {
		return
	}
	if i.routerMove(x, y) {
		return
	}
	if i.drawerMove(x, y) {
		return
	}
	if i.dragScroll(x, y) {
		return
	}
	if hit == i.hover && !i.dragging {
		return
	}
	i.hover = hit
	changed := false
	i.tree.Walk(func(n tree.Node) {
		want := isDescendantOf(hit, n)
		// A plain element can carry a state modifier too, so it follows the
		// pointer even when it is not a control.
		if n.Base().StateHover() != want {
			n.Base().SetStateHover(want)
			n.Base().MarkDirty(tree.DirtyPaint)
			changed = true
		}
		c := comp(n)
		if c == nil {
			return
		}
		// A tooltip is not a control, so it takes no focus and no press, but it
		// follows the pointer the way a control does: its hint is shown while
		// any part of the child under it is hovered.
		want = want && (interactive(n) || n.Kind() == "Tooltip")
		if c.Hover != want {
			c.Hover = want
			c.Base().MarkDirty(tree.DirtyPaint)
			changed = true
		}
	})
	if i.dragging {
		i.drag(x, y)
	}
	if changed {
		i.markDirty()
	}
}

// trackMouse reports the pointer to the GestureDetectors under it: enter for the
// ones it just reached, leave for the ones it left, and a move for every one it
// is over. The chain is innermost first, so a nested detector hears before its
// parent on the way in and after it on the way out.
func (i *interactor) trackMouse(hit tree.Node, x, y float64) {
	var chain []*tree.GestureDetector
	for n := hit; n != nil; n = n.Base().Parent() {
		if g, ok := n.(*tree.GestureDetector); ok {
			chain = append(chain, g)
		}
	}
	ev := tree.MouseEvent{X: x, Y: y}
	for _, g := range i.mouseNodes {
		if !hasMouseNode(chain, g) {
			g.MouseLeave.Emit(ev)
		}
	}
	for k := len(chain) - 1; k >= 0; k-- {
		if g := chain[k]; !hasMouseNode(i.mouseNodes, g) {
			g.MouseEnter.Emit(ev)
		}
	}
	for _, g := range chain {
		g.MouseMove.Emit(ev)
	}
	i.mouseNodes = append(i.mouseNodes[:0], chain...)
}

// hasMouseNode reports whether g is in chain.
func hasMouseNode(chain []*tree.GestureDetector, g *tree.GestureDetector) bool {
	for _, c := range chain {
		if c == g {
			return true
		}
	}
	return false
}

// pointer sets the native pointer shape when a driver is attached.
func (i *interactor) pointer(c platform.Cursor) {
	if i.setCursor != nil {
		i.setCursor(c)
	}
}

// cursorFor resolves the CSS `cursor` a node or its nearest ancestor declares.
// "auto" and an unset property are the framework's own affordance, so they
// report false and pointerAt falls through to the M3 shapes.
func cursorFor(hit tree.Node) (platform.Cursor, bool) {
	for n := hit; n != nil; n = n.Base().Parent() {
		name := n.Base().Cursor()
		if name == "" {
			continue // unset inherits from the parent, like CSS
		}
		if name == "auto" {
			// An explicit auto asks for the framework's own shape again instead
			// of inheriting an ancestor's choice.
			return 0, false
		}
		switch name {
		case "default", "context-menu", "help", "zoom-in", "zoom-out", "alias", "copy":
			// SDL has no shape for these; a browser falls back to the arrow for
			// a cursor the system lacks, and so do we.
			return platform.CursorArrow, true
		case "none":
			return platform.CursorNone, true
		case "pointer":
			return platform.CursorPointer, true
		case "progress":
			return platform.CursorProgress, true
		case "wait":
			return platform.CursorWait, true
		case "text", "vertical-text":
			return platform.CursorText, true
		case "cell", "crosshair":
			return platform.CursorCrosshair, true
		case "move", "grab", "grabbing", "all-scroll":
			return platform.CursorMove, true
		case "no-drop", "not-allowed":
			return platform.CursorNotAllowed, true
		case "col-resize", "ew-resize":
			return platform.CursorResizeEW, true
		case "row-resize", "ns-resize":
			return platform.CursorResizeNS, true
		case "n-resize":
			return platform.CursorResizeN, true
		case "e-resize":
			return platform.CursorResizeE, true
		case "s-resize":
			return platform.CursorResizeS, true
		case "w-resize":
			return platform.CursorResizeW, true
		case "ne-resize":
			return platform.CursorResizeNE, true
		case "nw-resize":
			return platform.CursorResizeNW, true
		case "se-resize":
			return platform.CursorResizeSE, true
		case "sw-resize":
			return platform.CursorResizeSW, true
		case "nesw-resize":
			return platform.CursorResizeNESW, true
		case "nwse-resize":
			return platform.CursorResizeNWSE, true
		}
	}
	return 0, false
}

// pointerAt picks the shape M3 shows: an I-beam over text a reader can edit or
// select, a pointing hand over anything clickable. An element's own `cursor`
// wins over both, the way CSS does.
func (i *interactor) pointerAt(hit tree.Node) {
	if hit == nil {
		i.pointer(platform.CursorArrow)
		return
	}
	if i.resizeCol != nil {
		i.pointer(platform.CursorResizeEW)
		return
	}
	if _, _, _, ok := tableResizeAt(hit, i.cursorX, i.cursorY); ok {
		i.pointer(platform.CursorResizeEW)
		return
	}
	if sv, ok := hit.(*tree.SplitView); ok {
		if _, div, _ := sv.Panes(absoluteRect(sv)); div.Contains(i.cursorX, i.cursorY) {
			if sv.Orientation.Get() == "vertical" {
				i.pointer(platform.CursorResizeNS)
			} else {
				i.pointer(platform.CursorResizeEW)
			}
			return
		}
	}
	if c, ok := cursorFor(hit); ok {
		i.pointer(c)
		return
	}
	if tableTarget(hit) {
		i.pointer(platform.CursorPointer)
		return
	}
	if n := mediaAt(hit); n != nil {
		if m, ok := tree.MediaNode(n); ok && m.Controls.Get() {
			i.pointer(platform.CursorPointer)
			return
		}
	}
	if codeCopyAt(hit, i.cursorX, i.cursorY) != nil {
		i.pointer(platform.CursorPointer)
		return
	}
	if _, _, _, ok := colorFieldAt(hit, i.cursorX, i.cursorY); ok {
		i.pointer(platform.CursorText)
		return
	}
	if n, _, ok := colorAt(hit, i.cursorX, i.cursorY); ok && n != nil {
		i.pointer(platform.CursorCrosshair)
		return
	}
	if term := terminalAt(hit); term != nil {
		if row, col, ok := i.terminalCellAt(term, i.cursorX, i.cursorY); ok {
			grid := term.Grid()
			if term.LinkAt(grid.Rows, row, col) != "" {
				i.pointer(platform.CursorPointer)
				return
			}
		}
		i.pointer(platform.CursorText)
		return
	}
	if selectableAt(hit) != nil {
		i.pointer(platform.CursorText)
		return
	}
	if nf := numberFieldAt(hit); nf != nil {
		if !nf.Disabled.Get() && !nf.ReadOnly.Get() {
			r := paint.TextFieldBox(absoluteRect(nf), nf.Supporting.Get() != "")
			up, down := nf.SteppersDir(r, i.windowRTL())
			if up.Contains(i.cursorX, i.cursorY) || down.Contains(i.cursorX, i.cursorY) {
				i.pointer(platform.CursorPointer)
				return
			}
		}
	}
	if f := fieldAt(hit); f != nil {
		if !f.Disabled.Get() {
			i.pointer(platform.CursorText)
			return
		}
		i.pointer(platform.CursorArrow)
		return
	}
	if m := mapAt(hit); m != nil && !m.DisablePan.Get() {
		i.pointer(platform.CursorMove)
		return
	}
	if i.actionAt(hit, i.cursorX, i.cursorY) != nil {
		i.pointer(platform.CursorPointer)
		return
	}
	i.pointer(platform.CursorArrow)
}

func (i *interactor) MouseDown(x, y float64, button int, shift bool) {
	if e := i.app.webviewAt(x, y); e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			// focusWebview also turns SDL's text input on; assigning the field
			// directly would leave committed text undelivered.
			i.app.focusWebview(e)
			i.app.pressWebview = e
			e.view.ForwardPointer(platform.PointerDown, x-frame.X, y-frame.Y, button, 0, 0, shift)
			// The press focuses the field in the page; ask for text input again
			// in case GTK took it during that focus change.
			i.app.reassertTextInput()
			return
		}
	}
	if i.app.focusedWebview != nil {
		// A press outside the native view returns the keyboard to the design.
		i.app.blurWebview()
	}
	// A release that never arrived leaves the entry behind; the next press is
	// not part of that drag.
	i.app.pressWebview = nil
	i.event("MouseDown", "x", x, "y", y, "button", button, "shift", shift)
	i.cursorX, i.cursorY = x, y
	i.pointerInside = true
	if button == 0 && i.pressSelMenu(x, y) {
		return
	}
	hit := i.hit(x, y)
	if m, ok := hit.(*tree.Model3D); ok && (button == 0 || button == 1 || button == 2) {
		i.modelDrag = m
		i.modelPan = button != 0 || shift
		i.modelMoved = false
		i.modelStartX, i.modelStartY = x, y
		i.modelLastX, i.modelLastY = x, y
		if button == 0 {
			i.setKbd(hit)
		}
		return
	}
	if button == 0 {
		i.hidePinnedTooltip()
		i.armTooltip(hit, x, y)
	}
	i.dismissNode = nil
	i.dismissMoved = false
	i.drawerNode, i.drawerMoved, i.drawerScrim = nil, false, false
	i.drawerHit, i.drawerDir = nil, 0
	if button == 0 {
		i.dismissNode = dismissibleAt(hit)
		i.dismissStartX, i.dismissStartY = x, y
		if dw, ok := hit.(*tree.DrawerWrapper); ok && dw.BlocksContent() {
			i.drawerNode = dw
			i.drawerHit = hit
			i.drawerStartX, i.drawerStartY = x, y
			i.drawerStartProgress = dw.Progress
			i.drawerMoved = false
			i.drawerScrim = true
			i.pressed = nil
			i.dragging = false
			i.scrolled = false
			i.scrollNode = nil
			i.markDirty()
			return
		}
	}
	if button == 2 {
		if cm := contextMenuAt(hit); cm != nil {
			i.openContextMenu(cm, x, y)
			i.pressed = nil
			i.dragging = false
			i.markDirty()
			return
		}
	}
	if button == 0 {
		if cp, ok := hit.(*tree.CommandPalette); ok && cp.Shown.Get() {
			i.closeMenusOutside(hit)
			i.setKbd(hit)
			i.pressed = hit
			i.dragging = false
			i.scrolled = false
			hit.Base().SetStatePressed(true)
			if c := comp(hit); c != nil {
				c.Pressed = true
			}
			i.markDirty()
			return
		}
		i.closeMenusOutside(hit)
		i.armContextMenu(hit, x, y)
		// A press on a split view's divider drags it, and nothing else.
		if sv, ok := hit.(*tree.SplitView); ok {
			if _, div, _ := sv.Panes(absoluteRect(hit)); div.Contains(x, y) {
				i.splitDrag, i.splitNode = sv, hit
				return
			}
		}
		// A press on an open list starts a drag of that list; a release without
		// movement is a tap on the row under it.
		if sel, ok := hit.(*tree.Select); ok && sel.Shown.Get() {
			panel, rows := sel.Panel(absoluteRect(hit),
				tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()})
			if rows > 0 && panel.Contains(x, y) {
				i.selDrag, i.selDragNode = sel, hit
				i.selDragY, i.selDragBase, i.selDragMoved = y, sel.Scroll, false
				i.setKbd(hit)
				return
			}
		}
		i.closeSelectsOutside(hit)
		i.clickOutside(hit, x, y)
	}
	// A press on a resizable table column's border starts a width drag before
	// the scrollbar, a cell selection or a sort can claim it.
	if button == 0 {
		if _, col, width, ok := tableResizeAt(hit, x, y); ok {
			i.resizeCol = col
			i.resizeX = x
			i.resizeW = width
			i.pressed = nil
			i.dragging = false
			i.selecting = false
			i.textField = nil
			i.scrollNode = nil
			i.scrollbar = nil
			i.pointer(platform.CursorResizeEW)
			return
		}
	}
	i.pressX, i.pressY = x, y
	if term := terminalAt(hit); term != nil && button <= 2 {
		i.setKbd(term)
		i.termSelMoved = false
		if row, col, ok := i.terminalCellAt(term, x, y); ok {
			if term.MouseReporting() {
				term.WriteMouse(button, row, col, true, false)
				i.termMouse, i.termMouseBtn = term, button
				i.termMouseRow, i.termMouseCol = row, col
				i.markDirty()
				return
			}
			if button == 0 {
				term.SelectionStart(row, col)
				i.termSel, i.termSelOn = term, true
				i.markDirty()
				return
			}
		}
	}
	i.pressed = nil
	i.dragging = false
	i.scrolled = false
	i.textField = nil
	i.selecting = false
	i.clearTextSelection()
	i.dragFromX, i.dragFromY = x, y
	i.dragLastX, i.dragLastY = x, y
	i.dragMoveAt = time.Now()
	i.dragVel, i.dragVelAt = 0, time.Time{}
	i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
	i.scrollNode = nil
	// A press on a visible scrollbar grabs the thumb before anything else: the
	// bar is drawn on top of the content, so it has to receive the press first.
	if button == 0 {
		if n, axis, in := i.scrollbarAt(x, y); n != nil {
			i.scrollbar = n
			i.scrollbarAxis = axis
			i.scrollbarIn = in
			thumb, _ := n.Base().ScrollbarThumbFor(in, axis)
			if i.scrollbarAxis == tree.AxisX {
				i.scrollbarGrab = x - thumb.X
			} else {
				i.scrollbarGrab = y - thumb.Y
			}
			i.showScrollbar(n)
			return
		}
	}
	// A map takes the press itself: its pan is a drag, not a click, so it must
	// not start a ripple, a gesture detector or a scroll. A second press on the
	// same spot zooms in; a press on a map that disabled panning falls through,
	// which leaves the page scrollable under it.
	if button == 0 && hit != nil {
		if m := mapAt(hit); m != nil {
			dbl := !i.mapClickAt.IsZero() && time.Since(i.mapClickAt) < gestureDoubleTap &&
				math.Hypot(x-i.mapClickX, y-i.mapClickY) < gestureSlop
			i.mapClickAt, i.mapClickX, i.mapClickY = time.Now(), x, y
			if dbl && !m.DisableZoom.Get() {
				ar := absoluteRect(m)
				m.ZoomAt(x-ar.X, y-ar.Y, 1)
				i.mapClickAt = time.Time{}
				i.markDirty()
				return
			}
			if !m.DisablePan.Get() {
				i.setFocus(nil)
				i.setKbd(m)
				i.scrollNode = nil
				// The press lands on an overlay (a Geom covers the map), but the
				// drag belongs to the Map; storing the hit made MouseMove's
				// *Map assertion fail and the pan silently stopped.
				i.mapNode, i.mapLastX, i.mapLastY = m, x, y
				i.pointer(platform.CursorMove)
				return
			}
		}
	}
	// A chart with zoom panning active or brush mode takes the press as a
	// drag; a press that does not move still selects the point on release.
	if button == 0 && hit != nil {
		if c := chartCore(hit); c != nil {
			wantDrag := c.Brushable.Get() || (c.Zoomable.Get() && c.Zoomed())
			if wantDrag {
				i.setFocus(nil)
				i.setKbd(hit)
				i.scrollNode = nil
				i.chartDrag = c
				i.chartDragNode = hit
				i.chartDragStartX, i.chartDragStartY = x, y
				i.chartDragLastX = x
				i.chartDragMoved = false
				i.chartPanLo, i.chartPanHi = c.ZoomRange()
				i.chartBrushAnchor = -1
				if c.Brushable.Get() {
					if idx, ok := chartCategoryAt(c, absoluteRect(hit), x, y); ok {
						i.chartBrushAnchor = c.OriginalCategory(idx)
					}
				}
				i.pointer(platform.CursorMove)
				return
			}
		}
	}
	if button == 0 {
		if m := mediaAt(hit); m != nil {
			// A press is intent, so the bar comes back even if the pointer has
			// not moved since it hid.
			i.showMediaControls(m)
			if i.pressMediaBar(m, x, y) || i.pressFullscreenMedia(m) {
				return
			}
		}
	}
	if button == 0 {
		if nf := numberFieldAt(hit); nf != nil {
			r := paint.TextFieldBox(absoluteRect(nf), nf.Supporting.Get() != "")
			up, down := nf.SteppersDir(r, i.windowRTL())
			switch {
			case up.Contains(x, y):
				i.nudgeNumber(nf, 1)
				return
			case down.Contains(x, y):
				i.nudgeNumber(nf, -1)
				return
			}
		}
	}
	field := fieldAt(hit)
	// A press in a scroll area can become a drag; a slider keeps the pointer,
	// and so does a text field, where the drag selects text.
	if hit != nil && hit.Kind() != "Slider" && field == nil {
		i.scrollNode = scrollableAt(hit)
	}

	// A selectable Text starts a selection drag before any container click:
	// reading a paragraph should not also press the card around it. The press
	// consumes the gesture, so MouseUp has nothing to activate.
	// A code block's copy button sits inside its selectable text, so it is
	// checked before the selection starts: the press copies and stops.
	if code := codeCopyAt(hit, x, y); code != nil && button == 0 {
		i.textSel = nil
		i.setFocus(nil)
		i.setKbd(nil)
		i.putClipboard(code.Source())
		// The button answers the press the way every other tappable surface
		// does: a ripple from the pointer, clipped to the button by paint.
		i.startRipple(code.Base().Node(), x, y)
		i.markDirty()
		return
	}

	if t := selectableAt(hit); t != nil && button == 0 && field == nil {
		i.setFocus(nil)
		i.setKbd(nil)
		i.scrollNode = nil
		i.pressTextNode(t, x, y, shift)
		return
	}

	// Text fields take focus wherever the press lands inside them. Only the
	// primary button moves the caret or starts a selection drag.
	if field != nil {
		i.setKbd(field.Base().Node())
		i.setFocus(field)
		if of, ok := field.Base().Node().(*tree.OTPField); ok && button == 0 {
			r := paint.TextFieldBox(absoluteRect(of), field.Supporting.Get() != "")
			if cell := of.CellAtDir(r, x, i.windowRTL()); cell >= 0 {
				field.Caret = minInt(cell, len(of.Text.Get()))
			}
			field.ResetCaretBlink()
			field.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return
		}
		if button == 0 {
			i.textField = field
			i.selecting = true
			i.dragX, i.dragY = x, y
			i.pressText(field, x, y, shift)
			i.armFieldLongPress(field, x, y)
		}
		return
	}
	i.setFocus(nil)
	i.setKbd(focusableAt(hit))

	if hit == nil {
		return
	}
	// The picker's hex field is a text field inside the card: focus it, put the
	// caret where the press landed, and drag a selection from there.
	if button == 0 {
		if n, c, cp, ok := colorFieldAt(hit, x, y); ok {
			i.scrollNode = nil
			i.setKbd(n)
			i.beginColorHex(cp, false)
			c.FocusRing = false
			i.textField = c
			i.selecting = true
			i.dragX = x
			i.pressText(c, x, y, shift)
			return
		}
	}
	// The dial is dragged, not clicked once: the press moves the hand to the
	// pointer and every move follows, so any minute is reachable.
	if button == 0 {
		if n, c, tp := i.pickDialAt(hit, x, y); n != nil && !readOnly(c) {
			i.setKbd(n)
			i.pickNode, i.pickField = n, c.PickerField
			i.resetPick(tp)
			i.pickAt(n, c, tp, x, y)
			return
		}
	}
	// A colour picker's square and hue bar are dragged the same way: the press
	// picks the point and every move follows, clamped to that control.
	if button == 0 {
		if n, mode, ok := colorAt(hit, x, y); ok && !readOnly(comp(n)) {
			i.scrollNode = nil
			i.setKbd(n)
			i.colorNode, i.colorMode = n, mode
			i.dragColor(x, y)
			return
		}
	}
	if button == 0 {
		if r := routerAt(hit); r != nil {
			i.routerNode = r
			i.routerHit = hit
			i.routerStartX, i.routerStartY = x, y
			i.routerStartProgress = 0
			i.routerMoved = false
			i.routerVel, i.routerVelAt = 0, time.Time{}
			i.routerLastX, i.routerLastAt = x, time.Now()
		}
		if dw := drawerWrapperAt(hit); dw != nil && !drawerSwipeBlocked(hit, dw) {
			i.drawerNode = dw
			i.drawerHit = hit
			i.drawerStartX, i.drawerStartY = x, y
			i.drawerStartProgress = dw.Progress
			i.drawerMoved = false
			i.drawerScrim = false
			i.drawerDir = 0
		}
		i.armGesture(hit, x, y)
		i.armDrag(hit, x, y)
	}
	// A press inside a table cell selects its row; a control in the cell keeps
	// its own click.
	hit = pressTarget(hit)
	// A detector with a click handler owns its whole area: a press on a child
	// that is not itself a control belongs to the detector.
	if i.pressed == nil {
		if g, gn := gestureAt(hit); g != nil && g.Base().Click.Len() > 0 {
			i.pressed = gn
			gn.Base().SetStatePressed(true)
			gn.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	// A press on a child belongs to the nearest node that has an action when
	// the child itself has none: `onClick` on a Row must answer a press on its
	// label or icon. A ripple-only child is feedback, not an action, so the
	// action still bubbles to its parent; only a child with its own handler
	// stops it. With no action anywhere, a ripple surface takes the press so a
	// card still answers on its empty space.
	if !i.activatable(hit, x, y) && selectableAt(hit) == nil {
		if action := i.actionAt(hit, x, y); action != nil {
			hit = action
		} else if !i.clickable(hit, x, y) {
			if host := rippleHost(hit); host != nil {
				hit = host
			}
		}
	}
	if i.clickable(hit, x, y) {
		// An explicit `focusable: false` also keeps a press from moving focus;
		// an unwritten control keeps the click-to-focus it always had.
		if !hit.Base().PropWritten("focusable") || hit.Base().Focusable() {
			i.setKbd(hit)
		}
		i.pressed = hit
		hit.Base().SetStatePressed(true)
		hit.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(hit); c != nil {
			c.Pressed = true
			c.Base().MarkDirty(tree.DirtyPaint)
			if hit.Kind() == "Slider" && !readOnly(c) {
				i.dragging = true
				i.grabSlider(hit, x, y)
				i.drag(x, y)
				i.markDirty()
				return
			}
		}
		// Every element can carry the press feedback, not only a component; paint
		// draws it when the element asks for one.
		i.startRipple(hit, x, y)
		i.markDirty()
		return
	}
	// Tapping a container selects its nearest selectable child.
	if sel := selectableChildAt(i.tree, hit); sel != nil {
		i.pressed = sel
		sel.Base().SetStatePressed(true)
		sel.Base().MarkDirty(tree.DirtyPaint)
	}
	_ = button
}

func (i *interactor) MouseUp(x, y float64, button int) {
	i.stopTooltipTimer()
	if m := i.modelDrag; m != nil {
		moved, pan := i.modelMoved, i.modelPan
		i.modelDrag, i.modelMoved, i.modelPan = nil, false, false
		if !moved && !pan {
			r := absoluteRect(m)
			m.Pick(x-r.X, y-r.Y, r.W, r.H)
		}
		i.markDirty()
		return
	}
	if e := i.app.pressWebview; e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			e.view.ForwardPointer(platform.PointerUp, x-frame.X, y-frame.Y, button, 0, 0, false)
		}
		// The engine focuses the clicked field between the press and the
		// release, and asking for text input again after it keeps it here.
		i.app.reassertTextInput()
		i.app.pressWebview = nil
		return
	}
	if i.splitDrag != nil {
		i.splitDrag, i.splitNode = nil, nil
		return
	}
	if i.selDrag != nil {
		sel, node, moved := i.selDrag, i.selDragNode, i.selDragMoved
		i.selDrag, i.selDragNode, i.selDragMoved = nil, nil, false
		if !moved {
			i.selectActivate(node, sel, x, y)
		}
		return
	}
	if i.chartDrag != nil {
		c, node := i.chartDrag, i.chartDragNode
		moved, anchor := i.chartDragMoved, i.chartBrushAnchor
		i.chartDrag, i.chartDragNode = nil, nil
		i.chartBrushAnchor = -1
		if !moved {
			i.selectChartPoint(node, x, y)
		} else if c.Brushable.Get() && anchor >= 0 {
			if lo, hi, ok := c.BrushSelection(); ok {
				c.BrushEvent.Emit([2]int{lo, hi})
			}
		}
		i.markDirty()
		return
	}
	i.stopMenuTimer()
	i.event("MouseUp", "x", x, "y", y, "button", button)
	if i.menuLong {
		i.menuLong = false
		i.endPress()
		i.markDirty()
		return
	}
	if i.dragActive {
		i.finishDrag(true)
		i.endPress()
		return
	}
	i.dragCandidate = nil
	i.dragNode = nil
	if i.resizeCol != nil {
		i.resizeCol = nil
		i.cursorX, i.cursorY = x, y
		i.pointerAt(i.hit(x, y))
		i.markDirty()
		return
	}
	if i.termMouse != nil {
		row, col := i.termMouseRow, i.termMouseCol
		if r, c, ok := i.terminalCellAt(i.termMouse, x, y); ok {
			row, col = r, c
		}
		i.termMouse.WriteMouse(i.termMouseBtn, row, col, false, false)
		i.termMouse = nil
		i.markDirty()
		return
	}
	if i.termSelOn {
		term := i.termSel
		i.termSelOn = false
		i.termSel = nil
		if button == 0 && !i.termSelMoved && term != nil {
			if row, col, ok := i.terminalCellAt(term, x, y); ok {
				grid := term.Grid()
				if link := term.LinkAt(grid.Rows, row, col); link != "" {
					i.openLink(link)
				}
			}
		}
		i.markDirty()
		return
	}
	if i.colorNode != nil {
		n := i.colorNode
		i.colorNode = nil
		defer i.endPress()
		if c := comp(n); c != nil {
			c.Submit.Emit(c.Text.Get())
		}
		i.markDirty()
		return
	}
	if i.pickNode != nil {
		n := i.pickNode
		i.pickNode = nil
		defer i.endPress()
		if c := comp(n); c != nil {
			if tp := timePickerAt(n); tp != nil {
				i.finishPick(n, c, tp)
			}
		}
		return
	}
	i.finishSeek()
	swallow := i.gestureRelease(x, y)
	defer i.endPress()
	if i.pressed == nil {
		i.dragging = false
		return
	}
	target := i.pressed
	target.Base().SetStatePressed(false)
	target.Base().MarkDirty(tree.DirtyPaint)
	c := comp(target)
	if c != nil && c.Pressed {
		c.Pressed = false
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.dragging = false
	if swallow {
		// A double tap or a long press already answered the press; the click it
		// would otherwise become is suppressed.
		i.markDirty()
		return
	}

	hit := i.hit(x, y)
	if target.Kind() == "Slider" && !readOnly(c) {
		i.markDirty()
		return
	}
	if !isDescendantOf(hit, target) && hit != target {
		return // press and release must land on the same component
	}

	i.activate(target, c, x, y)
	_ = button
}

// endPress drops the state one press owns, however the press ended: a click, a
// picker drag, a swallowed gesture. A scrollNode left behind is the one that
// bites: every later move would drag the page as if the button were still down.
func (i *interactor) endPress() {
	i.finishDismiss()
	i.finishRouter()
	i.finishDrawer()
	i.finishRefresh()
	if i.scrolled && i.scrollNode != nil {
		if !i.startDragCoast() {
			i.settleSnap(i.scrollNode, tree.AxisNone)
		}
	}
	i.dragMoveAt, i.dragVelAt = time.Time{}, time.Time{}
	i.dragVel = 0
	i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
	// A thumb that was pulled and let go settles the same way a drag does.
	if i.scrollbar != nil {
		i.settleSnap(i.scrollbar, i.scrollbarAxis)
	}
	if i.pressed != nil {
		i.pressed.Base().SetStatePressed(false)
		i.pressed.Base().MarkDirty(tree.DirtyPaint)
	}
	i.pressed = nil
	i.dragging = false
	i.scrollNode = nil
	i.scrolled = false
	i.textField = nil
	i.selecting = false
	i.stopFieldTimer()
	i.scrollbar = nil
	i.mapNode = nil
	i.chartDrag, i.chartDragNode = nil, nil
	i.chartBrushAnchor = -1
}

// activate runs the component's click behaviour.
func (i *interactor) activate(n tree.Node, c *tree.Component, x, y float64) {
	// A handler may open or close a command palette; move keyboard focus before
	// the next event, so the platform text input is on for the first character.
	defer i.syncPaletteFocus()
	i.clearFormError(n)
	// A link takes the click before the node's own handler: a run is what the
	// reader pointed at, and the paragraph around it is not the target.
	if link, ok := i.linkAt(n, x, y); ok {
		i.clickLink(n, link)
		i.markDirty()
		return
	}
	if c == nil {
		// A plain node with a click handler (a scrim, a custom hit area).
		n.Base().Click.Emit(tree.ClickEvent{X: x, Y: y, Button: 0})
		i.markDirty()
		return
	}
	if c.Disabled.Get() {
		return
	}
	switch n.Kind() {
	case "Checkbox", "Switch":
		if readOnly(c) {
			break
		}
		c.Checked.Set(!c.Checked.Get())
		c.Toggle.Emit(c.Checked.Get())
	case "RadioButton":
		if readOnly(c) {
			break
		}
		if !c.Checked.Get() {
			c.Checked.Set(true)
			c.Toggle.Emit(true)
		}
	case "Chip":
		if c.Variant.Get() == "filter" || c.Variant.Get() == "input" {
			c.Selected.Set(!c.Selected.Get())
			c.Toggle.Emit(c.Selected.Get())
		}
	case "Tab":
		// Tabs are a radio group: picking one clears its siblings, so the
		// underline and the label colour cannot disagree.
		if p := n.Base().Parent(); p != nil {
			for idx, kid := range p.Base().Kids() {
				if kid.Base() == n.Base() {
					if pc := comp(p); pc != nil {
						pc.SelectedIndex = idx
						pc.Select.Emit(idx)
					}
					continue
				}
				if kc := comp(kid.Node()); kc != nil && kc.Selected.Get() {
					kc.Selected.Set(false)
				}
			}
		}
		c.Selected.Set(true)
	case "MenuItem", "ListItem":
		if p := n.Base().Parent(); p != nil {
			if pc := comp(p); pc != nil {
				for idx, kid := range p.Base().Kids() {
					if kid.Base() == n.Base() {
						pc.SelectedIndex = idx
						pc.Select.Emit(idx)
					}
				}
			}
		}
		if n.Kind() == "MenuItem" {
			if mi, ok := n.(*tree.MenuItem); ok && mi.Panel != nil {
				// A submenu row opens its branch; the panel's items are the
				// actions that end the menu.
				if !mi.Open.Get() {
					mi.Open.Set(true)
					i.markDirty()
				}
				return
			}
			// A menu item is the end of the menu it was picked from.
			i.closeAllMenus()
		}
	case "MenuButton":
		if mb, ok := n.(*tree.MenuButton); ok && !c.Disabled.Get() {
			i.toggleMenuButton(mb)
		}
	case "CommandPalette":
		if cp, ok := n.(*tree.CommandPalette); ok {
			i.paletteClick(cp, x, y)
		}
		return
	case "SegmentedButton":
		i.activateSegment(n, c)
	case "TableColumn":
		i.toggleSort(n)
	case "TableCell":
		if cell, ok := n.(*tree.TableCell); ok {
			if tt, row := tree.TreeTableOfCell(cell); tt != nil {
				i.treeTableCellActivate(tt, row, cell, x, y)
			} else {
				i.selectRow(n)
				if cell.Editable.Get() {
					i.startCellEdit(cell)
				}
			}
		}
	case "LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart", "GaugeChart",
		"CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart":
		i.selectChartPoint(n, x, y)
	case "SankeyChart":
		i.selectSankeyPoint(n, x, y)
	case "NavigationItem":
		i.activateDestination(n, c)
	case "DatePicker":
		if !readOnly(c) {
			i.pickDate(n, c, x, y)
		}
	case "DateRangePicker":
		if !readOnly(c) {
			i.pickDateRange(n, c, x, y)
		}
	case "TimePicker":
		if !readOnly(c) {
			i.pickTime(n, c, x, y)
		}
	case "ColorPicker":
		if !readOnly(c) {
			i.pickColorAction(n, x, y)
		}
	case "Select":
		if sel, ok := n.(*tree.Select); ok && !readOnly(c) {
			i.selectActivate(n, sel, x, y)
		}
	case "Snackbar":
		// Only the action label does anything; a press on the message itself
		// is not an action.
		if sn, ok := n.(*tree.Snackbar); ok && sn.Action.Get() != "" &&
			sn.ActionRect.Contains(x, y) {
			sn.ActionClick.Emit(sn.Action.Get())
		}
	case "Banner":
		if bn, ok := n.(*tree.Banner); ok && bn.Action.Get() != "" &&
			bn.ActionRect.Contains(x, y) {
			bn.ActionClick.Emit(bn.Action.Get())
		}
	case "TreeItem":
		if ti, ok := n.(*tree.TreeItem); ok && !c.Disabled.Get() {
			r := absoluteRect(n)
			if y >= r.Y && y < r.Y+tree.TreeItemHeader {
				arrowZone := x-r.X < 36
				if i.windowRTL() {
					arrowZone = r.Right()-x < 36
				}
				if ti.HasChildren() && arrowZone {
					c.Expanded.Set(!c.Expanded.Get())
					c.Toggle.Emit(c.Expanded.Get())
				} else {
					i.selectTreeItem(n, c)
				}
			}
		}
	case "Rating":
		if rt, ok := n.(*tree.Rating); ok && !readOnly(c) {
			r := absoluteRect(n)
			at := x - r.X
			if i.windowRTL() {
				at = r.Right() - x
			}
			star := int(at / (tree.RatingStar + tree.RatingGap))
			if star < 0 {
				star = 0
			}
			if star >= rt.StarCount() {
				star = rt.StarCount() - 1
			}
			rt.SetRating(star + 1)
		}
	case "Accordion":
		if acc, ok := n.(*tree.Accordion); ok && !c.Disabled.Get() {
			r := absoluteRect(n)
			if y >= r.Y && y < r.Y+acc.HeaderHeight() {
				acc.Expanded.Set(!acc.Expanded.Get())
				c.Toggle.Emit(acc.Expanded.Get())
			}
		}
	case "Pagination":
		if pg, ok := n.(*tree.Pagination); ok {
			if btn := pg.ButtonAtDir(absoluteRect(n), x, y, i.windowRTL()); btn != nil {
				switch btn.Index {
				case tree.PrevButton:
					pg.SetPage(pg.CurrentPage() - 1)
				case tree.NextButton:
					pg.SetPage(pg.CurrentPage() + 1)
				case tree.GapButton:
				default:
					pg.SetPage(btn.Index)
				}
			}
		}
	case "TransferList":
		if tl, ok := n.(*tree.TransferList); ok && !readOnly(c) {
			i.transferActivate(n, tl, x, y)
		}
	case "Step":
		if step, ok := n.(*tree.Step); ok {
			if st, idx := step.ParentStepper(); st != nil {
				st.SelectStep(idx, step.Disabled.Get())
			}
		}
	}
	c.Click.Emit(tree.ClickEvent{X: x, Y: y})
	i.markDirty()
}

// mediaRect is a player's box in window coordinates. A fullscreen video is the
// whole window rather than its own little box in the tree.
func (i *interactor) mediaRect(n tree.Node) tree.Rect {
	if v, ok := n.(*tree.Video); ok && v.Fullscreen.Get() {
		return tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()}
	}
	return absoluteRect(n)
}

// mapAt returns the Map at or above n.
func mapAt(n tree.Node) *tree.Map {
	for ; n != nil; n = n.Base().Parent() {
		if m, ok := n.(*tree.Map); ok {
			return m
		}
	}
	return nil
}

// mediaAt returns the Audio or Video at or above n.
func mediaAt(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if _, ok := tree.MediaNode(n); ok {
			return n
		}
	}
	return nil
}

// hideMediaCursor hides the pointer while a video plays untouched: a picture is
// watched, not pointed at. Only the video under the pointer counts, and the next
// move brings the cursor back through pointerAt.
func (i *interactor) hideMediaCursor(n tree.Node) {
	if i.hover == nil || n == nil || mediaAt(i.hover) != n {
		return
	}
	if _, ok := n.(*tree.Video); !ok {
		return
	}
	i.pointer(platform.CursorNone)
}

// showMediaControls brings a player's bar back and restarts the idle clock that
// hides it again. The ui layer advances that clock and hides the bar, so the
// bar disappears whether the pointer rested on the picture or left it.
func (i *interactor) showMediaControls(n tree.Node) {
	if n == nil {
		return
	}
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	m.ControlsIdle = 0
	if !m.ControlsShown {
		m.ControlsShown = true
		m.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
	}
}

// pressMediaBar handles a press inside a player's control bar. It reports
// whether the press belonged to the bar, so a press on the picture can still
// toggle playback through onClick.
func (i *interactor) pressMediaBar(n tree.Node, x, y float64) bool {
	m, ok := tree.MediaNode(n)
	if !ok || !m.Controls.Get() {
		return false
	}
	r := i.mediaRect(n)
	lay := paint.MediaLayoutOf(m, r)
	if lay.Bar.H == 0 || !hitRect(lay.Bar, x, y) {
		return false
	}
	switch {
	case hitRect(lay.Button, x, y):
		i.toggleMediaPlayback(n, m)
	case hitRect(lay.Track, x, y) || hitRect(lay.Thumb, x, y):
		if m.Duration > 0 {
			// A press starts a scrub: the thumb follows the pointer and the
			// decoder is only moved once, on release, so a drag does not reopen
			// the file at every step.
			i.seekNode = n
			m.Scrubbing = true
			i.scrubTo(n, m, x)
		}
	default:
		return true // the bar swallows the press, it is not the picture
	}
	return true
}

// scrubTo moves the displayed position to the pointer without seeking yet.
func (i *interactor) scrubTo(n tree.Node, m *tree.Media, x float64) {
	lay := paint.MediaLayoutOf(m, i.mediaRect(n))
	f, ok := lay.MediaSeekFraction(x)
	if !ok || m.Duration <= 0 {
		return
	}
	m.Position = time.Duration(f * float64(m.Duration))
	m.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// finishSeek commits the dragged position to the decoder and ends the scrub.
func (i *interactor) finishSeek() {
	n := i.seekNode
	i.seekNode = nil
	if n == nil {
		return
	}
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	m.Scrubbing = false
	i.seekMedia(n, m.Position)
	i.markDirty()
}

// pressFullscreenMedia handles a press on a fullscreen picture, outside the bar:
// the way out of a player is the same everywhere, a click toggles it.
func (i *interactor) pressFullscreenMedia(n tree.Node) bool {
	v, ok := n.(*tree.Video)
	if !ok || !v.Fullscreen.Get() {
		return false
	}
	i.toggleMediaPlayback(n, &v.Media)
	return true
}

// toggleMediaPlayback is the play button: it asks the app to start or pause.
func (i *interactor) toggleMediaPlayback(n tree.Node, m *tree.Media) {
	if i.app != nil {
		if m.Playing && !m.Paused {
			i.app.pauseMedia(n)
		} else {
			i.app.playMedia(n)
		}
	}
}

// seekMedia asks the app for a new position, which restarts the decoder.
func (i *interactor) seekMedia(n tree.Node, at time.Duration) {
	if i.app != nil {
		i.app.seekMedia(n, at)
	}
}

// chartCore returns the shared chart state behind n, or nil.
func chartCore(n tree.Node) *tree.Chart {
	h, ok := n.(interface{ ChartCore() *tree.Chart })
	if !ok {
		return nil
	}
	return h.ChartCore()
}

// chartCategoryAt maps a pointer to the nearest visible category in the
// chart's plot, returning false outside its category axis.
func chartCategoryAt(c *tree.Chart, r tree.Rect, x, y float64) (int, bool) {
	lay := paint.ChartLayoutOf(c, r)
	if len(lay.CatPos) == 0 || lay.Plot.W <= 0 || lay.Plot.H <= 0 {
		return 0, false
	}
	pos, start, end := x, lay.Plot.X, lay.Plot.Right()
	if lay.Horizontal {
		pos, start, end = y, lay.Plot.Y, lay.Plot.Bottom()
	}
	if pos < start || pos > end {
		return 0, false
	}
	best, bestD := 0, math.Inf(1)
	for i, p := range lay.CatPos {
		if d := math.Abs(p - pos); d < bestD {
			best, bestD = i, d
		}
	}
	return best, true
}

// updateCodeHover reports pointer movement over a Code block's text through its
// OnHover event, only when the byte offset or inside state changes.
func (i *interactor) updateCodeHover(hit tree.Node, x, y float64) {
	var code *tree.Code
	for n := hit; n != nil; n = n.Base().Parent() {
		if c, ok := n.(*tree.Code); ok {
			code = c
			break
		}
	}
	if code != i.hoverCode {
		if i.hoverCode != nil {
			i.hoverCode.Hover.Emit(tree.CodeHoverEvent{Offset: -1, Inside: false})
		}
		i.hoverCode = code
		i.hoverCodeOffset = -1
		i.hoverCodeInside = false
	}
	if code == nil {
		return
	}
	f := &code.Component
	box := paint.CodeTextRect(f, absoluteRect(code))
	inside := x >= box.X && x <= box.Right() && y >= box.Y && y <= box.Bottom()
	if !inside {
		if i.hoverCodeInside {
			i.hoverCodeInside = false
			i.hoverCodeOffset = -1
			code.Hover.Emit(tree.CodeHoverEvent{Offset: -1, X: x, Y: y, Inside: false})
		}
		return
	}
	offset := i.areaIndexAt(f, x, y)
	if !i.hoverCodeInside || offset != i.hoverCodeOffset {
		i.hoverCodeInside = true
		i.hoverCodeOffset = offset
		code.Hover.Emit(tree.CodeHoverEvent{Offset: offset, X: x, Y: y, Inside: true})
	}
}

// updateChartHover hands every chart the point under the pointer. It runs on
// each move, because a chart's hot spot changes while the hovered node stays
// the same.
func (i *interactor) updateChartHover(x, y float64) {
	if i.tree == nil || i.tree.Root == nil {
		return
	}
	i.tree.Walk(func(n tree.Node) {
		if sk, ok := n.(*tree.SankeyChart); ok {
			r := absoluteRect(n)
			node, link := -1, -1
			if hitRect(r, x, y) {
				node, link = paint.SankeyHit(sk, r, x, y)
			}
			if node == sk.HoverNode && link == sk.HoverLink {
				return
			}
			sk.HoverNode, sk.HoverLink = node, link
			sk.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return
		}
		c := chartCore(n)
		if c == nil {
			return
		}
		r := absoluteRect(n)
		series, index := -1, -1
		if hitRect(r, x, y) {
			series, index = paint.ChartHit(c, r, x, y)
		}
		if series == c.HoverSeries && index == c.HoverIndex {
			return
		}
		c.HoverSeries, c.HoverIndex = series, index
		c.Base().MarkDirty(tree.DirtyPaint)
		c.HoverPoint.Emit(index)
		i.markDirty()
	})
}

// selectChartPoint records the clicked point and fires onSelect with its index.
func (i *interactor) selectChartPoint(n tree.Node, x, y float64) {
	c := chartCore(n)
	if c == nil {
		return
	}
	// A click on the legend turns that entry off, which is the way a reader
	// asks a chart to drop a line; only a click on the plot selects a point.
	for i, r := range c.LegendHits {
		if hitRect(r, x, y) {
			c.ToggleHidden(i)
			return
		}
	}
	series, index := paint.ChartHit(c, absoluteRect(n), x, y)
	if index < 0 {
		return
	}
	c.SelectedSeries, c.SelectedIndex = series, index
	c.Select.Emit(index)
	c.Base().MarkDirty(tree.DirtyPaint)
}

// selectSankeyPoint records the node or link under a click and emits the
// matching event: OnSelect with the node index, or LinkSelect with the link's
// Data index.
func (i *interactor) selectSankeyPoint(n tree.Node, x, y float64) {
	sk, ok := n.(*tree.SankeyChart)
	if !ok {
		return
	}
	node, link := paint.SankeyHit(sk, absoluteRect(n), x, y)
	if node >= 0 {
		sk.SelectedNode, sk.SelectedLink = node, -1
		sk.Select.Emit(node)
		sk.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return
	}
	if link >= 0 {
		sk.SelectedLink, sk.SelectedNode = link, -1
		sk.LinkSelect.Emit(link)
		sk.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
	}
}

// pressTextNode places a selectable Text's selection. A second click inside the
// word selects the word and a third selects the paragraph, which is the desktop
// convention; the drag after a multi-click extends from there instead of
// collapsing to the caret.
func (i *interactor) pressTextNode(n tree.Node, x, y float64, shift bool) {
	now := time.Now()
	same := n == i.textClickNode && now.Sub(i.textClickAt) < 400*time.Millisecond &&
		math.Abs(x-i.textClickX) <= 6 && math.Abs(y-i.textClickY) <= 6
	if same {
		i.textClickCount++
	} else {
		i.textClickCount = 1
	}
	i.textClickAt, i.textClickX, i.textClickY, i.textClickNode = now, x, y, n

	idx := i.selIndexAt(n, x, y)
	s := selText(n)
	i.textSel = n
	switch {
	case same && i.textClickCount >= 3:
		a, b := paragraphBounds(s, idx)
		setSel(n, a, b)
		i.selecting = false
	case same && i.textClickCount == 2:
		a, b := wordBounds(s, idx)
		setSel(n, a, b)
		i.selecting = false
	default:
		setSel(n, idx, idx)
		i.selecting = true
	}
	_ = shift
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// paragraphBounds expands an index to the text between the surrounding
// newlines, which is what a triple click selects.
func paragraphBounds(s string, idx int) (int, int) {
	idx = clampRune(s, idx)
	a := strings.LastIndexByte(s[:idx], '\n') + 1
	b := strings.IndexByte(s[idx:], '\n')
	if b < 0 {
		b = len(s)
	} else {
		b += idx
	}
	return a, b
}

// pickDate reads the click against the same layout the painter used: the
// arrows move the month, a day cell becomes the value.
func (i *interactor) pickDate(n tree.Node, c *tree.Component, x, y float64) {
	if readOnly(c) {
		return
	}
	d := paint.DateLayoutOf(absoluteRect(n), c.Text.Get(), c.PickerMonth)
	switch {
	case hitRect(d.Prev, x, y):
		c.PickerMonth = d.Month - 1
	case hitRect(d.Next, x, y):
		c.PickerMonth = d.Month + 1
	default:
		iso, ok := d.DateAt(x, y)
		if !ok {
			return
		}
		c.Text.Set(iso)
		c.Submit.Emit(iso)
	}
	n.Base().MarkDirty(tree.DirtyPaint)
}

// pickDateRange moves the month or picks one endpoint of a date range.
func (i *interactor) pickDateRange(n tree.Node, c *tree.Component, x, y float64) {
	dr, ok := n.(*tree.DateRangePicker)
	if !ok || readOnly(c) {
		return
	}
	d := paint.DateLayoutOf(absoluteRect(n), dr.Start.Get(), c.PickerMonth)
	switch {
	case hitRect(d.Prev, x, y):
		c.PickerMonth = d.Month - 1
	case hitRect(d.Next, x, y):
		c.PickerMonth = d.Month + 1
	default:
		if iso, ok := d.DateAt(x, y); ok {
			dr.Pick(iso)
		}
	}
	n.Base().MarkDirty(tree.DirtyPaint)
}

// pickTime sets the hour or the minutes from where the dial was clicked, and
// hands the dial over: hour first, then minutes.
func (i *interactor) pickTime(n tree.Node, c *tree.Component, x, y float64) {
	if readOnly(c) {
		return
	}
	tp, _ := n.(*tree.TimePicker)
	r := absoluteRect(n)
	format := 12
	if tp != nil && tp.HourFormat.Get() == 24 {
		format = 24
	}
	t := paint.TimeLayoutOf(r, c.Text.Get(), c.PickerField, c.Variant.Get(), format)
	switch {
	case hitRect(t.Switch, x, y):
		// The corner icon is the way between the clock and the fields, the same
		// toggle the M3 picker has.
		if t.Variant == "input" {
			c.Variant.Set("dial")
		} else {
			c.Variant.Set("input")
		}
	case hitRect(t.Cancel, x, y):
		if tp != nil {
			tp.Cancel.Emit(c.Text.Get())
		}
		i.resetPick(tp)
	case hitRect(t.OK, x, y):
		c.Submit.Emit(c.Text.Get())
		if tp != nil {
			tp.OK.Emit(c.Text.Get())
		}
	case t.Format == 12 && hitRect(t.AMBox, x, y):
		i.setPickHalf(c, true)
	case t.Format == 12 && hitRect(t.PMBox, x, y):
		i.setPickHalf(c, false)
	case hitRect(t.FormatToggle, x, y):
		// The chip is the visual way between the clocks.
		if t.Format == 24 {
			tp.HourFormat.Set(12)
		} else {
			tp.HourFormat.Set(24)
		}
	case hitRect(t.HourBox, x, y):
		i.focusPickField(tp, c, 0)
	case hitRect(t.MinBox, x, y):
		i.focusPickField(tp, c, 1)
	default:
		return
	}
	n.Base().MarkDirty(tree.DirtyPaint)
}

// timePickerAt returns the nearest TimePicker at or above n.
func timePickerAt(n tree.Node) *tree.TimePicker {
	for ; n != nil; n = n.Base().Parent() {
		if tp, ok := n.(*tree.TimePicker); ok {
			return tp
		}
	}
	return nil
}

// pickDialAt reports whether the point is on the dial of a time picker, which
// is dragged rather than clicked once.
func (i *interactor) pickDialAt(hit tree.Node, x, y float64) (tree.Node, *tree.Component, *tree.TimePicker) {
	tp := timePickerAt(hit)
	if tp == nil {
		return nil, nil, nil
	}
	n := tp.Base().Node()
	c := comp(n)
	if c == nil || c.Variant.Get() == "input" {
		return nil, nil, nil
	}
	format := 12
	if tp.HourFormat.Get() == 24 {
		format = 24
	}
	t := paint.TimeLayoutOf(absoluteRect(n), c.Text.Get(), c.PickerField, "dial", format)
	if !hitRect(t.Dial, x, y) {
		return nil, nil, nil
	}
	return n, c, tp
}

// pickAt moves the time to the pointer's angle on the dial. The field stays
// where it was, so dragging the minutes does not jump back to the hour.
func (i *interactor) pickAt(n tree.Node, c *tree.Component, tp *tree.TimePicker, x, y float64) {
	if readOnly(c) {
		return
	}
	format := 12
	if tp.HourFormat.Get() == 24 {
		format = 24
	}
	t := paint.TimeLayoutOf(absoluteRect(n), c.Text.Get(), c.PickerField, "dial", format)
	v, _, ok := t.TimeAt(x, y)
	if !ok {
		return
	}
	c.Text.Set(v)
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// finishPick ends a dial drag: the hour hands over to the minutes, the minutes
// stay put, and the value is reported once, on release.
func (i *interactor) finishPick(n tree.Node, c *tree.Component, tp *tree.TimePicker) {
	if readOnly(c) {
		return
	}
	if i.pickField == 0 {
		c.PickerField = 1
	} else {
		c.PickerField = 1
	}
	i.resetPick(tp)
	// The dial reports a changed value, not a confirmation: onOK belongs to the
	// OK action (and Enter), not to every drag.
	c.Submit.Emit(c.Text.Get())
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// colorFieldAt returns the ColorPicker whose hex field holds the point.
func colorFieldAt(hit tree.Node, x, y float64) (tree.Node, *tree.Component, *tree.ColorPicker, bool) {
	for ; hit != nil; hit = hit.Base().Parent() {
		if _, ok := hit.(*tree.ColorPicker); ok {
			break
		}
	}
	if hit == nil {
		return nil, nil, nil, false
	}
	cp, _ := hit.(*tree.ColorPicker)
	c := comp(hit)
	if cp == nil || c == nil {
		return nil, nil, nil, false
	}
	cl := paint.ColorLayoutOf(absoluteRect(hit))
	if !hitRect(cl.Hex, x, y) {
		return nil, nil, nil, false
	}
	return hit, c, cp, true
}

// beginColorHex makes the picker's field the text focus. Typing from the card
// selects the old value so the first character replaces it.
func (i *interactor) beginColorHex(cp *tree.ColorPicker, selectAll bool) {
	n := cp.Base().Node()
	c := comp(n)
	if c == nil {
		return
	}
	cp.HexActive = true
	if cp.Text.Get() != "" {
		cp.Text.Set(cp.Hex())
	}
	i.setFocus(c)
	if selectAll {
		cp.SelectAll()
	} else {
		cp.Caret = len(cp.Text.Get())
		cp.ClearSelection()
	}
	cp.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// Colour-picker drag modes: the square, the hue bar and the alpha bar.
const (
	colorSV = iota
	colorHue
	colorAlpha
)

// colorAt returns the ColorPicker whose square, hue bar or alpha bar holds the
// point, and which one. A few pixels around a thin bar still grab it, but the
// bars sit four pixels apart so their padded hit areas do not overlap.
func colorAt(hit tree.Node, x, y float64) (tree.Node, int, bool) {
	for ; hit != nil; hit = hit.Base().Parent() {
		if _, ok := hit.(*tree.ColorPicker); ok {
			break
		}
	}
	if hit == nil {
		return nil, 0, false
	}
	cl := paint.ColorLayoutOf(absoluteRect(hit))
	switch {
	case hitRect(cl.SV, x, y):
		return hit, colorSV, true
	case x >= cl.Hue.X && x <= cl.Hue.Right() && y >= cl.Hue.Y-4 && y <= cl.Hue.Bottom()+4:
		return hit, colorHue, true
	case x >= cl.Alpha.X && x <= cl.Alpha.Right() && y >= cl.Alpha.Y-4 && y <= cl.Alpha.Bottom()+4:
		return hit, colorAlpha, true
	}
	return nil, 0, false
}

// pickColorAction runs the Cancel and OK actions a press on the picker releases.
func (i *interactor) pickColorAction(n tree.Node, x, y float64) {
	cp, _ := n.(*tree.ColorPicker)
	if cp == nil {
		return
	}
	cl := paint.ColorLayoutOf(absoluteRect(n))
	switch {
	case hitRect(cl.Cancel, x, y):
		i.colorCancel(cp)
	case hitRect(cl.OK, x, y):
		i.colorOK(cp)
	}
}

// colorOK reports the normalized value through onSubmit and onOK, then leaves
// the hex field.
func (i *interactor) colorOK(cp *tree.ColorPicker) {
	hex := cp.CommitHex()
	cp.HexActive = false
	if c := comp(cp); c != nil {
		c.Submit.Emit(hex)
	}
	cp.OK.Emit(hex)
	i.setFocus(nil)
	cp.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// colorCancel reports the current value through onCancel and closes the hex
// field; the app decides whether that means reverting.
func (i *interactor) colorCancel(cp *tree.ColorPicker) {
	hex := cp.CommitHex()
	cp.HexActive = false
	cp.Cancel.Emit(hex)
	i.setFocus(nil)
	cp.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// dragColor follows the pointer on the control the press took, so leaving the
// square clamps to its edge instead of jumping to the hue bar.
func (i *interactor) dragColor(x, y float64) {
	n := i.colorNode
	cp, ok := n.(*tree.ColorPicker)
	if !ok {
		return
	}
	c := comp(n)
	if c == nil || readOnly(c) {
		return
	}
	cl := paint.ColorLayoutOf(absoluteRect(n))
	h, s, v := cp.HSV()
	switch i.colorMode {
	case colorHue:
		h = cl.HueAt(x)
	case colorAlpha:
		cp.Alpha = cl.AlphaAt(x)
		c.Edit.Emit(cp.SetHSVA(h, s, v, cp.Alpha))
		n.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return
	default:
		s, v = cl.SVAt(x, y)
	}
	c.Edit.Emit(cp.SetHSVA(h, s, v, cp.Alpha))
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// colorKey drives a focused colour picker: arrows change the hue, the value and
// with Ctrl the saturation, and Enter reports the value.
func (i *interactor) colorKey(n tree.Node, k tree.Key, mods tree.Mods) bool {
	cp, ok := n.(*tree.ColorPicker)
	if !ok {
		return false
	}
	c := comp(n)
	if c == nil || readOnly(c) {
		return false
	}
	step := 1.0
	if mods.Shift {
		step = 10
	}
	h, s, v := cp.HSV()
	a := cp.Alpha
	switch k {
	case tree.KeyLeft:
		if mods.Control() {
			a -= step / 100
		} else {
			h -= step
		}
	case tree.KeyRight:
		if mods.Control() {
			a += step / 100
		} else {
			h += step
		}
	case tree.KeyUp:
		if mods.Control() {
			s += step / 100
		} else {
			v += step / 100
		}
	case tree.KeyDown:
		if mods.Control() {
			s -= step / 100
		} else {
			v -= step / 100
		}
	case tree.KeyEnter:
		i.colorOK(cp)
		return true
	case tree.KeyEscape:
		i.colorCancel(cp)
		return true
	default:
		return false
	}
	c.Edit.Emit(cp.SetHSVA(h, s, v, a))
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// focusPickField makes one half of the time active and starts its digit buffer
// from scratch.
func (i *interactor) focusPickField(tp *tree.TimePicker, c *tree.Component, field int) {
	c.PickerField = field
	i.resetPick(tp)
}

// resetPick drops the digits typed so far, so a new field starts from zero.
func (i *interactor) resetPick(tp *tree.TimePicker) {
	if tp != nil {
		tp.PickBuffer, tp.PickDigits = 0, 0
	}
}

// setPickHalf switches the time between AM and PM, keeping the 12-hour reading.
func (i *interactor) setPickHalf(c *tree.Component, am bool) {
	if readOnly(c) {
		return
	}
	h, m := clockOf(c.Text.Get())
	h %= 12
	if !am {
		h += 12
	}
	c.Text.Set(clockText(h, m))
}

// clockOf reads "15:04" as hours and minutes, or now when it does not parse.
func clockOf(v string) (int, int) {
	t, err := time.Parse("15:04", v)
	if err != nil {
		t = time.Now()
	}
	return t.Hour(), t.Minute()
}

// clockText writes hours and minutes as the picker's value.
func clockText(h, m int) string { return fmt.Sprintf("%02d:%02d", h, m) }

// clampPick holds a typed number inside the field's range.
func clampPick(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// pickTimeDigit types one digit into the active field: a second digit completes
// the number and moves the hour on to the minutes.
func (i *interactor) pickTimeDigit(n tree.Node, d int) bool {
	c := comp(n)
	tp, _ := n.(*tree.TimePicker)
	if c == nil || tp == nil || c.Variant.Get() != "input" || readOnly(c) {
		return false
	}
	if tp.PickDigits >= 2 {
		tp.PickBuffer, tp.PickDigits = 0, 0
	}
	if tp.PickDigits == 0 {
		tp.PickBuffer = d
	} else {
		tp.PickBuffer = tp.PickBuffer*10 + d
	}
	tp.PickDigits++
	h, m := clockOf(c.Text.Get())
	if c.PickerField == 0 {
		h = clampPick(tp.PickBuffer, 0, 23)
	} else {
		m = clampPick(tp.PickBuffer, 0, 59)
	}
	c.Text.Set(clockText(h, m))
	if tp.PickDigits == 2 {
		tp.PickDigits = 0
		if c.PickerField == 0 {
			c.PickerField = 1
		}
	}
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// pickerText types a committed run of digits into the focused time picker. It
// reports whether the picker took it, so the text field path stays untouched.
func (i *interactor) pickerText(text string) bool {
	if i.focus != nil || i.kbd == nil || i.kbd.Kind() != "TimePicker" || text == "" {
		return false
	}
	handled := false
	for _, r := range text {
		if r < '0' || r > '9' {
			return handled
		}
		if i.pickTimeDigit(i.kbd, int(r-'0')) {
			handled = true
		}
	}
	return handled
}

// pickerKey handles the keys a time picker owns while it has keyboard focus:
// arrows step and switch fields, Enter is OK and Escape is Cancel.
func (i *interactor) pickerKey(n tree.Node, k tree.Key, mods tree.Mods) bool {
	c := comp(n)
	tp, _ := n.(*tree.TimePicker)
	if c == nil || tp == nil || readOnly(c) {
		return false
	}
	h, m := clockOf(c.Text.Get())
	switch k {
	case tree.KeyLeft:
		c.PickerField = 0
	case tree.KeyRight:
		c.PickerField = 1
	case tree.KeyUp:
		if c.PickerField == 0 {
			h = (h + 1) % 24
		} else {
			m = (m + 1) % 60
		}
	case tree.KeyDown:
		if c.PickerField == 0 {
			h = (h + 23) % 24
		} else {
			m = (m + 59) % 60
		}
	case tree.KeyEnter, tree.KeySpace:
		c.Submit.Emit(c.Text.Get())
		tp.OK.Emit(c.Text.Get())
		return true
	case tree.KeyEscape:
		tp.Cancel.Emit(c.Text.Get())
		return true
	case tree.KeyBackspace:
		tp.PickBuffer, tp.PickDigits = 0, 0
		return true
	default:
		return false
	}
	tp.PickBuffer, tp.PickDigits = 0, 0
	c.Text.Set(clockText(h, m))
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// activateDestination selects a navigation destination. Navigation is a radio
// group: picking one clears the others in the contiguous run, and the container
// reports the index so an app can swap pages. Clicking the active destination
// does nothing, which keeps a page from reloading itself.
func (i *interactor) activateDestination(n tree.Node, c *tree.Component) {
	if c.Selected.Get() {
		return
	}
	run := segmentRun(n, "NavigationItem")
	var from tree.Node
	for _, sib := range run {
		if oc := comp(sib); oc != nil && oc != c && oc.Selected.Get() {
			from = sib
			oc.Selected.Set(false)
			oc.Base().MarkDirty(tree.DirtyPaint)
			oc.Toggle.Emit(false)
		}
	}
	c.Selected.Set(true)
	c.Toggle.Emit(true)
	i.startNavAnimation(n, from)

	p := n.Base().Parent()
	if p == nil || comp(p) == nil {
		return
	}
	// The index counts destinations only: a rail may hold a header, a spacer or
	// an action of its own, and an app maps Select straight onto its page list.
	idx := 0
	for _, kid := range p.Base().Kids() {
		if kid.Node().Kind() != "NavigationItem" {
			continue
		}
		if kid.Base() == n.Base() {
			break
		}
		idx++
	}
	pc := comp(p)
	if pc.SelectedIndex != idx {
		pc.SelectedIndex = idx
		pc.Base().MarkDirty(tree.DirtyPaint)
	}
	pc.Select.Emit(idx)
}

// startNavAnimation records the indicator transition on the nearest navigation
// container. Paint reads it; a container with animation: none changes at once.
func (i *interactor) startNavAnimation(n, from tree.Node) {
	if from == nil {
		return
	}
	var nav *tree.Component
	for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
		switch p.Kind() {
		case "NavigationBar", "NavigationRail", "NavigationDrawer":
			nav = comp(p)
		}
		if nav != nil {
			break
		}
	}
	if nav == nil {
		return
	}
	mode := nav.Animation.Get()
	if mode == "" {
		mode = "slide"
	}
	if mode == "none" {
		nav.NavActive = false
		return
	}
	nav.NavFrom, nav.NavTo = from, n
	nav.NavActive = true
	nav.NavPosed = false
	if i.app != nil {
		nav.NavStart = i.app.clock
	} else {
		nav.NavStart = 0
	}
	nav.Base().MarkDirty(tree.DirtyPaint)
}

// activateSegment applies the group's mode to the contiguous run of segments
// around n. Multi (the default) toggles each segment independently; single
// (`variant: single`) keeps exactly one selected, like a radio group.
func (i *interactor) activateSegment(n tree.Node, c *tree.Component) {
	single := c.Variant.Get() == "single"
	if c.Selected.Get() {
		if single {
			return
		}
		c.Selected.Set(false)
		c.Toggle.Emit(false)
	} else {
		if single {
			for _, sib := range segmentRun(n, "SegmentedButton") {
				if oc := comp(sib); oc != nil && oc != c && oc.Selected.Get() {
					oc.Selected.Set(false)
					oc.Toggle.Emit(false)
				}
			}
		}
		c.Selected.Set(true)
		c.Toggle.Emit(true)
	}
	if p := n.Base().Parent(); p != nil {
		if pc := comp(p); pc != nil {
			for idx, kid := range p.Base().Kids() {
				if kid.Base() == n.Base() {
					pc.SelectedIndex = idx
					pc.Select.Emit(idx)
				}
			}
		}
	}
}

// toggleSort flips a table's sort when its header is pressed: the same column
// reverses, a new column starts ascending.
// startCellEdit opens a cell's inline editor and gives it the keyboard.
func (i *interactor) startCellEdit(cell *tree.TableCell) {
	if cell == nil || !cell.Editable.Get() {
		return
	}
	if i.editingCell != nil && i.editingCell != cell {
		i.commitCellEdit(i.editingCell)
	}
	if !cell.BeginEdit() {
		return
	}
	i.editingCell = cell
	i.setKbd(cell.Base().Node())
	// The press may already have made the cell the keyboard target before it
	// became a text field, so setKbd returned early; give the editor focus.
	if i.focus != &cell.Component {
		i.setFocus(&cell.Component)
	}
	i.markDirty()
}

// commitCellEdit commits a cell's buffer, emits the table's CellEdit event when
// the value changed, and releases the editing marker.
func (i *interactor) commitCellEdit(cell *tree.TableCell) {
	if cell == nil || !cell.Editing {
		return
	}
	value, changed := cell.CommitEdit()
	if i.editingCell == cell {
		i.editingCell = nil
	}
	if changed {
		i.emitCellEdit(cell, value)
	}
	i.markDirty()
}

// cancelCellEdit discards a cell's buffer and releases the editing marker.
func (i *interactor) cancelCellEdit(cell *tree.TableCell) {
	if cell == nil || !cell.Editing {
		return
	}
	cell.CancelEdit()
	if i.editingCell == cell {
		i.editingCell = nil
	}
	i.markDirty()
}

// emitCellEdit tells a table that one of its editable cells committed a new
// value. Row and Column are display indexes, matching the rows the reader sees.
func (i *interactor) emitCellEdit(cell *tree.TableCell, value string) {
	n := cell.Base().Node()
	row, ok := n.Base().Parent().(*tree.TableRow)
	if !ok {
		return
	}
	table, ok := row.Base().Parent().(*tree.Table)
	if !ok {
		return
	}
	rowIdx := table.RowIndex(row)
	colIdx := -1
	for idx, c := range tree.CellNodes(row) {
		if c == cell {
			colIdx = idx
			break
		}
	}
	if rowIdx < 0 || colIdx < 0 {
		return
	}
	table.CellEdit.Emit(tree.CellEditEvent{Row: rowIdx, Column: colIdx, Value: value})
}

func (i *interactor) toggleSort(n tree.Node) {
	tc, ok := n.(*tree.TableColumn)
	if !ok || !tc.Sortable.Get() {
		return
	}
	p := n.Base().Parent()
	if p == nil {
		return
	}
	t, ok := p.(*tree.Table)
	if !ok {
		return
	}
	cols := t.TableColumns()
	col := -1
	for j, c := range cols {
		if c == tc {
			col = j
			break
		}
	}
	if col < 0 {
		return
	}
	asc := true
	if t.SortIndex() == col {
		asc = !t.SortAscending.Get()
	}
	t.Sort(col, asc)
	t.SortEvent.Emit(tree.SortOrder{Column: col, Key: tc.Key.Get(), Ascending: asc})
	i.markDirty()
}

// treeTableCellActivate handles a press in a TreeTable cell: a press on the
// chevron toggles the row's children, and any other press selects the row when
// the table is selectable.
func (i *interactor) treeTableCellActivate(tt *tree.TreeTable, row *tree.TableRow, cell *tree.TableCell, x, y float64) {
	if tt == nil || row == nil || cell == nil || row.Disabled.Get() {
		return
	}
	if tree.TreeCellIsFirst(cell) && row.HasTreeChildren() {
		cellRect := absoluteRect(cell)
		arrow := tt.ArrowRect(row, cellRect, i.windowRTL())
		if arrow.Contains(x, y) {
			tt.ToggleExpanded(row)
			i.markDirty()
			return
		}
	}
	if tt.SelectableMode() == tree.SelectNone {
		return
	}
	if idx := tt.RowIndex(row); idx >= 0 && tt.ToggleRow(idx) {
		tt.Select.Emit(idx)
		i.markDirty()
	}
}

// selectRow selects the row a pressed cell belongs to and reports its display
// index, which is what a reader means by "row 2" after sorting.
func (i *interactor) selectRow(n tree.Node) {
	cell := cellAt(n)
	if cell == nil {
		return
	}
	t := tableOf(cell)
	if t == nil {
		return
	}
	row, _ := cell.Base().Parent().(*tree.TableRow)
	if row == nil {
		return
	}
	idx := t.RowIndex(row)
	if idx < 0 || !t.ToggleRow(idx) {
		return
	}
	t.Select.Emit(idx)
	i.markDirty()
}

// segmentRun returns the contiguous siblings of the given kind around n. A
// sibling of another kind, such as a label, ends the run and starts a new group.
func segmentRun(n tree.Node, kind string) []tree.Node {
	p := n.Base().Parent()
	if p == nil {
		return []tree.Node{n}
	}
	kids := p.Base().Kids()
	idx := -1
	for j, k := range kids {
		if k == n.Base() {
			idx = j
			break
		}
	}
	if idx < 0 {
		return []tree.Node{n}
	}
	start, end := idx, idx
	for start > 0 && kids[start-1].Node().Kind() == kind {
		start--
	}
	for end < len(kids)-1 && kids[end+1].Node().Kind() == kind {
		end++
	}
	run := make([]tree.Node, 0, end-start+1)
	for j := start; j <= end; j++ {
		run = append(run, kids[j].Node())
	}
	return run
}

// scrollStep is the distance one wheel notch moves, in logical pixels. It is the
// usual desktop notch, so a list moves a few lines per click of the wheel.
const scrollStep = 48

// Scroll turns wheel and touchpad input into a scroll offset.
//
// A notched wheel only goes up and down; Shift turns it into a horizontal
// wheel. A touchpad reports real dx and dy, so a two-finger sideways swipe
// drives a horizontal area without Shift. Each node takes the delta along its
// own axis and nothing else: scrolling down over a sideways row under the
// pointer keeps scrolling the page, which is what the hand is doing.
//
// The step goes to the nearest scrollable ancestor of the pointer, then to the
// next one up when it has no room left. A short TextArea or a list at its end
// must not swallow the wheel, or the pointer looks stuck over that component.
func (i *interactor) Scroll(dx, dy float64, shift bool) {
	if e := i.app.webviewAt(i.cursorX, i.cursorY); e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			e.view.ForwardPointer(platform.PointerScroll, i.cursorX-frame.X, i.cursorY-frame.Y, 0, dx, dy, shift)
		}
		return
	}
	i.event("Scroll", "dx", dx, "dy", dy, "shift", shift)
	if m, ok := i.hit(i.cursorX, i.cursorY).(*tree.Model3D); ok {
		m.ZoomBy(dy * 0.12)
		i.markDirty()
		return
	}
	precise := preciseWheel(dx) || preciseWheel(dy)
	if !precise {
		// A notched wheel is one step on one axis. Shift turns the vertical
		// wheel into a horizontal one, which is how a sideways area is reached
		// without a touchpad, and a sideways wheel into a vertical one.
		if shift {
			dx, dy = -dy, dx
		} else if dy != 0 {
			dx = 0
		}
	}
	// SDL's x is already a scroll direction (positive to the right), while its
	// y is positive away from the user, so only y flips.
	panX, panY := dx*scrollStep, -dy*scrollStep
	if i.windowRTL() {
		panX = -panX
	}
	if panX == 0 && panY == 0 {
		return
	}
	// A modal command palette owns the wheel while it is open.
	if cp := tree.OpenCommandPalette(i.tree); cp != nil {
		list := cp.Sync()
		lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(list))
		step := int(math.Round(panY / paint.CommandRowHeight))
		if step == 0 {
			if panY > 0 {
				step = 1
			} else if panY < 0 {
				step = -1
			}
		}
		rows := lay.Rows
		if rows < 1 {
			rows = 1
		}
		maxScroll := len(list) - rows
		if maxScroll < 0 {
			maxScroll = 0
		}
		cp.Scroll += step
		if cp.Scroll < 0 {
			cp.Scroll = 0
		}
		if cp.Scroll > maxScroll {
			cp.Scroll = maxScroll
		}
		if cp.Active < cp.Scroll {
			cp.Active = cp.Scroll
		}
		if cp.Active >= cp.Scroll+rows {
			cp.Active = cp.Scroll + rows - 1
		}
		i.markDirty()
		return
	}
	// A wheel over an open select's list scrolls that list, not the page under
	// it: the panel is painted over the page, so the wheel belongs to it.
	if _, sel := i.openSelectAt(i.cursorX, i.cursorY); sel != nil {
		rows := sel.VisibleRows
		if rows <= 0 {
			rows = tree.SelectMaxRows
		}
		step := int(math.Round(panY / tree.SelectRowHeight))
		if step == 0 {
			if panY > 0 {
				step = 1
			} else {
				step = -1
			}
		}
		sel.Scroll += step
		if sel.Scroll < 0 {
			sel.Scroll = 0
		}
		if last := len(sel.Options.Get()) - rows; sel.Scroll > last {
			sel.Scroll = max(last, 0)
		}
		i.markDirty()
		return
	}
	// A zoomable cartesian chart takes the wheel around the pointer's
	// category; when the range would not change, the wheel falls through.
	if c := chartCore(i.hit(i.cursorX, i.cursorY)); c != nil && c.Zoomable.Get() && dy != 0 {
		total := c.TotalCategories()
		if total >= 3 {
			r := absoluteRect(i.hit(i.cursorX, i.cursorY))
			lay := paint.ChartLayoutOf(c, r)
			if lay.Plot.W > 0 && lay.Plot.H > 0 && lay.Plot.Contains(i.cursorX, i.cursorY) {
				lo, hi := c.ZoomRange()
				n := hi - lo
				pos, start, length := i.cursorX, lay.Plot.X, lay.Plot.W
				if lay.Horizontal {
					pos, start, length = i.cursorY, lay.Plot.Y, lay.Plot.H
				}
				frac := (pos - start) / length
				if frac < 0 {
					frac = 0
				}
				if frac > 1 {
					frac = 1
				}
				want := n
				if dy > 0 {
					want = int(math.Round(float64(n) * 0.75))
					if want < 2 {
						want = 2
					}
					if want >= n && n > 2 {
						want = n - 1
					}
				} else {
					want = int(math.Ceil(float64(n) * 1.33))
					if want <= n && n < total {
						want = n + 1
					}
					if want > total {
						want = total
					}
				}
				if want >= 2 && want <= total && want != n {
					anchor := lo + int(frac*float64(n))
					if anchor >= hi {
						anchor = hi - 1
					}
					newLo := anchor - int(math.Round(frac*float64(want)))
					newHi := newLo + want
					if newLo < 0 {
						newLo, newHi = 0, want
					}
					if newHi > total {
						newHi = total
						newLo = total - want
					}
					c.SetZoomRange(newLo, newHi)
					i.markDirty()
					return
				}
			}
		}
	}
	// A wheel over a transfer list's pane scrolls that pane's rows; at an end
	// it falls through so the page behind keeps moving.
	if tl := transferListAt(i.hit(i.cursorX, i.cursorY)); tl != nil &&
		!tl.Disabled.Get() && !tl.ReadOnly.Get() {
		r := absoluteRect(tl)
		lay := tree.TransferLayoutOf(r, i.windowRTL())
		step := int(math.Round(panY / tree.TransferRow))
		if step == 0 {
			if panY > 0 {
				step = 1
			} else if panY < 0 {
				step = -1
			}
		}
		if step != 0 {
			if lay.SourcePane.Contains(i.cursorX, i.cursorY) {
				before := tl.SourceScroll
				tl.SourceScroll += step
				tl.ClampScroll(lay.Rows)
				if tl.SourceScroll != before {
					i.markDirty()
					return
				}
			} else if lay.TargetPane.Contains(i.cursorX, i.cursorY) {
				before := tl.TargetScroll
				tl.TargetScroll += step
				tl.ClampScroll(lay.Rows)
				if tl.TargetScroll != before {
					i.markDirty()
					return
				}
			}
		}
	}
	// The wheel zooms the map under the pointer, around the point under it,
	// instead of scrolling the page behind it. A notch away from the user zooms
	// in, which is the reverse of the usual scroll direction.
	if m := mapAt(i.hit(i.cursorX, i.cursorY)); m != nil && !m.DisableZoom.Get() && dy != 0 {
		ar := absoluteRect(m)
		dz := dy * 0.5
		if dz > 1 {
			dz = 1
		} else if dz < -1 {
			dz = -1
		}
		m.ZoomAt(i.cursorX-ar.X, i.cursorY-ar.Y, dz)
		i.markDirty()
		return
	}
	hit := i.hit(i.cursorX, i.cursorY)
	if term := terminalAt(hit); term != nil && dy != 0 {
		if term.MouseReporting() {
			if row, col, ok := i.terminalCellAt(term, i.cursorX, i.cursorY); ok {
				button := 65
				if dy > 0 {
					button = 64
				}
				term.WriteMouse(button, row, col, true, false)
				return
			}
		}
		if term.ScrollBy(int(dy) * 3) {
			i.markDirty()
			return
		}
	}
	if code := codeAt(hit); code != nil && panY != 0 {
		comp := code.M3()
		box := paint.CodeTextRect(comp, absoluteRect(code))
		st := paint.CodeStyleFor(comp)
		visible := int(box.H / st.LineHeight)
		if visible < 1 {
			visible = 1
		}
		rawLines := paint.CodeLines(code.Text.Get())
		rows := len(rawLines)
		if code.Editable.Get() && code.WordWrap.Get() {
			rows = len(paint.CodeWrapRows(comp, rawLines, box.W, func(t string) float64 {
				return i.fieldWidth(comp, t)
			}))
		}
		maxScroll := float64(max(rows-visible, 0)) * st.LineHeight
		before := code.TextScroll
		next := min(max(before+panY, 0), maxScroll)
		if next != before {
			code.TextScroll = next
			code.ScrollFree = true
			code.Base().MarkDirty(tree.DirtyPaint)
			i.showScrollbar(code)
			return
		}
	}
	start := scrollableAt(hit)
	if start == nil {
		return
	}
	last, used, axis := scrollChain(start, panX, panY)
	if last == nil {
		return
	}
	i.snapNode = nil
	// Only a touchpad coasts. A wheel notch is one deliberate step and must
	// stop where it lands; letting it fling too made every click of the wheel
	// travel several times as far as the notch.
	if precise {
		i.startFling(last, used, axis)
	} else {
		i.flingNode, i.flingV = nil, 0
		// A snapping container takes a notch as one snap point, whichever way
		// the wheel turned, instead of a few pixels that the settle would undo.
		if b := last.Base(); b.Snapping() {
			dir := 1.0
			if (axis == tree.AxisX && panX < 0) || (axis == tree.AxisY && panY < 0) {
				dir = -1
			}
			if to, ok := b.SnapNext(axis, b.ScrollOffsetFor(axis)-used, dir); ok {
				i.startSnap(last, axis, to)
			}
		}
	}
	// The content moved under a stationary pointer, so the shape may be stale.
	i.pointerAt(i.hit(i.cursorX, i.cursorY))
	i.showScrollbar(last)
	i.markDirty()
}

// scrollChain moves a gesture in logical pixels, starting at start and walking
// up the scrollable ancestors: each node takes the part along its own axis and
// the rest goes to the next one, so a child at its end does not swallow the
// gesture. A table takes both axes at once. It returns the outermost node that
// moved, the pixels it absorbed and the axis they went to.
func scrollChain(start tree.Node, panX, panY float64) (tree.Node, float64, tree.Axis) {
	var last tree.Node
	var used float64
	var usedAxis tree.Axis
	for n := start; n != nil; n = n.Base().Parent() {
		b := n.Base()
		moved := 0.0
		axis := tree.AxisNone
		if b.ScrollAxis() != tree.AxisNone && panX != 0 {
			off := b.ScrollOffsetFor(tree.AxisX)
			after := min(max(off+panX, 0), b.ScrollMaxFor(tree.AxisX))
			if after != off {
				b.SetScrollOffsetForBy(tree.AxisX, after, true)
				panX -= after - off
				moved, axis = after-off, tree.AxisX
			}
		}
		if b.ScrollAxis() != tree.AxisNone && panY != 0 {
			off := b.ScrollOffsetFor(tree.AxisY)
			after := min(max(off+panY, 0), b.ScrollMaxFor(tree.AxisY))
			if after != off {
				b.SetScrollOffsetForBy(tree.AxisY, after, true)
				panY -= after - off
				moved, axis = after-off, tree.AxisY
			}
		}
		if axis == tree.AxisNone {
			continue
		}
		b.MarkDirty(tree.DirtyPaint)
		used, usedAxis = moved, axis
		last = n
		if panX == 0 && panY == 0 {
			break
		}
	}
	return last, used, usedAxis
}

// preciseWheel reports whether a wheel delta comes from a touchpad or another
// smooth-scrolling device instead of a notched wheel. libinput reports a notch
// as a whole step and a touchpad as a fraction of one, so the fraction is what
// separates them.
func preciseWheel(delta float64) bool {
	if delta == 0 {
		return false
	}
	return math.Abs(delta) < 0.999 || math.Abs(delta-math.Round(delta)) > 0.001
}

// startFling turns the last touchpad step into a velocity, so a fast flick
// coasts. A step that arrives after a pause starts a new gesture instead of
// adding to a stale one.
func (i *interactor) startFling(n tree.Node, moved float64, axis tree.Axis) {
	now := time.Now()
	dt := now.Sub(i.lastWheel).Seconds()
	i.lastWheel = now
	if dt <= 0 || dt > 0.25 {
		dt = 0.05 // one step is about a 20 Hz gesture
	}
	i.beginFling(n, axis, moved/dt)
}

// beginFling starts a coast with a known pan velocity. The snap limit is the
// next stop point, so a snapStop container refuses to coast past one card.
func (i *interactor) beginFling(n tree.Node, axis tree.Axis, velocity float64) {
	i.flingNode, i.flingAxis = n, axis
	// A flick faster than this coasts further than the page is tall, which
	// reads as the scroll running away from the finger.
	i.flingV = min(max(velocity, -flingMaxSpeed), flingMaxSpeed)
	i.flingLimit = math.Inf(1)
	if b := n.Base(); b.Snapping() && b.SnapStop() {
		dir := 1.0
		if velocity < 0 {
			dir = -1
		}
		if to, ok := b.SnapNext(axis, b.ScrollOffsetFor(axis), dir); ok {
			i.flingLimit = to
		}
	}
}

// dragFlingMinSpeed is the slowest release that still coasts. Slower releases
// stop where the finger left the content.
const dragFlingMinSpeed = 80.0

// startDragCoast turns a touch or mouse drag's last velocity into a fling.
// A release after a pause, or against the edge the drag already reached, does
// not coast; the normal snap settle handles it instead.
func (i *interactor) startDragCoast() bool {
	n := i.scrollLast
	if n == nil || i.dragVelAt.IsZero() || n.Base().Snapping() {
		return false
	}
	elapsed := time.Since(i.dragVelAt).Seconds()
	if elapsed > 0.1 {
		return false
	}
	v := i.dragVel * math.Exp(-elapsed/0.04)
	if math.Abs(v) < dragFlingMinSpeed {
		return false
	}
	axis := i.dragAxis
	if axis == tree.AxisNone {
		axis = i.scrollLastAxis
	}
	if axis == tree.AxisNone {
		return false
	}
	i.beginFling(n, axis, v)
	return true
}

// flingFriction is the exponential decay per second. 6 is a short M3-like
// coast: about 400ms to a stop from a fast flick.
const flingFriction = 6.0

// flingMaxSpeed caps a coast at flingMaxSpeed/flingFriction logical pixels,
// about 430, so a hard flick glides without throwing the content past what the
// reader aimed at.
const flingMaxSpeed = 2600.0

// tickFling advances a coasting scroll and reports whether the loop must keep
// drawing. It stops at the end of the content instead of bouncing.
func (i *interactor) tickFling(dt float64) bool {
	if i.flingNode == nil || i.flingV == 0 {
		return false
	}
	panX, panY := 0.0, 0.0
	if i.flingAxis == tree.AxisX {
		panX = i.flingV * dt
	} else {
		panY = i.flingV * dt
	}
	// A stop container refuses to coast past its next snap point: the coast is
	// cut short there and the settle below takes over.
	if !math.IsInf(i.flingLimit, 1) {
		b := i.flingNode.Base()
		room := i.flingLimit - b.ScrollOffsetFor(i.flingAxis)
		if i.flingAxis == tree.AxisX && math.Abs(panX) >= math.Abs(room) {
			panX, i.flingV = room, 0
		}
		if i.flingAxis == tree.AxisY && math.Abs(panY) >= math.Abs(room) {
			panY, i.flingV = room, 0
		}
	}
	last, _, _ := scrollChain(i.flingNode, panX, panY)
	node, axis := i.flingNode, i.flingAxis
	i.flingV *= math.Exp(-flingFriction * dt)
	// Hitting an edge kills the momentum; otherwise the offset would keep
	// asking for frames while nothing moves. The chain hands a coast that
	// reaches the end of a child to the page above it.
	if last == nil || math.Abs(i.flingV) < 20 {
		i.flingNode = nil
		i.flingV = 0
		i.flingLimit = math.Inf(1)
		if last != nil {
			node = last
		}
		i.settleSnap(node, axis)
		return false
	}
	i.flingNode = last
	i.showScrollbar(last)
	i.markDirty()
	return true
}

// snapDur is how long a scroll takes to settle onto a snap point.
const snapDur = 0.18

// settleSnap eases n onto the snap point nearest its current offset, when the
// container snaps and the point counts for its type.
func (i *interactor) settleSnap(n tree.Node, axis tree.Axis) {
	if n == nil {
		return
	}
	b := n.Base()
	if !b.Snapping() {
		return
	}
	if axis == tree.AxisNone || axis == tree.AxisBoth {
		axis = snapAxisOf(b)
	}
	to, ok := b.SnapOffset(axis, b.ScrollOffsetFor(axis))
	if !ok {
		return
	}
	i.startSnap(n, axis, to)
}

// startSnap begins the eased move to one snap point. A move shorter than half a
// pixel is not worth a frame.
func (i *interactor) startSnap(n tree.Node, axis tree.Axis, to float64) {
	from := n.Base().ScrollOffsetFor(axis)
	if math.Abs(to-from) < 0.5 {
		return
	}
	i.snapNode, i.snapAxis = n, axis
	i.snapFrom, i.snapTo = from, to
	i.snapT, i.snapDur = 0, snapDur
	i.markDirty()
}

// tickSnap advances a settle and reports whether another frame is needed.
func (i *interactor) tickSnap(dt float64) bool {
	n := i.snapNode
	if n == nil {
		return false
	}
	i.snapT += dt
	p := min(i.snapT/i.snapDur, 1)
	off := i.snapFrom + (i.snapTo-i.snapFrom)*Standard(p)
	n.Base().SetScrollOffsetForBy(i.snapAxis, off, true)
	if p >= 1 {
		i.snapNode = nil
	}
	i.markDirty()
	return true
}

// snapAxisOf picks the axis a settle uses for a container that scrolls both
// ways, where the vertical one is the page's.
func snapAxisOf(b *tree.NodeBase) tree.Axis {
	if b.ScrollAxis() == tree.AxisX {
		return tree.AxisX
	}
	return tree.AxisY
}

// dragScroll follows the pointer while a press inside a scroll area moves. It
// reports whether it consumed the move, which also suppresses hover.
func (i *interactor) dragScroll(x, y float64) bool {
	n := i.scrollNode
	if n == nil {
		return false
	}
	dx, dy := x-i.dragLastX, y-i.dragLastY
	i.dragLastX, i.dragLastY = x, y
	now := time.Now()
	dt := now.Sub(i.dragMoveAt).Seconds()
	i.dragMoveAt = now
	if !i.scrolled {
		if math.Abs(x-i.dragFromX) < 4 && math.Abs(y-i.dragFromY) < 4 {
			return false
		}
		// Past the slop: this is a scroll, not a click. A drag locks to the
		// axis the hand moved along, the way touch scrolling does; a two-axis
		// table takes both, because that is the one surface where a diagonal
		// pull is meant literally.
		i.scrolled = true
		i.dragAxis = tree.AxisNone
		if n.Base().ScrollAxis() != tree.AxisBoth {
			i.dragAxis = tree.AxisX
			if math.Abs(y-i.dragFromY) > math.Abs(x-i.dragFromX) {
				i.dragAxis = tree.AxisY
			}
		}
		if target := i.pressed; target != nil {
			target.Base().SetStatePressed(false)
			target.Base().MarkDirty(tree.DirtyPaint)
			if c := comp(target); c != nil && c.Pressed {
				c.Pressed = false
			}
		}
		i.pressed = nil
		i.dragging = false
	}
	// Dragging pulls the content with the hand, and it chains to the page the
	// same way the wheel does, so the pointer never sticks at a child's end.
	// The cross-axis part of the movement is dropped: a hand that drags a
	// carousel sideways also moves a few pixels down, and that must not walk
	// the page under it.
	i.snapNode = nil
	panX, panY := -dx, -dy
	if i.dragAxis == tree.AxisX {
		panY = 0
	} else if i.dragAxis == tree.AxisY {
		panX = 0
	}
	if i.windowRTL() && panX != 0 {
		panX = -panX
	}
	// A RefreshIndicator owns a downward pull at the top of its own scrollable
	// before the chain can hand the drag to an outer page scroller.
	if i.dragAxis == tree.AxisY {
		if i.refreshPull != nil ||
			(panY < 0 && scrollsVertically(n) && n.Base().ScrollOffsetFor(tree.AxisY) <= 0.5) {
			if i.pullRefresh(n, panY) {
				i.flingNode, i.flingV = nil, 0
				i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
				i.dragVel, i.dragVelAt = 0, time.Time{}
				return i.scrolled
			}
		}
	}
	last, _, axis := scrollChain(n, panX, panY)
	if last == nil {
		i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
		i.dragVel, i.dragVelAt = 0, time.Time{}
		if i.pullRefresh(n, panY) {
			return i.scrolled
		}
		// Nothing moved: the drag is pulling past an edge, and the glow at that
		// edge is what answers it.
		i.pullEdge(n, panX, panY)
		return i.scrolled
	}
	if i.overscrollNode != nil {
		i.overscrollNode.Base().ClearOverscroll()
		i.overscrollNode = nil
	}
	i.flingNode, i.flingV = nil, 0
	// Track the hand's pan velocity (logical px/s along the locked axis) so a
	// release coasts with the same direction the drag was moving.
	if dt <= 0 {
		dt = 1.0 / 120
	} else if dt > 0.12 {
		dt = 1.0 / 120
		i.dragVel = 0
	}
	pan := panY
	if axis == tree.AxisX || (axis == tree.AxisNone && i.dragAxis == tree.AxisX) {
		pan = panX
	}
	sample := pan / dt
	if i.dragVel == 0 {
		i.dragVel = sample
	} else {
		alpha := 1 - math.Exp(-dt/0.045)
		i.dragVel += (sample - i.dragVel) * alpha
	}
	i.dragVelAt = now
	i.scrollLast = last
	i.scrollLastAxis = axis
	if i.scrollLastAxis == tree.AxisNone {
		i.scrollLastAxis = i.dragAxis
	}
	i.markDirty()
	return true
}

// terminalCellAt maps a window point to a terminal cell.
func (i *interactor) terminalCellAt(term *tree.Terminal, x, y float64) (row, col int, ok bool) {
	cw, ch := term.CellSize()
	if cw <= 0 || ch <= 0 {
		return 0, 0, false
	}
	r := absoluteRect(term)
	pad := term.Base().PaddingEdges()
	x -= r.X + pad.Left
	y -= r.Y + pad.Top
	if x < 0 || y < 0 {
		return 0, 0, false
	}
	grid := term.Grid()
	col, row = int(x/cw), int(y/ch)
	if col >= grid.Cols {
		col = grid.Cols - 1
	}
	if row >= grid.Rows {
		row = grid.Rows - 1
	}
	if col < 0 || row < 0 {
		return 0, 0, false
	}
	return row, col, true
}

// terminalAt returns the terminal at or above n.
func terminalAt(n tree.Node) *tree.Terminal {
	for n != nil {
		if t, ok := n.(*tree.Terminal); ok {
			return t
		}
		n = n.Base().Parent()
	}
	return nil
}

// codeAt returns the Code block at or above n.
func codeAt(n tree.Node) *tree.Code {
	for n != nil {
		if c, ok := n.(*tree.Code); ok {
			return c
		}
		n = n.Base().Parent()
	}
	return nil
}

// scrollableAt returns the nearest node at or above n that scrolls.
func scrollableAt(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if n.Base().ScrollAxis() != tree.AxisNone {
			return n
		}
	}
	return nil
}

// scrollbarAt finds the visible scrollbar thumb under the pointer. The thumb is
// only 4dp wide, so the grab area is padded by 8dp on each side across the axis:
// easy to hit without stealing presses from content further in.
func (i *interactor) scrollbarAt(x, y float64) (tree.Node, tree.Axis, tree.Rect) {
	if i.tree.Root == nil {
		return nil, tree.AxisNone, tree.Rect{}
	}
	var (
		found  tree.Node
		foundA tree.Axis
		inner  tree.Rect
	)
	var walk func(b *tree.NodeBase, ox, oy float64, clip tree.Rect)
	walk = func(b *tree.NodeBase, ox, oy float64, clip tree.Rect) {
		if !b.Visible() || found != nil {
			return
		}
		br := b.Bounds()
		ox += br.X
		oy += br.Y
		box := tree.Rect{X: ox, Y: oy, W: br.W, H: br.H}
		innerBox := b.ScrollClip(box)
		kidClip := clip
		if b.ClipsChildren() {
			kidClip = intersectRect(clip, innerBox)
		}
		kids := b.PaintOrder()
		// Children first, so a nested area's bar wins over the page's.
		for n := len(kids) - 1; n >= 0 && found == nil; n-- {
			kb := kids[n].Bounds()
			kx, ky := b.ChildScrollShift(kids[n])
			kb.X += kx
			kb.Y += ky
			walk(kids[n], ox, oy, b.ChildClip(kids[n], box, kidClip))
		}
		if found != nil || b.ScrollAxis() == tree.AxisNone || !b.ScrollbarVisible() {
			return
		}
		view := b.ScrollViewport(box)
		// The vertical thumb is painted last, so it wins where they cross.
		for _, axis := range [...]tree.Axis{tree.AxisY, tree.AxisX} {
			thumb, ok := b.ScrollbarThumbFor(view, axis)
			if !ok {
				continue
			}
			const pad = 8.0
			hit := thumb
			if axis == tree.AxisX {
				hit.Y -= pad
				hit.H += pad * 2
			} else {
				hit.X -= pad
				hit.W += pad * 2
			}
			if hit.Contains(x, y) && clip.Contains(x, y) {
				found, foundA, inner = b.Node(), axis, innerBox
				return
			}
		}
	}
	walk(i.tree.Root.Base(), 0, 0, tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()})
	return found, foundA, inner
}

// dragScrollbar moves the grabbed thumb with the pointer. The thumb is the
// handle, so the content follows it 1:1 over the track instead of by a delta.
func (i *interactor) dragScrollbar(x, y float64) {
	n := i.scrollbar
	if n == nil {
		return
	}
	b := n.Base()
	thumb, ok := b.ScrollbarThumbFor(i.scrollbarIn, i.scrollbarAxis)
	if !ok {
		return
	}
	var track, pos float64
	if i.scrollbarAxis == tree.AxisX {
		track = i.scrollbarIn.W - thumb.W
		pos = x - i.scrollbarGrab - i.scrollbarIn.X
	} else {
		track = i.scrollbarIn.H - thumb.H
		pos = y - i.scrollbarGrab - i.scrollbarIn.Y
	}
	if track <= 0 {
		return
	}
	frac := pos / track
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	if i.scrollbarAxis == tree.AxisX && b.RTL() {
		frac = 1 - frac
	}
	b.SetScrollOffsetForBy(i.scrollbarAxis, frac*b.ScrollMaxFor(i.scrollbarAxis), true)
	i.flingNode, i.flingV = nil, 0
	i.showScrollbar(n)
	i.markDirty()
}

// Pinch zooms a map under the pointer. SDL reports a relative scale and no
// position, so the pointer is the anchor: on a trackpad that is where the
// gesture is aimed.
func (i *interactor) Pinch(scale float64) {
	if scale <= 0 || scale == 1 {
		return
	}
	m := mapAt(i.hit(i.cursorX, i.cursorY))
	if m == nil || m.DisableZoom.Get() {
		return
	}
	ar := absoluteRect(m)
	m.ZoomAt(i.cursorX-ar.X, i.cursorY-ar.Y, math.Log2(scale))
	i.markDirty()
}

// scrollbarAreaAt returns the node whose scrollbar the pointer is over: a Code
// block draws its own bar, otherwise the nearest scrolling container.
func scrollbarAreaAt(hit tree.Node) tree.Node {
	if code := codeAt(hit); code != nil {
		return code
	}
	return scrollableAt(hit)
}

// updateScrollHover keeps the area under the pointer marked, so its bar is up
// while the pointer is inside and fades on the grace period after it leaves.
func (i *interactor) updateScrollHover(hit tree.Node) {
	hover := scrollbarAreaAt(hit)
	if hover == i.hoverScroll {
		return
	}
	if i.hoverScroll != nil {
		i.hoverScroll.Base().SetScrollbarHover(false)
		i.showScrollbar(i.hoverScroll)
	}
	i.hoverScroll = hover
	if hover != nil {
		hover.Base().SetScrollbarHover(true)
		i.showScrollbar(hover)
	}
}

// showScrollbar starts the grace period and asks for one repaint when it ends,
// so an auto-hiding bar disappears even if nothing else changes.
func (i *interactor) showScrollbar(n tree.Node) {
	if n == nil {
		return
	}
	n.Base().ShowScrollbar()
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	if i.hideTimer == nil {
		i.hideTimer = time.AfterFunc(tree.ScrollbarHideDelay, i.scrollbarHideTick)
	} else {
		i.hideTimer.Stop()
		i.hideTimer.Reset(tree.ScrollbarHideDelay)
	}
}

// scrollbarHideTick requests the repaint that clears a scrollbar after its
// grace period. One timer is kept and reset, so dragging a scrollable does not
// allocate a timer and closure for every pointer move.
func (i *interactor) scrollbarHideTick() {
	if i.app != nil {
		i.app.Post(func() { i.markDirty() })
	}
}

// MouseLeave clears the hovered area when the pointer leaves the window.
func (i *interactor) MouseLeave() {
	i.pointerInside = false
	i.event("MouseLeave")
	// The pointer left while holding a button over the view: the release will
	// not arrive, so do not let it swallow the next one.
	i.app.pressWebview = nil
	if i.hoverScroll != nil {
		i.hoverScroll.Base().SetScrollbarHover(false)
		i.showScrollbar(i.hoverScroll)
		i.hoverScroll = nil
	}
	i.updateCodeHover(nil, 0, 0)
	i.hover = nil
	if len(i.mouseNodes) > 0 {
		ev := tree.MouseEvent{X: i.cursorX, Y: i.cursorY}
		for _, g := range i.mouseNodes {
			g.MouseLeave.Emit(ev)
		}
		i.mouseNodes = i.mouseNodes[:0]
	}
	i.cancelDrag()
	i.markDirty()
}

func (i *interactor) Key(k platform.Key, mods platform.Mods) {
	// Android has exactly one system key, and a phone user expects it to undo
	// the last thing they opened before it ends the app.
	if k == platform.KeyBack {
		i.back()
		return
	}
	if e := i.app.focusedWebview; e != nil {
		// A navigation or modifier key has to reach the page directly.
		if mods.Ctrl || mods.Alt || mods.Super || webviewNavKey(k) {
			e.view.ForwardKey(k, mods)
		}
		return
	}
	i.event("Key", "key", int(k), "shift", mods.Shift, "ctrl", mods.Ctrl, "alt", mods.Alt, "super", mods.Super)
	i.key(toTreeKey(k), tree.Mods{Shift: mods.Shift, Ctrl: mods.Ctrl, Alt: mods.Alt, Super: mods.Super})
}

// back is what the Android back button does: it takes the keyboard down, then
// cancels a drag, then asks the window to close, which the platform turns into
// the app exiting. A design that shows a dialog closes it from Go before the
// press reaches here, so this stays the framework-wide fallback.
func (i *interactor) back() {
	i.event("Back")
	if i.focus != nil {
		i.setFocus(nil)
		return
	}
	if i.dragActive || i.dragCandidate != nil {
		i.cancelDrag()
		return
	}
	if dw := openDrawerAt(i.tree); dw != nil {
		dw.Settle(false)
		i.markDirty()
		return
	}
	if i.routerBack() {
		return
	}
	if i.app.win != nil {
		i.app.win.Close()
	}
}

// visibleBackRouter returns the first visible Router with an earlier entry.
func visibleBackRouter(t *tree.Tree) *tree.Router {
	var router *tree.Router
	if t != nil {
		t.WalkVisible(func(n tree.Node) {
			if router != nil {
				return
			}
			if r, ok := n.(*tree.Router); ok && r.CanBack() {
				router = r
			}
		})
	}
	return router
}

// routerBack walks the visible routers and steps the first one that has a
// history entry, so the phone's back button leaves a page before the app.
func (i *interactor) routerBack() bool {
	router := visibleBackRouter(i.tree)
	if router == nil {
		return false
	}
	router.Back()
	i.markDirty()
	return true
}

// systemBack applies one native back-gesture event. A Router that can go back
// previews the move with the platform's progress; anything else falls back to
// the ordinary back path when the system invokes it.
func (i *interactor) systemBack(ev systemBackEvent) {
	switch ev.kind {
	case platform.SystemBackStart:
		if i.systemBackActive {
			return
		}
		i.systemBackActive = true
		i.systemBackRouter = nil
		if i.focus != nil || i.dragActive || i.dragCandidate != nil || openDrawerAt(i.tree) != nil {
			return
		}
		if r := visibleBackRouter(i.tree); r != nil && r.StartSwipe(-1) {
			i.systemBackRouter = r
			i.markDirty()
		}
	case platform.SystemBackProgress:
		if !i.systemBackActive || i.systemBackRouter == nil {
			return
		}
		i.systemBackRouter.DragSwipe(ev.progress)
		i.markDirty()
	case platform.SystemBackCancel:
		if !i.systemBackActive {
			return
		}
		if r := i.systemBackRouter; r != nil {
			r.FinishSwipe(false)
		}
		i.systemBackActive, i.systemBackRouter = false, nil
		i.markDirty()
	case platform.SystemBackInvoke:
		was := i.systemBackActive
		r := i.systemBackRouter
		i.systemBackActive, i.systemBackRouter = false, nil
		if r != nil && r.SwipeDragging() {
			r.FinishSwipe(true)
			i.markDirty()
			return
		}
		if was {
			i.back()
		}
	}
}

// blurField drops a focused field after the platform took the keyboard away. The
// caret goes with it, so the next tap opens a keyboard again instead of typing
// into a field that looks focused but has no input.
func (i *interactor) blurField() {
	if i.focus != nil {
		i.setFocus(nil)
	}
}

// key handles a key press in framework terms, so tests need no platform types.
func (i *interactor) key(k tree.Key, mods tree.Mods) {
	if k == tree.KeyEscape && (i.dragActive || i.dragCandidate != nil) {
		i.cancelDrag()
		return
	}
	if i.app.win != nil {
		i.app.win.keys.Emit(tree.KeyEvent{Key: k, Mods: mods})
		captured := false
		for _, fn := range i.app.win.keyCapture {
			if fn != nil && fn(tree.KeyEvent{Key: k, Mods: mods}) {
				captured = true
				break
			}
		}
		if captured {
			i.syncPaletteFocus()
			i.markDirty()
			return
		}
		if i.app.win.handleShortcut(k, mods) {
			i.syncPaletteFocus()
			i.markDirty()
			return
		}
		if devBuild && mods.Control() && mods.Shift && !mods.Alt && k == tree.KeyI {
			i.app.ShowInspector(!i.app.Inspector())
			i.syncPaletteFocus()
			i.markDirty()
			return
		}
	}
	i.syncPaletteFocus()
	if cp := tree.OpenCommandPalette(i.tree); cp != nil {
		if i.paletteKey(cp, k, mods) {
			i.markDirty()
			return
		}
	}
	if cell := i.editingCell; cell != nil && cell.Editing {
		switch k {
		case tree.KeyEnter:
			i.commitCellEdit(cell)
			i.setKbd(nil)
			i.setFocus(nil)
			i.markDirty()
			return
		case tree.KeyEscape:
			i.cancelCellEdit(cell)
			i.setKbd(nil)
			i.setFocus(nil)
			i.markDirty()
			return
		}
	}
	// A terminal owns the keyboard while it has focus: Tab, Escape and the
	// control letters belong to the shell, not to focus traversal or copy.
	if term, ok := i.kbd.(*tree.Terminal); ok && i.focus == nil {
		if mods.Control() && mods.Shift {
			switch k {
			case tree.KeyC:
				if text := term.SelectedText(term.Grid().Rows); text != "" {
					i.putClipboard(text)
				}
				return
			case tree.KeyV:
				term.WritePaste(i.clipboardText())
				return
			}
		}
		if term.Key(k, mods) {
			i.markDirty()
			return
		}
	}
	// A static text selection is not an editable focus, so its two shortcuts
	// are handled before the field path.
	if mods.Control() && k == tree.KeyC && i.copyTextSelection() {
		return
	}
	if k == tree.KeyEscape {
		// Escape is the platform-wide way out of a fullscreen video, the same
		// as in every other player.
		if v := tree.FullscreenVideo(i.tree); v != nil {
			i.app.setFullscreen(v, false)
			return
		}
		// An open menu is the nearest thing to dismiss.
		if i.closeAllMenus() {
			return
		}
		if dw := openDrawerAt(i.tree); dw != nil {
			dw.Settle(false)
			i.markDirty()
			return
		}
	}
	if k == tree.KeyEscape && i.textSel != nil {
		i.clearTextSelection()
		return
	}
	if k == tree.KeyTab {
		if !mods.Shift && i.focus != nil {
			if code, ok := i.focus.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
				!code.ReadOnly.Get() && !code.Disabled.Get() {
				tabs := int(code.TabSize.Get())
				if tabs < 1 {
					tabs = 4
				}
				if code.InsertSpaces.Get() {
					i.insert(i.focus, strings.Repeat(" ", tabs))
				} else {
					i.insert(i.focus, "\t")
				}
				return
			}
		}
		i.closeOpenSelects()
		i.tabFocus(mods.Shift)
		return
	}
	if i.focus == nil && i.kbd != nil {
		// A slider takes arrow keys while it holds keyboard focus; that is the
		// M3 behaviour and the reason it is focusable at all.
		if i.kbd.Kind() == "Slider" && i.sliderKey(i.kbd, k, mods) {
			return
		}
		if i.kbd.Kind() == "TimePicker" && i.pickerKey(i.kbd, k, mods) {
			return
		}
		if i.kbd.Kind() == "ColorPicker" && i.colorKey(i.kbd, k, mods) {
			return
		}
		if sel, ok := i.kbd.(*tree.Select); ok && i.selectKey(sel, k, mods) {
			return
		}
		if pg, ok := i.kbd.(*tree.Pagination); ok && i.paginationKey(pg, k) {
			return
		}
		if tl, ok := i.kbd.(*tree.TransferList); ok && i.transferKey(i.kbd, tl, k) {
			return
		}
		if rt, ok := i.kbd.(*tree.Rating); ok && !rt.ReadOnly.Get() {
			switch k {
			case tree.KeyLeft:
				rt.SetRating(rt.RatingValue() - 1)
				return
			case tree.KeyRight:
				rt.SetRating(rt.RatingValue() + 1)
				return
			}
		}
		if k == tree.KeyEnter || k == tree.KeySpace {
			i.activateKey(i.kbd)
			return
		}
	}
	f := i.focus
	if f == nil {
		return
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if (k == tree.KeyDown || k == tree.KeyUp) && mods.Ctrl && mods.Alt && !mods.Shift {
			dir := 1
			if k == tree.KeyUp {
				dir = -1
			}
			i.addCodeCursorVertical(f, code, dir)
			return
		}
		if mods.Alt && mods.Shift {
			if i.extendCodeBox(f, code, k) {
				return
			}
		}
		if k == tree.KeyEscape && (len(code.ExtraCarets) > 0 || code.BoxSelect) {
			code.ExtraCarets = nil
			code.BoxSelect = false
			f.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return
		}
	}
	if sel, ok := f.Base().Node().(*tree.Select); ok && sel.Searchable.Get() {
		if i.searchSelectKey(sel, k) {
			return
		}
	}
	if nf, ok := f.Base().Node().(*tree.NumberField); ok {
		switch k {
		case tree.KeyUp:
			i.nudgeNumber(nf, 1)
			return
		case tree.KeyDown:
			i.nudgeNumber(nf, -1)
			return
		case tree.KeyEnter:
			i.commitNumber(nf)
			i.submitField(f)
			return
		}
	}
	if rte, ok := f.Base().Node().(*tree.RichTextEditor); ok && mods.Control() {
		switch k {
		case tree.KeyB:
			if rte.ToggleBold() {
				i.markDirty()
			}
			return
		case tree.KeyI:
			if rte.ToggleItalic() {
				i.markDirty()
			}
			return
		case tree.KeyU:
			if rte.ToggleUnderline() {
				i.markDirty()
			}
			return
		}
	}
	ctrl, shift := mods.Control(), mods.Shift
	// Alt is the other common word-delete modifier on Linux (Emacs style).
	word := ctrl || mods.Alt
	switch k {
	case tree.KeyA:
		if ctrl {
			f.SelectAll()
			f.Base().MarkDirty(tree.DirtyPaint)
		}
	case tree.KeyC:
		if ctrl {
			if !i.copySelection(f) {
				if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
					!code.ReadOnly.Get() && !code.Disabled.Get() {
					if line := codeCopyLine(f.Text.Get(), f.Caret); line != "" {
						i.putClipboard(line)
					}
				}
			}
		}
	case tree.KeyX:
		if ctrl {
			if i.copySelection(f) {
				i.deleteSelection(f)
			} else if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
				!code.ReadOnly.Get() && !code.Disabled.Get() {
				if line, out, caret, ok := codeCutLine(f.Text.Get(), f.Caret); ok {
					i.putClipboard(line)
					i.applyEdit(f, out, caret)
				}
			}
		}
	case tree.KeyV:
		if ctrl {
			pasted := i.clipboardText()
			if !isMultiline(f) {
				pasted = singleLine(pasted)
			}
			i.insert(f, strings.ReplaceAll(pasted, "\r\n", "\n"))
		}
	case tree.KeyBackspace:
		if !i.deleteSelection(f) {
			if word {
				i.deleteRange(f, prevWord(f.Text.Get(), f.Caret), f.Caret)
			} else {
				i.deleteBefore(f)
			}
		}
	case tree.KeyDelete:
		if !i.deleteSelection(f) {
			if word {
				i.deleteRange(f, f.Caret, nextWordEnd(f.Text.Get(), f.Caret))
			} else {
				i.deleteAfter(f)
			}
		}
	case tree.KeyLeft:
		i.moveCaret(f, -1, shift, ctrl)
	case tree.KeyRight:
		i.moveCaret(f, 1, shift, ctrl)
	case tree.KeyUp:
		i.moveCaretVertical(f, -1, shift)
	case tree.KeyDown:
		i.moveCaretVertical(f, 1, shift)
	case tree.KeyHome:
		i.caretTo(f, i.lineEdge(f, false), shift)
	case tree.KeyEnd:
		i.caretTo(f, i.lineEdge(f, true), shift)
	case tree.KeyEnter:
		// A multiline field takes the newline; a single-line one reports the
		// value, which is what submitting a form means.
		if isMultiline(f) {
			if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
				!code.ReadOnly.Get() && !code.Disabled.Get() {
				i.insertCodeNewline(f)
			} else {
				i.insert(f, "\n")
			}
		} else if cp := colorPickerOf(f); cp != nil {
			i.colorOK(cp)
		} else {
			i.submitField(f)
		}
	case tree.KeyEscape:
		if cp := colorPickerOf(f); cp != nil {
			i.colorCancel(cp)
		} else if _, _, ok := f.Selection(); ok {
			f.ClearSelection()
			f.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.markDirty()
}

// Char inserts committed text at the caret. IME commits arrive here as runes,
// so a composed run is inserted over the selection like typed text.
func (i *interactor) Char(r rune) {
	if e := i.app.focusedWebview; e != nil {
		e.view.ForwardText(r)
		return
	}
	i.event("Char", "rune", string(r))
	i.syncPaletteFocus()
	if term, ok := i.kbd.(*tree.Terminal); ok {
		if r >= 32 {
			term.WriteRune(r)
		}
		return
	}
	if i.pickerText(string(r)) {
		return
	}
	if i.focus == nil && r >= 32 {
		if cp, ok := i.kbd.(*tree.ColorPicker); ok && strings.ContainsRune(colorHexRunes, r) {
			i.beginColorHex(cp, true)
			i.insert(comp(cp), string(r))
			return
		}
	}
	f := i.focus
	if f == nil || r < 32 {
		return
	}
	if sel, ok := f.Base().Node().(*tree.Select); ok && sel.Searchable.Get() &&
		!sel.Shown.Get() && !sel.ReadOnly.Get() && !sel.Disabled.Get() {
		i.closeOtherSelects(sel.Base().Node())
		sel.SetOpen(true)
	}
	i.insert(f, string(r))
}

// Preedit shows the IME composition in the focused field. It is not part of the
// value until the input method commits it.
func (i *interactor) Preedit(text string, caret int) {
	i.event("Preedit", "text", text, "caret", caret)
	f := i.focus
	if f == nil || !isTextField(f) {
		return
	}
	f.SetPreedit(text, caret)
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// CommitText replaces the composition with finished text, over any selection.
func (i *interactor) CommitText(text string) {
	if e := i.app.focusedWebview; e != nil {
		for _, r := range text {
			e.view.ForwardText(r)
		}
		return
	}
	i.event("CommitText", "text", text)
	i.syncPaletteFocus()
	if term, ok := i.kbd.(*tree.Terminal); ok {
		term.WriteText(text)
		return
	}
	// A picker has no text field, but its input variant still takes digits from
	// the keyboard, and every platform delivers them here.
	if i.pickerText(text) {
		return
	}
	if i.focus == nil {
		if cp, ok := i.kbd.(*tree.ColorPicker); ok && hasColorHexRune(text) {
			i.beginColorHex(cp, true)
			i.insert(comp(cp), text)
			return
		}
	}
	f := i.focus
	if f == nil || !isTextField(f) {
		return
	}
	f.ClearPreedit()
	f.Base().MarkDirty(tree.DirtyPaint)
	i.insert(f, text)
	i.imeSync()
}

// DeleteSurrounding removes text around the caret on the input method's
// request, which is how an IME corrects input it already committed.
func (i *interactor) DeleteSurrounding(before, after int) {
	i.event("DeleteSurrounding", "before", before, "after", after)
	f := i.focus
	if f == nil || !isTextField(f) {
		return
	}
	s := f.Text.Get()
	c := f.Caret
	a := clampRune(s, c-before)
	b := clampRune(s, c+after)
	i.deleteRange(f, a, b)
	i.imeSync()
}

// minInt returns the smaller of two ints.
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// isTextField reports whether the component takes IME input.
func isTextField(c *tree.Component) bool {
	n := c.Base().Node()
	if n == nil {
		return false
	}
	if cp, ok := n.(*tree.ColorPicker); ok {
		return cp.HexActive
	}
	switch n.Kind() {
	case "TextField", "NumberField", "OTPField", "SearchBar", "TextArea", "RichTextEditor":
		return true
	case "Select":
		sel, ok := n.(*tree.Select)
		return ok && sel.Searchable.Get()
	case "CommandPalette":
		return true
	case "TableCell":
		cell, ok := n.(*tree.TableCell)
		return ok && cell.Editing
	case "Code":
		code, ok := n.(*tree.Code)
		return ok && code.Editable.Get()
	}
	return false
}

// imeSync tells the platform input method whether a field is focused and where
// its caret is, so composition and the candidate window follow the text.
func (i *interactor) imeSync() {
	d, ok := i.app.driver.(*gpuDriver)
	if !ok || d == nil || d.win == nil {
		return
	}
	if f := i.focus; f != nil && isTextField(f) {
		if n := i.focusNode(f); n != nil {
			i.syncAutofill(f, n)
		} else {
			platform.SetTextAutofill(nil)
		}
	} else {
		platform.SetTextAutofill(nil)
	}
	// A terminal has no Component text cell, but it still needs the platform's
	// text input: SDL delivers ordinary characters through that path, and
	// without it only the special keys would reach the shell.
	if t, ok := i.kbd.(*tree.Terminal); ok {
		r := absoluteRect(t)
		d.win.SetTextInput(true, r.X+r.W/2, r.Y+r.H/2, 2, 20, "text")
		return
	}
	if i.focus != nil {
		if cp, ok := i.focus.Base().Node().(*tree.CommandPalette); ok {
			lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(cp.Sync()))
			d.win.SetTextInput(true, lay.Field.X+lay.Field.W/2, lay.Field.Y+lay.Field.H/2, 2, 20, "text")
			return
		}
	}
	// A time picker's input variant takes digits from the keyboard too, so the
	// platform's text input has to stay on for it, anchored to the active field.
	if i.focus == nil {
		// A colour picker takes letters even when its hex field is not open yet:
		// the first one opens the field. Keeping the platform input on anchored
		// to that field is what lets the browser deliver the character.
		if _, ok := i.kbd.(*tree.ColorPicker); ok {
			cl := paint.ColorLayoutOf(absoluteRect(i.kbd))
			d.win.SetTextInput(true, cl.Hex.X+cl.Hex.W/2, cl.Hex.Y+cl.Hex.H/2, 2, 20, "text")
			return
		}
		if tp, ok := i.kbd.(*tree.TimePicker); ok && tp.Variant.Get() == "input" {
			format := 12
			if tp.HourFormat.Get() == 24 {
				format = 24
			}
			t := paint.TimeLayoutOf(absoluteRect(i.kbd), tp.Text.Get(), tp.PickerField, "input", format)
			box := t.HourBox
			if tp.PickerField == 1 {
				box = t.MinBox
			}
			d.win.SetTextInput(true, box.X+box.W/2, box.Y+box.H/2, 2, 20, "number")
			return
		}
	}
	f := i.focus
	if f == nil || !isTextField(f) {
		d.win.SetTextInput(false, 0, 0, 0, 0, "")
		return
	}
	kind := i.keyboardType(f)
	n := i.focusNode(f)
	if n == nil {
		return
	}
	if of, ok := f.Base().Node().(*tree.OTPField); ok {
		box := paint.TextFieldBox(absoluteRect(n), f.Supporting.Get() != "")
		cells := of.CellsDir(box, i.windowRTL())
		if len(cells) > 0 {
			cell := cells[of.ActiveCell()]
			d.win.SetTextInput(true, cell.X+cell.W/2, cell.Y+cell.H/2, 2, 20, "number")
		}
		return
	}
	if isMultiline(f) {
		// A multiline field puts the candidate window on the caret's own line,
		// which may be scrolled out of the single-line box.
		box := paint.TextAreaBox(absoluteRect(n), f.Supporting.Get() != "", areaFilled(f))
		lines := i.areaLines(f)
		lh := textAreaLineHeight()
		if n.Kind() == "Code" {
			box = paint.CodeTextRect(f, absoluteRect(n))
			lh = paint.CodeStyleFor(f).LineHeight
		} else if n.Kind() == "RichTextEditor" {
			box = paint.RichEditorBox(absoluteRect(n))
			lh = paint.RichEditorLineHeight()
		}
		line, x := 0, 0.0
		for idx, ln := range lines {
			if f.Caret >= ln.Start && f.Caret <= ln.End {
				line = idx
				prefix := ln.Text[:clampRune(ln.Text, f.Caret-ln.Start)]
				if n.Kind() == "Code" {
					prefix = paint.CodeExpandLine(prefix, paint.CodeTabSize(f))
				}
				x = i.textWidth(prefix)
				break
			}
		}
		if i.windowRTL() {
			x = box.W
		}
		d.win.SetTextInput(true, box.X+x, box.Y+float64(line)*lh-f.TextScroll, 2, lh, kind)
		return
	}
	box := fieldTextBox(n)
	// The caret sits after the value up to the caret, plus any composition
	// text before its own caret.
	value := f.Text.Get()
	obscure := f.Obscured()
	nCaret := tree.FieldIndex(value, minInt(f.Caret, len(value)), obscure)
	x := fieldTextStart(n) + i.textWidth(tree.FieldText(value, obscure)[:nCaret])
	if i.windowRTL() {
		x = fieldTextBox(n).Right()
	}
	if f.Preedit != "" {
		p := f.Preedit
		nPre := tree.FieldIndex(p, minInt(f.PreeditCaret, len(p)), obscure)
		x += i.textWidth(tree.FieldText(p, obscure)[:nPre])
	}
	y := box.Y + box.H/2 - 10
	d.win.SetTextInput(true, x, y, 2, 20, kind)
}

// syncAutofill publishes the focused field's hint, label, value and bounds for
// the platform autofill service. An obscured field defaults to the password
// hint; `autofill: off` (or an empty hint on a visible field) clears it.
func (i *interactor) syncAutofill(f *tree.Component, n tree.Node) {
	hint := f.Autofill.Get()
	if hint == "" && f.Obscured() {
		hint = "password"
	}
	if hint == "" || hint == "off" {
		platform.SetTextAutofill(nil)
		return
	}
	label := f.Label.Get()
	if label == "" {
		label = f.Placeholder.Get()
	}
	r := absoluteRect(n)
	platform.SetTextAutofill(&platform.AutofillInfo{
		Hint:  hint,
		Label: label,
		Value: f.Text.Get(),
		ID:    i.tree.SemanticID(n.Base()),
		X:     r.X, Y: r.Y, W: r.W, H: r.H,
	})
}

// keyboardType is the on-screen keyboard a focused field asks for.
// openSelectAt finds the open select whose list covers the point, with its
// node. A select closes the others when it opens, so there is at most one.
func (i *interactor) openSelectAt(x, y float64) (tree.Node, *tree.Select) {
	var node tree.Node
	var found *tree.Select
	viewport := tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()}
	i.tree.WalkVisible(func(n tree.Node) {
		s, ok := n.(*tree.Select)
		if !ok || !s.Shown.Get() {
			return
		}
		panel, rows := s.Panel(absoluteRect(n), viewport)
		if rows > 0 && panel.Contains(x, y) {
			node, found = n, s
		}
	})
	return node, found
}

// closeSelectsOutside closes an open list a press landed outside of. The press
// still reaches what it hit, the way a click that dismisses a menu also acts.
func (i *interactor) closeSelectsOutside(hit tree.Node) {
	i.tree.WalkVisible(func(n tree.Node) {
		s, ok := n.(*tree.Select)
		if !ok || !s.Shown.Get() || isDescendantOf(hit, n) {
			return
		}
		s.SetOpen(false)
		n.Base().MarkDirty(tree.DirtyPaint)
	})
}

// contextMenuAt finds the ContextMenu a press belongs to. A press inside an
// open menu's own panel is not a request for a new one: it belongs to the item
// under the pointer.
func contextMenuAt(hit tree.Node) *tree.ContextMenu {
	for n := hit; n != nil; n = n.Base().Parent() {
		cm, ok := n.(*tree.ContextMenu)
		if !ok {
			continue
		}
		if cm.Panel != nil && isDescendantOf(hit, cm.Panel) {
			return nil
		}
		return cm
	}
	return nil
}

// openContextMenu puts a wrapper's menu at a window point, closing every other
// menu first. The point is stored relative to the wrapper so it follows the
// content when the page scrolls.
func (i *interactor) openContextMenu(cm *tree.ContextMenu, x, y float64) {
	i.closeAllMenus()
	r := unshiftedAbsoluteRect(cm)
	cm.OpenAt(x-r.X, y-r.Y)
	i.markDirty()
}

// armContextMenu starts the long press that opens a context menu on a touch
// screen; a right click opens it at once and never arms the timer.
func (i *interactor) armContextMenu(hit tree.Node, x, y float64) {
	i.stopMenuTimer()
	cm := contextMenuAt(hit)
	if cm == nil {
		return
	}
	i.menuNode = cm
	i.menuDownX, i.menuDownY = x, y
	i.menuTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.fireContextMenu() })
		}
	})
}

func (i *interactor) stopMenuTimer() {
	if i.menuTimer != nil {
		i.menuTimer.Stop()
		i.menuTimer = nil
	}
	i.menuNode = nil
}

// fireContextMenu opens the menu under the finger once it has rested long
// enough without becoming a scroll or a drag.
func (i *interactor) fireContextMenu() {
	cm := i.menuNode
	i.menuTimer = nil
	i.menuNode = nil
	if cm == nil {
		return
	}
	if math.Hypot(i.cursorX-i.menuDownX, i.cursorY-i.menuDownY) > gestureSlop || i.scrolled {
		return
	}
	i.menuLong = true
	i.openContextMenu(cm, i.menuDownX, i.menuDownY)
}

// formAt returns the nearest Form at or above n.
func formAt(n tree.Node) *tree.Form {
	for ; n != nil; n = n.Base().Parent() {
		if f, ok := n.(*tree.Form); ok {
			return f
		}
	}
	return nil
}

// clearFormError drops a field's validation error once the reader edits it,
// restoring the supporting line the field had before the form wrote the error.
func (i *interactor) clearFormError(n tree.Node) {
	if f := formAt(n); f != nil {
		if id := n.Base().ID(); id != "" {
			f.ClearError(id)
		}
	}
}

// submitField reports a field's Enter: inside a form it validates the whole
// form, otherwise it is the field's own onSubmit value event.
func (i *interactor) submitField(f *tree.Component) {
	if f == nil {
		return
	}
	if cell, ok := f.Base().Node().(*tree.TableCell); ok && cell.Editing {
		i.commitCellEdit(cell)
		return
	}
	if form := formAt(f.Base().Node()); form != nil {
		i.submitForm(form)
		return
	}
	f.Submit.Emit(f.Text.Get())
}

// submitForm validates a form, focuses and reveals the first failing field,
// and returns whether the form passed.
func (i *interactor) submitForm(form *tree.Form) bool {
	valid := form.Submit()
	if !valid {
		if id := form.FirstInvalid(); id != "" && i.tree != nil {
			if n, ok := i.tree.ByID(id); ok {
				i.setKbd(n)
				if c := comp(n); c != nil && isTextField(c) {
					i.setFocus(c)
				}
				for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
					if p.Base().ScrollAxis() != tree.AxisNone {
						p.Base().ScrollToChild(id, tree.ScrollCenter)
					}
				}
			}
		}
	}
	i.markDirty()
	return valid
}

// scrollsVertically reports whether a node's own scroll axis includes Y.
func scrollsVertically(n tree.Node) bool {
	if n == nil {
		return false
	}
	a := n.Base().ScrollAxis()
	return a == tree.AxisY || a == tree.AxisBoth
}

// tooltipAt returns the nearest Tooltip at or above n.
func tooltipAt(n tree.Node) *tree.Tooltip {
	for ; n != nil; n = n.Base().Parent() {
		if t, ok := n.(*tree.Tooltip); ok {
			return t
		}
	}
	return nil
}

// armTooltip starts the long press that reveals a tooltip on a touch screen
// (or a held mouse press). A move past the slop or an early release stops it.
func (i *interactor) armTooltip(hit tree.Node, x, y float64) {
	i.stopTooltipTimer()
	tip := tooltipAt(hit)
	if tip == nil || tip.Text.Get() == "" {
		return
	}
	i.tipNode = tip
	i.tipX, i.tipY = x, y
	i.tipTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.showTooltip(tip) })
		}
	})
}

// stopTooltipTimer cancels a pending tooltip without hiding a pinned one.
func (i *interactor) stopTooltipTimer() {
	if i.tipTimer != nil {
		i.tipTimer.Stop()
		i.tipTimer = nil
	}
	i.tipNode = nil
}

// showTooltip pins a tooltip's bubble until the next press elsewhere.
func (i *interactor) showTooltip(tip *tree.Tooltip) {
	if tip == nil || i.tipTimer == nil && i.tipNode != tip {
		return
	}
	if i.tipNode != nil && i.tipNode != tip {
		return
	}
	i.tipTimer = nil
	i.tipNode = nil
	i.hidePinnedTooltip()
	i.tipPinned = tip
	if c := comp(tip); c != nil {
		c.Hover = true
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.markDirty()
}

// hidePinnedTooltip drops the bubble a long press left on screen.
func (i *interactor) hidePinnedTooltip() {
	if i.tipPinned == nil {
		return
	}
	if c := comp(i.tipPinned); c != nil {
		c.Hover = false
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.tipPinned = nil
	i.markDirty()
}

// dismissibleAt returns the nearest Dismissible at or above n.
func dismissibleAt(n tree.Node) *tree.Dismissible {
	for ; n != nil; n = n.Base().Parent() {
		if d, ok := n.(*tree.Dismissible); ok {
			return d
		}
	}
	return nil
}

// refreshIndicatorAt returns the nearest RefreshIndicator at or above n.
func refreshIndicatorAt(n tree.Node) *tree.RefreshIndicator {
	for ; n != nil; n = n.Base().Parent() {
		if r, ok := n.(*tree.RefreshIndicator); ok {
			return r
		}
	}
	return nil
}

// routerAt returns the nearest Router at or above n.
func routerAt(n tree.Node) *tree.Router {
	for ; n != nil; n = n.Base().Parent() {
		if r, ok := n.(*tree.Router); ok {
			return r
		}
	}
	return nil
}

// routerSwipeBlocked reports a horizontally scrolling control between the
// press and the router: it owns the drag so a horizontal list still scrolls.
func routerSwipeBlocked(hit tree.Node, r *tree.Router) bool {
	for n := hit; n != nil && n.Base() != r.Base(); n = n.Base().Parent() {
		ax := n.Base().ScrollAxis()
		if (ax == tree.AxisX || ax == tree.AxisBoth) && n.Base().ScrollMaxFor(tree.AxisX) > 0 {
			return true
		}
	}
	return false
}

// cancelRouterPress drops a router candidate without navigating.
func (i *interactor) cancelRouterPress() {
	i.routerNode, i.routerHit = nil, nil
	i.routerMoved = false
	i.routerVel, i.routerVelAt = 0, time.Time{}
	i.routerSign = 0
}

// sampleRouterVel updates the horizontal release velocity after a pointer
// move. The sign makes positive velocity mean "towards the target page".
func (i *interactor) sampleRouterVel(x float64) {
	now := time.Now()
	dt := now.Sub(i.routerLastAt).Seconds()
	if dt <= 0 {
		dt = 1.0 / 120
	} else if dt > 0.12 {
		dt = 1.0 / 120
		i.routerVel = 0
	}
	delta := (x - i.routerLastX) * i.routerSign
	i.routerVel = delta / dt
	i.routerVelAt = now
	i.routerLastX, i.routerLastAt = x, now
}

// routerReleaseVel returns the velocity at release, or zero after a pause.
func (i *interactor) routerReleaseVel() float64 {
	if i.routerVelAt.IsZero() {
		return 0
	}
	elapsed := time.Since(i.routerVelAt).Seconds()
	if elapsed > 0.1 {
		return 0
	}
	return i.routerVel * math.Exp(-elapsed/0.04)
}

// claimRouter cancels the press target and starts previewing the page move.
func (i *interactor) claimRouter(sign float64) {
	i.routerMoved = true
	i.routerSign = sign
	if target := i.pressed; target != nil {
		target.Base().SetStatePressed(false)
		target.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(target); c != nil && c.Pressed {
			c.Pressed = false
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.pressed = nil
	i.scrollNode = nil
	i.dragging = false
	i.scrolled = false
	i.stopGestureTimer()
	i.gesture, i.gestureNode, i.gestureDown = nil, nil, false
	i.cancelDrawerPress()
}

// routerMove turns a horizontal press that left the slop into a Router swipe.
func (i *interactor) routerMove(x, y float64) bool {
	r := i.routerNode
	if r == nil {
		return false
	}
	if i.routerMoved && r.SwipeDisabled.Get() {
		commit := r.SwipeProgress() >= tree.RouterSwipeThreshold
		i.cancelRouterPress()
		r.FinishSwipe(commit)
		i.markDirty()
		return true
	}
	if !i.routerMoved {
		dx, dy := x-i.routerStartX, y-i.routerStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		if dx == 0 || math.Abs(dx) < math.Abs(dy) {
			i.cancelRouterPress()
			return false
		}
		if routerSwipeBlocked(i.routerHit, r) {
			i.cancelRouterPress()
			return false
		}
		rtl := i.windowRTL()
		dir := -1
		if (dx > 0) == rtl {
			dir = 1
		}
		if !r.StartSwipe(dir) {
			i.cancelRouterPress()
			return false
		}
		sign := 1.0
		if dx < 0 {
			sign = -1
		}
		i.claimRouter(sign)
		i.routerLastX = i.routerStartX
		i.routerVel = 0
		if i.routerLastAt.IsZero() {
			i.routerLastAt = time.Now()
		}
	}
	r = i.routerNode
	if r == nil {
		return false
	}
	i.sampleRouterVel(x)
	r = i.routerNode
	if r == nil {
		return false
	}
	w := absoluteRect(r).W
	if w <= 0 {
		return true
	}
	dx := (x - i.routerStartX) * i.routerSign
	r.DragSwipe(i.routerStartProgress + dx/w)
	i.markDirty()
	return true
}

// finishRouter settles a released router swipe: a fast fling overrides the
// share threshold, so a short flick can still navigate.
func (i *interactor) finishRouter() {
	r := i.routerNode
	moved := i.routerMoved
	vel := i.routerReleaseVel()
	i.cancelRouterPress()
	if r == nil || !moved || !r.SwipeDragging() {
		return
	}
	p := r.SwipeProgress()
	commit := p >= tree.RouterSwipeThreshold
	if math.Abs(vel) >= tree.RouterFlingMinSpeed {
		commit = vel > 0
	}
	r.FinishSwipe(commit)
	i.markDirty()
}

// drawerWrapperAt returns the nearest DrawerWrapper at or above n.
func drawerWrapperAt(n tree.Node) *tree.DrawerWrapper {
	for ; n != nil; n = n.Base().Parent() {
		if d, ok := n.(*tree.DrawerWrapper); ok {
			return d
		}
	}
	return nil
}

// drawerSwipeBlocked reports a horizontally scrolling control between the press
// and the wrapper: it owns the drag so a carousel or a horizontal list still
// scrolls inside the drawer wrapper.
func drawerSwipeBlocked(hit tree.Node, dw *tree.DrawerWrapper) bool {
	for n := hit; n != nil && n.Base() != dw.Base(); n = n.Base().Parent() {
		ax := n.Base().ScrollAxis()
		if (ax == tree.AxisX || ax == tree.AxisBoth) && n.Base().ScrollMaxFor(tree.AxisX) > 0 {
			return true
		}
	}
	return false
}

// parentDrawer returns the next DrawerWrapper above dw, if any.
func parentDrawer(dw *tree.DrawerWrapper) *tree.DrawerWrapper {
	if dw == nil {
		return nil
	}
	for n := dw.Base().Parent(); n != nil; n = n.Base().Parent() {
		if d, ok := n.(*tree.DrawerWrapper); ok {
			return d
		}
	}
	return nil
}

// drawerSwipeFor reports which side a horizontal swipe dx should move and its
// opening direction (+1 for a left-edge panel, -1 for a right-edge panel).
func drawerSwipeFor(dw *tree.DrawerWrapper, dx float64) (string, float64, bool) {
	if dw == nil {
		return "", 0, false
	}
	if active := dw.ActiveSide(); active != "" && (dw.Shown.Get() || dw.Progress > 0.001 || dw.BlocksContent()) {
		dir := 1.0
		if !dw.PanelOnLeft(active) {
			dir = -1
		}
		if dir*dx > 0 && dw.Progress >= 0.999 {
			return "", 0, false
		}
		if dir*dx < 0 && dw.Progress <= 0.001 {
			return "", 0, false
		}
		return active, dir, true
	}
	for _, side := range []string{tree.DrawerSideLeading, tree.DrawerSideTrailing} {
		if !dw.UsablePanel(side) {
			continue
		}
		dir := 1.0
		if !dw.PanelOnLeft(side) {
			dir = -1
		}
		if dir*dx > 0 {
			return side, dir, true
		}
	}
	return "", 0, false
}

// cancelDrawerPress drops a drawer candidate without settling it.
func (i *interactor) cancelDrawerPress() {
	i.drawerNode, i.drawerHit = nil, nil
	i.drawerMoved, i.drawerScrim = false, false
	i.drawerDir = 0
}

// claimDrawer starts dragging a side of dw in a fixed direction.
func (i *interactor) claimDrawer(dw *tree.DrawerWrapper, side string, dir float64) {
	i.drawerNode = dw
	i.drawerMoved = true
	i.drawerDir = dir
	i.drawerScrim = false
	dw.BeginDrag(side)
	i.drawerStartProgress = dw.Progress
	if target := i.pressed; target != nil {
		target.Base().SetStatePressed(false)
		target.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(target); c != nil && c.Pressed {
			c.Pressed = false
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.pressed = nil
	i.scrollNode = nil
	i.dragging = false
	i.scrolled = false
	i.stopGestureTimer()
	i.gesture, i.gestureNode, i.gestureDown = nil, nil, false
}

// openDrawerAt returns the visible drawer that is open or opening, if any.
func openDrawerAt(t *tree.Tree) *tree.DrawerWrapper {
	if t == nil {
		return nil
	}
	var out *tree.DrawerWrapper
	t.WalkVisible(func(n tree.Node) {
		if d, ok := n.(*tree.DrawerWrapper); ok && (d.IsOpen() || d.Progress > 0.001) {
			out = d
		}
	})
	return out
}

// drawerMove turns a horizontal press that left the slop into a drawer drag.
// It follows the pointer from either state; the card under the finger and a
// click are cancelled once the drag claims the gesture.
func (i *interactor) drawerMove(x, y float64) bool {
	dw := i.drawerNode
	if dw == nil {
		return false
	}
	if i.drawerMoved && dw.SwipeDisabled.Get() {
		open := dw.Progress >= tree.DrawerSnapThreshold
		i.cancelDrawerPress()
		dw.EndDrag(open)
		return true
	}
	if !i.drawerMoved {
		dx, dy := x-i.drawerStartX, y-i.drawerStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		if dx == 0 || math.Abs(dx) < math.Abs(dy) {
			i.cancelDrawerPress()
			return false
		}
		if i.drawerScrim {
			if dw.SwipeDisabled.Get() {
				i.cancelDrawerPress()
				return false
			}
			side, dir, ok := drawerSwipeFor(dw, dx)
			if !ok || side != dw.ActiveSide() {
				i.cancelDrawerPress()
				return false
			}
			i.claimDrawer(dw, side, dir)
		} else {
			claimed := false
			for cand := dw; cand != nil; cand = parentDrawer(cand) {
				if cand.SwipeDisabled.Get() {
					continue
				}
				if i.drawerHit != nil && drawerSwipeBlocked(i.drawerHit, cand) {
					continue
				}
				side, dir, ok := drawerSwipeFor(cand, dx)
				if !ok {
					continue
				}
				i.claimDrawer(cand, side, dir)
				claimed = true
				break
			}
			if !claimed {
				i.cancelDrawerPress()
				return false
			}
		}
	}
	dw = i.drawerNode
	if dw == nil {
		return false
	}
	side := dw.ActiveSide()
	if side == "" {
		return true
	}
	delta := x - i.drawerStartX
	panelW := dw.PanelWidth(side)
	if panelW <= 0 {
		if pb := dw.PanelBase(side); pb != nil {
			panelW = pb.Bounds().W
		}
	}
	if panelW <= 0 {
		return true
	}
	dw.DragTo(i.drawerStartProgress + i.drawerDir*delta/panelW)
	i.markDirty()
	return true
}

// finishDrawer settles a released drag: past half open it opens, otherwise it
// closes; a scrim tap closes on release and a press that never dragged leaves
// the animation alone.
func (i *interactor) finishDrawer() {
	dw := i.drawerNode
	moved, scrim := i.drawerMoved, i.drawerScrim
	i.cancelDrawerPress()
	if dw == nil {
		return
	}
	if !moved {
		if scrim {
			dw.Settle(false)
		} else {
			dw.CancelDrag()
		}
		return
	}
	dw.EndDrag(dw.Progress >= tree.DrawerSnapThreshold)
}

// dismissMove turns a press that has left the slop into a swipe. The wrapper's
// direction decides whether the movement belongs to it; otherwise a vertical
// scroll still owns the gesture.
func (i *interactor) dismissMove(x, y float64) bool {
	d := i.dismissNode
	if d == nil || d.Disabled.Get() {
		return false
	}
	if !i.dismissMoved {
		dx, dy := x-i.dismissStartX, y-i.dismissStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		horizontal := math.Abs(dx) >= math.Abs(dy)
		sign := 1.0
		if (horizontal && dx < 0) || (!horizontal && dy < 0) {
			sign = -1
		}
		if !d.Allows(horizontal, sign) {
			i.dismissNode = nil
			return false
		}
		i.dismissMoved = true
		i.dismissHorizontal = horizontal
		// A swipe is not a click, and it owns the gesture instead of the page.
		if target := i.pressed; target != nil {
			target.Base().SetStatePressed(false)
			target.Base().MarkDirty(tree.DirtyPaint)
			if c := comp(target); c != nil && c.Pressed {
				c.Pressed = false
			}
		}
		i.pressed = nil
		i.scrollNode = nil
		i.dragging = false
		i.scrolled = false
		i.stopGestureTimer()
		i.gesture, i.gestureNode, i.gestureDown = nil, nil, false
	}
	if i.dismissHorizontal {
		d.OffsetX = d.ClampOffset(true, x-i.dismissStartX)
		d.OffsetY = 0
	} else {
		d.OffsetY = d.ClampOffset(false, y-i.dismissStartY)
		d.OffsetX = 0
	}
	d.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// finishDismiss releases a swipe: past the threshold it slides off and emits
// Dismiss, short of it it slides back.
func (i *interactor) finishDismiss() {
	d := i.dismissNode
	i.dismissNode = nil
	if d == nil || !i.dismissMoved {
		i.dismissMoved = false
		return
	}
	i.dismissMoved = false
	offset := d.OffsetX
	dir := tree.DismissName(true, offset)
	if !i.dismissHorizontal {
		offset = d.OffsetY
		dir = tree.DismissName(false, offset)
	}
	r := absoluteRect(d)
	extent := r.W
	if !i.dismissHorizontal {
		extent = r.H
	}
	if i.tree.ReducedMotion() || extent <= 0 {
		d.OffsetX, d.OffsetY = 0, 0
		if math.Abs(offset) >= extent*tree.DismissThreshold {
			d.Base().SetVisible(false)
			d.Dismiss.Emit(dir)
		}
		d.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return
	}
	to := 0.0
	fire := false
	if math.Abs(offset) >= extent*tree.DismissThreshold {
		fire = true
		to = math.Copysign(extent+24, offset)
	}
	i.startDismiss(d, offset, to, fire, dir)
}

// startDismiss begins the slide a swipe ends in.
func (i *interactor) startDismiss(d *tree.Dismissible, from, to float64, fire bool, dir string) {
	i.dismissAnim = d
	i.dismissFrom = from
	i.dismissTo = to
	i.dismissT = 0
	i.dismissFire = fire
	i.dismissDir = dir
	i.markDirty()
}

// tickDismiss advances the release slide and reports whether it needs a frame.
func (i *interactor) tickDismiss(dt float64) bool {
	d := i.dismissAnim
	if d == nil {
		return false
	}
	i.dismissT += dt
	p := min(i.dismissT/tree.DismissDur, 1)
	v := i.dismissFrom + (i.dismissTo-i.dismissFrom)*Standard(p)
	if i.dismissHorizontal {
		d.OffsetX = v
	} else {
		d.OffsetY = v
	}
	d.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	if p >= 1 {
		i.dismissAnim = nil
		d.OffsetX, d.OffsetY = 0, 0
		if i.dismissFire {
			d.Base().SetVisible(false)
			d.Dismiss.Emit(i.dismissDir)
		}
		i.dismissFire = false
		i.dismissDir = ""
	}
	return true
}

// pullRefresh turns a pull at the top edge of a scrollable into a refresh
// indicator drag. It returns false when the wrapper does not own the pull.
func (i *interactor) pullRefresh(n tree.Node, panY float64) bool {
	ri := i.refreshPull
	if ri == nil {
		if i.dragAxis != tree.AxisY || panY >= 0 {
			return false
		}
		ri = refreshIndicatorAt(n)
		if ri == nil || ri.Disabled.Get() || ri.Refreshing.Get() {
			return false
		}
		i.refreshPull = ri
	}
	if ri.Disabled.Get() {
		return false
	}
	amount := -panY * 0.45
	ri.Pull += amount
	if ri.Pull < 0 {
		ri.Pull = 0
	}
	if ri.Pull > tree.RefreshMaxPull {
		ri.Pull = tree.RefreshMaxPull
	}
	if i.overscrollNode != nil {
		i.overscrollNode.Base().ClearOverscroll()
		i.overscrollNode = nil
	}
	ri.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// finishRefresh releases a pull: past the threshold it starts the spinner and
// fires Refresh, short of it the pull drops back.
func (i *interactor) finishRefresh() {
	ri := i.refreshPull
	i.refreshPull = nil
	if ri == nil {
		return
	}
	if ri.Pull >= tree.RefreshThreshold && !ri.Disabled.Get() && !ri.Refreshing.Get() {
		ri.Pull = 0
		ri.Refreshing.Set(true)
		ri.Refresh.Emit(struct{}{})
	} else {
		ri.Pull = 0
	}
	ri.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// syncPaletteFocus keeps keyboard focus on an open command palette and drops
// it when the palette closes, including a close the app did from Go.
func (i *interactor) syncPaletteFocus() {
	cp := tree.OpenCommandPalette(i.tree)
	if cp == nil {
		i.clearPaletteFocus()
		return
	}
	n := cp.Base().Node()
	if i.kbd != n {
		i.setKbd(n)
	}
}

// clearPaletteFocus drops both the keyboard target and the text focus a closed
// palette held. setKbd(nil) alone leaves focus behind, which would keep the
// on-screen keyboard up.
func (i *interactor) clearPaletteFocus() {
	if i.kbd != nil && i.kbd.Kind() == "CommandPalette" {
		i.setKbd(nil)
	}
	if i.focus != nil {
		if _, ok := i.focus.Base().Node().(*tree.CommandPalette); ok {
			i.setFocus(nil)
		}
	}
}

// paletteKey drives the open palette from the keyboard: arrows move the
// highlight, Enter runs it and Escape closes. Other keys fall through to the
// field editing path so the query can be typed, edited and pasted.
func (i *interactor) paletteKey(cp *tree.CommandPalette, k tree.Key, mods tree.Mods) bool {
	lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(cp.Sync()))
	rows := lay.Rows
	if rows < 1 {
		rows = 1
	}
	switch k {
	case tree.KeyEscape:
		i.closePalette(cp)
	case tree.KeyTab:
		// The palette is modal: Tab stays in its field.
	case tree.KeyDown:
		cp.MoveActive(1, rows)
	case tree.KeyUp:
		cp.MoveActive(-1, rows)
	case tree.KeyEnter:
		i.runPaletteActive(cp)
	default:
		return false
	}
	return true
}

// closePalette hides the palette and releases keyboard focus if it held it.
func (i *interactor) closePalette(cp *tree.CommandPalette) {
	if cp == nil {
		return
	}
	cp.Close()
	i.clearPaletteFocus()
	i.markDirty()
}

// runPaletteActive closes the palette and runs the highlighted command.
func (i *interactor) runPaletteActive(cp *tree.CommandPalette) {
	cmd, ok := cp.ActiveCommand()
	i.closePalette(cp)
	if ok && cmd.Run != nil {
		cmd.Run()
	}
	i.markDirty()
}

// paletteClick handles a press on the open palette: the field keeps focus, a
// row runs its command, and the scrim closes it.
func (i *interactor) paletteClick(cp *tree.CommandPalette, x, y float64) {
	if cp == nil || !cp.Shown.Get() {
		return
	}
	list := cp.Sync()
	lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(list))
	if !lay.Panel.Contains(x, y) {
		i.closePalette(cp)
		return
	}
	if lay.Field.Contains(x, y) {
		i.setKbd(cp.Base().Node())
		return
	}
	row := lay.RowAt(y)
	if row < 0 {
		return
	}
	pos := cp.Scroll + row
	if pos < 0 || pos >= len(list) {
		return
	}
	cmd, ok := cp.CommandAt(list[pos])
	if !ok {
		return
	}
	i.closePalette(cp)
	if cmd.Run != nil {
		cmd.Run()
	}
	i.markDirty()
}

// toggleMenuButton opens a title's menu and closes the others, or closes it
// when it is already open.
func (i *interactor) toggleMenuButton(mb *tree.MenuButton) {
	if mb.Open.Get() {
		mb.Open.Set(false)
		i.tree.Walk(func(n tree.Node) {
			if mi, ok := n.(*tree.MenuItem); ok && mi.Open.Get() && isDescendantOf(n, mb) {
				mi.Open.Set(false)
			}
		})
		return
	}
	i.closeAllMenus()
	mb.Open.Set(true)
}

// closeAllMenus closes every open menu button, submenu and context menu, and
// reports whether one was open.
func (i *interactor) closeAllMenus() bool {
	closed := false
	i.tree.WalkVisible(func(n tree.Node) {
		switch p := n.(type) {
		case *tree.MenuButton:
			if p.Open.Get() {
				p.Open.Set(false)
				closed = true
			}
		case *tree.MenuItem:
			if p.Open.Get() {
				p.Open.Set(false)
				closed = true
			}
		case *tree.ContextMenu:
			if p.Open.Get() {
				p.Open.Set(false)
				closed = true
			}
		}
	})
	return closed
}

// hoverSubmenus opens the submenu of the row under the pointer and closes the
// ones the pointer left. Walking past sibling rows therefore swaps the open
// branch, while moving into a submenu keeps the chain it belongs to.
func (i *interactor) hoverSubmenus(hit tree.Node) {
	if hit == nil {
		return
	}
	i.tree.WalkVisible(func(n tree.Node) {
		mi, ok := n.(*tree.MenuItem)
		if ok && mi.Panel != nil && mi.Open.Get() && !isDescendantOf(hit, n) &&
			!mi.Component.Disabled.Get() {
			mi.Open.Set(false)
			i.markDirty()
		}
	})
	for n := hit; n != nil; n = n.Base().Parent() {
		mi, ok := n.(*tree.MenuItem)
		if !ok || mi.Panel == nil {
			continue
		}
		if !mi.Open.Get() && !mi.Component.Disabled.Get() {
			mi.Open.Set(true)
			i.markDirty()
		}
		break
	}
}

// closeMenusOutside closes a menu a press did not land in. A menu button owns
// its whole box; a context menu only owns its floating panel, so a press on the
// content itself closes it and still does what the content says.
func (i *interactor) closeMenusOutside(hit tree.Node) {
	i.tree.WalkVisible(func(n tree.Node) {
		switch p := n.(type) {
		case *tree.MenuButton:
			if p.Open.Get() && !isDescendantOf(hit, n) {
				p.Open.Set(false)
			}
		case *tree.MenuItem:
			if p.Open.Get() && !isDescendantOf(hit, n) {
				p.Open.Set(false)
			}
		case *tree.ContextMenu:
			if p.Open.Get() && (p.Panel == nil || !isDescendantOf(hit, p.Panel)) {
				p.Open.Set(false)
			}
		}
	})
}

// closeOtherSelects keeps one list open: a second select closes the first.
func (i *interactor) closeOtherSelects(keep tree.Node) {
	i.tree.WalkVisible(func(n tree.Node) {
		s, ok := n.(*tree.Select)
		if !ok || n == keep || !s.Shown.Get() {
			return
		}
		s.SetOpen(false)
		n.Base().MarkDirty(tree.DirtyPaint)
	})
}

// closeOpenSelects closes every open list, which Tab does before it moves on.
func (i *interactor) closeOpenSelects() {
	i.closeOtherSelects(nil)
}

// selectActivate opens the list, closes it, or picks the row under the pointer.
func (i *interactor) selectActivate(n tree.Node, sel *tree.Select, x, y float64) {
	if sel.Shown.Get() {
		panel, rows := sel.Panel(absoluteRect(n), tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()})
		if rows > 0 && panel.Contains(x, y) {
			if idx := sel.RowAt(panel, y); idx >= 0 {
				if sel.Multiple.Get() {
					sel.ToggleIndex(idx)
				} else {
					sel.SelectIndex(idx)
				}
				i.markDirty()
			}
			return
		}
		sel.SetOpen(false)
		i.markDirty()
		return
	}
	i.closeOtherSelects(n)
	i.setKbd(n)
	if v := int(sel.SelectedIndex.Get()); v >= 0 {
		sel.Active = v
	}
	sel.SetOpen(true)
	i.markDirty()
}

// selectKey drives an open (or closed) select from the keyboard: arrows move,
// Enter picks, Escape closes.
func (i *interactor) selectKey(sel *tree.Select, k tree.Key, mods tree.Mods) bool {
	options := len(sel.Options.Get())
	if options == 0 || sel.ReadOnly.Get() {
		return false
	}
	if !sel.Shown.Get() {
		switch k {
		case tree.KeyEnter, tree.KeySpace, tree.KeyDown:
			i.closeOtherSelects(nil)
			sel.SetOpen(true)
			i.markDirty()
			return true
		case tree.KeyUp:
			i.closeOtherSelects(nil)
			sel.SetOpen(true)
			sel.Active = options - 1
			sel.EnsureVisible(sel.VisibleRows)
			i.markDirty()
			return true
		}
		return false
	}
	rows := sel.VisibleRows
	if rows <= 0 {
		rows = tree.SelectMaxRows
	}
	switch k {
	case tree.KeyDown:
		sel.MoveActive(1)
		sel.EnsureVisible(rows)
	case tree.KeyUp:
		sel.MoveActive(-1)
		sel.EnsureVisible(rows)
	case tree.KeyHome:
		if list := sel.Matches(); len(list) > 0 {
			sel.Active = list[0]
		}
		sel.EnsureVisible(rows)
	case tree.KeyEnd:
		if list := sel.Matches(); len(list) > 0 {
			sel.Active = list[len(list)-1]
		}
		sel.EnsureVisible(rows)
	case tree.KeyEnter, tree.KeySpace:
		sel.PickActive()
	case tree.KeyEscape:
		sel.SetOpen(false)
	default:
		return false
	}
	i.markDirty()
	return true
}

// searchSelectKey drives the field of a searchable select: Down and Up open the
// list and walk its matches, Enter picks one, Escape closes. Any other key is a
// text edit and falls through to the field path.
func (i *interactor) searchSelectKey(sel *tree.Select, k tree.Key) bool {
	if sel.ReadOnly.Get() {
		return false
	}
	if !sel.Shown.Get() {
		switch k {
		case tree.KeyDown, tree.KeyUp:
			i.closeOtherSelects(sel.Base().Node())
			sel.SetOpen(true)
			i.markDirty()
			return true
		}
		return false
	}
	rows := sel.VisibleRows
	if rows <= 0 {
		rows = tree.SelectMaxRows
	}
	switch k {
	case tree.KeyDown:
		sel.MoveActive(1)
		sel.EnsureVisible(rows)
	case tree.KeyUp:
		sel.MoveActive(-1)
		sel.EnsureVisible(rows)
	case tree.KeyEnter:
		sel.PickActive()
	case tree.KeyEscape:
		sel.SetOpen(false)
	default:
		return false
	}
	i.markDirty()
	return true
}

// accessibilityAction is what a platform screen reader asks a node to do:
// focus it, click it, or replace a text field's value. It runs on the UI
// goroutine, the same one that owns the tree.
func (i *interactor) accessibilityAction(n tree.Node, action, text string) {
	if n == nil {
		return
	}
	switch action {
	case "focus":
		i.setKbd(n)
		if c := comp(n); c != nil && isTextField(c) {
			i.setFocus(c)
		}
		i.markDirty()
	case "click":
		r := absoluteRect(n)
		y := r.Y + r.H/2
		if acc, ok := n.(*tree.Accordion); ok {
			y = r.Y + acc.HeaderHeight()/2
		}
		i.setKbd(n)
		i.activate(n, comp(n), r.X+r.W/2, y)
		i.markDirty()
	case "setText":
		c := comp(n)
		if c == nil || !isTextField(c) {
			return
		}
		i.setKbd(n)
		i.setFocus(c)
		i.applyEdit(c, text, len(text))
		i.imeSync()
	}
}

// transferListAt returns the TransferList at or above a hit node, if any.
func transferListAt(n tree.Node) *tree.TransferList {
	for ; n != nil; n = n.Base().Parent() {
		if tl, ok := n.(*tree.TransferList); ok {
			return tl
		}
	}
	return nil
}

// transferPosition finds an option index in a pane's display order, or -1.
func transferPosition(items []int, index int) int {
	for i, v := range items {
		if v == index {
			return i
		}
	}
	return -1
}

// transferEnsure scrolls a pane just enough to show row pos within rows.
func transferEnsure(scroll *int, pos, rows, total int) {
	if rows < 1 {
		rows = 1
	}
	maxScroll := total - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if pos < *scroll {
		*scroll = pos
	}
	if pos >= *scroll+rows {
		*scroll = pos - rows + 1
	}
	if *scroll > maxScroll {
		*scroll = maxScroll
	}
	if *scroll < 0 {
		*scroll = 0
	}
}

// transferActivate handles a press on a pane row or one of the arrow buttons.
func (i *interactor) transferActivate(n tree.Node, tl *tree.TransferList, x, y float64) {
	if tl.ReadOnly.Get() {
		return
	}
	r := absoluteRect(n)
	lay := tree.TransferLayoutOf(r, i.windowRTL())
	if lay.MoveToTarget.Contains(x, y) {
		i.transferMove(tl, true, lay)
		return
	}
	if lay.MoveToSource.Contains(x, y) {
		i.transferMove(tl, false, lay)
		return
	}
	if lay.SourcePane.Contains(x, y) {
		tl.ActivePane = 0
		if y >= lay.SourceBody.Y && y < lay.SourceBody.Y+lay.SourceBody.H {
			row := int((y-lay.SourceBody.Y)/tree.TransferRow) + tl.SourceScroll
			items := tl.SourceIndices()
			if row >= 0 && row < len(items) {
				tl.SourceCursor = items[row]
			}
		}
		i.markDirty()
		return
	}
	if lay.TargetPane.Contains(x, y) {
		tl.ActivePane = 1
		if y >= lay.TargetBody.Y && y < lay.TargetBody.Y+lay.TargetBody.H {
			row := int((y-lay.TargetBody.Y)/tree.TransferRow) + tl.TargetScroll
			items := tl.TargetIndices()
			if row >= 0 && row < len(items) {
				tl.TargetCursor = items[row]
			}
		}
		i.markDirty()
	}
}

// transferMove moves the highlighted row across the panes, then places the
// cursors on the next row the same pane and on the moved row in the other.
func (i *interactor) transferMove(tl *tree.TransferList, fromSource bool, lay tree.TransferLayout) bool {
	if tl.Disabled.Get() || tl.ReadOnly.Get() {
		return false
	}
	rows := lay.Rows
	moved := false
	if fromSource {
		if !tl.CanMoveToTarget() {
			return false
		}
		idx := tl.SourceCursor
		pos := transferPosition(tl.SourceIndices(), idx)
		if !tl.MoveToTarget(idx) {
			return false
		}
		moved = true
		src := tl.SourceIndices()
		if len(src) == 0 {
			tl.SourceCursor, tl.SourceScroll = -1, 0
		} else {
			if pos < 0 || pos >= len(src) {
				pos = len(src) - 1
			}
			tl.SourceCursor = src[pos]
			transferEnsure(&tl.SourceScroll, pos, rows, len(src))
		}
		dst := tl.TargetIndices()
		tl.TargetCursor = idx
		if p := transferPosition(dst, idx); p >= 0 {
			transferEnsure(&tl.TargetScroll, p, rows, len(dst))
		}
	} else {
		if !tl.CanMoveToSource() {
			return false
		}
		idx := tl.TargetCursor
		pos := transferPosition(tl.TargetIndices(), idx)
		if !tl.MoveToSource(idx) {
			return false
		}
		moved = true
		dst := tl.TargetIndices()
		if len(dst) == 0 {
			tl.TargetCursor, tl.TargetScroll = -1, 0
		} else {
			if pos < 0 || pos >= len(dst) {
				pos = len(dst) - 1
			}
			tl.TargetCursor = dst[pos]
			transferEnsure(&tl.TargetScroll, pos, rows, len(dst))
		}
		src := tl.SourceIndices()
		tl.SourceCursor = idx
		if p := transferPosition(src, idx); p >= 0 {
			transferEnsure(&tl.SourceScroll, p, rows, len(src))
		}
	}
	tl.ClampScroll(rows)
	if moved {
		i.markDirty()
	}
	return moved
}

// transferKey drives a focused transfer list: Up/Down move in the active pane,
// Left/Right switch panes, Home/End jump, Enter/Space transfer the cursor row.
func (i *interactor) transferKey(n tree.Node, tl *tree.TransferList, k tree.Key) bool {
	if tl.Disabled.Get() || tl.ReadOnly.Get() {
		return false
	}
	r := absoluteRect(n)
	lay := tree.TransferLayoutOf(r, i.windowRTL())
	rows := lay.Rows
	source := tl.ActivePane == 0
	items := tl.SourceIndices()
	cursor := tl.SourceCursor
	if !source {
		items = tl.TargetIndices()
		cursor = tl.TargetCursor
	}
	switch k {
	case tree.KeyUp, tree.KeyDown, tree.KeyHome, tree.KeyEnd:
		if len(items) == 0 {
			return true
		}
		pos := transferPosition(items, cursor)
		switch k {
		case tree.KeyUp:
			if pos < 0 {
				pos = 0
			} else {
				pos--
			}
		case tree.KeyDown:
			if pos < 0 {
				pos = 0
			} else {
				pos++
			}
		case tree.KeyHome:
			pos = 0
		case tree.KeyEnd:
			pos = len(items) - 1
		}
		if pos < 0 {
			pos = 0
		}
		if pos >= len(items) {
			pos = len(items) - 1
		}
		if source {
			tl.SourceCursor = items[pos]
			transferEnsure(&tl.SourceScroll, pos, rows, len(items))
		} else {
			tl.TargetCursor = items[pos]
			transferEnsure(&tl.TargetScroll, pos, rows, len(items))
		}
		i.markDirty()
		return true
	case tree.KeyLeft, tree.KeyRight:
		toTarget := tree.KeyRight
		if i.windowRTL() {
			toTarget = tree.KeyLeft
		}
		if k == toTarget {
			tl.ActivePane = 1
			dst := tl.TargetIndices()
			if transferPosition(dst, tl.TargetCursor) < 0 && len(dst) > 0 {
				tl.TargetCursor = dst[0]
				transferEnsure(&tl.TargetScroll, 0, rows, len(dst))
			}
		} else {
			tl.ActivePane = 0
			src := tl.SourceIndices()
			if transferPosition(src, tl.SourceCursor) < 0 && len(src) > 0 {
				tl.SourceCursor = src[0]
				transferEnsure(&tl.SourceScroll, 0, rows, len(src))
			}
		}
		i.markDirty()
		return true
	case tree.KeyEnter, tree.KeySpace:
		i.transferMove(tl, source, lay)
		return true
	}
	return false
}

// selectTreeItem makes one row the selected row of its tree, clearing the
// previous one under the same TreeView.
func (i *interactor) selectTreeItem(n tree.Node, c *tree.Component) {
	root := n.Base()
	for p := root.Parent(); p != nil; p = p.Base().Parent() {
		if p.Kind() == "TreeView" {
			root = p.Base()
			break
		}
	}
	var walk func(b *tree.NodeBase)
	walk = func(b *tree.NodeBase) {
		if ti, ok := b.Node().(*tree.TreeItem); ok && b != n.Base() && ti.Selected.Get() {
			ti.Selected.Set(false)
		}
		for _, k := range b.Kids() {
			walk(k)
		}
	}
	walk(root)
	c.Selected.Set(true)
}

// paginationKey moves a focused pagination one page at a time.
func (i *interactor) paginationKey(pg *tree.Pagination, k tree.Key) bool {
	switch k {
	case tree.KeyLeft:
		pg.SetPage(pg.CurrentPage() - 1)
	case tree.KeyRight:
		pg.SetPage(pg.CurrentPage() + 1)
	case tree.KeyHome:
		pg.SetPage(0)
	case tree.KeyEnd:
		pg.SetPage(pg.PageCount() - 1)
	default:
		return false
	}
	i.markDirty()
	return true
}

func (i *interactor) keyboardType(f *tree.Component) string {
	return keyboardTypeFor(f.Keyboard.Get(), f.Obscured(), isMultiline(f))
}

func (i *interactor) Focus(focused bool) {
	i.event("Focus", "focused", focused)
	platform.SetWebviewFocus(focused)
	if term, ok := i.kbd.(*tree.Terminal); ok {
		term.WriteFocus(focused)
	}
	if !focused {
		i.setFocus(nil)
	}
}

func (i *interactor) Resize(width, height int, scale float32) {
	i.event("Resize", "width", width, "height", height, "scale", scale)
	if width <= 0 || height <= 0 {
		return
	}
	if d, ok := i.app.driver.(*gpuDriver); ok {
		d.pendingW, d.pendingH, d.pendingScale = width, height, scale
		d.resized = true
	}
	i.viewportW = float64(width) / float64(maxScale(scale))
	i.viewportH = float64(height) / float64(maxScale(scale))
	if i.tree.Root != nil {
		i.tree.Root.Base().MarkDirty(tree.DirtyLayout)
	}
	i.markDirty()
}

// Expose asks for a frame without touching the tree: the window system needs a
// buffer to finish an interactive resize, but nothing about the design changed.
func (i *interactor) Expose() {
	i.event("Expose")
	i.app.needsFrame = true
}

// ThemeChanged follows the desktop switching between light and dark: the tree
// re-reads the preference and a design that said `theme: app.systemMode` picks
// the other scheme on the next frame.
func (i *interactor) ThemeChanged() {
	i.event("ThemeChanged")
	if i.tree != nil {
		i.tree.SetSystemMode(systemMode())
	}
	i.app.needsFrame = true
}

// Lifecycle follows the app leaving and returning to the foreground. A phone
// shows the home screen and takes the surface away: players pause there, so the
// sound stops with the picture, and the ones that were running resume on
// return. The app hears it through Window.OnLifecycle.
func (i *interactor) Lifecycle(paused bool) {
	i.event("Lifecycle", "paused", paused)
	if i.app == nil {
		return
	}
	i.app.paused = paused
	if paused {
		i.pausedMedia = i.app.pauseAllMedia()
	} else if len(i.pausedMedia) > 0 {
		i.app.resumeMedia(i.pausedMedia)
		i.pausedMedia = nil
	}
	if i.app.win != nil && i.app.win.lifecycle != nil {
		i.app.win.lifecycle(paused)
	}
	i.markDirty()
}

// LocaleChanged follows the desktop's language setting: the tree re-reads it and
// a design that reads `app.systemLanguage` sees the new value on the next frame.
func (i *interactor) LocaleChanged() {
	i.event("LocaleChanged")
	if i.tree != nil {
		i.tree.SetSystemLanguage(systemLanguage())
	}
	i.app.needsFrame = true
}

func (i *interactor) Close() {
	i.event("Close")
	i.app.Quit()
}

func (i *interactor) markDirty() {
	// Every edit ends here, so this is the one place that keeps the input
	// method's caret in step with the field. The platform layer drops repeats.
	i.imeSync()
	i.app.needsFrame = true
	if i.app.driver != nil {
		i.app.driver.wake()
	}
}

// hit finds the topmost node at a point, respecting clipping and visibility.
func (i *interactor) hit(x, y float64) tree.Node {
	if i.tree.Root == nil {
		return nil
	}
	// An open command palette is the topmost modal surface.
	if p := tree.OpenCommandPalette(i.tree); p != nil {
		return p
	}
	// A fullscreen video covers everything, so it owns every press. Its own
	// control bar still decides what the press does.
	if v := tree.FullscreenVideo(i.tree); v != nil {
		return v
	}
	// An open select paints its list outside its own box, so a press there has
	// to find it before the walk of the tree does.
	if n, _ := i.openSelectAt(x, y); n != nil {
		return n
	}
	var found tree.Node
	window := tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()}
	walkHit(i.tree.Root.Base(), 0, 0, x, y, window, window, &found)
	return found
}

// frozenTableHit finds the frozen header column or row cell drawn at a point
// inside a table's leading frozen strip. The strip is painted above the
// scrolled content, so it takes presses before the normal child walk.
func frozenTableHit(t *tree.Table, box, clip tree.Rect, x, y float64) tree.Node {
	n := t.FrozenCount()
	if n <= 0 {
		return nil
	}
	cols := t.TableColumns()
	widths := t.ColumnWidths()
	if len(cols) < n || len(widths) < n {
		return nil
	}
	total := 0.0
	for i := 0; i < n; i++ {
		total += widths[i]
	}
	if total <= 0 {
		return nil
	}
	pe, be := t.Base().PaddingEdges(), t.Base().BorderEdges()
	rtl := t.Base().RTL()
	regionX := box.X + pe.Left + be.Left
	if rtl {
		regionX = box.Right() - pe.Right - be.Right - total
	}
	region := intersectRect(clip, tree.Rect{X: regionX, Y: box.Y, W: total, H: box.H})
	if !region.Contains(x, y) {
		return nil
	}
	_, oy := t.Base().ScrollShift()
	hh := t.HeaderBand()
	sticky := hh > 0 && t.StickyHeader.Get()
	if hh > 0 && len(cols) > 0 {
		hb := cols[0].Base().Bounds()
		hy := box.Y + hb.Y
		if !sticky {
			hy += oy
		}
		if region.Contains(x, y) && y >= hy && y < hy+hb.H {
			if i := frozenColumnIndex(regionX, total, widths, n, rtl, x); i >= 0 {
				return cols[i]
			}
		}
	}
	rowsClip := clip
	if sticky && len(cols) > 0 {
		top := box.Y + cols[0].Base().Bounds().Y + hh
		rowsClip = intersectRect(clip, tree.Rect{X: box.X, Y: top, W: box.W, H: box.Bottom() - top})
	}
	if !rowsClip.Contains(x, y) {
		return nil
	}
	j := frozenColumnIndex(regionX, total, widths, n, rtl, x)
	if j < 0 {
		return nil
	}
	for _, row := range t.TableRows() {
		rb := row.Base().Bounds()
		ry := box.Y + rb.Y + oy
		if y < ry || y >= ry+rb.H {
			continue
		}
		cells := tree.CellNodes(row)
		if j < len(cells) {
			return cells[j]
		}
		return nil
	}
	return nil
}

// frozenColumnIndex maps an x inside the frozen strip to one of the frozen
// columns, counting from the leading edge in the table's direction.
func frozenColumnIndex(regionX, total float64, widths []float64, n int, rtl bool, x float64) int {
	if !rtl {
		left := regionX
		for i := 0; i < n; i++ {
			if x >= left && x < left+widths[i] {
				return i
			}
			left += widths[i]
		}
		return -1
	}
	right := regionX + total
	for i := 0; i < n; i++ {
		if x <= right && x > right-widths[i] {
			return i
		}
		right -= widths[i]
	}
	return -1
}

// panelHitPlace gives a popover panel the same bounds and clip paint gives it,
// so a press on the floating surface lands where it is drawn. ox, oy is the
// parent's absolute origin, and anchor its absolute box.
func panelHitPlace(b *tree.NodeBase, anchor tree.Rect, k *tree.NodeBase, kb tree.Rect, clip, scroll tree.Rect, ox, oy float64) (tree.Rect, tree.Rect) {
	fp, ok := b.Node().(interface {
		PanelNode() tree.Node
		ShiftPanel(anchor, panel tree.Rect, winW, winH float64) (dx, dy float64)
	})
	if !ok || fp.PanelNode() == nil || k != fp.PanelNode().Base() {
		return kb, clip
	}
	winW, winH := b.TreeRef().Viewport()
	if winW <= 0 || winH <= 0 {
		return kb, clip
	}
	abs := tree.Rect{X: ox + kb.X, Y: oy + kb.Y, W: kb.W, H: kb.H}
	// Paint leaves a panel whose anchor scrolled out of the viewport where the
	// content put it, so hit-testing must not clamp it into the window either.
	if vis := intersectRect(anchor, scroll); vis.W <= 0 || vis.H <= 0 {
		return kb, scroll
	}
	dx, dy := fp.ShiftPanel(anchor, abs, winW, winH)
	kb.X += dx
	kb.Y += dy
	return kb, scroll
}

// clickOutside reports a primary press to every element that declared
// onClickOutside and does not contain the press. A popover uses it to dismiss
// itself, so the handler runs on the press, before the control under the
// pointer sees its click. Targets are collected first: a handler that rebuilds
// a list must not change the walk it was found by.
func (i *interactor) clickOutside(hit tree.Node, x, y float64) {
	var targets []*tree.NodeBase
	i.tree.WalkVisible(func(n tree.Node) {
		b := n.Base()
		if b.Outside.Len() == 0 || isDescendantOf(hit, n) || !b.PointerEventsEnabled() {
			return
		}
		// A popover whose panel is hidden is not asking to be dismissed: the
		// element is on the page, but nothing is showing.
		if p, ok := n.(*tree.Popover); ok && p.Panel != nil && !p.Panel.Base().Visible() {
			return
		}
		targets = append(targets, b)
	})
	ev := tree.ClickEvent{X: x, Y: y}
	for _, b := range targets {
		b.Outside.Emit(ev)
	}
}

// walkHit visits children last-first so the topmost node wins.
func walkHit(b *tree.NodeBase, ox, oy float64, x, y float64, clip, scroll tree.Rect, found *tree.Node) {
	if !b.Visible() {
		return
	}
	// A closed command palette is a full-window placeholder that draws
	// nothing; it must not swallow presses meant for the page beneath it.
	if p, ok := b.Node().(*tree.CommandPalette); ok && !p.Shown.Get() {
		return
	}
	br := b.Bounds()
	ox += br.X
	oy += br.Y
	box := tree.Rect{X: ox, Y: oy, W: br.W, H: br.H}

	inner := b.ScrollClip(box)
	kidClip := clip
	if b.ClipsChildren() {
		kidClip = intersectRect(clip, inner)
	}
	if b.ScrollAxis() != tree.AxisNone && b.ClipsChildren() {
		scroll = intersectRect(scroll, inner)
	}
	if t, ok := b.Node().(*tree.Table); ok {
		if hit := frozenTableHit(t, box, kidClip, x, y); hit != nil {
			*found = hit
			return
		}
	}
	kids := b.PaintOrder()
	dw, isDrawer := b.Node().(*tree.DrawerWrapper)
	for n := len(kids) - 1; n >= 0; n-- {
		side := ""
		if isDrawer {
			side = dw.SideOf(kids[n])
		}
		if isDrawer && dw.BlocksContent() && side == "" {
			continue
		}
		kb := kids[n].Bounds()
		kx, ky := b.ChildScrollShift(kids[n])
		kb.X += kx
		kb.Y += ky
		if d, ok := b.Node().(*tree.Dismissible); ok {
			kb.X += d.OffsetX
			kb.Y += d.OffsetY
		}
		if isDrawer {
			if side != "" {
				kb.X += dw.PanelOffset(side)
			} else if dw.IsPush() {
				kb.X += dw.ContentOffset()
			}
		}
		if m, ok := b.Node().(*tree.Map); ok {
			if p, ok := kids[n].Node().(*tree.Point); ok {
				if ax, ay, ok := p.Anchor(m); ok {
					kb.X, kb.Y = ax-kb.W/2, ay-kb.H/2
				} else {
					continue
				}
			}
		}
		kc := b.ChildClip(kids[n], box, kidClip)
		kb, kc = panelHitPlace(b, box, kids[n], kb, kc, scroll, ox, oy)
		walkHitOffset(kids[n], ox, oy, kb, x, y, kc, scroll, found)
		if *found != nil {
			return
		}
	}
	if b.PointerEventsEnabled() && box.Contains(x, y) && clip.Contains(x, y) {
		*found = b.Node()
	}
}

func walkHitOffset(b *tree.NodeBase, ox, oy float64, bounds tree.Rect, x, y float64, clip, scroll tree.Rect, found *tree.Node) {
	if !b.Visible() {
		return
	}
	if p, ok := b.Node().(*tree.CommandPalette); ok && !p.Shown.Get() {
		return
	}
	ox += bounds.X
	oy += bounds.Y
	box := tree.Rect{X: ox, Y: oy, W: bounds.W, H: bounds.H}
	inner := b.ScrollClip(box)
	kidClip := clip
	if b.ClipsChildren() {
		kidClip = intersectRect(clip, inner)
	}
	if b.ScrollAxis() != tree.AxisNone && b.ClipsChildren() {
		scroll = intersectRect(scroll, inner)
	}
	if t, ok := b.Node().(*tree.Table); ok {
		if hit := frozenTableHit(t, box, kidClip, x, y); hit != nil {
			*found = hit
			return
		}
	}
	kids := b.PaintOrder()
	dw, isDrawer := b.Node().(*tree.DrawerWrapper)
	for n := len(kids) - 1; n >= 0; n-- {
		side := ""
		if isDrawer {
			side = dw.SideOf(kids[n])
		}
		if isDrawer && dw.BlocksContent() && side == "" {
			continue
		}
		kb := kids[n].Bounds()
		kx, ky := b.ChildScrollShift(kids[n])
		kb.X += kx
		kb.Y += ky
		if d, ok := b.Node().(*tree.Dismissible); ok {
			kb.X += d.OffsetX
			kb.Y += d.OffsetY
		}
		if isDrawer {
			if side != "" {
				kb.X += dw.PanelOffset(side)
			} else if dw.IsPush() {
				kb.X += dw.ContentOffset()
			}
		}
		if m, ok := b.Node().(*tree.Map); ok {
			if p, ok := kids[n].Node().(*tree.Point); ok {
				if ax, ay, ok := p.Anchor(m); ok {
					kb.X, kb.Y = ax-kb.W/2, ay-kb.H/2
				} else {
					continue
				}
			}
		}
		kc := b.ChildClip(kids[n], box, kidClip)
		kb, kc = panelHitPlace(b, box, kids[n], kb, kc, scroll, ox, oy)
		walkHitOffset(kids[n], ox, oy, kb, x, y, kc, scroll, found)
		if *found != nil {
			return
		}
	}
	if b.PointerEventsEnabled() && box.Contains(x, y) && clip.Contains(x, y) {
		*found = b.Node()
	}
}

// windowRTL reports whether the window lays its content out right to left.
func (i *interactor) windowRTL() bool {
	return i.tree != nil && i.tree.Root != nil && i.tree.Root.Direction.Get() == "rtl"
}

// rtlNode reports whether the tree a node belongs to lays out right to left.
func rtlNode(n tree.Node) bool {
	if n == nil {
		return false
	}
	tr := n.Base().TreeRef()
	return tr != nil && tr.Root != nil && tr.Root.Direction.Get() == "rtl"
}

func (i *interactor) windowW() float64 {
	if i.viewportW > 0 {
		return i.viewportW
	}
	if d, ok := i.app.driver.(*gpuDriver); ok {
		return d.windowLogicalW()
	}
	return 0
}

func (i *interactor) windowH() float64 {
	if i.viewportH > 0 {
		return i.viewportH
	}
	if d, ok := i.app.driver.(*gpuDriver); ok {
		return d.windowLogicalH()
	}
	return 0
}

// setFocus moves keyboard focus, clearing the old field.
func (i *interactor) setFocus(c *tree.Component) {
	if i.focus == c {
		return
	}
	if old := i.focus; old != nil {
		if cell, ok := old.Base().Node().(*tree.TableCell); ok && cell.Editing {
			i.commitCellEdit(cell)
		}
	}
	if i.selMenu != nil && i.selMenu != c {
		i.closeSelMenu()
	}
	if i.focus != nil {
		if nf, ok := i.focus.Base().Node().(*tree.NumberField); ok {
			i.commitNumber(nf)
		}
		// Leaving a field ends its composition: the input method will not
		// commit text for a field the user has left.
		i.focus.ClearPreedit()
		if cp := colorPickerOf(i.focus); cp != nil && cp.HexActive {
			cp.HexActive = false
			cp.CommitHex()
		}
		i.focus.Focused = false
		i.focus.Base().SetStateFocused(false)
		i.focus.Base().MarkDirty(tree.DirtyPaint)
	}
	i.focus = c
	if c != nil {
		if of, ok := c.Base().Node().(*tree.OTPField); ok {
			c.Caret = len(of.Text.Get())
		}
		c.Focused = true
		c.ResetCaretBlink()
		c.Base().SetStateFocused(true)
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.imeSync()
	i.markDirty()
}

// focusables returns the nodes Tab can reach, in document order. Hidden
// subtrees and disabled controls are skipped, which is what makes focus order
// match what the user can see. A written `focusable` decides on its own; an
// unwritten one keeps the keyboard access the control already had.
func (i *interactor) focusables() []tree.Node {
	var out []tree.Node
	var walk func(tree.Node)
	walk = func(n tree.Node) {
		if n == nil || !n.Base().Visible() {
			return
		}
		if focusable(n) {
			out = append(out, n)
		}
		for _, k := range n.Base().Kids() {
			walk(k.Node())
		}
	}
	if i.tree != nil {
		walk(i.tree.Root)
	}
	return out
}

// focusable reports whether n takes keyboard focus. A design that writes
// `focusable` decides alone; an unwritten one leaves a control with the focus
// it already had, and a plain element with none.
func focusable(n tree.Node) bool {
	b := n.Base()
	if c := comp(n); c != nil && c.Disabled.Get() {
		return false
	}
	if b.PropWritten("focusable") {
		return b.Focusable()
	}
	if c := comp(n); c != nil && (interactive(n) || n.Kind() == "TextArea") {
		return true
	}
	return false
}

// focusableAt finds the nearest element at or above n that takes focus, which
// is what a press focuses: a label inside a focusable Column focuses the
// Column, while a control inside it keeps its own focus.
func focusableAt(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if focusable(n) {
			return n
		}
	}
	return nil
}

// applyAutoFocus focuses the first visible text field whose design asked for
// autoFocus. It runs once per appearance: the fields are marked done, and
// hiding, disabling or turning autoFocus off re-arms them. The first field takes
// focus and the rest wait, so a later frame does not steal it.
func (i *interactor) applyAutoFocus() {
	if i.tree == nil {
		return
	}
	var target tree.Node
	var pending []*tree.Component
	i.tree.Walk(func(n tree.Node) {
		c := comp(n)
		if c == nil {
			return
		}
		if !c.AutoFocus.Get() || !visibleInTree(n) || c.Disabled.Get() || !isTextField(c) {
			c.ResetAutoFocus()
			return
		}
		if !c.AutoFocusPending() {
			return
		}
		pending = append(pending, c)
		if target == nil {
			target = n
		}
	})
	if target == nil {
		return
	}
	for _, c := range pending {
		c.MarkAutoFocus()
	}
	i.setKbd(target)
}

// visibleInTree reports whether n and every ancestor is visible.
func visibleInTree(n tree.Node) bool {
	for ; n != nil; n = n.Base().Parent() {
		if !n.Base().Visible() {
			return false
		}
	}
	return true
}

// setKbd moves keyboard focus. A text field also takes the character focus, so
// Tab lands in a field ready to type; any other target releases the field.
func (i *interactor) setKbd(n tree.Node) {
	if i.kbd == n {
		return
	}
	if old := i.kbd; old != nil {
		if nf, ok := old.(*tree.NumberField); ok {
			i.commitNumber(nf)
		}
		old.Base().SetStateFocused(false)
		if c := comp(old); c != nil {
			c.Focused = false
			c.FocusRing = false
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.kbd = n
	if n == nil {
		i.imeSync()
		return
	}
	if c := comp(n); c != nil && isTextField(c) {
		i.setFocus(c)
	} else {
		// A plain focusable element holds the state itself, so a child can read
		// `parent.state.focus`; a control also mirrors its own focused field.
		i.setFocus(nil)
		n.Base().SetStateFocused(true)
		n.Base().MarkDirty(tree.DirtyPaint)
		if c := comp(n); c != nil {
			c.Focused = true
			c.Base().MarkDirty(tree.DirtyPaint)
		}
	}
	i.imeSync()
	i.markDirty()
}

// tabFocus moves to the next or previous focusable and wraps at the ends.
func (i *interactor) tabFocus(back bool) {
	list := i.focusables()
	if len(list) == 0 {
		return
	}
	idx := -1
	for j, n := range list {
		if n == i.kbd {
			idx = j
			break
		}
	}
	next := 0
	if idx >= 0 {
		if back {
			next = (idx - 1 + len(list)) % len(list)
		} else {
			next = (idx + 1) % len(list)
		}
	}
	i.setKbd(list[next])
	// Tab is keyboard focus, so it is the one path that asks for the M3 ring.
	if c := comp(list[next]); c != nil {
		c.FocusRing = true
		c.Base().MarkDirty(tree.DirtyPaint)
	}
	i.markDirty()
}

// sliderStep is the arrow-key increment as a fraction of the range, matching
// M3's 5% suggestion when the slider declares no step of its own.
const sliderStep = 0.05

// sliderKey applies an arrow, Home or End press to a focused slider and reports
// whether it consumed the key. Shift makes an arrow jump ten steps.
func (i *interactor) sliderKey(n tree.Node, k tree.Key, mods tree.Mods) bool {
	c := comp(n)
	if c == nil || readOnly(c) {
		return false
	}
	lo, hi := c.Min.Get(), c.Max.Get()
	if hi <= lo {
		return false
	}
	step := c.Step.Get()
	if step <= 0 {
		step = (hi - lo) * sliderStep
	}
	if mods.Shift {
		step *= 10
	}
	v := c.Value.Get()
	// A range slider's keys move the handle the pointer last took, which starts
	// at the low one.
	s, isRange := n.(*tree.Slider)
	grabbedEnd := isRange && s.Variant.Get() == "range" && s.Grab == 1
	if grabbedEnd {
		v = s.End.Get()
	}
	switch k {
	case tree.KeyRight, tree.KeyUp:
		v += step
	case tree.KeyLeft, tree.KeyDown:
		v -= step
	case tree.KeyHome:
		v = lo
	case tree.KeyEnd:
		v = hi
	default:
		return false
	}
	// Snap to the grid so repeated steps do not drift off a declared step.
	if s := c.Step.Get(); s > 0 {
		v = lo + float64(int((v-lo)/s+0.5))*s
	}
	v = math.Max(lo, math.Min(hi, v))
	if grabbedEnd {
		low, _ := s.Range()
		v = math.Max(v, low)
		if v == s.End.Get() {
			return true
		}
		s.End.Set(v)
		s.RangeEvent.Emit([2]float64{low, v})
		c.Change.Emit(v)
		c.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return true
	}
	if v == c.Value.Get() {
		return true
	}
	c.Value.Set(v)
	if isRange && s.Variant.Get() == "range" {
		_, high := s.Range()
		s.RangeEvent.Emit([2]float64{v, high})
	}
	c.Change.Emit(v)
	c.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// activateKey presses the focused node, the way a click would. Coordinates are
// the centre of the node in window space, because a click handler may read them.
func (i *interactor) activateKey(n tree.Node) {
	x, y, w, h := absoluteBounds(n)
	i.activate(n, comp(n), x+w/2, y+h/2)
}

// absoluteBounds sums the layout offsets up to the window.
func absoluteBounds(n tree.Node) (x, y, w, h float64) {
	b := n.Base().Bounds()
	x, y, w, h = b.X, b.Y, b.W, b.H
	for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
		pb := p.Base().Bounds()
		x += pb.X
		y += pb.Y
	}
	return x, y, w, h
}

// numberFieldAt returns the number field at or above a hit node.
func numberFieldAt(n tree.Node) *tree.NumberField {
	c := fieldAt(n)
	if c == nil {
		return nil
	}
	nf, _ := c.Base().Node().(*tree.NumberField)
	return nf
}

// nudgeNumber steps a number field from its steppers or its arrow keys.
func (i *interactor) nudgeNumber(nf *tree.NumberField, dir int) {
	if nf.Nudge(dir) {
		i.markDirty()
	}
}

// commitNumber parses the field's text and writes the normalized value back.
func (i *interactor) commitNumber(nf *tree.NumberField) {
	if nf.Commit() {
		i.markDirty()
	}
}

// fieldAt finds the text field at or above a hit node. A control placed in a
// field's leading or trailing slot takes the press itself: focusing the field
// would swallow the control's click.
func fieldAt(n tree.Node) *tree.Component {
	for n != nil {
		if cell, ok := n.(*tree.TableCell); ok && cell.Editing {
			return &cell.Component
		}
		if code, ok := n.(*tree.Code); ok && code.Editable.Get() {
			return &code.Component
		}
		switch n.Kind() {
		case "TextField", "NumberField", "OTPField", "SearchBar", "TextArea", "RichTextEditor":
			return comp(n)
		}
		if n.Base().Click.Len() > 0 {
			return nil
		}
		if c := comp(n); c != nil && interactive(n) {
			return nil
		}
		n = n.Base().Parent()
	}
	return nil
}

// selectableChildAt returns the nearest selectable child of a container hit.
func selectableChildAt(t *tree.Tree, hit tree.Node) tree.Node {
	for n := hit; n != nil; n = n.Base().Parent() {
		switch n.Kind() {
		case "Tab", "SegmentedButton", "MenuItem", "ListItem":
			return n
		}
	}
	return nil
}

func isDescendantOf(n, ancestor tree.Node) bool {
	for n != nil {
		if n == ancestor {
			return true
		}
		n = n.Base().Parent()
	}
	return false
}

// deleteRange removes s[a:b], leaving the caret at a. Ctrl+Backspace and
// Ctrl+Delete use it to delete a whole word at once.
func (i *interactor) deleteRange(f *tree.Component, a, b int) {
	s := f.Text.Get()
	a, b = clampRune(s, a), clampRune(s, b)
	if a >= b {
		return
	}
	ns, caret := s[:a]+s[b:], a
	if tf := textField(f); tf != nil {
		ns, caret = tree.InputRemove(tf.Type.Get(), tf.Mask.Get(), s, a, b)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputRemove(colorHexRunes, "", s, a, b)
	}
	i.applyEdit(f, ns, caret)
}

func (i *interactor) deleteBefore(f *tree.Component) {
	s := f.Text.Get()
	c := f.Caret
	if c <= 0 || c > len(s) {
		return
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if code.BoxSelect && i.editCodeBox(f, code, s, "", true, false) {
			return
		}
		if len(code.ExtraCarets) > 0 && i.deleteCodeMulti(f, code, s, true) {
			return
		}
		if start, end, ok := codePairDelete(s, c); ok {
			i.applyEdit(f, s[:start]+s[end:], start)
			return
		}
	}
	p := prevRune(s, c)
	ns, caret := s[:p]+s[c:], p
	if tf := textField(f); tf != nil {
		ns, caret = tree.InputDelete(tf.Type.Get(), tf.Mask.Get(), s, c, true)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputDelete(colorHexRunes, "", s, c, true)
	}
	i.applyEdit(f, ns, caret)
}

func (i *interactor) deleteAfter(f *tree.Component) {
	s := f.Text.Get()
	c := f.Caret
	if c >= len(s) {
		return
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if code.BoxSelect && i.editCodeBox(f, code, s, "", false, true) {
			return
		}
		if len(code.ExtraCarets) > 0 && i.deleteCodeMulti(f, code, s, false) {
			return
		}
	}
	n := nextRune(s, c)
	ns, caret := s[:c]+s[n:], c
	if tf := textField(f); tf != nil {
		ns, caret = tree.InputDelete(tf.Type.Get(), tf.Mask.Get(), s, c, false)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputDelete(colorHexRunes, "", s, c, false)
	}
	i.applyEdit(f, ns, caret)
}

// colorHexRunes is what the picker's hex field accepts: the hash and hex digits
// in either case.
const colorHexRunes = "0123456789abcdefABCDEF#"

// hasColorHexRune reports whether text contains a character the hex field takes,
// which is what starts editing when the card itself has keyboard focus.
func hasColorHexRune(text string) bool {
	for _, r := range text {
		if strings.ContainsRune(colorHexRunes, r) {
			return true
		}
	}
	return false
}

// colorPickerOf returns the ColorPicker behind an editing component, or nil.
func colorPickerOf(c *tree.Component) *tree.ColorPicker {
	if c == nil {
		return nil
	}
	cp, _ := c.Base().Node().(*tree.ColorPicker)
	return cp
}

// textField returns the TextField behind an editing component, or nil.
func textField(c *tree.Component) *tree.TextField {
	if c == nil {
		return nil
	}
	return tree.AsTextField(c.Base().Node())
}

// applyEdit writes an edit back and reports it through onEdit. A colour picker's
// field reports the colour only once the text parses, so a half-typed hex does
// not reach the app.
func (i *interactor) applyEdit(f *tree.Component, s string, caret int) {
	if readOnly(f) {
		return
	}
	i.clearFormError(f.Base().Node())
	old := f.Text.Get()
	if rte, ok := f.Base().Node().(*tree.RichTextEditor); ok {
		rte.ApplyEdit(old, s)
	}
	f.Text.Set(s)
	if of, ok := f.Base().Node().(*tree.OTPField); ok {
		of.Value.Set(s)
	}
	f.Caret = caret
	f.ScrollFree = false
	f.ClearSelection()
	f.ResetCaretBlink()
	if code, ok := f.Base().Node().(*tree.Code); ok {
		code.CaretChange.Emit(caret)
	}
	f.Base().MarkDirty(tree.DirtyPaint)
	if cp := colorPickerOf(f); cp != nil {
		if hex, ok := cp.ValidHex(); ok {
			f.Edit.Emit(hex)
		}
	} else {
		f.Edit.Emit(s)
	}
	i.markDirty()
}

// drag updates a slider from the pointer position. In range mode it moves the
// handle the press took, clamped so the two cannot cross.
func (i *interactor) drag(x, y float64) {
	if i.pressed == nil || i.pressed.Kind() != "Slider" {
		return
	}
	c := comp(i.pressed)
	if readOnly(c) {
		return
	}
	box := absoluteRect(i.pressed)
	s, _ := i.pressed.(*tree.Slider)
	frac := sliderFracFor(s, box, x, y, i.windowRTL())
	lo, hi := c.Min.Get(), c.Max.Get()
	v := lo + frac*(hi-lo)
	if step := c.Step.Get(); step > 0 {
		v = lo + float64(int((v-lo)/step+0.5))*step
	}
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	isRange := s != nil
	if isRange && s.Variant.Get() == "range" {
		a, b := s.Range()
		if s.Grab == 1 {
			b = math.Max(v, a)
		} else {
			a = math.Min(v, b)
		}
		s.Value.Set(a)
		s.End.Set(b)
		s.RangeEvent.Emit([2]float64{a, b})
		c.Change.Emit(v)
		i.markDirty()
		return
	}
	c.Value.Set(v)
	c.Change.Emit(v)
	i.markDirty()
}

// updateSliderHover records which handle the pointer is over, so a range
// slider's value tooltip names the handle a press would move.
func (i *interactor) updateSliderHover(hit tree.Node, x, y float64) {
	if s, ok := hit.(*tree.Slider); ok {
		s.HoverGrab = sliderHandleAt(s, absoluteRect(s), x, y, i.windowRTL())
	}
}

// sliderHandleAt is the handle nearest a pointer position: the low one unless
// the high one of a range slider is nearer.
func sliderHandleAt(s *tree.Slider, box tree.Rect, x, y float64, rtl bool) int {
	if s.Variant.Get() != "range" {
		return 0
	}
	lo, hi := s.Min.Get(), s.Max.Get()
	if hi <= lo {
		return 0
	}
	frac := sliderFracFor(s, box, x, y, rtl)
	a, b := s.Range()
	if math.Abs(frac-(b-lo)/(hi-lo)) < math.Abs(frac-(a-lo)/(hi-lo)) {
		return 1
	}
	return 0
}

// grabSlider picks the handle a press takes: in range mode the nearer of the
// two, otherwise the only one.
func (i *interactor) grabSlider(n tree.Node, x, y float64) {
	s, ok := n.(*tree.Slider)
	if !ok {
		return
	}
	s.Grab = sliderHandleAt(s, absoluteRect(s), x, y, i.windowRTL())
	s.HoverGrab = s.Grab
}

// sliderFracFor is the pointer fraction on the slider's own axis: x for a
// horizontal slider, y for a vertical one.
func sliderFracFor(s *tree.Slider, box tree.Rect, x, y float64, rtl bool) float64 {
	if s != nil && s.Orientation.Get() == "vertical" {
		return verticalSliderFrac(box, y)
	}
	return sliderFrac(box, x, rtl)
}

// verticalSliderFrac turns a y position into a 0..1 fraction, 1 at the top.
func verticalSliderFrac(box tree.Rect, y float64) float64 {
	inset := 2.0 // half the 4dp handle
	trackH := box.H - 2*inset
	if trackH <= 0 {
		return 0
	}
	frac := 1 - (y-box.Y-inset)/trackH
	return math.Max(0, math.Min(1, frac))
}

// sliderFrac turns an x position into a 0..1 track fraction.
func sliderFrac(box tree.Rect, x float64, rtl bool) float64 {
	inset := 2.0 // half the 4dp handle, matching paintSlider
	trackW := box.W - 2*inset
	if trackW <= 0 {
		return 0
	}
	frac := (x - box.X - inset) / trackW
	if rtl {
		frac = 1 - frac
	}
	return math.Max(0, math.Min(1, frac))
}

// caretFromPoint places the caret at the nearest rune boundary to x, extending
// the selection when extend is set.
func (i *interactor) caretFromPoint(f *tree.Component, x, y float64, extend bool) {
	idx := i.indexAtXY(f, x, y)
	f.MoveCaret(idx, extend)
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// indexAtXY is the multiline form: a TextArea is mapped through its wrapped
// lines, everything else through the single line it draws.
func (i *interactor) indexAtXY(f *tree.Component, x, y float64) int {
	if isMultiline(f) {
		return i.areaIndexAt(f, x, y)
	}
	node := i.focusNode(f)
	if node == nil {
		return 0
	}
	// A hidden field paints dots, and the click is measured against them, so
	// the nearest boundary in that text is mapped back to the value it hides.
	s := f.Text.Get()
	obscure := f.Obscured()
	shown := tree.FieldText(s, obscure)
	box := fieldTextBox(node)
	size, _ := lineFieldSize(node)
	var cmap *text.ShapedCaretMap
	if !obscure {
		cmap = i.fieldLineMap(f, shown, 0, size)
	}
	lineW := i.textWidth(shown)
	if cmap != nil {
		lineW = cmap.LineWidth()
	}
	lineLeft := fieldTextStart(node)
	if i.windowRTL() {
		lineLeft = box.Right() - lineW
	}
	var best int
	if cmap != nil {
		best = cmap.IndexAt(x - lineLeft)
	} else {
		best = text.CaretIndexAt(shown, x-lineLeft, i.textWidth)
	}
	return tree.FieldValueIndex(s, best, obscure)
}

// fieldTextStart is where the visible value text begins inside a field,
// matching the painter: a 16dp inset plus room for a leading icon, minus the
// horizontal scroll that keeps the caret in view. A search bar starts after its
// own 52dp search icon instead.
func fieldTextStart(n tree.Node) float64 {
	c := comp(n)
	if c == nil {
		return absoluteRect(n).X + 16
	}
	// The text may be scrolled left to keep the caret in view.
	return fieldTextBox(n).X - c.TextScroll
}

// fieldTextBox is the visible area the value text occupies, in window
// coordinates. It matches the painter: 16dp inset plus room for icons, or the
// 52dp search inset.
func fieldTextBox(n tree.Node) tree.Rect {
	box := absoluteRect(n)
	if c := comp(n); c != nil && (n.Kind() == "TextField" || n.Kind() == "NumberField" || n.Kind() == "OTPField") {
		box = paint.TextFieldBox(box, c.Supporting.Get() != "")
	}
	if n.Kind() == "ColorPicker" {
		field := paint.ColorLayoutOf(box).Hex
		return tree.Rect{X: field.X + 12, Y: field.Y, W: field.W - 24, H: field.H}
	}
	if n.Kind() == "SearchBar" {
		return tree.Rect{X: box.X + 52, Y: box.Y, W: box.W - 104, H: box.H}
	}
	if n.Kind() == "Code" {
		return paint.CodeTextRect(comp(n), box)
	}
	if n.Kind() == "RichTextEditor" {
		return paint.RichEditorBox(box)
	}
	x, w := box.X+16, box.W-32
	if c := comp(n); c != nil {
		lead, trail := c.FieldGutters()
		rtl := rtlNode(n)
		if rtl {
			if trail {
				x += 40
				w -= 40
			}
			if lead {
				w -= 40
			}
		} else {
			if lead {
				x += 40
				w -= 40
			}
			if trail {
				w -= 40
			}
		}
	}
	if n.Kind() == "NumberField" {
		if rtlNode(n) {
			x += tree.NumberStepperWidth
		}
		w -= tree.NumberStepperWidth
	}
	if otp, ok := n.(*tree.OTPField); ok {
		cells := otp.CellsDir(box, rtlNode(n))
		if len(cells) > 0 {
			cell := cells[otp.ActiveCell()]
			return tree.Rect{X: cell.X, Y: cell.Y, W: cell.W, H: cell.H}
		}
	}
	return tree.Rect{X: x, Y: box.Y, W: w, H: box.H}
}

// textWidth is the advance width of field text, measured the same way the
// painter measures it so carets land between the glyphs they follow.
func (i *interactor) textWidth(s string) float64 {
	if s == "" {
		return 0
	}
	if i.measure != nil {
		return i.measure(s, 16, 400)
	}
	// shortcut: without a font library (headless), the painter's 0.55 estimate
	// stands in for shaped advances.
	return float64(len([]rune(s))) * 16 * 0.55
}

// lineEdge is the start or end of the logical line the caret is on, which is
// what Home and End mean in a multiline field.
func (i *interactor) lineEdge(f *tree.Component, end bool) int {
	s, c := f.Text.Get(), clampRune(f.Text.Get(), f.Caret)
	if !isMultiline(f) {
		if end {
			return len(s)
		}
		return 0
	}
	if end {
		if n := strings.IndexByte(s[c:], '\n'); n >= 0 {
			return c + n
		}
		return len(s)
	}
	if n := strings.LastIndexByte(s[:c], '\n'); n >= 0 {
		return n + 1
	}
	return 0
}

// moveCaretVertical walks the wrapped lines, keeping the caret at the same
// horizontal position rather than the same byte column, which is what the eye
// expects when a line wraps.
// fieldWidth measures one field's text at the size its painter uses.
// fieldLineMap builds the cluster-exact caret map for one visual line of an
// editing field. RichTextEditor style runs use their own weight face so bold
// runs measure wider and caret positions land on real glyph clusters.
func (i *interactor) fieldLineMap(f *tree.Component, line string, lineStart int, size float64) *text.ShapedCaretMap {
	if i.caretFace == nil || line == "" {
		return nil
	}
	weight := 400
	var rte *tree.RichTextEditor
	if f != nil {
		if n, ok := f.Base().Node().(*tree.RichTextEditor); ok {
			rte = n
		}
	}
	if rte == nil {
		face := i.caretFace(size, weight, "")
		if face == nil {
			return nil
		}
		return face.CaretMap(line)
	}
	styles := rte.StyleBytes()
	var runs []text.StyledRun
	start := 0
	for start < len(line) {
		_, sz := utf8.DecodeRuneInString(line[start:])
		if sz < 1 {
			sz = 1
		}
		flag := byte(0)
		if at := lineStart + start; at < len(styles) {
			flag = styles[at]
		}
		end := start + sz
		for end < len(line) {
			_, n := utf8.DecodeRuneInString(line[end:])
			if n < 1 {
				n = 1
			}
			next := byte(0)
			if at := lineStart + end; at < len(styles) {
				next = styles[at]
			}
			if next != flag {
				break
			}
			end += n
		}
		w := weight
		if flag&1 != 0 {
			w = text.StepWeight(w, true)
		}
		face := i.caretFace(size, w, "")
		if face == nil {
			return nil
		}
		runs = append(runs, text.StyledRun{Text: line[start:end], Face: face})
		start = end
	}
	return text.StyledCaretMap(runs)
}

// lineFieldSize returns the point size and line height an editing node paints
// with, matching paint's text-role choices.
func lineFieldSize(n tree.Node) (size, lh float64) {
	if n != nil && n.Kind() == "Code" {
		var comp *tree.Component
		if code, ok := n.(*tree.Code); ok {
			comp = code.M3()
		}
		st := paint.CodeStyleFor(comp)
		return st.Size, st.LineHeight
	}
	st := m3.RoleStyle("bodyLarge")
	lh = st.LineHeight
	if lh <= 0 {
		lh = st.Size * 1.2
	}
	return st.Size, lh
}

func (i *interactor) fieldWidth(f *tree.Component, s string) float64 {
	if s == "" {
		return 0
	}
	size := 16.0
	if n := f.Base().Node(); n != nil && n.Kind() == "Code" {
		size = paint.CodeStyleFor(f).Size
	}
	if i.measure != nil {
		return i.measure(s, size, 400)
	}
	return float64(len([]rune(s))) * size * 0.55
}

func (i *interactor) moveCaretVertical(f *tree.Component, dir int, extend bool) {
	if !isMultiline(f) {
		// Single-line fields treat Up/Down as home/end, as they always have.
		if dir < 0 {
			i.caretTo(f, 0, extend)
		} else {
			i.caretTo(f, len(f.Text.Get()), extend)
		}
		return
	}
	lines := i.areaLines(f)
	if len(lines) == 0 {
		return
	}
	measure := func(t string) float64 { return i.fieldWidth(f, t) }
	size, _ := lineFieldSize(i.focusNode(f))
	isCode := i.focusNode(f).Kind() == "Code"
	codeTabs := paint.CodeTabSize(f)
	cur, x, curW := 0, 0.0, 0.0
	for idx, ln := range lines {
		if f.Caret >= ln.Start && f.Caret <= ln.End {
			cur = idx
			lineText := ln.Text
			local := clampRune(ln.Text, f.Caret-ln.Start)
			if isCode {
				lineText = paint.CodeExpandLine(ln.Text, codeTabs)
				local = paint.CodeDisplayIndex(ln.Text, local, codeTabs)
			}
			if cm := i.fieldLineMap(f, lineText, ln.Start, size); cm != nil {
				x, curW = cm.CaretX(local), cm.LineWidth()
			} else {
				x, curW = text.CaretX(lineText, local, measure)
			}
			break
		}
	}
	next := cur + dir
	if next < 0 || next >= len(lines) {
		return
	}
	target := lines[next]
	targetText := target.Text
	if isCode {
		targetText = paint.CodeExpandLine(target.Text, codeTabs)
	}
	var targetW float64
	var stops []text.CaretStop
	if cm := i.fieldLineMap(f, targetText, target.Start, size); cm != nil {
		targetW = cm.LineWidth()
		stops = cm.Stops()
	} else {
		targetW = measure(targetText)
		stops = text.CaretStops(targetText, measure)
	}
	want := x
	if i.windowRTL() {
		want = x + targetW - curW
	}
	best, bestD := 0, math.Inf(1)
	for _, stop := range stops {
		if d := math.Abs(stop.X - want); d < bestD {
			best, bestD = stop.Index, d
		}
	}
	if isCode {
		best = paint.CodeRawIndex(target.Text, best, codeTabs)
	}
	i.caretTo(f, target.Start+best, extend)
}

// areaFilled reports whether a multiline field uses the filled variant, whose
// content starts under the label band.
func areaFilled(f *tree.Component) bool { return f.Variant.Get() != "outlined" }

// areaLines wraps the focused TextArea's value the way the painter does, so the
// caret and the pointer agree on which visual line is which.
func (i *interactor) areaLines(f *tree.Component) []text.Line {
	n := i.focusNode(f)
	if n == nil {
		return nil
	}
	if n.Kind() == "Code" {
		return paint.CodeLines(f.Text.Get())
	}
	box := paint.TextAreaBox(absoluteRect(n), f.Supporting.Get() != "", areaFilled(f))
	if n.Kind() == "RichTextEditor" {
		box = paint.RichEditorBox(absoluteRect(n))
	}
	return paint.TextAreaLines(f.Text.Get(), box.W, i.textWidth)
}

// areaIndexAt maps a pointer to a byte index inside a wrapped TextArea.
func (i *interactor) areaIndexAt(f *tree.Component, x, y float64) int {
	n := i.focusNode(f)
	if n == nil {
		return 0
	}
	var box tree.Rect
	lh := textAreaLineHeight()
	if n.Kind() == "Code" {
		box = paint.CodeTextRect(f, absoluteRect(n))
		lh = paint.CodeStyleFor(f).LineHeight
	} else if n.Kind() == "RichTextEditor" {
		box = paint.RichEditorBox(absoluteRect(n))
		lh = paint.RichEditorLineHeight()
	} else {
		box = paint.TextAreaBox(absoluteRect(n), f.Supporting.Get() != "", areaFilled(f))
	}
	lines := i.areaLines(f)
	if len(lines) == 0 {
		return 0
	}
	if n.Kind() == "Code" {
		if code, ok := n.(*tree.Code); ok && code.WordWrap.Get() {
			rows := paint.CodeWrapRows(f, lines, box.W, func(t string) float64 { return i.fieldWidth(f, t) })
			if len(rows) == 0 {
				return 0
			}
			ri := int((y - box.Y + f.TextScroll) / lh)
			if ri < 0 {
				ri = 0
			}
			if ri >= len(rows) {
				ri = len(rows) - 1
			}
			row := rows[ri]
			if row.Line < 0 || row.Line >= len(lines) {
				return 0
			}
			rawLine := lines[row.Line]
			tabs := paint.CodeTabSize(f)
			expanded := paint.CodeExpandLine(rawLine.Text, tabs)
			from, to := clampInt(row.From, 0, len(expanded)), clampInt(row.To, 0, len(expanded))
			if from > to {
				from = to
			}
			segment := expanded[from:to]
			measure := func(t string) float64 { return i.fieldWidth(f, t) }
			size, _ := lineFieldSize(n)
			cmap := i.fieldLineMap(f, segment, rawLine.Start, size)
			lineW := measure(segment)
			if cmap != nil {
				lineW = cmap.LineWidth()
			}
			lineLeft := box.X
			if i.windowRTL() {
				lineLeft = box.Right() - lineW
			}
			var best int
			if cmap != nil {
				best = cmap.IndexAt(x - lineLeft)
			} else {
				best = text.CaretIndexAt(segment, x-lineLeft, measure)
			}
			rawLocal := paint.CodeRawIndex(rawLine.Text, from+best, tabs)
			return rawLine.Start + rawLocal
		}
	}
	li := int((y - box.Y + f.TextScroll) / lh)
	if li < 0 {
		li = 0
	}
	if li >= len(lines) {
		li = len(lines) - 1
	}
	line := lines[li]
	isCode := n.Kind() == "Code"
	codeTabs := paint.CodeTabSize(f)
	lineText := line.Text
	if isCode {
		lineText = paint.CodeExpandLine(line.Text, codeTabs)
	}
	measure := func(t string) float64 { return i.fieldWidth(f, t) }
	size, _ := lineFieldSize(n)
	cmap := i.fieldLineMap(f, lineText, line.Start, size)
	lineW := measure(lineText)
	if cmap != nil {
		lineW = cmap.LineWidth()
	}
	lineLeft := box.X
	if i.windowRTL() {
		lineLeft = box.Right() - lineW
	}
	var best int
	if cmap != nil {
		best = cmap.IndexAt(x - lineLeft)
	} else {
		best = text.CaretIndexAt(lineText, x-lineLeft, measure)
	}
	if isCode {
		best = paint.CodeRawIndex(line.Text, best, codeTabs)
	}
	return line.Start + best
}

// textAreaLineHeight is the line advance the TextArea painter uses.
func textAreaLineHeight() float64 {
	lh := m3.RoleStyle("bodyLarge").LineHeight
	if lh <= 0 {
		lh = 16 * 1.2
	}
	return lh
}

// isMultiline reports whether a field holds more than one line.
func isMultiline(c *tree.Component) bool {
	n := c.Base().Node()
	if n == nil {
		return false
	}
	switch n.Kind() {
	case "TextArea", "RichTextEditor":
		return true
	case "Code":
		code, ok := n.(*tree.Code)
		return ok && code.Editable.Get()
	}
	return false
}

// pressText handles a press inside a field: single click places the caret,
// shift-click extends, double click selects a word, triple click selects all.
func (i *interactor) pressText(f *tree.Component, x, y float64, shift bool) {
	i.closeSelMenu()
	if code, ok := f.Base().Node().(*tree.Code); ok {
		code.ExtraCarets = nil
		code.BoxSelect = false
	}
	idx := i.indexAtXY(f, x, y)
	now := time.Now()
	multi := f == i.lastField && now.Sub(i.lastClick) < 400*time.Millisecond &&
		math.Abs(x-i.lastClickX) <= 6 && math.Abs(y-i.lastClickY) <= 6
	if multi {
		i.clickCount++
	} else {
		i.clickCount = 1
	}
	i.lastClick, i.lastClickX, i.lastClickY, i.lastField = now, x, y, f

	f.ScrollFree = false
	switch {
	case multi && (i.clickCount >= 3 || f.Obscured()):
		// A hidden field has no readable words: a double click selects the whole
		// value, the same as a triple click on a visible one.
		f.SelectAll()
	case multi:
		a, b := wordBounds(f.Text.Get(), idx)
		f.SelAnchor, f.Caret = a, b
	case shift:
		f.MoveCaret(idx, true)
	default:
		f.MoveCaret(idx, false)
	}
	f.ResetCaretBlink()
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// armFieldLongPress starts the clock that turns a still press in a field into a
// word selection. Moving past the slop cancels it, so a drag selects text
// instead.
func (i *interactor) armFieldLongPress(f *tree.Component, x, y float64) {
	i.stopFieldTimer()
	i.fieldPressX, i.fieldPressY = x, y
	i.fieldTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.fireFieldLongPress(f) })
		}
	})
}

func (i *interactor) stopFieldTimer() {
	if i.fieldTimer != nil {
		i.fieldTimer.Stop()
		i.fieldTimer = nil
	}
}

// fireFieldLongPress selects the word under the finger and opens the copy/paste
// bar, the way a phone does. The keyboard stays up: the field keeps focus.
func (i *interactor) fireFieldLongPress(f *tree.Component) {
	i.fieldTimer = nil
	if i.textField != f || !i.selecting {
		return
	}
	idx := i.indexAtXY(f, i.fieldPressX, i.fieldPressY)
	a, b := wordBounds(f.Text.Get(), idx)
	f.SelAnchor, f.Caret = a, b
	f.ScrollFree = false
	f.ShowSelMenu = true
	f.ResetCaretBlink()
	i.selMenu = f
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	// A tick under the finger is the half of the feedback the eye misses.
	platform.Haptic(0.3, 15)
}

// pressSelMenu handles a press while the selection bar is open. It reports
// whether the bar took the press; a press anywhere else closes it and returns
// false, so the press still lands where it was aimed.
func (i *interactor) pressSelMenu(x, y float64) bool {
	f := i.selMenu
	if f == nil {
		return false
	}
	bar, buttons := tree.SelectionMenuRects(absoluteRect(f.Node()))
	if !bar.Contains(x, y) {
		i.closeSelMenu()
		return false
	}
	for idx, b := range buttons {
		if !b.Contains(x, y) {
			continue
		}
		switch idx {
		case 0:
			i.copySelection(f)
		case 1:
			i.insert(f, i.clipboardText())
		case 2:
			f.SelectAll()
			f.ResetCaretBlink()
			f.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return true
		}
		i.closeSelMenu()
		return true
	}
	return true
}

// closeSelMenu hides the copy/paste bar.
func (i *interactor) closeSelMenu() {
	f := i.selMenu
	i.selMenu = nil
	if f == nil {
		return
	}
	f.ShowSelMenu = false
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// overscrollMax is the deepest the edge glow's pull is allowed to go, in
// logical pixels.
const overscrollMax = 56.0

// pullEdge starts the glow at the edge a drag cannot scroll past. panX/panY are
// what the scroll chain could not use; their sign says which edge.
func (i *interactor) pullEdge(n tree.Node, panX, panY float64) {
	if n == nil {
		return
	}
	axis := tree.AxisY
	if i.dragAxis == tree.AxisX {
		axis = tree.AxisX
	}
	var amount float64
	if axis == tree.AxisX {
		amount = -panX * 0.45
	} else {
		amount = -panY * 0.45
	}
	if amount > overscrollMax {
		amount = overscrollMax
	} else if amount < -overscrollMax {
		amount = -overscrollMax
	}
	if i.overscrollNode != nil && i.overscrollNode != n {
		i.overscrollNode.Base().ClearOverscroll()
	}
	n.Base().SetOverscroll(axis, amount)
	i.overscrollNode = n
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// tickOverscroll eases a pulled edge back to rest and reports whether another
// frame is needed.
func (i *interactor) tickOverscroll(dt float64) bool {
	if i.overscrollNode == nil {
		return false
	}
	if i.scrolled && i.scrollNode != nil {
		// The finger is still down: the pull holds where the last move left it,
		// and only letting go starts the ease back.
		return false
	}
	b := i.overscrollNode.Base()
	amount, axis := b.Overscroll()
	amount *= math.Exp(-dt * 16)
	if math.Abs(amount) < 0.5 {
		b.ClearOverscroll()
		i.overscrollNode = nil
	} else {
		b.SetOverscroll(axis, amount)
	}
	b.MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

// insert replaces the selection (or the caret position) with text.
func (i *interactor) insert(f *tree.Component, text string) {
	if text == "" {
		return
	}
	s := f.Text.Get()
	a := clampRune(s, f.Caret)
	b := a
	if x, y, ok := f.Selection(); ok {
		a, b = x, y
	}
	if code, ok := f.Base().Node().(*tree.Code); ok && code.Editable.Get() &&
		!code.ReadOnly.Get() && !code.Disabled.Get() {
		if code.BoxSelect && i.editCodeBox(f, code, s, text, false, false) {
			return
		}
		if a == b && len(code.ExtraCarets) > 0 && i.insertCodeMulti(f, code, s, text) {
			return
		}
		if utf8.RuneCountInString(text) == 1 {
			r, _ := utf8.DecodeRuneInString(text)
			if i.insertCodeRune(f, s, a, b, r) {
				return
			}
		}
	}
	ns, caret := s[:a]+text+s[b:], a+len(text)
	if of, ok := f.Base().Node().(*tree.OTPField); ok {
		if utf8.RuneCountInString(text) == 1 && b == a && a < len(s) {
			_, size := utf8.DecodeRuneInString(s[a:])
			b = a + size
		}
		ns, caret = tree.InputInsert("0123456789", "", s, a, b, text)
		ns = of.Code(ns)
		if caret > len(ns) {
			caret = len(ns)
		}
	} else if tf := textField(f); tf != nil {
		ns, caret = tree.InputInsert(tf.Type.Get(), tf.Mask.Get(), s, a, b, text)
	} else if colorPickerOf(f) != nil {
		ns, caret = tree.InputInsert(colorHexRunes, "", s, a, b, text)
	}
	if ns == s {
		return
	}
	i.applyEdit(f, ns, caret)
}

// deleteSelection removes the selected range and reports whether there was one.
func (i *interactor) deleteSelection(f *tree.Component) bool {
	a, b, ok := f.Selection()
	if !ok {
		return false
	}
	i.deleteRange(f, a, b)
	return true
}

// copySelection puts the selected text on the clipboard.
func (i *interactor) copySelection(f *tree.Component) bool {
	a, b, ok := f.Selection()
	if !ok {
		return false
	}
	i.putClipboard(f.Text.Get()[a:b])
	return true
}

func (i *interactor) clipboardText() string {
	if i.getClipboard != nil {
		return i.getClipboard()
	}
	return platform.Clipboard()
}

func (i *interactor) putClipboard(s string) {
	if s == "" {
		return
	}
	if i.setClipboard != nil {
		i.setClipboard(s)
		return
	}
	platform.SetClipboard(s)
}

// singleLine flattens pasted text: a TextField is one line, so newlines become
// spaces instead of silently drawing outside the box.
func singleLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.ReplaceAll(s, "\n", " ")
}

// moveCaret moves the caret by one rune or one word. Without shift, an existing
// selection collapses to the edge the movement points at.
func (i *interactor) moveCaret(f *tree.Component, dir int, extend, word bool) {
	s := f.Text.Get()
	if !extend {
		if a, b, ok := f.Selection(); ok {
			to := a
			if dir > 0 {
				to = b
			}
			f.MoveCaret(to, false)
			f.Base().MarkDirty(tree.DirtyPaint)
			return
		}
	}
	// Plain left/right walk visual caret stops so mixed right-to-left text
	// moves the caret where the eye expects; word jumps stay logical.
	if !word {
		if to, handled := i.visualCaretNeighbor(f, dir); handled {
			if to != f.Caret {
				f.MoveCaret(to, extend)
			}
			f.Base().MarkDirty(tree.DirtyPaint)
			return
		}
	}
	to := f.Caret
	switch {
	case dir < 0 && word:
		to = prevWord(s, to)
	case dir < 0:
		to = prevRune(s, to)
	case word:
		to = nextWord(s, to)
	default:
		to = nextRune(s, to)
	}
	f.MoveCaret(to, extend)
	f.Base().MarkDirty(tree.DirtyPaint)
}

// visualCaretNeighbor finds the next caret boundary to the left or right by
// visual x within the current logical line. It returns false at the line edge
// or when the line has no bidi stops, so moveCaret can fall back to logical
// rune/newline movement.
func (i *interactor) visualCaretNeighbor(f *tree.Component, dir int) (int, bool) {
	s := f.Text.Get()
	if s == "" || isObscuredField(f) {
		return 0, false
	}
	start, end := 0, len(s)
	if isMultiline(f) {
		c := clampRune(s, f.Caret)
		start = 0
		if n := strings.LastIndexByte(s[:c], '\n'); n >= 0 {
			start = n + 1
		}
		end = len(s)
		if n := strings.IndexByte(s[c:], '\n'); n >= 0 {
			end = c + n
		}
	}
	if f.Caret < start || f.Caret > end {
		return 0, false
	}
	lineRaw := s[start:end]
	isCode := f.Base().Node().Kind() == "Code"
	codeTabs := paint.CodeTabSize(f)
	line := lineRaw
	caret := clampRune(lineRaw, f.Caret-start)
	if isCode {
		line = paint.CodeExpandLine(lineRaw, codeTabs)
		caret = paint.CodeDisplayIndex(lineRaw, caret, codeTabs)
	}
	measure := func(t string) float64 { return i.fieldWidth(f, t) }
	size, _ := lineFieldSize(i.focusNode(f))
	var curX, lineW float64
	var stops []text.CaretStop
	if cm := i.fieldLineMap(f, line, start, size); cm != nil {
		curX, lineW, stops = cm.CaretX(caret), cm.LineWidth(), cm.Stops()
	} else {
		curX, lineW = text.CaretX(line, caret, measure)
		stops = text.CaretStops(line, measure)
	}
	if lineW <= 0 {
		return f.Caret, true
	}
	if dir > 0 {
		best, bestX := -1, math.Inf(1)
		for _, stop := range stops {
			if stop.X > curX+0.001 && stop.X < bestX {
				best, bestX = stop.Index, stop.X
			}
		}
		if best >= 0 {
			if isCode {
				best = paint.CodeRawIndex(lineRaw, best, codeTabs)
			}
			return start + best, true
		}
	} else {
		best, bestX := -1, math.Inf(-1)
		for _, stop := range stops {
			if stop.X < curX-0.001 && stop.X > bestX {
				best, bestX = stop.Index, stop.X
			}
		}
		if best >= 0 {
			if isCode {
				best = paint.CodeRawIndex(lineRaw, best, codeTabs)
			}
			return start + best, true
		}
	}
	if isMultiline(f) {
		// Let the logical fallback cross a newline at the line edge.
		return 0, false
	}
	return f.Caret, true
}

func isObscuredField(f *tree.Component) bool {
	return f != nil && f.Obscured()
}

// caretTo moves the caret to an absolute index, extending when shift is held.
func (i *interactor) caretTo(f *tree.Component, to int, extend bool) {
	f.MoveCaret(to, extend)
	f.Base().MarkDirty(tree.DirtyPaint)
}

// wordBounds expands idx to the run of runes of the same class (space, word or
// punctuation), which is what a double click selects.
func wordBounds(s string, idx int) (int, int) {
	idx = clampRune(s, idx)
	if idx == len(s) {
		if len(s) == 0 {
			return 0, 0
		}
		_, size := utf8.DecodeLastRuneInString(s)
		idx -= size
	}
	r, _ := utf8.DecodeRuneInString(s[idx:])
	cl := runeClass(r)
	start, end := idx, idx
	for start > 0 {
		p, size := utf8.DecodeLastRuneInString(s[:start])
		if runeClass(p) != cl {
			break
		}
		start -= size
	}
	for end < len(s) {
		q, size := utf8.DecodeRuneInString(s[end:])
		if runeClass(q) != cl {
			break
		}
		end += size
	}
	return start, end
}

func prevWord(s string, c int) int {
	c = clampRune(s, c)
	for c > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:c])
		if !unicode.IsSpace(r) {
			break
		}
		c -= size
	}
	if c == 0 {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(s[:c])
	cl := runeClass(r)
	for c > 0 {
		p, size := utf8.DecodeLastRuneInString(s[:c])
		if runeClass(p) != cl {
			break
		}
		c -= size
	}
	return c
}

func nextWord(s string, c int) int {
	c = clampRune(s, c)
	for c < len(s) {
		r, size := utf8.DecodeRuneInString(s[c:])
		if !unicode.IsSpace(r) {
			break
		}
		c += size
	}
	if c == len(s) {
		return c
	}
	r, _ := utf8.DecodeRuneInString(s[c:])
	cl := runeClass(r)
	for c < len(s) {
		q, size := utf8.DecodeRuneInString(s[c:])
		if runeClass(q) != cl {
			break
		}
		c += size
	}
	return c
}

// runeClass groups runes for word selection: 0 space, 1 word, 2 punctuation.
// nextWordEnd is where Ctrl+Delete stops: the end of the next word plus the
// spaces after it, so repeated presses remove one word and its separator.
// Ctrl+Right keeps using nextWord, which stops at the word end.
func nextWordEnd(s string, c int) int {
	c = nextWord(s, c)
	for c < len(s) {
		r, size := utf8.DecodeRuneInString(s[c:])
		if !unicode.IsSpace(r) {
			break
		}
		c += size
	}
	return c
}

func runeClass(r rune) int {
	if r < utf8.RuneSelf {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f':
			return 0
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_':
			return 1
		}
		return 2
	}
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	}
	return 2
}

// clampRune clamps a byte index and moves it back to a rune boundary.
func clampRune(s string, i int) int {
	if i <= 0 {
		return 0
	}
	if i >= len(s) {
		return len(s)
	}
	for i > 0 && s[i]&0xC0 == 0x80 {
		i--
	}
	return i
}

// focusNode returns the tree node wrapping a component.
func (i *interactor) focusNode(f *tree.Component) tree.Node {
	var found tree.Node
	i.tree.Walk(func(n tree.Node) {
		if found == nil && comp(n) == f {
			found = n
		}
	})
	return found
}

// absoluteRect returns a node's rectangle in window coordinates.
func absoluteRect(n tree.Node) tree.Rect {
	r := unshiftedAbsoluteRect(n)
	if n == nil {
		return r
	}
	// A popover panel shifts to stay inside the window in paint and in the hit
	// walk. Internal controls (a colour square, a date/day grid, a slider) also
	// use their node's absolute box, so the same shift has to reach this helper;
	// otherwise a click on the drawn panel lands where the unshifted layout put
	// it, which is a large miss once the panel moves.
	for child := n; child != nil; {
		parent := child.Base().Parent()
		if parent == nil {
			break
		}
		if fp, ok := parent.(interface {
			PanelNode() tree.Node
			ShiftPanel(anchor, panel tree.Rect, winW, winH float64) (dx, dy float64)
		}); ok && fp.PanelNode() != nil && fp.PanelNode().Base() == child.Base() {
			anchor := unshiftedAbsoluteRect(parent)
			panel := unshiftedAbsoluteRect(child)
			w, h := child.Base().TreeRef().Viewport()
			dx, dy := fp.ShiftPanel(anchor, panel, w, h)
			r.X += dx
			r.Y += dy
		}
		child = parent
	}
	return r
}

// unshiftedAbsoluteRect is the layout box of n in window space, before a
// popover panel shift.
func unshiftedAbsoluteRect(n tree.Node) tree.Rect {
	if n == nil {
		return tree.Rect{}
	}
	b := n.Base().Bounds()
	x, y := b.X, b.Y
	child := n
	for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
		pb := p.Base().Bounds()
		x += pb.X
		y += pb.Y
		sx, sy := p.Base().ScrollShift()
		x += sx
		y += sy
		if d, ok := p.(*tree.Dismissible); ok {
			x += d.OffsetX
			y += d.OffsetY
		}
		if dw, ok := p.(*tree.DrawerWrapper); ok {
			if side := dw.SideOf(child.Base()); side != "" {
				x += dw.PanelOffset(side)
			} else {
				x += dw.ContentOffset()
			}
		}
		child = p
	}
	return tree.Rect{X: x, Y: y, W: b.W, H: b.H}
}

// hitRect reports whether a point falls in a box.
func hitRect(r tree.Rect, x, y float64) bool {
	return x >= r.X && x < r.Right() && y >= r.Y && y < r.Bottom()
}

func intersectRect(a, b tree.Rect) tree.Rect {
	x0 := maxf(a.X, b.X)
	y0 := maxf(a.Y, b.Y)
	x1 := minf(a.Right(), b.Right())
	y1 := minf(a.Bottom(), b.Bottom())
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	return tree.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func prevRune(s string, i int) int {
	if i <= 0 {
		return 0
	}
	if i > len(s) {
		i = len(s)
	}
	for j := i - 1; j > 0 && s[j]&0xC0 == 0x80; j-- {
		i = j
	}
	return i - 1
}

func nextRune(s string, i int) int {
	if i >= len(s) {
		return len(s)
	}
	i++
	for i < len(s) && s[i]&0xC0 == 0x80 {
		i++
	}
	return i
}

func toTreeKey(k platform.Key) tree.Key {
	switch k {
	case platform.KeyBackspace:
		return tree.KeyBackspace
	case platform.KeyDelete:
		return tree.KeyDelete
	case platform.KeyLeft:
		return tree.KeyLeft
	case platform.KeyRight:
		return tree.KeyRight
	case platform.KeyHome:
		return tree.KeyHome
	case platform.KeyEnd:
		return tree.KeyEnd
	case platform.KeyEnter:
		return tree.KeyEnter
	case platform.KeyTab:
		return tree.KeyTab
	case platform.KeyEscape:
		return tree.KeyEscape
	case platform.KeyUp:
		return tree.KeyUp
	case platform.KeyDown:
		return tree.KeyDown
	case platform.KeyA:
		return tree.KeyA
	case platform.KeyB:
		return tree.KeyB
	case platform.KeyC:
		return tree.KeyC
	case platform.KeyD:
		return tree.KeyD
	case platform.KeyE:
		return tree.KeyE
	case platform.KeyF:
		return tree.KeyF
	case platform.KeyG:
		return tree.KeyG
	case platform.KeyH:
		return tree.KeyH
	case platform.KeyI:
		return tree.KeyI
	case platform.KeyJ:
		return tree.KeyJ
	case platform.KeyK:
		return tree.KeyK
	case platform.KeyL:
		return tree.KeyL
	case platform.KeyM:
		return tree.KeyM
	case platform.KeyN:
		return tree.KeyN
	case platform.KeyO:
		return tree.KeyO
	case platform.KeyP:
		return tree.KeyP
	case platform.KeyQ:
		return tree.KeyQ
	case platform.KeyR:
		return tree.KeyR
	case platform.KeyS:
		return tree.KeyS
	case platform.KeyT:
		return tree.KeyT
	case platform.KeyU:
		return tree.KeyU
	case platform.KeyV:
		return tree.KeyV
	case platform.KeyW:
		return tree.KeyW
	case platform.KeyX:
		return tree.KeyX
	case platform.KeyY:
		return tree.KeyY
	case platform.KeyZ:
		return tree.KeyZ
	}
	return tree.KeyNone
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

// webviewNavKey reports a key that edits or moves in the page rather than
// producing a character. Printable keys arrive through Char and must not be
// forwarded twice.
func webviewNavKey(k platform.Key) bool {
	switch k {
	case platform.KeyBackspace, platform.KeyDelete, platform.KeyLeft, platform.KeyRight,
		platform.KeyUp, platform.KeyDown, platform.KeyHome, platform.KeyEnd,
		platform.KeyEnter, platform.KeyTab, platform.KeyEscape:
		return true
	}
	return false
}
