// Package ui is the public API of the goi declarative GUI framework.
//
// A .goi file describes the window; Go code finds elements by id and attaches
// behaviour:
//
//	win.Bind(func(w *ui.Window) error {
//		label := w.MustByID[*ui.Text]("label")
//		w.MustByID[*ui.Button]("inc").OnClick(func(ui.ClickEvent) {
//			label.Text.Set(strconv.Itoa(n))
//		})
//		return nil
//	})
//
// All widgets and events are re-exported from the internal tree, whose types
// are the actual storage: setting label.Text marks the tree dirty and schedules
// a frame.
package ui

import (
	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// Component is the shared Material 3 component state (label, icon, variant,
// checked, value and the events).
type Component = tree.Component

// Prop is a typed property cell. Set is a no-op when the value is unchanged.
type Prop[T comparable] = tree.Prop[T]

// Event is a typed event with On/Emit.
type Event[E any] = tree.Event[E]

// NodeBase is the state shared by every node: id, parent, children, bounds and
// dirty flags.
type NodeBase = tree.NodeBase

// Node is any element in the tree.
type Node = tree.Node

// Rect is a layout rectangle in logical pixels.
type Rect = tree.Rect

// ScrollAlign is where a scroll shortcut lands a child in the viewport.
type ScrollAlign = tree.ScrollAlign

// Scroll alignments.
const (
	ScrollStart  = tree.ScrollStart
	ScrollCenter = tree.ScrollCenter
	ScrollEnd    = tree.ScrollEnd
)

// Shadow is one shadow layer, the same value `shadow:` writes: an offset, an
// optional blur and spread, a colour and whether it paints inside the shape.
type Shadow = tree.ShadowLayer

// Theme is a complete Material 3 colour scheme. Start from M3LightTheme or
// M3DarkTheme and change the roles you want, or build one from a single seed
// colour with NewThemeFromSeed, then register it with Window.DefineTheme.
type Theme = m3.Theme

// Colors is the set of Material 3 colour roles, as 0xRRGGBBAA.
type Colors = m3.Colors

// M3LightTheme returns the baseline Material 3 light scheme. Copy it before
// editing, so the built-in one stays intact.
func M3LightTheme() *Theme { return m3.Light() }

// M3DarkTheme returns the baseline Material 3 dark scheme.
func M3DarkTheme() *Theme { return m3.Dark() }

// OSLightTheme builds the light scheme from the desktop accent colour. Without
// a readable accent it returns M3LightTheme.
func OSLightTheme() *Theme { return osThemeNow(false) }

// OSDarkTheme builds the dark scheme from the desktop accent colour. Without a
// readable accent it returns M3DarkTheme.
func OSDarkTheme() *Theme { return osThemeNow(true) }

// NewThemeFromSeed builds a complete light or dark scheme from one seed colour,
// so an app can theme itself from a brand colour without naming every role. The
// result is named `lightFromSeed` or `darkFromSeed`; register it with
// Window.DefineTheme and select it from the design:
//
//	light := ui.NewThemeFromSeed(0x6750A4FF, false)
//	dark := ui.NewThemeFromSeed(0x6750A4FF, true)
//	win.DefineTheme(light)
//	win.DefineTheme(dark)
//
//	Window { theme: darkFromSeed }
//
// The colour is 0xRRGGBBAA, the same form a role uses. A six-digit colour goes
// through Opaque. The seed sets the hue; every role's tone follows Material 3.
func NewThemeFromSeed(color uint32, isDark bool) *Theme {
	return m3.FromSeed(color, isDark)
}

// NewThemeFromSeedContrast is NewThemeFromSeed with a contrast level: 0 is the
// Material 3 baseline, 1 is the high-contrast variant that pushes text,
// outlines and filled roles further from the surface. Values are clamped to
// 0..1. Define the result under the same name to switch a design to it; the
// scheme's colours crossfade like any other theme change.
//
//	win.DefineTheme(ui.NewThemeFromSeedContrast(ui.Opaque(0x006B5F), false, 1))
func NewThemeFromSeedContrast(color uint32, isDark bool, contrast float64) *Theme {
	return m3.FromSeedContrast(color, isDark, contrast)
}

// Opaque reads a colour written as 0xRRGGBB as 0xRRGGBBAA, with full alpha:
//
//	light := ui.NewThemeFromSeed(ui.Opaque(0x014896), false)
//	label.Color.Set(ui.Opaque(0x014896))
//
// A value that already carries an alpha byte is returned unchanged, and 0 stays
// transparent. The widening is explicit because a six-digit literal and an
// 0x00RRGGBBAA value are the same number at run time.
func Opaque(color uint32) uint32 { return csscolor.Opaque(color) }

// Mode is a light or dark scheme: the mood a design shows, which
// `Theme.Dark` on the resolved scheme decides.
type Mode = tree.Mode

// Mode values. ModeUnknown is only what SystemMode reports when the desktop
// does not say; a window always resolves to light or dark.
const (
	ModeLight   = tree.ModeLight
	ModeDark    = tree.ModeDark
	ModeUnknown = tree.ModeUnknown
)

// DirtyKind says what a change affects.
type DirtyKind = tree.DirtyKind

// Dirty kinds.
const (
	DirtyPaint  = tree.DirtyPaint
	DirtyLayout = tree.DirtyLayout
)

// Widget types.
type (
	// WindowNode is the root node of a tree; ui.Window is the handle you get in
	// Bind and is not itself a node.
	WindowNode = tree.Window
	// Layout primitives.
	Column     = tree.Column
	Flex       = tree.Flex
	Row        = tree.Row
	TitleBar   = tree.TitleBar
	Stack      = tree.Stack
	Positioned = tree.Positioned
	Hero       = tree.Hero
	Wrap       = tree.Wrap
	Grid       = tree.Grid
	SplitView  = tree.SplitView
	Accordion  = tree.Accordion
	Router     = tree.Router
	Route      = tree.Route
	TreeView   = tree.TreeView
	TreeItem   = tree.TreeItem
	Rectangle  = tree.Rectangle
	Canvas     = tree.Canvas
	Shader     = tree.Shader
	Model3D    = tree.Model3D
	CameraView = tree.CameraView
	Painter    = tree.CanvasPainter
	QRCode     = tree.QRCode
	Barcode    = tree.Barcode
	DrawPath   = tree.DrawPath
	Image      = tree.Image
	SVG        = tree.SVG
	Text       = tree.Text
	RichText   = tree.RichText
	Span       = tree.Span

	// Material 3 components.
	Button           = tree.Button
	IconButton       = tree.IconButton
	FAB              = tree.FAB
	FABMenu          = tree.FABMenu
	ButtonGroup      = tree.ButtonGroup
	SplitButton      = tree.SplitButton
	SegmentedButton  = tree.SegmentedButton
	Select           = tree.Select
	Chip             = tree.Chip
	Kbd              = tree.Kbd
	Badge            = tree.Badge
	Checkbox         = tree.Checkbox
	RadioButton      = tree.RadioButton
	Switch           = tree.Switch
	Slider           = tree.Slider
	Mermaid          = tree.Mermaid
	TextField        = tree.TextField
	NumberField      = tree.NumberField
	OTPField         = tree.OTPField
	SearchBar        = tree.SearchBar
	Tooltip          = tree.Tooltip
	Card             = tree.Card
	Dialog           = tree.Dialog
	BottomSheet      = tree.BottomSheet
	SideSheet        = tree.SideSheet
	Divider          = tree.Divider
	List             = tree.List
	ListItem         = tree.ListItem
	Table            = tree.Table
	TreeTable        = tree.TreeTable
	TableColumn      = tree.TableColumn
	TableRow         = tree.TableRow
	TableCell        = tree.TableCell
	Menu             = tree.Menu
	MenuItem         = tree.MenuItem
	Menubar          = tree.Menubar
	MenuButton       = tree.MenuButton
	CommandPalette   = tree.CommandPalette
	Command          = tree.Command
	Dismissible      = tree.Dismissible
	DrawerWrapper    = tree.DrawerWrapper
	Form             = tree.Form
	RefreshIndicator = tree.RefreshIndicator
	ContextMenu      = tree.ContextMenu
	Popover          = tree.Popover
	Snackbar         = tree.Snackbar
	Banner           = tree.Banner
	Rating           = tree.Rating
	Pagination       = tree.Pagination
	TransferList     = tree.TransferList
	Stepper          = tree.Stepper
	Step             = tree.Step
	Timeline         = tree.Timeline
	TimelineItem     = tree.TimelineItem
	TopAppBar        = tree.TopAppBar
	NavigationBar    = tree.NavigationBar
	NavigationRail   = tree.NavigationRail
	NavigationDrawer = tree.NavigationDrawer
	NavigationItem   = tree.NavigationItem
	Breadcrumb       = tree.Breadcrumb
	Tabs             = tree.Tabs
	Tab              = tree.Tab
	LinearProgress   = tree.LinearProgress
	CircularProgress = tree.CircularProgress
	LoadingIndicator = tree.LoadingIndicator
	Icon             = tree.Icon
	Skeleton         = tree.Skeleton
	DatePicker       = tree.DatePicker
	DateRangePicker  = tree.DateRangePicker
	TimePicker       = tree.TimePicker
	ColorPicker      = tree.ColorPicker
	TextArea         = tree.TextArea
	RichTextEditor   = tree.RichTextEditor
	Audio            = tree.Audio
	Video            = tree.Video
	Media            = tree.Media
	LineChart        = tree.LineChart
	AreaChart        = tree.AreaChart
	BarChart         = tree.BarChart
	PieChart         = tree.PieChart
	ScatterChart     = tree.ScatterChart
	RadarChart       = tree.RadarChart
	GaugeChart       = tree.GaugeChart
	CandlestickChart = tree.CandlestickChart
	HeatmapChart     = tree.HeatmapChart
	FunnelChart      = tree.FunnelChart
	TreemapChart     = tree.TreemapChart
	SankeyChart      = tree.SankeyChart
	SankeyLink       = tree.SankeyLink
	SankeyLinkData   = tree.SankeyLinkData
	ChartData        = tree.ChartData
	Series           = tree.Series
	ChartSeries      = tree.ChartSeries
	ClipRRect        = tree.ClipRRect
	Code             = tree.Code
	Terminal         = tree.Terminal
	WebView          = tree.WebView
	TerminalSize     = tree.TerminalSize
	TerminalExit     = tree.TerminalExit
	TerminalCell     = tree.TerminalCell
	TerminalView     = tree.TerminalView
	Markdown         = tree.Markdown
	Map              = tree.Map
	Geom             = tree.Geom
	Point            = tree.Point
	Path             = tree.Path
	MapTile          = tree.MapTile
	Coord            = tree.Coord
	Carousel         = tree.Carousel
	CarouselItem     = tree.CarouselItem
	Toolbar          = tree.Toolbar
	AspectRatio      = tree.AspectRatio
	GestureDetector  = tree.GestureDetector
	Draggable        = tree.Draggable
	DropTarget       = tree.DropTarget
	DragEvent        = tree.DragEvent
	DropFileEvent    = tree.DropFileEvent
	ReorderEvent     = tree.ReorderEvent
	PanEvent         = tree.PanEvent
	MouseEvent       = tree.MouseEvent
)

// Event types.
type (
	ClickEvent     = tree.ClickEvent
	SortOrder      = tree.SortOrder
	CellEditEvent  = tree.CellEditEvent
	KeyEvent       = tree.KeyEvent
	CodeHoverEvent = tree.CodeHoverEvent
	Mods           = tree.Mods
	FocusEvent     = tree.FocusEvent
	ScrollEvent    = tree.ScrollEvent
)

// Keys.
const (
	KeyNone      = tree.KeyNone
	KeyBackspace = tree.KeyBackspace
	KeyDelete    = tree.KeyDelete
	KeyLeft      = tree.KeyLeft
	KeyRight     = tree.KeyRight
	KeyHome      = tree.KeyHome
	KeyEnd       = tree.KeyEnd
	KeyEnter     = tree.KeyEnter
	KeyTab       = tree.KeyTab
	KeySpace     = tree.KeySpace
	KeyEscape    = tree.KeyEscape
	KeyUp        = tree.KeyUp
	KeyDown      = tree.KeyDown
)
