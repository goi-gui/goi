package paint

import (
	"time"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func (l *List) paintTopAppBar(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	l.fillRect(r, col.Surface, 0, 0, 0, clip)
	// No leading icon means no navigation affordance: a wide window shows the
	// rail instead, so the bar drops the hamburger and starts the title at the
	// M3 edge inset rather than leaving a gap where the icon was.
	textX := r.X + 16
	textW := r.W - 16 - 64
	align := AlignStart
	if l.RTL {
		textX = r.X + 64
		textW = r.W - 64 - 16
		align = AlignEnd
	}
	if name := c.Icon.Get(); name != "" {
		cx := r.X + 28
		if l.RTL {
			cx = r.Right() - 28
			textX = r.X + 64
			textW = r.W - 64 - 56
		} else {
			textX = r.X + 56
			textW = r.W - 56 - 64
		}
		l.leadingIconIn(name, 24, col.OnSurface, cx, r.Y+r.H/2, clip)
	}
	l.textIn(c.Label.Get(), l.style("titleLarge"), col.OnSurface,
		tree.Rect{X: textX, Y: r.Y, W: textW, H: r.H}, align, clip)
	if c.Trailing.Get() != "" {
		cx := r.Right() - 28
		if l.RTL {
			cx = r.X + 28
		}
		l.trailingIconIn(c.Trailing.Get(), 24, col.OnSurface, cx, r.Y+r.H/2, clip)
	}
}

// The bar paints the container; each destination draws its own indicator, so
// an item nested inside a Column still shows its state.
func (l *List) paintNavigationBar(c *tree.Component, r tree.Rect, clip tree.Rect) {
	l.fillRect(r, l.Theme.Colors.SurfaceContainer, 0, 0, 0, clip)
	l.paintNavIndicator(c, "NavigationBar", clip)
}

func (l *List) paintNavigationRail(c *tree.Component, r tree.Rect, clip tree.Rect) {
	// No edge line of its own: a rail on Surface was invisible against a
	// Surface page, so it sits on SurfaceContainer, and a design that wants a
	// divider asks for one with borderRightThickness or a Divider.
	l.fillRect(r, l.Theme.Colors.SurfaceContainer, 0, 0, 0, clip)
	l.paintNavIndicator(c, "NavigationRail", clip)
}

func (l *List) paintNavigationDrawer(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	// A drawer is a sheet: rounded on the right, elevated above the page.
	rad := float32(m3.ShapeLarge)
	radii := [4]float32{0, rad, rad, 0}
	l.shadowRadii(r, radii, m3.Elevation1)
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect, Rect: rectArr(r), Radius: radii,
		Color: col.SurfaceContainerLow, Clip: clipArr(clip),
	})
	view := intersect(clip, c.Base().ScrollClip(r))
	_, sy := c.Base().ScrollShift()
	if c.Label.Get() != "" {
		titleAlign := AlignStart
		if l.RTL {
			titleAlign = AlignEnd
		}
		// The headline belongs to the moving content: it scrolls away with
		// the items instead of staying pinned over them.
		l.textIn(c.Label.Get(), l.style("titleSmall"), col.OnSurfaceVariant,
			tree.Rect{X: r.X + 28, Y: r.Y + 16 + sy, W: r.W - 56, H: 20}, titleAlign, view)
	}
	l.paintNavIndicator(c, "NavigationDrawer", view)
}

// enclosingNav is the nearest navigation container above a node, so an item
// wrapped in a Column for layout still knows how its parent arranges it. The
// component is returned with the kind because a bar's variant decides how its
// items are arranged.
func enclosingNav(b *tree.NodeBase) (string, *tree.Component) {
	for p := b.Parent(); p != nil; p = p.Base().Parent() {
		switch p.Kind() {
		case "NavigationBar", "NavigationRail", "NavigationDrawer":
			return p.Kind(), m3Of(p.Base())
		}
	}
	return "", nil
}

func (l *List) paintNavigationItem(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	nav, navComp := enclosingNav(c.Base())
	selected := c.Selected.Get()
	animating := navComp != nil && navComp.NavActive
	ni, _ := c.Node().(*tree.NavigationItem)
	// A medium bar puts the icon and the label side by side in one pill; the
	// compact one stacks them under the icon.
	medium := nav == "NavigationBar" && navComp != nil && variant(navComp, "compact") == "medium"

	container := col.SecondaryContainer
	if ni != nil {
		if v := ni.SelectedContainerColor.Get(); v != 0 {
			container = v
		}
	}

	// The indicator belongs to the item, so it follows the item wherever the
	// design puts it, and the container only paints its own surface.
	if selected && !medium && !animating {
		switch nav {
		case "NavigationDrawer":
			l.fillRect(r, container, 28, 0, 0, clip)
		case "NavigationRail":
			cx := r.X + r.W/2
			l.fillRect(tree.Rect{X: cx - 28, Y: r.Y + 4, W: 56, H: 32}, container, 16, 0, 0, clip)
		default:
			cx := r.X + r.W/2
			l.fillRect(tree.Rect{X: cx - 32, Y: r.Y + 12, W: 64, H: 32}, container, 16, 0, 0, clip)
		}
	}

	fg := col.OnSurfaceVariant
	if selected {
		fg = col.OnSecondaryContainer
	}
	icon, label := fg, fg
	if v := c.LeadingIconColor.Get(); v != 0 {
		icon = v
	}
	if ni != nil {
		if v := ni.IconColor.Get(); v != 0 {
			icon = v
		}
		if selected {
			if v := ni.SelectedIconColor.Get(); v != 0 {
				icon = v
			}
		}
	}
	if v := c.LabelColor.Get(); v != 0 {
		label = v
	}
	if ni != nil && selected {
		if v := ni.SelectedLabelColor.Get(); v != 0 {
			label = v
		}
	}

	// A selected destination shows the filled glyph: the state is the signal, so
	// the icon follows it even when the design left the filled properties off.
	filled := selected || l.filledIcons || l.filledLeading

	if medium {
		// Icon, an 8dp gap and the label, all inside a 32dp pill with 16dp of
		// padding at each end, centred in the destination's share of the bar.
		st := l.style("labelMedium")
		textW := textWidth(l, c.Label.Get(), st)
		content := textW
		if c.Icon.Get() != "" {
			content += 24 + 8
		}
		pillW := content + 32
		pillX := r.X + (r.W-pillW)/2
		cy := r.Y + r.H/2
		if selected && !animating {
			l.fillRect(tree.Rect{X: pillX, Y: cy - 16, W: pillW, H: 32}, container, 16, 0, 0, clip)
		}
		x := pillX + 16
		if l.RTL {
			x = pillX + 16
		}
		if name := c.Icon.Get(); name != "" {
			cx := x + 12
			if l.RTL {
				cx = pillX + pillW - 16 - 12
			}
			l.iconInFilled(name, 24, disabledAlpha(c, icon), cx, cy, clip, filled)
			x += 24 + 8
		}
		labelBox := tree.Rect{X: x, Y: r.Y, W: pillX + pillW - 16 - x, H: r.H}
		labelAlign := AlignStart
		if l.RTL {
			labelBox.X = pillX + 16
			labelBox.W = pillW - 32
			if c.Icon.Get() != "" {
				labelBox.W -= 32
			}
			labelAlign = AlignEnd
		}
		l.textIn(c.Label.Get(), st, disabledAlpha(c, label), labelBox, labelAlign, clip)
		return
	}

	if nav == "NavigationDrawer" {
		cx, x, align := r.X+24, r.X+52, AlignStart
		if l.RTL {
			cx, x, align = r.Right()-24, r.X+8, AlignEnd
		}
		l.iconInFilled(c.Icon.Get(), 24, disabledAlpha(c, icon), cx, r.Y+r.H/2, clip, filled)
		l.textIn(c.Label.Get(), l.style("labelMedium"), disabledAlpha(c, label),
			tree.Rect{X: x, Y: r.Y, W: r.W - 60, H: r.H}, align, clip)
		return
	}
	// Icon sits in the 32dp indicator; the label follows underneath. The
	// indicator is at 12dp in a bar and 4dp in a rail.
	iconY, labelY := r.Y+28, r.Y+48
	if nav == "NavigationRail" {
		iconY, labelY = r.Y+20, r.Y+40
	}
	l.iconInFilled(c.Icon.Get(), 24, disabledAlpha(c, icon), r.X+r.W/2, iconY, clip, filled)
	l.textIn(c.Label.Get(), l.style("labelMedium"), disabledAlpha(c, label),
		tree.Rect{X: r.X, Y: labelY, W: r.W, H: 16}, AlignCenter, clip)
}

const navIndicatorDuration = 250 * time.Millisecond

// paintNavIndicator draws the moving band behind a navigation destination.
// Items skip their own indicator while NavActive is set, so there is only one
// band on screen; at the end the target item draws it again.
func (l *List) paintNavIndicator(c *tree.Component, nav string, clip tree.Rect) {
	if !c.NavActive || c.NavFrom == nil || c.NavTo == nil {
		return
	}
	if l.ReducedMotion {
		c.NavActive = false
		return
	}
	mode := c.Animation.Get()
	if mode == "" {
		mode = "slide"
	}
	if mode == "none" {
		c.NavActive = false
		return
	}
	if !c.NavPosed {
		// Start on the first painted frame. A click after an idle wake can move
		// the frame clock by the idle time before the first paint, which would
		// otherwise skip most of the transition.
		c.NavStart = l.Clock
		c.NavPosed = true
	}
	t := navProgress(l.Clock, c.NavStart)
	if t >= 1 {
		c.NavActive = false
		return
	}
	l.Animating = true
	from := l.navIndicatorRect(c, nav, c.NavFrom)
	to := l.navIndicatorRect(c, nav, c.NavTo)
	radius := navIndicatorRadius(nav)
	if mode == "fade" {
		// A crossfade has to spend time at the middle. The slide's ease-out
		// would already be at ~88% by the half-way frame and read as a cut.
		l.fillRect(from, withAlpha(l.navIndicatorColor(c.NavFrom), 1-t), radius, 0, 0, clip)
		l.fillRect(to, withAlpha(l.navIndicatorColor(c.NavTo), t), radius, 0, 0, clip)
		return
	}
	l.fillRect(lerpRect(from, to, navEase(t)), l.navIndicatorColor(c.NavTo), radius, 0, 0, clip)
}

// navProgress is linear time through the indicator transition. Fade uses it
// directly; slide shapes it with navEase.
func navProgress(clock, start time.Duration) float64 {
	if clock <= start {
		return 0
	}
	t := float64(clock-start) / float64(navIndicatorDuration)
	if t > 1 {
		t = 1
	}
	return t
}

func navEase(t float64) float64 { return 1 - (1-t)*(1-t)*(1-t) }

func lerpRect(a, b tree.Rect, t float64) tree.Rect {
	return tree.Rect{
		X: a.X + (b.X-a.X)*t,
		Y: a.Y + (b.Y-a.Y)*t,
		W: a.W + (b.W-a.W)*t,
		H: a.H + (b.H-a.H)*t,
	}
}

func navIndicatorRadius(nav string) float64 {
	if nav == "NavigationDrawer" {
		return 28
	}
	return 16
}

func (l *List) navIndicatorColor(n tree.Node) uint32 {
	if ni, ok := n.(*tree.NavigationItem); ok {
		if v := ni.SelectedContainerColor.Get(); v != 0 {
			return v
		}
	}
	return l.Theme.Colors.SecondaryContainer
}

func (l *List) navIndicatorRect(c *tree.Component, nav string, n tree.Node) tree.Rect {
	r := windowRect(n.Base())
	switch nav {
	case "NavigationDrawer":
		return r
	case "NavigationRail":
		cx := r.X + r.W/2
		return tree.Rect{X: cx - 28, Y: r.Y + 4, W: 56, H: 32}
	default:
		cx := r.X + r.W/2
		if variant(c, "compact") == "medium" {
			item, _ := n.(*tree.NavigationItem)
			st := l.style("labelMedium")
			textW := textWidth(l, item.Label.Get(), st)
			content := textW
			if item.Icon.Get() != "" {
				content += 24 + 8
			}
			pillW := content + 32
			return tree.Rect{X: r.X + (r.W-pillW)/2, Y: r.Y + r.H/2 - 16, W: pillW, H: 32}
		}
		return tree.Rect{X: cx - 32, Y: r.Y + 12, W: 64, H: 32}
	}
}

// windowRect is a node's laid-out box in window coordinates, including the
// scroll of every ancestor.
func windowRect(b *tree.NodeBase) tree.Rect {
	r := b.Bounds()
	child := b
	for p := b.Parent(); p != nil; p = p.Base().Parent() {
		pb := p.Base()
		r.X += pb.Bounds().X
		r.Y += pb.Bounds().Y
		sx, sy := pb.ScrollShift()
		r.X += sx
		r.Y += sy
		if d, ok := p.(*tree.Dismissible); ok {
			r.X += d.OffsetX
			r.Y += d.OffsetY
		}
		if dw, ok := p.(*tree.DrawerWrapper); ok {
			if side := dw.SideOf(child); side != "" {
				r.X += dw.PanelOffset(side)
			} else if dw.IsPush() {
				r.X += dw.ContentOffset()
			}
		}
		child = pb
	}
	return r
}

// paintBreadcrumb draws the separator in each gap. The crumbs are the children
// and paint themselves, so a crumb can be a Text, a link or anything else.
func (l *List) paintBreadcrumb(c *tree.Component, r tree.Rect, clip tree.Rect) {
	bc, ok := c.Node().(*tree.Breadcrumb)
	if !ok || bc.Separator.Get() == "" {
		return
	}
	size := bc.SeparatorSize.Get()
	if size <= 0 {
		size = 18
	}
	col := l.Theme.Colors.OnSurfaceVariant
	if v := bc.SeparatorColor.Get(); v != 0 {
		col = v
	}
	sx, sy := scrollShift(c.Base())
	var prev tree.Rect
	have := false
	for _, k := range c.Base().Kids() {
		if !k.Visible() {
			continue
		}
		b := k.Bounds()
		if have {
			cx := r.X + sx + (prev.X+prev.W+b.X)/2
			cy := r.Y + sy + (prev.Y+prev.H/2+b.Y+b.H/2)/2
			l.iconIn(bc.Separator.Get(), size, col, cx, cy, clip)
		}
		prev, have = b, true
	}
}

// m3Of returns the component state behind a node, or nil for a layout node.
func m3Of(b *tree.NodeBase) *tree.Component {
	if c, ok := b.Node().(interface{ M3() *tree.Component }); ok {
		return c.M3()
	}
	return nil
}

func (l *List) paintTabs(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	primary := variant(c, "secondary") == "primary"
	l.fillRect(r, col.Surface, 0, 0, 0, clip)
	// Divider under the row.
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect,
		Rect:  [4]float32{float32(r.X), float32(r.Bottom() - 1), float32(r.W), 1},
		Color: col.SurfaceVariant, Clip: clipArr(clip),
	})
	kids := c.Base().Kids()
	// A design marks the active tab with `selected: true`; code that only set
	// the container's SelectedIndex still gets the underline on that tab.
	anySelected := false
	for _, k := range kids {
		if kc := m3Of(k); kc != nil && kc.Selected.Get() {
			anySelected = true
			break
		}
	}
	for i, k := range kids {
		kc := m3Of(k)
		active := false
		if kc != nil {
			active = kc.Selected.Get()
		}
		if !anySelected {
			active = i == c.SelectedIndex
		}
		if !active {
			continue
		}
		kb := k.Bounds()
		indicator := tree.Rect{X: r.X + kb.X + 8, Y: r.Bottom() - 3, W: kb.W - 16, H: 3}
		radius := [4]float32{3, 3, 0, 0}
		if primary {
			// A primary tab's indicator hugs the content instead of the cell.
			w := 24.0
			if kc != nil {
				w = maxf(textWidth(l, kc.Label.Get(), l.style("titleSmall")), 24)
			}
			w = minf(w, kb.W-16)
			indicator = tree.Rect{X: r.X + kb.X + (kb.W-w)/2, Y: r.Bottom() - 3, W: w, H: 3}
			radius = [4]float32{3, 3, 3, 3}
		}
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect, Rect: rectArr(indicator),
			Radius: radius, Color: col.Primary, Clip: clipArr(clip),
		})
	}
}

func (l *List) paintTab(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	fg := col.OnSurfaceVariant
	if c.Selected.Get() {
		fg = col.Primary
	}
	fg = disabledAlpha(c, fg)
	l.stateLayer(c, r, 0, fg, clip)
	box := tree.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	if c.Icon.Get() != "" {
		l.leadingIconIn(c.Icon.Get(), 24, fg, r.X+r.W/2, r.Y+r.H/2-10, clip)
		l.textIn(c.Label.Get(), l.style("titleSmall"), fg,
			tree.Rect{X: r.X, Y: r.Y + 20, W: r.W, H: r.H - 20}, AlignCenter, clip)
		return
	}
	l.textIn(c.Label.Get(), l.style("titleSmall"), fg, box, AlignCenter, clip)
}
