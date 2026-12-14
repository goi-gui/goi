package tree

// MenuGap is the space between a menu button and its panel, and between a
// press and a context menu's panel.
const MenuGap = 4.0

// MenuBarHeight is the bar every menu title sits in.
const MenuBarHeight = 40.0

// Menubar is a row of MenuButtons across the top of a page. It lays them out
// like a Row, and a title's panel belongs to the bar rather than the page: it
// floats over the content below.
type Menubar struct{ Component }

// Kind implements Node.
func (*Menubar) Kind() string              { return "Menubar" }
func (c *Menubar) namedProps() []NamedProp { return c.props("Menubar") }

// MenuButton is one title in a Menubar, or a standalone dropdown button: a
// label that opens the element in its $menu slot under its own box.
type MenuButton struct {
	Component
	// Open is the panel's state. A press flips it; a design can also write
	// `open: true` or set it from Go.
	Open Prop[bool]
	// Panel is the node built from the $menu slot, nil when the design wrote
	// none. It stays an ordinary child so paint and hit-testing reach it;
	// layout is the one place that treats it apart.
	Panel Node
	// pinnedOpen is the state the pinned flags were last built from.
	pinnedOpen bool
}

// Kind implements Node.
func (*MenuButton) Kind() string { return "MenuButton" }

func (c *MenuButton) namedProps() []NamedProp {
	return append(c.propsExcept("MenuButton", "open"),
		BoolProp(&c.NodeBase, "open", DirtyLayout, &c.Open))
}

// PinnedOpen reports the state the pinned paint flags were last built from.
func (c *MenuButton) PinnedOpen() bool { return c.pinnedOpen }

// SetPinnedOpen records the state the pinned flags were just built from.
func (c *MenuButton) SetPinnedOpen(open bool) { c.pinnedOpen = open }

// PanelNode returns the floating panel, or nil when the design wrote none.
func (c *MenuButton) PanelNode() Node { return c.Panel }

// ShiftPanel moves the panel into the window: it flips above the button when
// it would run off the bottom, then slides in from the edges.
func (c *MenuButton) ShiftPanel(anchor, panel Rect, winW, winH float64) (dx, dy float64) {
	return placePanel(anchor, panel, MenuGap, winW, winH)
}

// PinnedOpen reports the state the pinned paint flags were last built from.
func (c *MenuItem) PinnedOpen() bool { return c.pinnedOpen }

// SetPinnedOpen records the state the pinned flags were just built from.
func (c *MenuItem) SetPinnedOpen(open bool) { c.pinnedOpen = open }

// PanelNode returns the submenu panel, or nil when the design wrote none.
func (c *MenuItem) PanelNode() Node { return c.Panel }

// ShiftPanel moves the submenu into the window: it flips to the other side of
// the row when it would run off that edge, then stays inside the window.
func (c *MenuItem) ShiftPanel(anchor, panel Rect, winW, winH float64) (dx, dy float64) {
	return placeSubmenu(anchor, panel, MenuGap, winW, winH, c.RTL())
}

// placeSubmenu keeps a submenu beside its row: on the trailing side, flipping
// to the leading side when it would leave the window, and clamped vertically.
func placeSubmenu(anchor, panel Rect, gap, winW, winH float64, rtl bool) (dx, dy float64) {
	if winW <= 0 || winH <= 0 {
		return 0, 0
	}
	x, y := panel.X, panel.Y
	if rtl {
		if panel.X < 0 && anchor.Right()+gap+panel.W <= winW {
			x = anchor.Right() + gap
		}
	} else if panel.Right() > winW && anchor.X-gap-panel.W >= 0 {
		x = anchor.X - gap - panel.W
	}
	y = clampRange(y, 0, winH-panel.H)
	x = clampRange(x, 0, winW-panel.W)
	return x - panel.X, y - panel.Y
}

// ContextMenu wraps content and holds a $menu panel it opens where the pointer
// was: a right press on the desktop, a long press on a touch screen. The
// content lays out as a Column, and the menu floats over it.
type ContextMenu struct {
	Container
	// Open is the panel's state.
	Open Prop[bool]
	// Panel is the node built from the $menu slot.
	Panel Node
	// openX and openY are the press point relative to this node's own box.
	openX, openY float64
	// pinnedOpen is the state the pinned flags were last built from.
	pinnedOpen bool
}

// Kind implements Node.
func (*ContextMenu) Kind() string { return "ContextMenu" }

func (c *ContextMenu) namedProps() []NamedProp {
	return append(c.Container.namedProps(),
		BoolProp(&c.NodeBase, "open", DirtyLayout, &c.Open))
}

// OpenAt opens the menu at a point relative to the wrapper's own box.
func (c *ContextMenu) OpenAt(x, y float64) {
	if c == nil {
		return
	}
	c.openX, c.openY = x, y
	c.Open.Set(true)
}

// OpenPoint is the point the panel hangs from, relative to the wrapper.
func (c *ContextMenu) OpenPoint() (x, y float64) {
	if c == nil {
		return 0, 0
	}
	return c.openX, c.openY
}

// PinnedOpen reports the state the pinned paint flags were last built from.
func (c *ContextMenu) PinnedOpen() bool { return c.pinnedOpen }

// SetPinnedOpen records the state the pinned flags were just built from.
func (c *ContextMenu) SetPinnedOpen(open bool) { c.pinnedOpen = open }

// PanelNode returns the floating panel, or nil when the design wrote none.
func (c *ContextMenu) PanelNode() Node { return c.Panel }

// ShiftPanel moves the panel into the window: the press point is a zero-size
// anchor, so the panel flips above or left of it as it nears an edge.
func (c *ContextMenu) ShiftPanel(box, panel Rect, winW, winH float64) (dx, dy float64) {
	anchor := Rect{X: box.X + c.openX, Y: box.Y + c.openY}
	return placePanel(anchor, panel, MenuGap, winW, winH)
}
