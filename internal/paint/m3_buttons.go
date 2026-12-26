package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// buttonColors returns container, content, border and elevation for a variant.
func (l *List) buttonColors(c *tree.Component) (bg, fg, border uint32, elev int, bw float64) {
	col := l.Theme.Colors
	switch variant(c, "filled") {
	case "tonal":
		return col.SecondaryContainer, col.OnSecondaryContainer, 0, 0, 0
	case "elevated":
		return col.SurfaceContainerLow, col.Primary, 0, 1, 0
	case "outlined":
		return 0, col.Primary, col.Outline, 0, 1
	case "text":
		return 0, col.Primary, 0, 0, 0
	default: // filled
		return col.Primary, col.OnPrimary, 0, 0, 0
	}
}

func (l *List) paintButton(c *tree.Component, r tree.Rect, clip tree.Rect) {
	bg, fg, border, elev, bw := l.buttonColors(c)
	col := l.Theme.Colors
	radius := radiusFor(m3.ShapeFull, r)
	if themeRadius := r.H / 2; themeRadius > 0 {
		radius = themeRadius
	}
	// The design may style the box itself: a background, a border and a radius
	// replace the variant's, and color replaces the label's foreground.
	radii := componentRadii(c.Base(), radius)
	bg, gradient := componentFill(c.Base(), bg)
	if v := componentColor(c); v != 0 {
		fg = v
	}
	if c.Disabled.Get() {
		// M3 dims the label against the page, not against the container's
		// content colour: onSurface at 38% over onSurface at 12%. Dimming
		// OnPrimary instead left white at 38% on a pale container, so the label
		// nearly vanished. The 38% comes from disabledAlpha below; applying it
		// here as well would multiply into 14%.
		bg = withAlpha(col.OnSurface, m3.DisabledContainerOpacity)
		border = withAlpha(col.OnSurface, m3.DisabledContainerOpacity)
		fg = col.OnSurface
	}
	border, bw = componentBorder(c.Base(), border, bw)
	l.shadowRadii(r, radii32(radii), elev)
	l.fillShape(r, bg, gradient, radii, border, bw, clip)
	if !c.Disabled.Get() {
		l.ripple(c, r, radii[0], fg, clip)
		l.tint(c, r, radii32(radii), fg, clip)
	}

	btn, _ := c.Node().(*tree.Button)
	const (
		side = 16.0
		slot = 24.0
	)
	gap := 8.0
	if btn != nil {
		gap = maxf(btn.Gap.Get(), 0)
	}
	pe, be := c.PaddingEdges(), c.BorderEdges()
	left, right := r.X+pe.Left+be.Left, r.Right()-pe.Right-be.Right
	top, bottom := r.Y+pe.Top+be.Top, r.Bottom()-pe.Bottom-be.Bottom
	innerH := bottom - top
	if innerH < 0 {
		innerH = 0
	}
	glyph := func(size float64) float64 {
		if size <= 0 {
			return 18
		}
		return size
	}
	leadSize, trailSize := 0.0, 0.0
	if btn != nil {
		if c.Icon.Get() != "" {
			leadSize = glyph(btn.LeadingIconSize.Get())
		} else if btn.LeadingNode != nil && btn.LeadingNode.Base().Visible() {
			leadSize = math.Min(slot, r.H)
		}
		if c.Trailing.Get() != "" {
			trailSize = glyph(btn.TrailingIconSize.Get())
		} else if btn.TrailingNode != nil && btn.TrailingNode.Base().Visible() {
			trailSize = math.Min(slot, r.H)
		}
	}
	leadZone, trailZone := 0.0, 0.0
	if leadSize > 0 {
		leadZone = leadSize + gap
	}
	if trailSize > 0 {
		trailZone = trailSize + gap
	}
	// An icon-only button has no label to sit beside, so its glyph (or pair of
	// glyphs) is centred in the container instead of taking the label's start
	// offset and leaving the right side empty.
	iconOnly := btn != nil && c.Label.Get() == "" && !buttonHasContent(btn)
	if c.Icon.Get() != "" {
		color := fg
		if v := c.LeadingIconColor.Get(); v != 0 {
			color = v
		}
		cx := left + side + leadSize/2
		if l.RTL {
			cx = right - side - leadSize/2
		}
		if iconOnly {
			if trailSize > 0 {
				total := leadSize + gap + trailSize
				start := left + (right-left-total)/2
				if l.RTL {
					cx = start + trailSize + gap + leadSize/2
				} else {
					cx = start + leadSize/2
				}
			} else {
				cx = left + (right-left)/2
			}
		}
		l.leadingIconIn(c.Icon.Get(), leadSize, disabledAlpha(c, color),
			cx, top+innerH/2, clip)
	}
	if c.Trailing.Get() != "" {
		color := fg
		if v := c.TrailingIconColor.Get(); v != 0 {
			color = v
		}
		cx := right - side - trailSize/2
		if l.RTL {
			cx = left + side + trailSize/2
		}
		if iconOnly {
			if leadSize > 0 {
				total := leadSize + gap + trailSize
				start := left + (right-left-total)/2
				if l.RTL {
					cx = start + trailSize/2
				} else {
					cx = start + leadSize + gap + trailSize/2
				}
			} else {
				cx = left + (right-left)/2
			}
		}
		l.trailingIconIn(c.Trailing.Get(), trailSize, disabledAlpha(c, color),
			cx, top+innerH/2, clip)
	}

	// Default children replace the label. They are laid out by buttonChildren;
	// paint only has to keep the label out of their way.
	if btn == nil || buttonHasContent(btn) || c.Label.Get() == "" {
		return
	}
	content := tree.Rect{X: left, Y: top, W: right - left, H: innerH}
	if leadZone > 0 || trailZone > 0 {
		content = tree.Rect{
			X: left + side + leadZone,
			Y: top,
			W: right - left - 2*side - leadZone - trailZone,
			H: innerH,
		}
		if l.RTL {
			// The trailing body is on the left, so the label keeps clear of it.
			content.X = left + side + trailZone
		}
		content.W = maxf(content.W, 0)
	}
	label := btn.LabelText
	label.Text.Set(c.Label.Get())
	label.Color.Set(disabledAlpha(c, fg))
	l.paintText(label, content, clip)
}

// buttonHasContent reports whether the button's default children are present,
// which make the label property fall back to being ignored.
func buttonHasContent(b *tree.Button) bool {
	for _, k := range b.Kids() {
		if !k.Visible() {
			continue
		}
		if b.LeadingNode != nil && k == b.LeadingNode.Base() {
			continue
		}
		if b.TrailingNode != nil && k == b.TrailingNode.Base() {
			continue
		}
		return true
	}
	return false
}

func (l *List) paintIconButton(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	radius := radiusFor(m3.ShapeFull, r)
	var icon uint32
	switch variant(c, "standard") {
	case "filled":
		bg := col.Primary
		if c.Selected.Get() {
			bg = col.Primary
		}
		if c.Disabled.Get() {
			bg = withAlpha(bg, m3.DisabledContainerOpacity)
		}
		l.fillRect(r, bg, radius, 0, 0, clip)
		icon = disabledAlpha(c, col.OnPrimary)
	case "tonal":
		bg := col.SecondaryContainer
		if c.Selected.Get() {
			bg = col.SecondaryContainer
		}
		if c.Disabled.Get() {
			bg = withAlpha(bg, m3.DisabledContainerOpacity)
		}
		l.fillRect(r, bg, radius, 0, 0, clip)
		icon = disabledAlpha(c, col.OnSecondaryContainer)
	case "outlined":
		// A disabled outlined button dims its border with its glyph; leaving the
		// border solid made the control read as active next to a dimmed icon.
		l.fillRect(r, 0, radius, disabledAlpha(c, col.Outline), 1, clip)
		icon = disabledAlpha(c, col.OnSurfaceVariant)
	default:
		if c.Selected.Get() {
			l.fillRect(r, col.SecondaryContainer, radius, 0, 0, clip)
			icon = disabledAlpha(c, col.OnSecondaryContainer)
		} else {
			icon = disabledAlpha(c, col.OnSurfaceVariant)
		}
	}
	// Material puts a 24dp glyph in a 40dp button, so a design that sizes the
	// button scales the glyph with it. iconSize or iconWidth/iconHeight give the
	// glyph box explicitly; the shorter side wins, as with Icon.
	gw, gh := r.W*0.6, r.H*0.6
	if ib, ok := c.Node().(*tree.IconButton); ok {
		if v := ib.IconColor.Get(); v != 0 {
			icon = disabledAlpha(c, v)
		}
		if v := ib.IconSize.Get(); v > 0 {
			gw, gh = v, v
		}
		if v := ib.IconWidth.Get(); v > 0 {
			gw = v
		}
		if v := ib.IconHeight.Get(); v > 0 {
			gh = v
		}
	}
	l.stateLayer(c, r, radius, icon, clip)
	l.iconIn(c.Icon.Get(), minf(gw, gh), icon, r.X+r.W/2, r.Y+r.H/2, clip)
}

func (l *List) paintFAB(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	size := variant(c, "md")
	radius := m3.ShapeLarge
	elev := m3.Elevation3
	iconSize := 24.0
	switch size {
	case "sm", "small":
		radius = m3.ShapeMedium
		iconSize = 24
		elev = m3.Elevation3
	case "lg", "large":
		radius = m3.ShapeExtraLarge
		iconSize = 36
		elev = m3.Elevation3
	}
	bg := col.PrimaryContainer
	fg := col.OnPrimaryContainer
	if variantColor := variant(c, ""); variantColor == "secondary" {
		bg, fg = col.SecondaryContainer, col.OnSecondaryContainer
	} else if variantColor == "tertiary" {
		bg, fg = col.TertiaryContainer, col.OnTertiaryContainer
	}
	if c.Disabled.Get() {
		// Same rule as Button: the container and the icon both come from
		// onSurface, at 12% and 38%.
		bg = withAlpha(col.OnSurface, m3.DisabledContainerOpacity)
		fg = withAlpha(col.OnSurface, m3.DisabledOpacity)
	}
	l.shadow(r, radius, elev)
	l.fillRect(r, bg, radius, 0, 0, clip)
	l.stateLayer(c, r, radius, fg, clip)

	if c.Label.Get() != "" {
		// Extended FAB: 20dp of padding, then the icon and a 12dp gap when
		// there is one, then the label, then 20dp again. The metrics use the
		// same numbers, so the box hugs its content.
		x := r.X + 20
		if c.Icon.Get() != "" {
			l.iconIn(c.Icon.Get(), 24, fg, x+12, r.Y+r.H/2, clip)
			x += 24 + 12
		}
		l.textIn(c.Label.Get(), l.style("labelLarge"), fg,
			tree.Rect{X: x, Y: r.Y, W: r.Right() - 20 - x, H: r.H}, AlignStart, clip)
		return
	}
	l.iconIn(c.Icon.Get(), iconSize, fg, r.X+r.W/2, r.Y+r.H/2, clip)
}

func (l *List) paintFABMenu(c *tree.Component, r tree.Rect, clip tree.Rect) {
	// Only the FAB is drawn here: layout stacks the actions above it, and they
	// paint themselves. While the menu is closed the rect is the FAB.
	const fab = 56.0
	side := minf(minf(r.W, r.H), fab)
	if side <= 0 {
		return
	}
	box := tree.Rect{X: r.Right() - side, Y: r.Bottom() - side, W: side, H: side}
	col := l.Theme.Colors
	bg, fg := col.PrimaryContainer, col.OnPrimaryContainer
	switch variant(c, "") {
	case "secondary":
		bg, fg = col.SecondaryContainer, col.OnSecondaryContainer
	case "tertiary":
		bg, fg = col.TertiaryContainer, col.OnTertiaryContainer
	}
	if c.Disabled.Get() {
		bg = withAlpha(bg, m3.DisabledContainerOpacity)
		fg = withAlpha(fg, m3.DisabledOpacity)
	}
	radius := radiusFor(m3.ShapeLarge, box)
	l.shadow(box, radius, m3.Elevation3)
	l.fillRect(box, bg, radius, 0, 0, clip)
	l.iconIn(c.Icon.Get(), 24, fg, box.X+box.W/2, box.Y+box.H/2, clip)
}

func (l *List) paintButtonGroup(c *tree.Component, r tree.Rect, clip tree.Rect) {
	// Children are the buttons; the group only provides spacing and clipping.
	_ = c
	_ = r
	_ = clip
}

func (l *List) paintSplitButton(c *tree.Component, r tree.Rect, clip tree.Rect) {
	bg, fg, border, elev, bw := l.buttonColors(c)
	border, bw = componentBorder(c.Base(), border, bw)
	col := l.Theme.Colors
	if c.Disabled.Get() {
		// Dim the pair the way a Button dims: the container and outline take the
		// disabled surface, the label its 38% onSurface.
		bg = withAlpha(col.OnSurface, m3.DisabledContainerOpacity)
		border = withAlpha(col.OnSurface, m3.DisabledContainerOpacity)
		fg = disabledAlpha(c, col.OnSurface)
	}

	// Expressive keeps two segments apart with a 2dp gap. Outer ends stay full
	// and inner corners are only lightly rounded, so the pair reads as one
	// control that is split, not one pill with a line. The radii never change
	// with hover or press: only the state layer moves.
	const (
		gap   = 2.0
		menuW = 48.0
	)
	mainW, trailW := r.W-menuW-gap, menuW
	if mainW < 48 {
		mainW = (r.W - gap) / 2
		trailW = mainW
	}
	main := tree.Rect{X: r.X, Y: r.Y, W: mainW, H: r.H}
	trail := tree.Rect{X: r.X + mainW + gap, Y: r.Y, W: trailW, H: r.H}
	outer := float32(r.H / 2)
	inner := float32(4)
	segs := []struct {
		r     tree.Rect
		radii [4]float32
	}{
		{main, [4]float32{outer, inner, inner, outer}},
		{trail, [4]float32{inner, outer, outer, inner}},
	}
	for _, s := range segs {
		l.shadowRadii(s.r, s.radii, elev)
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect, Rect: rectArr(s.r),
			Radius: s.radii, Color: bg,
			BorderColor: border, BorderThickness: float32(bw),
			Clip: clipArr(clip),
		})
	}
	// Ripple starts in the segment under the pointer; the shared click state
	// tints both, since the framework exposes one button here.
	if !c.Disabled.Get() {
		hit := main
		if c.RippleX >= trail.X {
			hit = trail
		}
		l.ripple(c, hit, r.H/2, fg, clip)
		for _, s := range segs {
			l.tint(c, s.r, s.radii, fg, clip)
		}
	}

	if c.Icon.Get() != "" {
		// Icon then label, as one centred pair inside the leading segment.
		labelWidth := textWidth(l, c.Label.Get(), l.style("labelLarge")) + 8 + 18
		start := main.X + (main.W-labelWidth)/2
		l.leadingIconIn(c.Icon.Get(), 18, fg, start+9, r.Y+r.H/2, clip)
		l.textIn(c.Label.Get(), l.style("labelLarge"), fg,
			tree.Rect{X: start + 18 + 8, Y: r.Y, W: labelWidth - 26, H: r.H}, AlignStart, clip)
	} else {
		l.textIn(c.Label.Get(), l.style("labelLarge"), fg, main, AlignCenter, clip)
	}
	trailIcon := c.Trailing.Get()
	if trailIcon == "" {
		trailIcon = "arrow_drop_down"
	}
	l.trailingIconIn(trailIcon, 24, fg, trail.X+trail.W/2, r.Y+r.H/2, clip)
}

func (l *List) paintSegmentedButton(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	bg := uint32(0)
	fg := disabledAlpha(c, col.OnSurface)
	if c.Selected.Get() {
		bg = col.SecondaryContainer
		fg = disabledAlpha(c, col.OnSecondaryContainer)
	}
	// The group rounds only its outer ends: the first and last segment of the
	// contiguous SegmentedButton run in a parent. Siblings inside the run keep
	// square corners so a border between them reads as one divider.
	left, right := segmentEdges(c)
	radii := [4]float32{}
	if left {
		radii[0], radii[3] = float32(r.H/2), float32(r.H/2)
	}
	if right {
		radii[1], radii[2] = float32(r.H/2), float32(r.H/2)
	}
	border, bw := componentBorder(c.Base(), col.Outline, 1)
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect, Rect: rectArr(r),
		Radius:      radii,
		Color:       bg,
		BorderColor: border, BorderThickness: float32(bw),
		Clip: clipArr(clip),
	})
	l.ripple(c, r, 0, fg, clip)
	l.tint(c, r, radii, fg, clip)

	labelW := 0.0
	if c.Label.Get() != "" {
		labelW = textWidth(l, c.Label.Get(), l.style("labelLarge"))
	}
	iconW := 0.0
	if c.Selected.Get() {
		iconW = 26
	} else if c.Icon.Get() != "" {
		iconW = 26
	}
	start := r.X + (r.W-labelW-iconW)/2
	if iconW > 0 {
		name := c.Icon.Get()
		if c.Selected.Get() && name == "" {
			name = "check"
		}
		l.leadingIconIn(name, 18, fg, start+9, r.Y+r.H/2, clip)
	}
	if labelW > 0 {
		l.textIn(c.Label.Get(), l.style("labelLarge"), fg,
			tree.Rect{X: start + iconW, Y: r.Y, W: labelW + 4, H: r.H}, AlignStart, clip)
	}
}

// segmentEdges reports whether a segmented button starts or ends a run of
// segments in its parent, so only the run's outer ends get full radius.
func segmentEdges(c *tree.Component) (left, right bool) {
	p := c.Base().Parent()
	if p == nil {
		return true, true
	}
	kids := p.Base().Kids()
	idx := -1
	for i, k := range kids {
		if k == c.Base() {
			idx = i
			break
		}
	}
	if idx < 0 {
		return true, true
	}
	return idx == 0 || kids[idx-1].Node().Kind() != "SegmentedButton",
		idx == len(kids)-1 || kids[idx+1].Node().Kind() != "SegmentedButton"
}

func (l *List) paintChip(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	radius := radiusFor(m3.ShapeSmall, r)
	fg := col.OnSurfaceVariant
	bg := uint32(0)
	border := col.OutlineVariant
	bw := 1.0
	switch variant(c, "assist") {
	case "filter":
		if c.Selected.Get() {
			bg, fg, border, bw = col.SecondaryContainer, col.OnSecondaryContainer, 0, 0
		}
	case "input", "suggestion":
		if c.Selected.Get() {
			bg, fg, border, bw = col.SecondaryContainer, col.OnSecondaryContainer, 0, 0
		}
	}
	if c.Disabled.Get() {
		fg = withAlpha(fg, m3.DisabledOpacity)
		border = withAlpha(border, m3.DisabledContainerOpacity)
	}
	l.fillRect(r, bg, radius, border, bw, clip)
	l.stateLayer(c, r, radius, fg, clip)
	iconColor := fg
	if v := c.LeadingIconColor.Get(); v != 0 {
		iconColor = disabledAlpha(c, v)
	}
	labelColor := fg
	if v := c.LabelColor.Get(); v != 0 {
		labelColor = disabledAlpha(c, v)
	}
	trailColor := fg
	if v := c.TrailingIconColor.Get(); v != 0 {
		trailColor = disabledAlpha(c, v)
	}

	// A leading icon sits 8dp from the edge with an 8dp gap, which pushes the
	// label 18dp further in than the plain 16dp padding.
	leadSpace, trailPad := 16.0, 16.0
	lead := c.Icon.Get()
	if c.Selected.Get() && lead == "" {
		lead = "check"
	}
	if lead != "" {
		leadSpace = 8 + 18 + 8
	}
	trail := c.Trailing.Get()
	if trail != "" {
		trailPad = 8 + 18 + 8
	}
	x := r.X + leadSpace
	align := AlignStart
	if l.RTL {
		x = r.X + trailPad
		align = AlignEnd
	}
	l.textIn(c.Label.Get(), l.style("labelLarge"), labelColor,
		tree.Rect{X: x, Y: r.Y, W: r.W - leadSpace - trailPad, H: r.H}, align, clip)
	if lead != "" {
		cx := r.X + 17
		if l.RTL {
			cx = r.Right() - 17
		}
		l.leadingIconIn(lead, 18, iconColor, cx, r.Y+r.H/2, clip)
	}
	if trail != "" {
		cx := r.Right() - 17
		if l.RTL {
			cx = r.X + 17
		}
		l.trailingIconIn(trail, 18, trailColor, cx, r.Y+r.H/2, clip)
	}
}

func (l *List) paintBadge(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	if c.Label.Get() == "" {
		// Small dot.
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: Circle, Rect: rectArr(r),
			Color: col.Error, Clip: clipArr(clip),
		})
		return
	}
	l.fillRect(r, col.Error, radiusFor(m3.ShapeFull, r), 0, 0, clip)
	l.textIn(c.Label.Get(), l.style("labelSmall"), col.OnError, r, AlignCenter, clip)
}
