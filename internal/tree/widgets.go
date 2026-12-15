package tree

import (
	"image"
	"image/draw"
	"time"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/svg"
	"github.com/goi-gui/goi/internal/text"
)

// Node is any element in the tree. The interface is intentionally narrow: all
// state lives in NodeBase, and namedProps is the only per-type hook.
type Node interface {
	Base() *NodeBase
	// Kind returns the .goi element name.
	Kind() string
	namedProps() []NamedProp
}

// commonPropCount is how many cells the shared table has. Naming it keeps the
// per-node table one exact allocation instead of the three or four that append
// growth used to make (the largest heap cost of a big design).
const commonPropCount = 84

// commonProps returns the property table shared by every element. extra is how
// many cells the caller will append, so the slice is sized once. "id" is absent
// on purpose: it is assigned by the builder and is not a runtime cell.
func commonProps(b *NodeBase, extra int) []NamedProp {
	out := make([]NamedProp, 0, commonPropCount+extra)
	return append(out, []NamedProp{
		NumberProp(b, "width", DirtyLayout, &b.width),
		NumberProp(b, "height", DirtyLayout, &b.height),
		SizeProp(b),
		NumberProp(b, "minWidth", DirtyLayout, &b.minWidth),
		NumberProp(b, "maxWidth", DirtyLayout, &b.maxWidth),
		NumberProp(b, "minHeight", DirtyLayout, &b.minHeight),
		NumberProp(b, "maxHeight", DirtyLayout, &b.maxHeight),
		NumberProp(b, "margin", DirtyLayout, &b.margin),
		NumberProp(b, "padding", DirtyLayout, &b.padding),
		NumberProp(b, "paddingX", DirtyLayout, &b.paddingX),
		NumberProp(b, "paddingY", DirtyLayout, &b.paddingY),
		NumberProp(b, "marginX", DirtyLayout, &b.marginX),
		NumberProp(b, "marginY", DirtyLayout, &b.marginY),
		NumberProp(b, "marginTop", DirtyLayout, &b.marginTop),
		NumberProp(b, "marginRight", DirtyLayout, &b.marginRight),
		NumberProp(b, "marginBottom", DirtyLayout, &b.marginBottom),
		NumberProp(b, "marginLeft", DirtyLayout, &b.marginLeft),
		NumberProp(b, "paddingTop", DirtyLayout, &b.paddingTop),
		NumberProp(b, "paddingRight", DirtyLayout, &b.paddingRight),
		NumberProp(b, "paddingBottom", DirtyLayout, &b.paddingBottom),
		NumberProp(b, "paddingLeft", DirtyLayout, &b.paddingLeft),
		ColorProp(b, "background", DirtyPaint, &b.background),
		ColorProp(b, "borderColor", DirtyPaint, &b.borderColor),
		NumberProp(b, "borderThickness", DirtyLayout, &b.borderT),
		NumberProp(b, "borderXThickness", DirtyLayout, &b.borderXT),
		NumberProp(b, "borderYThickness", DirtyLayout, &b.borderYT),
		NumberProp(b, "borderTopThickness", DirtyLayout, &b.borderTopT),
		NumberProp(b, "borderRightThickness", DirtyLayout, &b.borderRightT),
		NumberProp(b, "borderBottomThickness", DirtyLayout, &b.borderBottomT),
		NumberProp(b, "borderLeftThickness", DirtyLayout, &b.borderLeftT),
		ColorProp(b, "borderXColor", DirtyPaint, &b.borderXColor),
		ColorProp(b, "borderYColor", DirtyPaint, &b.borderYColor),
		ColorProp(b, "borderTopColor", DirtyPaint, &b.borderTopColor),
		ColorProp(b, "borderRightColor", DirtyPaint, &b.borderRightColor),
		ColorProp(b, "borderBottomColor", DirtyPaint, &b.borderBottomColor),
		ColorProp(b, "borderLeftColor", DirtyPaint, &b.borderLeftColor),
		EnumProp(b, "borderType", DirtyPaint, &b.borderType, BorderTypeValues),
		NumberProp(b, "radius", DirtyPaint, &b.radius),
		NumberProp(b, "radiusTop", DirtyPaint, &b.radiusTop),
		NumberProp(b, "radiusRight", DirtyPaint, &b.radiusRight),
		NumberProp(b, "radiusBottom", DirtyPaint, &b.radiusBottom),
		NumberProp(b, "radiusLeft", DirtyPaint, &b.radiusLeft),
		NumberProp(b, "radiusTopLeft", DirtyPaint, &b.radiusTopLeft),
		NumberProp(b, "radiusTopRight", DirtyPaint, &b.radiusTopRight),
		NumberProp(b, "radiusBottomRight", DirtyPaint, &b.radiusBottomRight),
		NumberProp(b, "radiusBottomLeft", DirtyPaint, &b.radiusBottomLeft),
		LayoutStringProp(b, "fontFamily", &b.fontFamily),
		NamedShadow(b, "shadow", &b.shadow),
		NamedEffect(b, "in", &b.enter),
		NamedEffect(b, "out", &b.exit),
		BoolProp(b, "visible", DirtyLayout, &b.visible),
		ScalarProp(b, "key", DirtyPaint, &b.key),
		DurationProp(b, "flip", DirtyPaint, &b.flip),
		BoolProp(b, "ripple", DirtyPaint, &b.ripple),
		BoolProp(b, "focusable", DirtyPaint, &b.focusable),
		StringProp(b, "semanticsLabel", &b.semanticLabel),
		StringProp(b, "semanticsHint", &b.semanticHint),
		StringProp(b, "semanticsValue", &b.semanticValue),
		EnumProp(b, "semanticsRole", DirtyPaint, &b.semanticRole, componentdef.SemanticRoles),
		BoolProp(b, "semanticsHidden", DirtyPaint, &b.semanticHidden),
		BoolProp(b, "scroll", DirtyPaint, &b.scroll),
		EnumProp(b, "virtual", DirtyLayout, &b.virtual, VirtualValues),
		BoolProp(b, "autoScroll", DirtyPaint, &b.autoScroll),
		BoolProp(b, "hideScrollbar", DirtyPaint, &b.hideScrollbar),
		BoolProp(b, "autoHideScrollbar", DirtyPaint, &b.autoHideScrollbar),
		NumberProp(b, "scrollbarWidth", DirtyPaint, &b.scrollbarWidth),
		ColorProp(b, "scrollbarColor", DirtyPaint, &b.scrollbarColor),
		BoolProp(b, "scrollShadow", DirtyPaint, &b.scrollShadow),
		ColorProp(b, "scrollShadowColor", DirtyPaint, &b.scrollShadowColor),
		EnumProp(b, "scrollSnapType", DirtyPaint, &b.scrollSnapType, SnapTypeValues),
		EnumProp(b, "scrollSnapStop", DirtyPaint, &b.scrollSnapStop, SnapStopValues),
		EnumProp(b, "scrollSnapAlign", DirtyPaint, &b.scrollSnapAlign, SnapAlignValues),
		NumberProp(b, "scrollPadding", DirtyPaint, &b.scrollPadding),
		NumberProp(b, "opacity", DirtyPaint, &b.opacity),
		BackdropBlurProp(b, "backdropBlur", DirtyPaint, &b.backdropBlur),
		NumberProp(b, "zIndex", DirtyPaint, &b.zIndex),
		NumberProp(b, "colSpan", DirtyLayout, &b.colSpan),
		NumberProp(b, "rowSpan", DirtyLayout, &b.rowSpan),
		EnumProp(b, "cursor", DirtyPaint, &b.cursor, schema.CursorValues),
		EnumProp(b, "pointerEvents", DirtyPaint, &b.pointerEvents, schema.PointerEventsValues),
		NumberProp(b, "flex", DirtyLayout, &b.flex),
		EnumProp(b, "alignSelf", DirtyLayout, &b.alignSelf, AlignSelfValues),
		RotateProp(b, "rotate", DirtyPaint, &b.rotate),
		ScaleProp(b, "scale", DirtyPaint, &b.scale),
	}...)
}

// Window is the root of a tree. It owns the title but no size of its own; the
// platform window provides the outer size.
type Window struct {
	NodeBase
	Title Prop[string]
	// Direction is the layout direction of the window: "ltr" (default) or
	// "rtl". A right-to-left window runs horizontal rows from the right and
	// swaps the start and end of a column's cross axis.
	Direction Prop[string]
	// Theme names a scheme: "light", "dark" or one the app registered.
	Theme Prop[string]
	// ThemeTransition is how a new scheme arrives: crossfade or wipe for a
	// duration, or none.
	ThemeTransition Prop[ThemeTransition]
	// TitleBar is "system" (the platform's decorations) or "custom" (none, so
	// the design draws a TitleBar of its own).
	TitleBar Prop[string]
	// DisableResize stops the user from resizing or maximizing the window.
	// Resizable is the same switch read the other way round, and is the one a
	// design or Go is expected to write.
	DisableResize Prop[bool]
	// Resizable lets the user resize the window; `disableResize: true` is its
	// old spelling and still works.
	Resizable Prop[bool]
	// Minimizable and Maximizable gate the framework's own minimize and maximize
	// requests. A design that draws its own title bar uses them to disable its
	// buttons.
	Minimizable Prop[bool]
	Maximizable Prop[bool]
	// Minimized and Maximized are requests: writing one asks the native window to
	// move to that state. What the window actually is lives in the platform
	// report below, which is what `window.minimized` and the Go getters read.
	Minimized Prop[bool]
	Maximized Prop[bool]

	// platformMin/Max/Full are the state the platform last reported, and
	// platformKnown says whether it has reported yet. They are deliberately
	// separate from the request props: echoing into the request would undo a
	// maximize a compositor applies one frame later.
	platformMin, platformMax, platformFull bool
	platformKnown                          bool
	// Fullscreen fills the display instead of showing a normal window.
	Fullscreen Prop[bool]
	// BarIcons chooses the status and navigation bar icon colour: "auto" reads
	// what the design draws behind them, "light" forces light icons, "dark"
	// forces dark ones. Only a phone has bars over the window.
	BarIcons Prop[string]

	// insetLeft, insetTop, insetRight and insetBottom are the system bars the
	// window sits under, in logical pixels, as the platform last reported them.
	// `app.statusBarHeight`, `app.navigationBarHeight` and
	// `app.safeAreaLeft`/`app.safeAreaRight` read them; a design pads with them
	// when it does not want to draw under the bars.
	insetLeft, insetTop, insetRight, insetBottom float64
	// keyboard is what the on-screen keyboard takes at the bottom, in logical
	// pixels. Layout ends the client area above it, so a design keeps clear of
	// the keyboard, while the window's own background still reaches the screen
	// edge. The driver eases it, which is what makes the design move with the
	// keyboard instead of jumping a frame ahead of it.
	keyboard float64
}

// Kind implements Node.
func (w *Window) Kind() string { return "Window" }

// SetInsets records the system bars the window sits under and reports whether
// any changed. A design padding with `app.statusBarHeight` needs the layout
// redone when one does.
func (w *Window) SetInsets(left, top, right, bottom float64) bool {
	if w == nil {
		return false
	}
	if w.insetLeft == left && w.insetTop == top && w.insetRight == right && w.insetBottom == bottom {
		return false
	}
	w.insetLeft, w.insetTop, w.insetRight, w.insetBottom = left, top, right, bottom
	return true
}

// Insets returns the system bar heights in logical pixels. Left and right are
// the display cutout on a phone held sideways.
func (w *Window) Insets() (left, top, right, bottom float64) {
	if w == nil {
		return 0, 0, 0, 0
	}
	return w.insetLeft, w.insetTop, w.insetRight, w.insetBottom
}

// SetKeyboard records what the on-screen keyboard takes at the bottom, in
// logical pixels.
func (w *Window) SetKeyboard(v float64) {
	if w == nil {
		return
	}
	w.keyboard = v
}

// Keyboard returns what the on-screen keyboard takes at the bottom of the
// window, in logical pixels. Layout ends the client area above it.
func (w *Window) Keyboard() float64 {
	if w == nil {
		return 0
	}
	return w.keyboard
}

// SetPlatformState records the state the platform actually reported, so a design
// reading `window.minimized` sees the truth, and reports whether either value
// changed. It does not mark the node dirty: the caller decides whether a repaint
// is owed.
func (w *Window) SetPlatformState(minimized, maximized, fullscreen bool) bool {
	changed := !w.platformKnown || w.platformMin != minimized ||
		w.platformMax != maximized || w.platformFull != fullscreen
	w.platformMin, w.platformMax, w.platformFull = minimized, maximized, fullscreen
	w.platformKnown = true
	return changed
}

// PlatformState returns the minimized, maximized and fullscreen state the
// platform last reported, plus whether it has reported at all. Before the first
// report the request props are the best answer, which is what a headless window
// has.
func (w *Window) PlatformState() (minimized, maximized, fullscreen, known bool) {
	return w.platformMin, w.platformMax, w.platformFull, w.platformKnown
}

func (w *Window) namedProps() []NamedProp {
	return append(
		commonProps(&w.NodeBase, 11),
		StringProp(&w.NodeBase, "title", &w.Title),
		EnumProp(&w.NodeBase, "direction", DirtyLayout, &w.Direction, WindowDirectionValues),
		StringProp(&w.NodeBase, "theme", &w.Theme),
		ThemeTransitionProp(&w.NodeBase, "themeTransition", DirtyPaint, &w.ThemeTransition),
		EnumProp(&w.NodeBase, "titleBar", DirtyPaint, &w.TitleBar, TitleBarValues),
		BoolProp(&w.NodeBase, "disableResize", DirtyPaint, &w.DisableResize),
		BoolProp(&w.NodeBase, "resizable", DirtyPaint, &w.Resizable),
		BoolProp(&w.NodeBase, "minimizable", DirtyPaint, &w.Minimizable),
		BoolProp(&w.NodeBase, "maximizable", DirtyPaint, &w.Maximizable),
		BoolProp(&w.NodeBase, "minimized", DirtyPaint, &w.Minimized),
		BoolProp(&w.NodeBase, "maximized", DirtyPaint, &w.Maximized),
		BoolProp(&w.NodeBase, "fullscreen", DirtyPaint, &w.Fullscreen),
		EnumProp(&w.NodeBase, "barIcons", DirtyPaint, &w.BarIcons, BarIconsValues),
	)
}

// ThemeTransition is the effect that carries a new scheme in. Name is empty for
// none; the ui layer knows how to run crossfade and wipe.
type ThemeTransition struct {
	Name string
	Dur  time.Duration
}

// AlignValues are the start/center/end alignments a Text, table cell or popover
// takes. The slice is shared: an enum cell used to copy it per node.
var AlignValues = []string{"start", "center", "end"}

// AlignSelfValues are the overrides a child may make on its parent's cross axis.
var AlignSelfValues = []string{"start", "center", "end", "stretch"}

// WindowDirectionValues are the layout directions a window takes.
var WindowDirectionValues = []string{"ltr", "rtl"}

// TitleBarValues are the two window chrome modes.
var TitleBarValues = []string{"system", "custom"}

// BarIconsValues are the ways the system bar icons can be chosen. `light` and
// `dark` name the icon colour: light icons on a dark backdrop, dark icons on a
// light one.
var BarIconsValues = []string{"auto", "light", "dark"}

// GridVariantValues are the grid layouts.
var GridVariantValues = []string{"normal", "masonry"}

// FitValues are the image fitting modes.
var FitValues = []string{"cover", "contain", "fill"}

// FontStyleValues are the two text slants.
var FontStyleValues = []string{"normal", "italic"}

// DecorationStyleValues are the CSS underline styles a Text accepts.
var DecorationStyleValues = []string{"solid", "wavy", "dotted", "double", "dashed"}

// TableSelectableValues are the row-selection modes of a Table.
var TableSelectableValues = []string{"none", "single", "multiple"}

// CrossAxisValues are the cross-axis alignments a flow container accepts.
// `stretch` is the default feel of a Column: a child that can fill the width
// does, because most children are containers themselves.
var CrossAxisValues = []string{"start", "center", "end", "stretch"}

// MainAxisValues are the main-axis alignments, the same set Flutter's
// MainAxisAlignment offers: the space handlers only matter when the children do
// not already fill the axis.
// SnapTypeValues, SnapStopValues and SnapAlignValues are the words a scroll
// snap property accepts. They follow CSS, minus the axis suffix: the container
// already knows which way it scrolls.
var (
	SnapTypeValues  = []string{"none", "mandatory", "proximity"}
	SnapStopValues  = []string{"normal", "stop"}
	SnapAlignValues = []string{"none", "start", "center", "end"}
)

var MainAxisValues = []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}

// VirtualValues are the modes `virtual` accepts: none builds every row, auto
// builds only the rows the scroll viewport shows.
var VirtualValues = []string{"none", "auto"}

// Container holds the properties shared by Column, Row and Stack. It is never
// a node by itself; the three concrete types give each its own Go type so id
// lookups are type-checked.
type Container struct {
	NodeBase
	Spacing Prop[float64]
	// CrossAlign places a child that is smaller than the container across the
	// container's own direction: side to side in a Column, top to bottom in a
	// Row. MainAlign places the whole run along that direction.
	CrossAlign Prop[string]
	MainAlign  Prop[string]
}

func (c *Container) namedProps() []NamedProp {
	return append(
		commonProps(&c.NodeBase, 4),
		NumberProp(&c.NodeBase, "spacing", DirtyLayout, &c.Spacing),
		NumberProp(&c.NodeBase, "gap", DirtyLayout, &c.Spacing),
		EnumProp(&c.NodeBase, "crossAxisAlign", DirtyLayout, &c.CrossAlign, CrossAxisValues),
		EnumProp(&c.NodeBase, "mainAxisAlign", DirtyLayout, &c.MainAlign, MainAxisValues),
	)
}

// Column stacks children vertically.
type Column struct{ Container }

// Kind implements Node.
func (*Column) Kind() string { return "Column" }

// Row places children horizontally.
type Row struct{ Container }

// Kind implements Node.
func (*Row) Kind() string { return "Row" }

// TitleBar behaves like a Row, and a press on it moves the window. It draws
// nothing itself: the custom title bar's contents are its children.
type TitleBar struct{ Container }

// Kind implements Node.
func (*TitleBar) Kind() string { return "TitleBar" }

// DragRegion marks the node as a place where a press moves the window. A
// clickable child such as a window button keeps its own press.
func (*TitleBar) DragRegion() bool { return true }

// Flex lays its children along one axis, chosen by a property: `direction: row`
// is a Row and `direction: column` a Column. A Row cannot become a Column
// because its axis is its kind, so a layout that flips with the window needs
// this one.
type Flex struct {
	Container
	Direction Prop[string]
	// Accepts admits internal drags, operating-system files, or both.
	Accepts Prop[string]
	// Move reports a live reorder of the direct Draggable children.
	Move Event[ReorderEvent]
	// Drop reports an internal drag from outside this list.
	Drop Event[DragEvent]
	// DropFile reports one operating-system file dropped on the list.
	DropFile Event[DropFileEvent]
}

// Kind implements Node.
func (*Flex) Kind() string { return "Flex" }

func (c *Flex) namedProps() []NamedProp {
	return append(c.Container.namedProps(),
		EnumProp(&c.NodeBase, "direction", DirtyLayout, &c.Direction, DirectionValues),
		EnumProp(&c.NodeBase, "accepts", DirtyPaint, &c.Accepts, AcceptsValues))
}

// OnMove subscribes to live reorder steps. The app moves its slice and calls
// Store.SetData; a keyed loop animates the move with flip.
func (f *Flex) OnMove(fn func(ReorderEvent)) (off func()) { return f.Move.On(fn) }

// OnDrop subscribes to an internal drag released on this list.
func (f *Flex) OnDrop(fn func(DragEvent)) (off func()) { return f.Drop.On(fn) }

// OnDropFile subscribes to files dropped from the operating system.
func (f *Flex) OnDropFile(fn func(DropFileEvent)) (off func()) { return f.DropFile.On(fn) }

// DirectionValues lists the axes a Flex runs along.
var DirectionValues = []string{"row", "column"}

// Stack overlays children, last on top.
type Stack struct{ Container }

// Kind implements Node.
func (*Stack) Kind() string { return "Stack" }

// GestureDetector is a hit area with gestures beyond a click, the way Flutter's
// detector works: it wraps its children, sizes to them, and reports a double
// tap, a long press and a pan beside the click every element already has.
type GestureDetector struct {
	Container
	// DragHandle marks this detector as the place a surrounding Draggable may
	// be grabbed. Without one the whole Draggable is the grab area.
	DragHandle Prop[bool]
	DoubleTap  Event[ClickEvent]
	LongPress  Event[ClickEvent]
	PanStart   Event[PanEvent]
	PanUpdate  Event[PanEvent]
	PanEnd     Event[PanEvent]
	MouseEnter Event[MouseEvent]
	MouseMove  Event[MouseEvent]
	MouseLeave Event[MouseEvent]
}

// Kind implements Node.
func (*GestureDetector) Kind() string { return "GestureDetector" }

func (g *GestureDetector) namedProps() []NamedProp {
	return append(g.Container.namedProps(),
		BoolProp(&g.NodeBase, "dragHandle", DirtyPaint, &g.DragHandle))
}

// OnDoubleTap, OnLongPress and OnPanStep are the Go side of the gestures; each
// returns an unsubscribe function.
func (g *GestureDetector) OnDoubleTap(fn func(ClickEvent)) (off func()) {
	return g.DoubleTap.On(fn)
}

func (g *GestureDetector) OnLongPress(fn func(ClickEvent)) (off func()) {
	return g.LongPress.On(fn)
}

func (g *GestureDetector) OnPanStart(fn func(PanEvent)) (off func()) {
	return g.PanStart.On(fn)
}

func (g *GestureDetector) OnPanUpdate(fn func(PanEvent)) (off func()) {
	return g.PanUpdate.On(fn)
}

func (g *GestureDetector) OnPanEnd(fn func(PanEvent)) (off func()) {
	return g.PanEnd.On(fn)
}

// OnMouseEnter, OnMouseMove and OnMouseLeave are the pointer's position over the
// detector; the handler runs once per move, with the window coordinates.
func (g *GestureDetector) OnMouseEnter(fn func(MouseEvent)) (off func()) {
	return g.MouseEnter.On(fn)
}

func (g *GestureDetector) OnMouseMove(fn func(MouseEvent)) (off func()) {
	return g.MouseMove.On(fn)
}

func (g *GestureDetector) OnMouseLeave(fn func(MouseEvent)) (off func()) {
	return g.MouseLeave.On(fn)
}

// ClipRRect lays its children out like a Stack and cuts them to a rounded box,
// which is what a photo in a circle or a scrolling row inside a pill needs. The
// radius comes from the common `radius` property; a background painted on it is
// rounded too.
type ClipRRect struct{ Container }

// Kind implements Node.
func (*ClipRRect) Kind() string { return "ClipRRect" }

// Positioned places itself inside a Stack. left/top are distances from the
// Stack's content edges; right/bottom anchor the opposite edges. A negative
// value means "auto", and an unanchored axis follows the Stack's align.
type Positioned struct {
	NodeBase
	Left   Prop[float64]
	Top    Prop[float64]
	Right  Prop[float64]
	Bottom Prop[float64]
	// TranslateX/Y shift the box after anchoring, which is what an enter/exit
	// animation needs: left/top reserve -1 for "auto", so they cannot go
	// negative.
	TranslateX Prop[float64]
	TranslateY Prop[float64]
}

// Kind implements Node.
func (*Positioned) Kind() string { return "Positioned" }

func (p *Positioned) namedProps() []NamedProp {
	return append(
		commonProps(&p.NodeBase, 6),
		NumberProp(&p.NodeBase, "left", DirtyLayout, &p.Left),
		NumberProp(&p.NodeBase, "top", DirtyLayout, &p.Top),
		NumberProp(&p.NodeBase, "right", DirtyLayout, &p.Right),
		NumberProp(&p.NodeBase, "bottom", DirtyLayout, &p.Bottom),
		NumberProp(&p.NodeBase, "translateX", DirtyLayout, &p.TranslateX),
		NumberProp(&p.NodeBase, "translateY", DirtyLayout, &p.TranslateY),
	)
}

// Wrap flows children horizontally and continues on a new run when the width
// runs out. spacing is both the gap inside a run and the gap between runs.
type Wrap struct{ Container }

// Kind implements Node.
func (*Wrap) Kind() string { return "Wrap" }

// Grid lays children out in a fixed number of equal-width columns. spacing is
// the gap between columns and between rows.
type Grid struct {
	Container
	Columns Prop[float64]
	// Variant is "normal" (rows of equal height) or "masonry" (each child in the
	// shortest column, so a page of mixed heights packs like a pinboard).
	Variant Prop[string]
}

// AspectRatio sizes its box from a ratio: the width comes from the parent and
// the height follows, the way Flutter's AspectRatio does. Its children fill the
// box, so a picture keeps its shape and the layout around it only sees one size.
type AspectRatio struct {
	Container
	Ratio Prop[float64]
}

// Kind implements Node.
func (*AspectRatio) Kind() string { return "AspectRatio" }

func (a *AspectRatio) namedProps() []NamedProp {
	return append(a.Container.namedProps(),
		NumberProp(&a.NodeBase, "aspectRatio", DirtyLayout, &a.Ratio),
	)
}

// Kind implements Node.
func (*Grid) Kind() string { return "Grid" }

func (g *Grid) namedProps() []NamedProp {
	return append(
		g.Container.namedProps(),
		NumberProp(&g.NodeBase, "columns", DirtyLayout, &g.Columns),
		EnumProp(&g.NodeBase, "variant", DirtyLayout, &g.Variant, GridVariantValues),
	)
}

// Rectangle is a plain colored box.
type Rectangle struct {
	NodeBase
}

// Kind implements Node.
func (r *Rectangle) Kind() string { return "Rectangle" }

func (r *Rectangle) namedProps() []NamedProp { return commonProps(&r.NodeBase, 0) }

// SrcFade is the outgoing bitmap of an Image or SVG while it crossfades to a
// new source. The ui layer starts it when the new bitmap is ready; paint reads
// the progress and fades the two bitmaps over the same box.
type SrcFade struct {
	Prev   *img.Data
	Start  time.Time
	Dur    time.Duration
	Active bool
}

// Begin starts a fade from prev for dur. The caller replaces the node's Data
// with the new bitmap after this call; a zero duration means no fade.
func (f *SrcFade) Begin(prev *img.Data, dur time.Duration) {
	if prev == nil || dur <= 0 {
		return
	}
	f.Prev, f.Start, f.Dur, f.Active = prev, time.Now(), dur, true
}

// Progress is the current blend in 0..1 and clears the fade when it ends.
func (f *SrcFade) Progress() float64 {
	if !f.Active {
		return 1
	}
	if f.Dur <= 0 {
		f.Active, f.Prev = false, nil
		return 1
	}
	p := float64(time.Since(f.Start)) / float64(f.Dur)
	if p >= 1 {
		f.Active, f.Prev = false, nil
		return 1
	}
	if p < 0 {
		return 0
	}
	return p
}

// Image draws a decoded bitmap. The ui layer fills Data from Src, because a node
// has no way to read files; an empty Data draws the Background as a placeholder,
// which keeps a missing file visible instead of blank.
type Image struct {
	NodeBase
	Src          Prop[string]
	Fit          Prop[string]
	CrossfadeSrc Prop[time.Duration]
	Fade         SrcFade
	Data         *img.Data
	// Loading is true while the ui layer is fetching a remote src; paint draws a
	// breathing placeholder for it instead of leaving a hole.
	Loading bool
	// Phase is that placeholder's 0..1 opacity, advanced per frame by the ui
	// layer. It is UI state, not a property: a rate belongs to the loop, not to
	// the design file.
	Phase float64
	// LoadErr is the load or decode failure, if any. The node keeps drawing its
	// placeholder, which is why a bad src shows as a coloured box.
	LoadErr error
	// RenderedSrc is the src the current Data came from, so the ui layer can
	// tell a src an expression just changed from one it already loaded.
	RenderedSrc string
	// NoFile marks a bitmap Go supplied (SetImage, including a nil that clears
	// it), so the loader does not replace it from src.
	NoFile bool
	// NoRetry marks a load the loader gave up on; a changed src clears it.
	NoRetry bool
	// Anim is the decoded animation behind src, nil for a still picture. Frame
	// and AnimTime are the player's state: the ui layer advances them and swaps
	// Data.Pix before repainting, so the design file never mentions them.
	Anim     *img.Anim
	Frame    int
	AnimTime time.Duration
	// AnimDone is set when a finite animation played its passes; the last
	// frame then stays on screen.
	AnimDone bool
	// Paused stops the animation clock; it stays where it is until set back.
	Paused Prop[bool]
	// Loop keeps an animation running after its first pass; false plays it
	// once and holds the last frame. True by default.
	Loop Prop[bool]
	// Lazy defers reading or decoding src until the element is on screen. The
	// box is laid out at once, so a design with a declared size reserves it.
	Lazy Prop[bool]
	// Exposure scales linear HDR pixels before tone mapping; <= 0 uses the
	// default 0.6 multiplier or the file's EXPOSURE header.
	Exposure Prop[float64]
	// ToneMap selects "aces", "reinhard", "filmic" or "linear".
	ToneMap Prop[string]
	// HDR keeps the linear source pixels for an HDR image so changing Exposure
	// or ToneMap can re-tone-map without reading or decoding the file again.
	HDR *img.HDRImage
	// RenderedExposure and RenderedToneMap remember the last HDR conversion.
	RenderedExposure float64
	RenderedToneMap  string
}

// Kind implements Node.
func (i *Image) Kind() string { return "Image" }

// SetImage shows an image that already exists in Go: a chart, a screenshot, a
// picture decoded from somewhere the framework does not read. It replaces
// whatever `src` loaded, and needs no file at all.
//
// Call it from Bind, which runs again after every hot reload; the bitmap itself
// is not carried across a reload.
func (i *Image) SetImage(src image.Image) {
	if src == nil {
		i.Data = nil
	} else {
		d := i.CrossfadeSrc.Get()
		if d > 0 && i.Data != nil {
			i.Fade.Begin(i.Data, d)
			i.Data = img.FromImage(src)
		} else if i.Data != nil && sameImageSize(i.Data, src) {
			// A camera or chart that updates at a fixed size reuses the same
			// pixels, so the image atlas updates one region instead of packing a
			// new one every frame.
			rgba := image.RGBA{Pix: i.Data.Pix, Stride: i.Data.W * 4, Rect: image.Rect(0, 0, i.Data.W, i.Data.H)}
			draw.Draw(&rgba, rgba.Rect, src, src.Bounds().Min, draw.Src)
			i.Data.Gen++
		} else {
			i.Data = img.FromImage(src)
		}
	}
	i.Anim = nil
	i.HDR = nil
	i.RenderedExposure, i.RenderedToneMap = 0, ""
	i.Frame, i.AnimTime, i.AnimDone = 0, 0, false
	i.NoFile = true
	i.Paused.Set(false)
	i.LoadErr = nil
	i.Loading = false
	i.Base().MarkDirty(DirtyPaint)
}

func sameImageSize(d *img.Data, src image.Image) bool {
	bd := src.Bounds()
	return d != nil && d.W == bd.Dx() && d.H == bd.Dy()
}

func (i *Image) namedProps() []NamedProp {
	return append(
		commonProps(&i.NodeBase, 7),
		StringProp(&i.NodeBase, "src", &i.Src),
		EnumProp(&i.NodeBase, "fit", DirtyLayout, &i.Fit, FitValues),
		DurationProp(&i.NodeBase, "crossfadeSrc", DirtyPaint, &i.CrossfadeSrc),
		BoolProp(&i.NodeBase, "paused", DirtyPaint, &i.Paused),
		BoolProp(&i.NodeBase, "loop", DirtyPaint, &i.Loop),
		BoolProp(&i.NodeBase, "lazy", DirtyPaint, &i.Lazy),
		NumberProp(&i.NodeBase, "exposure", DirtyPaint, &i.Exposure),
		EnumProp(&i.NodeBase, "toneMap", DirtyPaint, &i.ToneMap, ToneMapValues),
	)
}

// Play resumes an animation from where it is. After Stop or a finished
// one-shot it replays from the first frame.
func (i *Image) Play() {
	if i.AnimDone {
		i.rewind()
	}
	i.Paused.Set(false)
	i.AnimDone = false
	i.Base().MarkDirty(DirtyPaint)
}

// rewind puts the first frame back on screen.
func (i *Image) rewind() {
	i.Frame, i.AnimTime = 0, 0
	if i.Anim != nil && len(i.Anim.Frames) > 0 && i.Data != nil {
		i.Data.Pix = i.Anim.Frames[0].Pix
		i.Data.Gen++
	}
}

// Pause holds the current frame.
func (i *Image) Pause() {
	i.Paused.Set(true)
	i.Base().MarkDirty(DirtyPaint)
}

// Stop rewinds to the first frame and pauses there.
func (i *Image) Stop() {
	i.Paused.Set(true)
	i.AnimDone = false
	i.rewind()
	i.Base().MarkDirty(DirtyPaint)
}

// SVG draws an SVG file. The ui layer rasterizes it, replacing the file's
// currentColor with Color, so one icon can follow the theme. IntrinsicW/H is
// the viewBox size, which is the element's size when width and height are
// omitted.
type SVG struct {
	NodeBase
	Src          Prop[string]
	Fit          Prop[string]
	Color        Prop[uint32]
	CrossfadeSrc Prop[time.Duration]
	Fade         SrcFade
	Data         *img.Data
	// IntrinsicW/H is the parsed viewBox size in logical pixels.
	IntrinsicW, IntrinsicH float64
	// RenderedSrc and RenderedColor are what Data was rasterized from. The ui
	// layer compares them to re-rasterize when Go changes the colour.
	RenderedSrc   string
	RenderedColor uint32
	// LoadErr is a read, parse or rasterize failure. The node keeps drawing
	// whatever background its box has, so a bad file is visible rather than a
	// silent hole.
	LoadErr error
	// Loading is true while a remote src is on the way; paint draws the same
	// breathing placeholder Image uses. Phase is that placeholder's 0..1
	// opacity, advanced per frame by the ui layer.
	Loading bool
	Phase   float64
	// Inline is SVG source set from Go with SetDataString/SetDataBytes. While it
	// is set it replaces `src`. InlineGen counts the sets and RenderedGen is the
	// one the ui layer last rasterized, so a frame can tell a new document from
	// the one already on the GPU.
	Inline      []byte
	InlineGen   int
	RenderedGen int
	// Source is the parsed document when it animates, so a frame can be
	// rasterized again without parsing the file; AnimDur is its length.
	Source *svg.SVG
	// AnimDur is the file's SMIL animation length, zero for a still document.
	// AnimTime and Frame are the player's state, advanced by the ui layer.
	AnimDur  time.Duration
	AnimTime time.Duration
	Frame    int
	// AnimDone is set when a finite animation played its passes.
	AnimDone bool
	// Paused stops the SMIL clock; the frame it stopped on stays on screen.
	Paused Prop[bool]
	// Loop keeps a SMIL animation running after its first pass; false plays it
	// once and holds the last frame. True by default.
	Loop Prop[bool]
	// Lazy defers reading or rasterizing src until the element is on screen.
	Lazy Prop[bool]
}

// Kind implements Node.
func (s *SVG) Kind() string { return "SVG" }

// SetDataString draws an SVG document held in Go as a string, instead of
// loading `src`. `color` still replaces the document's currentColor.
//
// Call it from Bind; the document is not carried across a hot reload.
func (s *SVG) SetDataString(v string) { s.SetDataBytes([]byte(v)) }

// Play resumes a SMIL animation from where it is. After Stop or a finished
// one-shot it replays from the first frame.
func (s *SVG) Play() {
	if s.AnimDone {
		s.AnimTime, s.Frame = 0, 0
	}
	s.Paused.Set(false)
	s.AnimDone = false
	s.Base().MarkDirty(DirtyPaint)
}

// Pause holds the current SMIL frame.
func (s *SVG) Pause() {
	s.Paused.Set(true)
	s.Base().MarkDirty(DirtyPaint)
}

// Stop rewinds a SMIL animation to the start and pauses there; the ui layer
// draws the first frame on the next pass.
func (s *SVG) Stop() {
	s.Paused.Set(true)
	s.AnimTime, s.Frame, s.AnimDone = 0, 0, false
	s.Base().MarkDirty(DirtyPaint)
}

// SetDataBytes is SetDataString for bytes an icon was embedded as.
func (s *SVG) SetDataBytes(b []byte) {
	s.Inline = b
	s.InlineGen++
	s.AnimTime, s.Frame, s.AnimDone = 0, 0, false
	s.Source = nil
	s.LoadErr = nil
	s.Loading = false
	// The new document may have a different viewBox, so the element's size can
	// change; the rasterizer fills IntrinsicW/H on the next frame.
	s.Base().MarkDirty(DirtyLayout)
}

func (s *SVG) namedProps() []NamedProp {
	return append(
		commonProps(&s.NodeBase, 6),
		BoolProp(&s.NodeBase, "paused", DirtyPaint, &s.Paused),
		BoolProp(&s.NodeBase, "loop", DirtyPaint, &s.Loop),
		BoolProp(&s.NodeBase, "lazy", DirtyPaint, &s.Lazy),
		DurationProp(&s.NodeBase, "crossfadeSrc", DirtyPaint, &s.CrossfadeSrc),
		StringProp(&s.NodeBase, "src", &s.Src),
		EnumProp(&s.NodeBase, "fit", DirtyLayout, &s.Fit, FitValues),
		ColorProp(&s.NodeBase, "color", DirtyPaint, &s.Color),
	)
}

// textRoles are the type-scale names a Text or a RichText may name as its role.
var textRoles = []string{
	"displayLarge", "displayMedium", "displaySmall",
	"headlineLarge", "headlineMedium", "headlineSmall",
	"titleLarge", "titleMedium", "titleSmall",
	"bodyLarge", "bodyMedium", "bodySmall",
	"labelLarge", "labelMedium", "labelSmall",
}

// Text draws a single run of text. FontSize 0 means "use the M3 role in Role";
// Role is one of the type-scale names (bodyMedium is the default).
type Text struct {
	NodeBase
	Text       Prop[string]
	FontSize   Prop[float64]
	Color      Prop[uint32]
	Align      Prop[string]
	Wrap       Prop[bool]
	Role       Prop[string]
	Weight     Prop[float64]
	FontStyle  Prop[string]
	Decoration Prop[string]
	// DecorationStyle, DecorationThickness and DecorationColor apply to every
	// line `decoration` names.
	DecorationStyle     Prop[string]
	DecorationThickness Prop[float64]
	DecorationColor     Prop[uint32]
	Selectable          Prop[bool]
	// Truncate keeps the text on one line and ends it with an ellipsis when it
	// does not fit its box, the way CSS text-overflow does. MaxLines wraps and
	// stops after that many lines, ending the last one with an ellipsis.
	Truncate Prop[bool]
	MaxLines Prop[float64]
	// Link is the URL, deep link or path this text points at. A text with one is
	// a link: it draws in the primary colour, and a click opens it unless a
	// LinkClick handler says otherwise. Inside a RichText it is the run's link.
	Link Prop[string]
	// LinkClick is the handler slot for a clicked link. With a handler goi does
	// not open anything, so an app can route `goi://settings` itself.
	LinkClick Event[string]
	// SelA and SelB are the selection in byte offsets; equal values mean none.
	SelA, SelB int
}

// OnLink subscribes to a clicked link, which is the text's own or the run of a
// RichText under the pointer. Without a handler goi hands the target to the
// desktop: the user's browser for a URL or a deep link, the file manager for a
// path that exists.
func (t *Text) OnLink(fn func(link string)) (off func()) { return t.LinkClick.On(fn) }

// Relative font weights, the values `fontWeight: bolder` and `lighter` keep
// until Text.WeightFor resolves them against the role's weight.
const (
	weightBolder  = -1
	weightLighter = -2
)

// WeightFor resolves weight/fontWeight against the role's weight. bolder and
// lighter are relative, so they need the role; layout and paint both call this
// so a line is measured with the face it is drawn in.
func (t *Text) WeightFor(role int) int {
	switch w := t.Weight.Get(); {
	case w == weightBolder:
		return text.StepWeight(role, true)
	case w == weightLighter:
		return text.StepWeight(role, false)
	case w > 0:
		return int(w)
	}
	return role
}

// Kind implements Node.
func (t *Text) Kind() string { return "Text" }

func (t *Text) namedProps() []NamedProp {
	return append(
		commonProps(&t.NodeBase, 15),
		LayoutStringProp(&t.NodeBase, "text", &t.Text),
		NumberProp(&t.NodeBase, "fontSize", DirtyLayout, &t.FontSize),
		ColorProp(&t.NodeBase, "color", DirtyPaint, &t.Color),
		EnumProp(&t.NodeBase, "align", DirtyLayout, &t.Align, AlignValues),
		BoolProp(&t.NodeBase, "wrap", DirtyLayout, &t.Wrap),
		EnumProp(&t.NodeBase, "role", DirtyLayout, &t.Role, textRoles),
		NumberProp(&t.NodeBase, "weight", DirtyLayout, &t.Weight),
		// fontWeight is the CSS spelling: the parser turns its keywords into the
		// same number, so both names share one cell and the last write wins.
		NumberProp(&t.NodeBase, "fontWeight", DirtyLayout, &t.Weight),
		EnumProp(&t.NodeBase, "fontStyle", DirtyPaint, &t.FontStyle, FontStyleValues),
		StringProp(&t.NodeBase, "decoration", &t.Decoration),
		EnumProp(&t.NodeBase, "decorationStyle", DirtyPaint, &t.DecorationStyle, DecorationStyleValues),
		NumberProp(&t.NodeBase, "decorationThickness", DirtyPaint, &t.DecorationThickness),
		ColorProp(&t.NodeBase, "decorationColor", DirtyPaint, &t.DecorationColor),
		BoolProp(&t.NodeBase, "selectable", DirtyPaint, &t.Selectable),
		BoolProp(&t.NodeBase, "truncate", DirtyLayout, &t.Truncate),
		NumberProp(&t.NodeBase, "maxLines", DirtyLayout, &t.MaxLines),
		StringProp(&t.NodeBase, "link", &t.Link),
	)
}

// Transport runs one of the playback methods an event can call by id, so a
// design can write `onClick: spin.pause` without a store handler.
func (i *Image) Transport(method string) bool {
	switch method {
	case "play":
		i.Play()
	case "pause":
		i.Pause()
	case "stop":
		i.Stop()
	default:
		return false
	}
	return true
}

// Transport runs one of the playback methods an event can call by id.
func (s *SVG) Transport(method string) bool {
	switch method {
	case "play":
		s.Play()
	case "pause":
		s.Pause()
	case "stop":
		s.Stop()
	default:
		return false
	}
	return true
}
