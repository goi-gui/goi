package ui

import (
	"time"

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
	// pointerTouch marks pointer events synthesized from a touch screen, which
	// has no hover; scrollbars follow drags instead of a resting pointer.
	pointerTouch bool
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
