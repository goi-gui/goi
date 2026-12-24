// Package schema defines every element and property the .goi language accepts,
// along with the literal type each property requires. It is the single place
// that knows the vocabulary; the parser stays generic.
package schema

import (
	"sort"
	"time"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/syntax"
)

// ValueType is the literal type a property demands.
type ValueType int

// Value types. Enum and String accept an Ident and a String respectively; the
// parser keeps them distinct so diagnostics can name the expected form.
const (
	TypeString ValueType = iota
	TypeNumber
	TypeBool
	TypeColor
	TypeEnum
	TypeID
	// TypeShadow is the CSS-style shadow list: `2 2 5 #000000 inset`.
	TypeShadow
	// TypeScalar accepts a string, number or bool, which is what a table cell's
	// sort value is: whatever the row's data holds.
	TypeScalar
	// TypeRotate is the CSS rotate value: none, an angle, an axis plus angle, or
	// a vector plus angle.
	TypeRotate
	// TypeScale is the CSS scale value: none, one factor, or x, y and z.
	TypeScale
	// TypeList is a list literal, `[1, 2, 3]`, whose items Elem types.
	TypeList
	// TypeCoords is one item of a coordinate list: `[lon, lat]`.
	TypeCoords
	// TypeTransition is `width 500ms, height 500ms, background 1s`.
	TypeTransition
	// TypeDuration is one time value, `500ms` or `1s`.
	TypeDuration
	// TypeThemeTransition is `crossfade 500ms`, `wipe 500ms` or `none`.
	TypeThemeTransition
	// TypeBackdropBlur is a blur radius, or a linear/radial gradient of radii
	// with percentage or dp stops.
	TypeBackdropBlur
	// TypeEffect is an `in` or `out` effect: a name and its parameters, such as
	// `fade { delay: 200ms duration: 200ms }`.
	TypeEffect
)

func (t ValueType) String() string {
	switch t {
	case TypeString:
		return "string"
	case TypeNumber:
		return "number"
	case TypeBool:
		return "bool"
	case TypeColor:
		return "color"
	case TypeEnum:
		return "identifier"
	case TypeID:
		return "id"
	case TypeShadow:
		return "shadow"
	case TypeScalar:
		return "string, number or bool"
	case TypeRotate:
		return "a rotate value"
	case TypeScale:
		return "a scale value"
	case TypeCoords:
		return "a [lon, lat] pair"
	case TypeTransition:
		return "a transition list"
	case TypeDuration:
		return "a duration"
	case TypeThemeTransition:
		return "a theme transition"
	case TypeBackdropBlur:
		return "a number or a blur gradient"
	case TypeEffect:
		return "an enter or exit effect"
	}
	return "unknown"
}

// DirtyKind describes what a property affects when it changes.
type DirtyKind int

// Dirty kinds.
const (
	DirtyNone DirtyKind = iota
	DirtyPaint
	DirtyLayout
)

// Prop describes one property of one element.
type Prop struct {
	Name  string
	Type  ValueType
	Dirty DirtyKind
	Enum  []string // valid values for TypeEnum
	// Elem is the type of one item of a TypeList property.
	Elem    ValueType
	Default any // string/float64/bool/uint32/time.Duration/enum string
	// Common marks properties every element accepts.
	Common bool
}

// Element describes one element type.
type Element struct {
	Name     string
	Children bool // may contain child elements
	Attrs    []Prop
	// Events lists the event properties the element accepts. A value is always
	// a store handler call, never a literal.
	Events []string
}

// Prop returns the named property, or nil.
func (e *Element) Prop(name string) *Prop {
	for i := range e.Attrs {
		if e.Attrs[i].Name == name {
			return &e.Attrs[i]
		}
	}
	return nil
}

// HasEvent reports whether the element accepts the named event property.
func (e *Element) HasEvent(name string) bool {
	for _, n := range e.Events {
		if n == name {
			return true
		}
	}
	return false
}

// EventDef is one event property and the function value an event handler is.
type EventDef struct {
	Name string
	// Payload are the parameters the handler receives: onToggle a bool,
	// onChange a number, onEdit and onSubmit a string, onSelect an index, and
	// onScroll the offsets and whether the user moved them. A click carries no
	// payload.
	Payload []syntax.Field
	// Component marks the events only a component has; onClick is on every
	// element because every node is a hit area.
	Component bool
}

// ScrollMethods are the scroll shortcuts an event can call on a scrolling
// element by id inside an inline function, as in
// `onClick: func() { page.scrollToSmooth(0, "300ms") }`.
var ScrollMethods = []string{
	"scrollTo", "scrollToSmooth",
	"scrollToNthChild", "scrollToNthChildSmooth",
	"scrollToChild", "scrollToChildSmooth",
	"autoScroll", "autoScrollSmooth",
}

// RouterMethods are the Router actions and reads an event or setup function
// can call through the window's `router` handle or a Router element's id, as in
// `router.push("/users")` or `router.param("id")`.
var RouterMethods = []string{"push", "replace", "replaceAll", "back", "forward", "reset", "openURL", "param", "query"}

// RouterMethod reports whether name is a Router action.
func RouterMethod(name string) bool {
	for _, m := range RouterMethods {
		if m == name {
			return true
		}
	}
	return false
}

// RouterStringMethod reports whether a Router method returns a captured value
// instead of acting on the navigation.
func RouterStringMethod(name string) bool {
	return name == "param" || name == "query"
}

// NodeMethods are the methods an event can call on an element by id, as in
// `onClick: spin.pause`. They are the transport of an animated Image or SVG,
// the transport of a player, and the scroll shortcuts.
var NodeMethods = append([]string{"play", "pause", "stop", "toggle", "seek", "volume",
	"fullscreen", "windowed", "toggleFullscreen", "audioTrack", "expand", "setObscureText", "show", "clear"},
	ScrollMethods...)

// WindowMethods are the window controls an event can call, as in
// `onClick: window.close`. The names are the lowerCamel forms the design
// language uses; the Go methods are the exported equivalents.
var WindowMethods = []string{"maximize", "toggleMaximize", "minimize", "close", "fullscreen"}

// WindowMethod reports whether name is a window control an event can call.
func WindowMethod(name string) bool {
	for _, m := range WindowMethods {
		if m == name {
			return true
		}
	}
	return false
}

// NodeMethod reports whether name is a method an event can call on an element.
func NodeMethod(name string) bool {
	for _, m := range NodeMethods {
		if m == name {
			return true
		}
	}
	return false
}

// ScrollMethod reports whether name is one of the scroll shortcuts.
func ScrollMethod(name string) bool {
	for _, m := range ScrollMethods {
		if m == name {
			return true
		}
	}
	return false
}

// Event returns the definition of an event property.
func Event(name string) (EventDef, bool) {
	for _, e := range eventDefs {
		if e.Name == name {
			return e, true
		}
	}
	return EventDef{}, false
}

// CursorValues lists the CSS cursor names a design may write. Every CSS value
// is accepted; the platform maps the ones SDL has no shape for to the closest
// one, which is what a browser does with a cursor the OS lacks.
var CursorValues = []string{
	"auto", "default", "none",
	"context-menu", "help", "pointer", "progress", "wait",
	"cell", "crosshair", "text", "vertical-text",
	"alias", "copy", "move", "no-drop", "not-allowed", "grab", "grabbing",
	"all-scroll", "col-resize", "row-resize",
	"n-resize", "e-resize", "s-resize", "w-resize",
	"ne-resize", "nw-resize", "se-resize", "sw-resize",
	"ew-resize", "ns-resize", "nesw-resize", "nwse-resize",
	"zoom-in", "zoom-out",
}

// PointerEventsValues lists the values a design may write. The CSS initial
// value is auto; an unwritten property inherits instead, so it has no default
// string here.
var PointerEventsValues = []string{"auto", "none"}

// VirtualValues are the modes `virtual` accepts: none builds every row, auto
// builds only the rows the scroll viewport shows.
var VirtualValues = []string{"none", "auto"}

var eventDefs = []EventDef{
	// A click carries no payload: the handler takes no parameters.
	{Name: "onClick"},
	{Name: "onClickOutside"},
	// The scroll offsets and whether the user moved them.
	{Name: "onScroll", Payload: []syntax.Field{
		{Name: "x", Type: syntax.Type{Kind: syntax.TypeScalar, Name: "float64"}},
		{Name: "y", Type: syntax.Type{Kind: syntax.TypeScalar, Name: "float64"}},
		{Name: "maxX", Type: syntax.Type{Kind: syntax.TypeScalar, Name: "float64"}},
		{Name: "maxY", Type: syntax.Type{Kind: syntax.TypeScalar, Name: "float64"}},
		{Name: "byUser", Type: syntax.Type{Kind: syntax.TypeScalar, Name: "bool"}},
	}},
	{Name: "onScrollToEnd"},
	{Name: "onScrollToStart"},
	{Name: "onDismiss", Payload: []syntax.Field{stringParam("direction")}},
	{Name: "onRefresh"},
	{Name: "onSubmitForm", Payload: []syntax.Field{boolParam("valid")}},
	{Name: "onToggle", Payload: []syntax.Field{boolParam("value")}, Component: true},
	{Name: "onToggleLeading", Payload: []syntax.Field{boolParam("value")}},
	{Name: "onToggleTrailing", Payload: []syntax.Field{boolParam("value")}},
	{Name: "onChange", Payload: []syntax.Field{numberParam("value")}, Component: true},
	{Name: "onEdit", Payload: []syntax.Field{stringParam("value")}, Component: true},
	{Name: "onSubmit", Payload: []syntax.Field{stringParam("value")}, Component: true},
	{Name: "onSelect", Payload: []syntax.Field{intParam("value")}, Component: true},
	{Name: "onHover", Payload: []syntax.Field{intParam("value")}, Component: true},
	// Media: the payload is the position in seconds.
	{Name: "onPlay", Payload: []syntax.Field{numberParam("value")}, Component: true},
	{Name: "onPause", Payload: []syntax.Field{numberParam("value")}, Component: true},
	{Name: "onEnd", Payload: []syntax.Field{numberParam("value")}, Component: true},
	// The pickers' actions; the value is the time or colour the picker holds.
	{Name: "onCancel", Payload: []syntax.Field{stringParam("value")}},
	{Name: "onOK", Payload: []syntax.Field{stringParam("value")}},
	// A snackbar's action label, with the label itself as the payload.
	{Name: "onAction", Payload: []syntax.Field{stringParam("value")}},
	// A Command child's action when the palette runs it; no payload.
	{Name: "run"},
	// Gestures and pointer positions carry no payload a design can use.
	{Name: "onDoubleTap"},
	{Name: "onLongPress"},
	{Name: "onMouseEnter"},
	{Name: "onMouseMove"},
	{Name: "onMouseLeave"},
	{Name: "onPanStart"},
	{Name: "onPanUpdate"},
	{Name: "onPanEnd"},
	// Drag and drop. A drop names the payload and the target slot, a reorder
	// step the two indexes, and a file drop the path and the slot.
	{Name: "onDragStart"},
	{Name: "onDragEnd"},
	{Name: "onDragEnter"},
	{Name: "onDragLeave"},
	{Name: "onMove", Payload: []syntax.Field{intParam("from"), intParam("to")}},
	{Name: "onDrop", Payload: []syntax.Field{stringParam("data"), intParam("index")}},
	{Name: "onDropFile", Payload: []syntax.Field{stringParam("path"), intParam("index")}},
}

func boolParam(name string) syntax.Field {
	return syntax.Field{Name: name, Type: syntax.Type{Kind: syntax.TypeScalar, Name: "bool"}}
}

func numberParam(name string) syntax.Field {
	return syntax.Field{Name: name, Type: syntax.Type{Kind: syntax.TypeScalar, Name: "float64"}}
}

func intParam(name string) syntax.Field {
	return syntax.Field{Name: name, Type: syntax.Type{Kind: syntax.TypeScalar, Name: "int"}}
}

func stringParam(name string) syntax.Field {
	return syntax.Field{Name: name, Type: syntax.Type{Kind: syntax.TypeScalar, Name: "string"}}
}

var common = []Prop{
	{Name: "id", Type: TypeID, Dirty: DirtyNone, Common: true},
	{Name: "width", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true}, // -1 = auto
	{Name: "height", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	// size sets both axes at once: `size: 32` is a 32 by 32 box.
	{Name: "size", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "minWidth", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0, Common: true},
	{Name: "maxWidth", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "minHeight", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0, Common: true},
	{Name: "maxHeight", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "margin", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0, Common: true},
	{Name: "padding", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0, Common: true},
	{Name: "paddingX", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "paddingY", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	// -1 means "follow margin/padding", so a side can be set on its own.
	{Name: "marginX", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "marginY", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "marginTop", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "marginRight", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "marginBottom", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "marginLeft", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "paddingTop", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "paddingRight", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "paddingBottom", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "paddingLeft", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "background", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	{Name: "borderColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	// -1 means "no border": a component keeps its own outline, and an explicit 0
	// removes it. A thickness alone restyles the border the component draws.
	{Name: "borderThickness", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	// A side width or colour overrides borderThickness/borderColor for that side;
	// -1 follows borderThickness, and 0 follows borderColor.
	{Name: "borderXThickness", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "borderYThickness", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "borderTopThickness", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "borderRightThickness", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "borderBottomThickness", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "borderLeftThickness", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0, Common: true},
	{Name: "borderXColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	{Name: "borderYColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	{Name: "borderTopColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	{Name: "borderRightColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	{Name: "borderBottomColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	{Name: "borderLeftColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	// The style a border draws in; solid unless the design says otherwise.
	{Name: "borderType", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"solid", "dashed", "dotted"}, Default: "solid", Common: true},
	{Name: "radius", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0, Common: true},
	// A side radius rounds both corners on that side; a corner radius rounds
	// that one corner. -1 follows the broader property.
	{Name: "radiusTop", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	{Name: "radiusRight", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	{Name: "radiusBottom", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	{Name: "radiusLeft", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	{Name: "radiusTopLeft", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	{Name: "radiusTopRight", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	{Name: "radiusBottomRight", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	{Name: "radiusBottomLeft", Type: TypeNumber, Dirty: DirtyPaint, Default: -1.0, Common: true},
	// The font family a node draws in; children inherit it.
	{Name: "fontFamily", Type: TypeString, Dirty: DirtyLayout, Default: "", Common: true},
	// A CSS-style shadow: on Text it shadows the glyphs, everywhere else the
	// box. It paints outside the layout box, so it never changes layout.
	{Name: "shadow", Type: TypeShadow, Dirty: DirtyPaint, Common: true},
	// transition names the properties that animate when their value changes.
	{Name: "transition", Type: TypeTransition, Dirty: DirtyNone, Common: true},
	// in and out describe the visual state a visibility change comes from and
	// goes to; see the Enter and exit guide.
	// key names a row for a for loop, so a data fill can keep the same nodes
	// for the same item; see the Lists guide.
	{Name: "key", Type: TypeScalar, Dirty: DirtyNone, Common: true},
	{Name: "in", Type: TypeEffect, Dirty: DirtyNone, Common: true},
	{Name: "out", Type: TypeEffect, Dirty: DirtyNone, Common: true},
	// flip is how long an in/out takes to open or close its room, and how long
	// a keyed row takes to slide to a slot a fill moved it to; 0 turns both off.
	{Name: "flip", Type: TypeDuration, Dirty: DirtyNone, Default: time.Duration(0), Common: true},
	{Name: "visible", Type: TypeBool, Dirty: DirtyLayout, Default: true, Common: true},
	// ripple asks for press feedback on any element. Unwritten keeps the host's
	// default: a component that paints one keeps it, a plain element has none.
	{Name: "ripple", Type: TypeBool, Dirty: DirtyPaint, Default: false, Common: true},
	// focusable makes any element reachable with Tab, like HTML's tabIndex.
	// Unwritten follows the host: a control keeps the keyboard access it already
	// had, and a plain element takes none.
	{Name: "focusable", Type: TypeBool, Dirty: DirtyPaint, Default: false, Common: true},
	{Name: "semanticsLabel", Type: TypeString, Dirty: DirtyPaint, Default: "", Common: true},
	{Name: "semanticsHint", Type: TypeString, Dirty: DirtyPaint, Default: "", Common: true},
	{Name: "semanticsValue", Type: TypeString, Dirty: DirtyPaint, Default: "", Common: true},
	{Name: "semanticsRole", Type: TypeEnum, Dirty: DirtyPaint, Enum: componentdef.SemanticRoles, Default: "", Common: true},
	{Name: "semanticsHidden", Type: TypeBool, Dirty: DirtyPaint, Default: false, Common: true},
	{Name: "flex", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0, Common: true},
	{Name: "alignSelf", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "", Common: true},
	// Grid spans: how many grid columns and rows a Grid child occupies.
	{Name: "colSpan", Type: TypeNumber, Dirty: DirtyLayout, Default: 1.0, Common: true},
	{Name: "rowSpan", Type: TypeNumber, Dirty: DirtyLayout, Default: 1.0, Common: true},
	{Name: "scroll", Type: TypeBool, Dirty: DirtyPaint, Default: false, Common: true},
	// virtual turns a scroll container's direct range loop into a windowed list:
	// only the rows its viewport shows are built, and the rest are blank extent.
	// auto measures them; none keeps every row built.
	{Name: "virtual", Type: TypeEnum, Dirty: DirtyLayout, Enum: VirtualValues, Default: "none", Common: true},
	{Name: "autoScroll", Type: TypeBool, Dirty: DirtyPaint, Default: false, Common: true},
	// Scrollbar and scroll-shadow behaviour on any scrollable element.
	{Name: "hideScrollbar", Type: TypeBool, Dirty: DirtyPaint, Default: false, Common: true},
	{Name: "autoHideScrollbar", Type: TypeBool, Dirty: DirtyPaint, Default: true, Common: true},
	{Name: "scrollbarWidth", Type: TypeNumber, Dirty: DirtyPaint, Default: 4.0, Common: true},
	{Name: "scrollbarColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	{Name: "scrollShadow", Type: TypeBool, Dirty: DirtyPaint, Default: false, Common: true},
	{Name: "scrollShadowColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0), Common: true},
	// Scroll snapping. The container says how strictly a stop is taken; each
	// child says which edge snaps. The axis is the container's own, so a Column
	// snaps vertically and a Row sideways, with no `x`/`y` suffix.
	{Name: "scrollSnapType", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"none", "mandatory", "proximity"}, Default: "none", Common: true},
	{Name: "scrollSnapStop", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"normal", "stop"}, Default: "normal", Common: true},
	{Name: "scrollSnapAlign", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"none", "start", "center", "end"}, Default: "none", Common: true},
	{Name: "scrollPadding", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0, Common: true},
	// opacity fades the node and its subtree. It also accepts a percentage.
	{Name: "opacity", Type: TypeNumber, Dirty: DirtyPaint, Default: 1.0, Common: true},
	// backdropBlur blurs what is already painted behind the element, like CSS
	// backdrop-filter. It is a radius in logical pixels; 0 is no blur.
	{Name: "backdropBlur", Type: TypeBackdropBlur, Dirty: DirtyPaint, Default: 0.0, Common: true},
	// zIndex orders a node among its siblings when painting; layout ignores it.
	{Name: "zIndex", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0, Common: true},
	// cursor is the pointer shape, named the way CSS names it.
	{Name: "cursor", Type: TypeEnum, Dirty: DirtyPaint, Enum: CursorValues, Default: "", Common: true},
	// pointerEvents makes an element transparent to the pointer; an empty
	// value inherits, so an auto child can opt back in under a none parent.
	{Name: "pointerEvents", Type: TypeEnum, Dirty: DirtyPaint, Enum: PointerEventsValues, Default: "", Common: true},
	// rotate turns the element and everything under it, the way CSS rotate
	// does. Layout ignores it, so the box keeps its place.
	{Name: "rotate", Type: TypeRotate, Dirty: DirtyPaint, Common: true},
	// scale stretches the element and its subtree about its centre, the way CSS
	// scale does; layout ignores it. A percentage is a factor, so 50% is 0.5.
	{Name: "scale", Type: TypeScale, Dirty: DirtyPaint, Common: true},
}

func withCommon(extra ...Prop) []Prop {
	out := make([]Prop, len(common), len(common)+len(extra))
	copy(out, common)
	return append(out, extra...)
}

// textRoles are the M3 type scale names accepted by Text.role.
var textRoles = []string{
	"displayLarge", "displayMedium", "displaySmall",
	"headlineLarge", "headlineMedium", "headlineSmall",
	"titleLarge", "titleMedium", "titleSmall",
	"bodyLarge", "bodyMedium", "bodySmall",
	"labelLarge", "labelMedium", "labelSmall",
}

// pageTransitionValues mirrors tree.PageTransitions; schema cannot import the
// tree, so the names live here too.
var (
	pageTransitionValues  = []string{"none", "fade", "slide", "slideUp", "zoom", "fadeThrough"}
	routeTransitionValues = append([]string{"inherit"}, pageTransitionValues...)
)

var elements = func() []Element {
	out := []Element{
		{Name: "Window", Children: true, Attrs: withCommon(
			Prop{Name: "title", Type: TypeString, Dirty: DirtyNone, Default: ""},
			Prop{Name: "direction", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"ltr", "rtl"}, Default: "ltr"},
			// Any scheme the app defined with Window.DefineTheme; `light` and
			// `dark` are always available.
			Prop{Name: "theme", Type: TypeString, Dirty: DirtyPaint, Default: "light"},
			Prop{Name: "themeTransition", Type: TypeThemeTransition, Dirty: DirtyNone},
			// system keeps the platform's title bar; custom hides it, so the
			// design draws its own inside a TitleBar.
			Prop{Name: "titleBar", Type: TypeEnum, Dirty: DirtyNone, Enum: []string{"system", "custom"}, Default: "system"},
			// The window chrome: the platform reads both on every frame, so a
			// design or Go can flip them without a reload.
			// `resizable` is the readable spelling; `disableResize` is kept so an
			// older design keeps working. Either false turns resizing off.
			Prop{Name: "resizable", Type: TypeBool, Dirty: DirtyNone, Default: true},
			Prop{Name: "disableResize", Type: TypeBool, Dirty: DirtyNone, Default: false},
			Prop{Name: "minimizable", Type: TypeBool, Dirty: DirtyNone, Default: true},
			Prop{Name: "maximizable", Type: TypeBool, Dirty: DirtyNone, Default: true},
			// The two state props: writing one asks the window to move there, and
			// the platform reports the real state back every frame.
			Prop{Name: "minimized", Type: TypeBool, Dirty: DirtyNone, Default: false},
			Prop{Name: "maximized", Type: TypeBool, Dirty: DirtyNone, Default: false},
			Prop{Name: "fullscreen", Type: TypeBool, Dirty: DirtyNone, Default: false},
			// The system bar icon colour: `auto` follows whatever the design
			// draws behind them, the other two force it.
			Prop{Name: "barIcons", Type: TypeEnum, Dirty: DirtyNone, Enum: []string{"auto", "light", "dark"}, Default: "auto"},
		)},
		{Name: "Column", Children: true, Attrs: withCommon(
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "Row", Children: true, Attrs: withCommon(
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "Flex", Children: true, Attrs: withCommon(
			// The axis is a property, so an expression or a Go call can flip it:
			// row is a Row, column a Column.
			Prop{Name: "direction", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"row", "column"}, Default: "row"},
			Prop{Name: "accepts", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"any", "files", "all"}, Default: "any"},
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "TitleBar", Children: true, Attrs: withCommon(
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "Stack", Children: true, Attrs: withCommon(
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			// An overlay places one box at a time, so only the geometric
			// alignments mean anything; spaceBetween has nothing to space.
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
		)},
		{Name: "ClipRRect", Children: true, Attrs: withCommon(
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
		)},
		{Name: "Hero", Children: true, Attrs: withCommon(
			Prop{Name: "tag", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "duration", Type: TypeDuration, Dirty: DirtyPaint, Default: 300 * time.Millisecond},
		)},
		{Name: "GestureDetector", Children: true, Attrs: withCommon(
			// dragHandle marks the detector a surrounding Draggable may be
			// grabbed from; without one the whole Draggable is the grab area.
			Prop{Name: "dragHandle", Type: TypeBool, Dirty: DirtyPaint, Default: false},
		)},
		{Name: "Draggable", Children: true, Attrs: withCommon(
			Prop{Name: "data", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "disabled", Type: TypeBool, Dirty: DirtyPaint, Default: false},
		)},
		{Name: "DropTarget", Children: true, Attrs: withCommon(
			Prop{Name: "accepts", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"any", "files", "all"}, Default: "any"},
		)},
		{Name: "Form", Children: true, Attrs: withCommon(
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "stretch"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "Dismissible", Children: true, Attrs: withCommon(
			Prop{Name: "direction", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"horizontal", "vertical", "left", "right", "up", "down"}, Default: "horizontal"},
			Prop{Name: "disabled", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
		)},
		{Name: "RefreshIndicator", Children: true, Attrs: withCommon(
			Prop{Name: "refreshing", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "disabled", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
		)},
		{Name: "DrawerWrapper", Children: true, Attrs: withCommon(
			Prop{Name: "open", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "reverse", Type: TypeBool, Dirty: DirtyLayout, Default: false},
			Prop{Name: "mode", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"overlay", "push", "resize"}, Default: "overlay"},
			Prop{Name: "scrim", Type: TypeBool, Dirty: DirtyPaint, Default: true},
			Prop{Name: "swipeDisabled", Type: TypeBool, Dirty: DirtyPaint, Default: false},
		)},
		{Name: "Positioned", Children: true, Attrs: withCommon(
			Prop{Name: "left", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0}, // -1 = auto
			Prop{Name: "top", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0},
			Prop{Name: "right", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0},
			Prop{Name: "bottom", Type: TypeNumber, Dirty: DirtyLayout, Default: -1.0},
			Prop{Name: "translateX", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "translateY", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
		)},
		{Name: "Wrap", Children: true, Attrs: withCommon(
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "AspectRatio", Children: true, Attrs: withCommon(
			// The width comes from the parent; the height is width / ratio.
			Prop{Name: "aspectRatio", Type: TypeNumber, Dirty: DirtyLayout, Default: 1.0},
		)},
		{Name: "Grid", Children: true, Attrs: withCommon(
			Prop{Name: "columns", Type: TypeNumber, Dirty: DirtyLayout, Default: 2.0},
			Prop{Name: "variant", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"normal", "masonry"}, Default: "normal"},
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "ContextMenu", Children: true, Attrs: withCommon(
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
			Prop{Name: "open", Type: TypeBool, Dirty: DirtyLayout, Default: false},
		)},
		{Name: "Router", Children: true, Attrs: withCommon(
			Prop{Name: "path", Type: TypeString, Dirty: DirtyLayout, Default: "/"},
			Prop{Name: "pageTransition", Type: TypeEnum, Dirty: DirtyPaint, Enum: pageTransitionValues, Default: "fade"},
			Prop{Name: "duration", Type: TypeDuration, Dirty: DirtyPaint, Default: 300 * time.Millisecond},
			Prop{Name: "swipeDisabled", Type: TypeBool, Dirty: DirtyPaint, Default: false},
		)},
		{Name: "Route", Children: true, Attrs: withCommon(
			Prop{Name: "path", Type: TypeString, Dirty: DirtyLayout, Default: "*"},
			Prop{Name: "pageTransition", Type: TypeEnum, Dirty: DirtyPaint, Enum: routeTransitionValues, Default: "inherit"},
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "TreeView", Children: true, Attrs: withCommon(
			Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "stretch"},
			Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
		)},
		{Name: "SplitView", Children: true, Attrs: withCommon(
			Prop{Name: "orientation", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"horizontal", "vertical"}, Default: "horizontal"},
			Prop{Name: "ratio", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.5},
			Prop{Name: "divider", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "min", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
		)},
		{Name: "Rectangle", Children: false, Attrs: withCommon()},
		// Canvas is drawn from Go with a painter callback; only the common box
		// properties are written in the design.
		{Name: "Canvas", Children: false, Attrs: withCommon()},
		// Shader is drawn from Go with a WGSL fragment source; its box and common
		// properties are written in the design.
		{Name: "Shader", Children: false, Attrs: withCommon(
			Prop{Name: "hdr", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "exposure", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "toneMap", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"aces", "reinhard", "filmic", "linear"}, Default: "aces"},
		)},
		// CameraView previews a live camera selected by facing with optional
		// mirroring, fit, digital zoom and open resolution/fps.
		{Name: "CameraView", Children: false, Attrs: withCommon(
			Prop{Name: "facing", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"any", "front", "back"}, Default: "any"},
			Prop{Name: "mirror", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "fit", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"cover", "contain", "fill"}, Default: "cover"},
			Prop{Name: "active", Type: TypeBool, Dirty: DirtyPaint, Default: true},
			Prop{Name: "resolution", Type: TypeString, Dirty: DirtyPaint, Default: "640x480"},
			Prop{Name: "fps", Type: TypeNumber, Dirty: DirtyPaint, Default: 30.0},
			Prop{Name: "zoom", Type: TypeNumber, Dirty: DirtyPaint, Default: 1.0},
		)},
		// Model3D renders a 3D model; src and camera/light settings are .goi
		// properties while models can also be handed over from Go.
		{Name: "Model3D", Children: false, Attrs: withCommon(
			Prop{Name: "src", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "autoRotate", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "wireframe", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "cameraYaw", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "cameraPitch", Type: TypeNumber, Dirty: DirtyPaint, Default: 20.0},
			Prop{Name: "cameraDistance", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "lightAzimuth", Type: TypeNumber, Dirty: DirtyPaint, Default: 35.0},
			Prop{Name: "lightElevation", Type: TypeNumber, Dirty: DirtyPaint, Default: 45.0},
			Prop{Name: "ambient", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.25},
			Prop{Name: "lightColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0xFFFFFFFF)},
		)},
		{Name: "Image", Children: false, Attrs: withCommon(
			Prop{Name: "src", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "fit", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"cover", "contain", "fill"}, Default: "cover"},
			Prop{Name: "crossfadeSrc", Type: TypeDuration, Dirty: DirtyPaint, Default: time.Duration(0)},
			Prop{Name: "paused", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "loop", Type: TypeBool, Dirty: DirtyPaint, Default: true},
			Prop{Name: "lazy", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "exposure", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "toneMap", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"aces", "reinhard", "filmic", "linear"}, Default: "aces"},
		)},
		{Name: "SVG", Children: false, Attrs: withCommon(
			Prop{Name: "src", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "fit", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"cover", "contain", "fill"}, Default: "contain"},
			Prop{Name: "color", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "crossfadeSrc", Type: TypeDuration, Dirty: DirtyPaint, Default: time.Duration(0)},
			Prop{Name: "paused", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "loop", Type: TypeBool, Dirty: DirtyPaint, Default: true},
			Prop{Name: "lazy", Type: TypeBool, Dirty: DirtyPaint, Default: false},
		)},
		{Name: "Text", Children: false, Attrs: withCommon(
			Prop{Name: "text", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "fontSize", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "weight", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "fontWeight", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "fontStyle", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"normal", "italic"}, Default: "normal"},
			Prop{Name: "decoration", Type: TypeString, Dirty: DirtyPaint, Default: "none"},
			Prop{Name: "decorationStyle", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"solid", "wavy", "dotted", "double", "dashed"}, Default: "solid"},
			Prop{Name: "decorationThickness", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "decorationColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "selectable", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			// link makes the text a link: it draws in primary, and a click opens
			// it. Inside a RichText it is the run's link.
			Prop{Name: "link", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "color", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "align", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end"}, Default: "start"},
			Prop{Name: "wrap", Type: TypeBool, Dirty: DirtyLayout, Default: false},
			// truncate is one line and an ellipsis; maxLines wraps up to that
			// many lines and ellipsizes the last, the way CSS line-clamp does.
			Prop{Name: "truncate", Type: TypeBool, Dirty: DirtyLayout, Default: false},
			Prop{Name: "maxLines", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "role", Type: TypeEnum, Dirty: DirtyLayout, Enum: textRoles, Default: "bodyMedium"},
		)},
		// RichText is the inline model: one paragraph whose runs may be bold,
		// italic, a link or code. The runs come from Go, so only the paragraph's
		// own style is a .goi property.
		{Name: "RichText", Children: true, Attrs: withCommon(
			Prop{Name: "text", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "fontSize", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "color", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "align", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end"}, Default: "start"},
			Prop{Name: "wrap", Type: TypeBool, Dirty: DirtyLayout, Default: false},
			Prop{Name: "role", Type: TypeEnum, Dirty: DirtyLayout, Enum: textRoles, Default: "bodyMedium"},
		)},
		// ChartSeries is one series of a chart written in the design. Like a
		// RichText run it is data, not a node: the values become the chart's
		// data when the file is built, and the element leaves the tree.
		{Name: "ChartSeries", Attrs: withCommon(
			Prop{Name: "label", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "values", Type: TypeList, Elem: TypeNumber, Dirty: DirtyLayout},
			Prop{Name: "colors", Type: TypeList, Elem: TypeColor, Dirty: DirtyPaint},
			Prop{Name: "color", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
		)},
		// SankeyLink is one flow of a SankeyChart, detached into its data on
		// build like ChartSeries.
		{Name: "SankeyLink", Attrs: withCommon(
			Prop{Name: "from", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "to", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "value", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
		)},
		// Command is one row of a CommandPalette, written in the design. Like a
		// ChartSeries it is authoring data: the palette turns it into a command
		// and the element leaves the tree. Its `run` event is its action.
		{Name: "Command", Attrs: withCommon(
			Prop{Name: "label", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "detail", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "icon", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "shortcut", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "keywords", Type: TypeString, Dirty: DirtyPaint, Default: ""},
		)},
	}
	// Media players. They are not Material components: their chrome is a control
	// bar, not a shape from the type scale, so the properties are declared here
	// beside Text and Image.
	out = append(out,
		Element{Name: "Audio", Attrs: withCommon(
			Prop{Name: "src", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "referer", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "mediaSession", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "title", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "artist", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "lazy", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "controls", Type: TypeBool, Dirty: DirtyLayout, Default: true},
			Prop{Name: "variant", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"normal", "wavy"}, Default: "normal"},
			Prop{Name: "color", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "surfaceColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "autoplay", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "loop", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "muted", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "volume", Type: TypeNumber, Dirty: DirtyPaint, Default: 1.0},
			Prop{Name: "startAt", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "buffer", Type: TypeNumber, Dirty: DirtyPaint, Default: 1.5},
			Prop{Name: "subtitles", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "audioTrack", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "subtitleFontSize", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "subtitleColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "subtitleFontWeight", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "subtitleShadow", Type: TypeShadow, Dirty: DirtyPaint, Default: "none"},
			Prop{Name: "subtitleBackground", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "controlsIconColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "controlsTextColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "controlsTrackColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
		)},
		Element{Name: "Video", Attrs: withCommon(
			Prop{Name: "src", Type: TypeString, Dirty: DirtyLayout, Default: ""},
			Prop{Name: "referer", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "lazy", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "controls", Type: TypeBool, Dirty: DirtyLayout, Default: true},
			Prop{Name: "variant", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"normal", "wavy"}, Default: "normal"},
			Prop{Name: "color", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "surfaceColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "autoplay", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "loop", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "muted", Type: TypeBool, Dirty: DirtyPaint, Default: false},
			Prop{Name: "volume", Type: TypeNumber, Dirty: DirtyPaint, Default: 1.0},
			Prop{Name: "startAt", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "buffer", Type: TypeNumber, Dirty: DirtyPaint, Default: 1.5},
			Prop{Name: "subtitles", Type: TypeString, Dirty: DirtyPaint, Default: ""},
			Prop{Name: "audioTrack", Type: TypeNumber, Dirty: DirtyPaint, Default: 0.0},
			Prop{Name: "subtitleFontSize", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "subtitleColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "subtitleFontWeight", Type: TypeNumber, Dirty: DirtyLayout, Default: 0.0},
			Prop{Name: "subtitleShadow", Type: TypeShadow, Dirty: DirtyPaint, Default: "none"},
			Prop{Name: "subtitleBackground", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "controlsIconColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "controlsTextColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "controlsTrackColor", Type: TypeColor, Dirty: DirtyPaint, Default: uint32(0)},
			Prop{Name: "fit", Type: TypeEnum, Dirty: DirtyPaint, Enum: []string{"cover", "contain", "fill"}, Default: "contain"},
			Prop{Name: "fullscreen", Type: TypeBool, Dirty: DirtyLayout, Default: false},
		)},
	)

	// Every Material 3 component, with the properties componentdef declares.
	for _, k := range componentdef.Kinds {
		var attrs []Prop
		if componentdef.Flow(k.Name) {
			// Containers that lay their children out in a row or column accept
			// the same spacing and alignment as Row and Column. A breadcrumb
			// gives the gap to its separators, so it starts wider than 0.
			spacing := 0.0
			if d, ok := componentdef.Default(k.Name, "spacing"); ok {
				spacing, _ = d.(float64)
			}
			attrs = append(
				attrs,
				Prop{Name: "spacing", Type: TypeNumber, Dirty: DirtyLayout, Default: spacing},
				// gap is the same cell as spacing; it carries the same default so
				// applying it cannot wipe the spacing a component starts with.
				Prop{Name: "gap", Type: TypeNumber, Dirty: DirtyLayout, Default: spacing},
				Prop{Name: "crossAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "stretch"}, Default: "start"},
				Prop{Name: "mainAxisAlign", Type: TypeEnum, Dirty: DirtyLayout, Enum: []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly"}, Default: "start"},
			)
		}
		for _, name := range componentdef.Props(k.Name) {
			// A flow container's layout properties are already typed above,
			// with their defaults; Props() lists them again for the node tree,
			// and a second entry would show up twice in completion.
			if componentdef.Flow(k.Name) && (name == "spacing" || name == "gap" || name == "crossAxisAlign" || name == "mainAxisAlign") {
				continue
			}
			p := Prop{Name: name}
			def, hasDef := componentdef.Default(k.Name, name)
			switch componentdef.TypeOfFor(k.Name, name) {
			case componentdef.Bool:
				p.Type, p.Dirty, p.Default = TypeBool, DirtyPaint, false
			case componentdef.Number:
				p.Type, p.Dirty, p.Default = TypeNumber, DirtyPaint, 0.0
				// A progress bar runs 0..1 by default; a chart reads a zero max
				// as "follow the data".
				if name == "max" && !componentdef.Chart(k.Name) {
					p.Default = 1.0
				}
			case componentdef.Enum:
				p.Type, p.Dirty, p.Enum = TypeEnum, DirtyLayout, componentdef.EnumValuesFor(k.Name, name)
			case componentdef.Scalar:
				p.Type, p.Dirty, p.Default = TypeScalar, DirtyLayout, ""
			case componentdef.Color:
				p.Type, p.Dirty, p.Default = TypeColor, DirtyPaint, uint32(0)
			case componentdef.List:
				p.Type, p.Dirty = TypeList, DirtyLayout
				p.Elem = listElemType(componentdef.ListElem(name))
			default:
				p.Type, p.Dirty, p.Default = TypeString, DirtyLayout, ""
			}
			if hasDef {
				p.Default = def
			}
			attrs = append(attrs, p)
		}
		// A chart's children are its series: data written in the design rather
		// than handed over from Go.
		out = append(out, Element{Name: k.Name, Children: k.Container || componentdef.Chart(k.Name) || k.Name == "SankeyChart", Attrs: withCommon(attrs...)})
	}
	// These containers scroll as soon as their content overflows. The property
	// stays writable, so a design that wants the old overflow can say
	// `scroll: false`.
	for i := range out {
		switch out[i].Name {
		case "Column", "Row", "Flex", "Carousel", "NavigationRail":
			if p := out[i].Prop("scroll"); p != nil {
				p.Default = true
			}
		}
	}
	// A carousel is a snapping strip: its items take the full height and line
	// up with the leading edge when a gesture ends. A design can still write
	// scrollSnapType: none or its own crossAxisAlign.
	for i := range out {
		switch out[i].Name {
		case "Carousel":
			if p := out[i].Prop("scrollSnapType"); p != nil {
				p.Default = "mandatory"
			}
			if p := out[i].Prop("crossAxisAlign"); p != nil {
				p.Default = "stretch"
			}
			if p := out[i].Prop("shrink"); p != nil {
				p.Default = 0.7
			}
		case "Menu":
			// An M3 menu row spans the menu; otherwise a selected short row
			// highlights only its own label width.
			if p := out[i].Prop("crossAxisAlign"); p != nil {
				p.Default = "stretch"
			}
		case "Menubar":
			// The titles fill the bar from edge to edge.
			if p := out[i].Prop("crossAxisAlign"); p != nil {
				p.Default = "stretch"
			}
		case "CarouselItem":
			if p := out[i].Prop("scrollSnapAlign"); p != nil {
				p.Default = "start"
			}
			if p := out[i].Prop("radius"); p != nil {
				p.Default = 28.0
			}
		}
	}
	// Every element is a hit area; only components have the value-carrying
	// events. The list stays in one place so the validator, the builder and the
	// language server cannot drift apart.
	for i := range out {
		out[i].Events = append(out[i].Events,
			"onClick", "onClickOutside", "onScroll", "onScrollToEnd", "onScrollToStart")
		if out[i].Name == "Audio" || out[i].Name == "Video" {
			out[i].Events = append(out[i].Events, "onPlay", "onPause", "onEnd")
			continue
		}
		switch out[i].Name {
		case "GestureDetector":
			out[i].Events = append(out[i].Events,
				"onDoubleTap", "onLongPress", "onMouseEnter", "onMouseMove", "onMouseLeave",
				"onPanStart", "onPanUpdate", "onPanEnd")
			continue
		case "Draggable":
			out[i].Events = append(out[i].Events, "onDragStart", "onDragEnd")
			continue
		case "DropTarget":
			out[i].Events = append(out[i].Events,
				"onDragEnter", "onDragLeave", "onDrop", "onDropFile")
			continue
		case "Form":
			out[i].Events = append(out[i].Events, "onSubmitForm")
			continue
		case "Dismissible":
			out[i].Events = append(out[i].Events, "onDismiss")
			continue
		case "RefreshIndicator":
			out[i].Events = append(out[i].Events, "onRefresh")
			continue
		case "DrawerWrapper":
			out[i].Events = append(out[i].Events, "onToggle", "onToggleLeading", "onToggleTrailing")
			continue
		case "Flex":
			out[i].Events = append(out[i].Events, "onMove", "onDrop", "onDropFile")
		}
		if out[i].Name == "TimePicker" || out[i].Name == "ColorPicker" {
			out[i].Events = append(out[i].Events, "onCancel", "onOK")
		}
		if out[i].Name == "Snackbar" || out[i].Name == "Banner" {
			out[i].Events = append(out[i].Events, "onAction")
		}
		if out[i].Name == "Command" {
			out[i].Events = append(out[i].Events, "run")
		}
		if _, ok := componentdef.Lookup(out[i].Name); ok {
			for _, ev := range eventDefs {
				if ev.Component {
					out[i].Events = append(out[i].Events, ev.Name)
				}
			}
		}
	}
	return out
}()

var elementIndex = func() map[string]*Element {
	m := make(map[string]*Element, len(elements))
	for i := range elements {
		m[elements[i].Name] = &elements[i]
	}
	return m
}()

// Lookup returns the element definition by name.
func Lookup(name string) (*Element, bool) {
	e, ok := elementIndex[name]
	return e, ok
}

// ElementNames returns all element names, sorted, for suggestions.
func ElementNames() []string {
	names := make([]string, 0, len(elements))
	for _, e := range elements {
		names = append(names, e.Name)
	}
	sort.Strings(names)
	return names
}

// RootNames returns the elements allowed as a file root.
func RootNames() []string { return []string{"Window"} }

// ValidID reports whether name can be an element id, which is what rename and
// the checker both accept.
func ValidID(name string) bool { return idPattern.MatchString(name) }

// NullableProp reports whether a property accepts `nil` to return to the value
// it starts at: the inherited sides and offsets, and the size properties whose
// -1 means auto. A negative number is still meaningless for a size, so -1 keeps
// working there; on an inherited side it is a real value.
func NullableProp(name string) bool {
	switch name {
	case "marginX", "marginY",
		"marginTop", "marginRight", "marginBottom", "marginLeft",
		"paddingX", "paddingY",
		"paddingTop", "paddingRight", "paddingBottom", "paddingLeft",
		"radiusTop", "radiusRight", "radiusBottom", "radiusLeft",
		"radiusTopLeft", "radiusTopRight", "radiusBottomRight", "radiusBottomLeft",
		"borderThickness", "borderXThickness", "borderYThickness",
		"borderTopThickness", "borderRightThickness", "borderBottomThickness", "borderLeftThickness",
		"left", "top", "right", "bottom",
		"width", "height", "size", "minWidth", "minHeight", "maxWidth", "maxHeight":
		return true
	}
	return false
}

// InheritedProp reports whether an unwritten property reads as nil rather than
// its sentinel. A size keeps -1 (auto) when read; a side that follows an
// aggregate has no number of its own.
func InheritedProp(name string) bool {
	switch name {
	case "marginX", "marginY",
		"marginTop", "marginRight", "marginBottom", "marginLeft",
		"paddingX", "paddingY",
		"paddingTop", "paddingRight", "paddingBottom", "paddingLeft",
		"radiusTop", "radiusRight", "radiusBottom", "radiusLeft",
		"radiusTopLeft", "radiusTopRight", "radiusBottomRight", "radiusBottomLeft",
		"borderThickness", "borderXThickness", "borderYThickness",
		"borderTopThickness", "borderRightThickness", "borderBottomThickness", "borderLeftThickness",
		"left", "top", "right", "bottom":
		return true
	}
	return false
}

// listElemType maps a componentdef list element to the schema type it checks
// against.
func listElemType(t componentdef.PropType) ValueType {
	switch t {
	case componentdef.Number:
		return TypeNumber
	case componentdef.Color:
		return TypeColor
	case componentdef.Coords:
		return TypeCoords
	}
	return TypeString
}
