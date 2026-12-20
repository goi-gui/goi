package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func (l *List) paintCard(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	radius := m3.ShapeMedium
	fg, sub := col.OnSurface, col.OnSurfaceVariant
	switch variant(c, "elevated") {
	case "filled":
		bg := col.SurfaceContainerHighest
		if c.Disabled.Get() {
			bg = withAlpha(bg, m3.DisabledContainerOpacity)
			fg = withAlpha(fg, m3.DisabledOpacity)
			sub = withAlpha(sub, m3.DisabledOpacity)
		}
		l.fillRect(r, bg, radius, 0, 0, clip)
	case "outlined":
		border := col.OutlineVariant
		if c.Disabled.Get() {
			border = withAlpha(border, m3.DisabledContainerOpacity)
			fg = withAlpha(fg, m3.DisabledOpacity)
			sub = withAlpha(sub, m3.DisabledOpacity)
		}
		l.fillRect(r, col.Surface, radius, border, 1, clip)
	default: // elevated
		if !c.Disabled.Get() {
			l.shadow(r, radius, m3.Elevation1)
		}
		bg := col.SurfaceContainerLow
		if c.Disabled.Get() {
			bg = withAlpha(bg, m3.DisabledContainerOpacity)
			fg = withAlpha(fg, m3.DisabledOpacity)
			sub = withAlpha(sub, m3.DisabledOpacity)
		}
		l.fillRect(r, bg, radius, 0, 0, clip)
	}
	if c.Label.Get() != "" {
		box := tree.Rect{X: r.X + 16, Y: r.Y + 16, W: r.W - 32, H: 24}
		l.textIn(c.Label.Get(), l.style("titleMedium"), fg, box, AlignStart, clip)
	}
	if c.Supporting.Get() != "" {
		l.textIn(c.Supporting.Get(), l.style("bodyMedium"), sub,
			tree.Rect{X: r.X + 16, Y: r.Y + 40, W: r.W - 32, H: 20}, AlignStart, clip)
	}
}

func (l *List) paintDialog(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	radius := m3.ShapeExtraLarge
	l.shadow(r, radius, m3.Elevation3)
	l.fillRect(r, col.SurfaceContainerHigh, radius, 0, 0, clip)
	if c.Icon.Get() != "" {
		l.leadingIconIn(c.Icon.Get(), 24, col.Secondary, r.X+r.W/2, r.Y+40, clip)
	}
	y := r.Y + 24.0
	if c.Icon.Get() != "" {
		y = r.Y + 64
	}
	if c.Label.Get() != "" {
		l.textIn(c.Label.Get(), l.style("headlineSmall"), col.OnSurface,
			tree.Rect{X: r.X + 24, Y: y, W: r.W - 48, H: 32}, AlignCenter, clip)
		y += 40
	}
	if c.Supporting.Get() != "" {
		l.textIn(c.Supporting.Get(), l.style("bodyMedium"), col.OnSurfaceVariant,
			tree.Rect{X: r.X + 24, Y: y, W: r.W - 48, H: 20}, AlignStart, clip)
	}
}

func (l *List) paintBottomSheet(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	// Only the top corners are rounded.
	rad := [4]float32{m3.ShapeExtraLarge, m3.ShapeExtraLarge, 0, 0}
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect, Rect: rectArr(r), Radius: rad,
		Color: col.SurfaceContainerLow, Clip: clipArr(clip),
	})
	// Drag handle.
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect,
		Rect:   [4]float32{float32(r.X + r.W/2 - 16), float32(r.Y + 22), 32, 4},
		Radius: [4]float32{2, 2, 2, 2},
		Color:  col.OnSurfaceVariant, Clip: clipArr(clip),
	})
	if c.Label.Get() != "" {
		l.textIn(c.Label.Get(), l.style("titleLarge"), col.OnSurface,
			tree.Rect{X: r.X + 24, Y: r.Y + 40, W: r.W - 48, H: 28}, AlignStart, clip)
	}
}

func (l *List) paintSideSheet(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	rad := [4]float32{0, m3.ShapeLarge, m3.ShapeLarge, 0}
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: RoundedRect, Rect: rectArr(r), Radius: rad,
		Color: col.SurfaceContainerLow, Clip: clipArr(clip),
	})
	if c.Label.Get() != "" {
		l.textIn(c.Label.Get(), l.style("titleLarge"), col.OnSurface,
			tree.Rect{X: r.X + 16, Y: r.Y + 16, W: r.W - 32, H: 28}, AlignStart, clip)
	}
}

func (l *List) paintDivider(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	if c.Variant.Get() == "vertical" {
		w := r.W
		if w <= 0 {
			w = 1
		}
		l.fillRect(tree.Rect{X: r.X + (r.W-w)/2, Y: r.Y, W: w, H: r.H},
			col.OutlineVariant, 0, 0, 0, clip)
		return
	}
	h := r.H
	if h <= 0 {
		h = 1
	}
	l.fillRect(tree.Rect{X: r.X, Y: r.Y + (r.H-h)/2, W: r.W, H: h}, col.OutlineVariant, 0, 0, 0, clip)
}

func (l *List) paintList(c *tree.Component, r tree.Rect, clip tree.Rect) {
	// List items paint themselves; the list only clips.
	_ = c
	_ = r
	_ = clip
}

func (l *List) paintListItem(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	if c.Selected.Get() {
		l.fillRect(r, col.SecondaryContainer, 0, 0, 0, clip)
	}
	l.stateLayer(c, r, 0, col.OnSurface, clip)

	leading, trailing := "", ""
	var slots *tree.ListItem
	if li, ok := c.Node().(*tree.ListItem); ok {
		slots = li
	}
	leadColor, trailColor := col.OnSurfaceVariant, col.OnSurfaceVariant
	if v := c.LeadingIconColor.Get(); v != 0 {
		leadColor = v
	}
	if v := c.TrailingIconColor.Get(); v != 0 {
		trailColor = v
	}
	labelColor, supportColor := col.OnSurface, col.OnSurfaceVariant
	if v := c.LabelColor.Get(); v != 0 {
		labelColor = v
	}
	if v := c.SupportingColor.Get(); v != 0 {
		supportColor = v
	}

	// Padding insets the content the same way it insets the layout's slots.
	pe, be := c.PaddingEdges(), c.BorderEdges()
	left, right := r.X+pe.Left+be.Left, r.Right()-pe.Right-be.Right
	top, bottom := r.Y+pe.Top+be.Top, r.Bottom()-pe.Bottom-be.Bottom
	innerW, innerH := maxf(right-left, 0), maxf(bottom-top, 0)
	midY := top + innerH/2

	// An explicit icon wins over the slot; the slot node is only laid out when
	// the icon is empty, so its space is reserved exactly when it draws.
	leadSpace, trailSpace := 0.0, 0.0
	if c.Icon.Get() != "" {
		leading = c.Icon.Get()
		cx := left + 28
		if l.RTL {
			cx = right - 28
		}
		l.leadingIconIn(leading, 24, leadColor, cx, midY, clip)
		leadSpace = 40
	} else if slots != nil && slots.LeadingNode != nil {
		leadSpace = 40
	}
	if c.Trailing.Get() != "" {
		trailing = c.Trailing.Get()
		cx := right - 28
		if l.RTL {
			cx = left + 28
		}
		l.trailingIconIn(trailing, 24, trailColor, cx, midY, clip)
		trailSpace = 40
	} else if slots != nil && slots.TrailingNode != nil {
		trailSpace = 40
	}
	x := left + 16 + leadSpace
	textW := innerW - 32 - leadSpace - trailSpace
	align := AlignStart
	if l.RTL {
		x = left + 16 + trailSpace
		align = AlignEnd
	}

	fg := disabledAlpha(c, labelColor)
	if c.Supporting.Get() != "" {
		// Two line boxes centred as one block.
		blockTop := top + (innerH-44)/2
		l.textIn(c.Label.Get(), l.style("bodyLarge"), fg,
			tree.Rect{X: x, Y: blockTop, W: textW, H: 24}, align, clip)
		l.textIn(c.Supporting.Get(), l.style("bodyMedium"), disabledAlpha(c, supportColor),
			tree.Rect{X: x, Y: blockTop + 24, W: textW, H: 20}, align, clip)
		return
	}
	l.textIn(c.Label.Get(), l.style("bodyLarge"), fg,
		tree.Rect{X: x, Y: top, W: textW, H: innerH}, align, clip)
}

func (l *List) paintMenu(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	l.shadow(r, m3.ShapeExtraSmall, m3.Elevation2)
	l.fillRect(r, col.SurfaceContainer, m3.ShapeExtraSmall, 0, 0, clip)
}

func (l *List) paintMenuItem(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	if c.Selected.Get() {
		l.fillRect(r, col.SurfaceContainerHighest, 0, 0, 0, clip)
	}
	l.stateLayer(c, r, 0, col.OnSurface, clip)
	trailing := c.Trailing.Get()
	if mi, ok := c.Node().(*tree.MenuItem); ok && mi.Panel != nil {
		trailing = "chevron_right"
	}
	lead, trail := 0.0, 0.0
	if c.Icon.Get() != "" {
		lead = 36
	}
	if trailing != "" {
		trail = 36
	}
	textW := r.W - 24 - lead - trail
	textX := r.X + 12 + lead
	align := AlignStart
	if l.RTL {
		// The leading icon moves to the right, the trailing one to the left,
		// and the label ends against the leading side.
		textX = r.X + 12 + trail
		align = AlignEnd
		if c.Icon.Get() != "" {
			l.leadingIconIn(c.Icon.Get(), 24, col.OnSurfaceVariant, r.Right()-24, r.Y+r.H/2, clip)
		}
		if trailing != "" {
			l.trailingIconIn(trailing, 24, col.OnSurfaceVariant, r.X+24, r.Y+r.H/2, clip)
		}
	} else {
		if c.Icon.Get() != "" {
			l.leadingIconIn(c.Icon.Get(), 24, col.OnSurfaceVariant, r.X+24, r.Y+r.H/2, clip)
		}
		if trailing != "" {
			l.trailingIconIn(trailing, 24, col.OnSurfaceVariant, r.Right()-24, r.Y+r.H/2, clip)
		}
	}
	l.textIn(c.Label.Get(), l.style("labelLarge"), disabledAlpha(c, col.OnSurface),
		tree.Rect{X: textX, Y: r.Y, W: textW, H: r.H}, align, clip)
}

func (l *List) paintSnackbar(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	l.shadow(r, m3.ShapeExtraSmall, m3.Elevation3)
	l.fillRect(r, col.InverseSurface, m3.ShapeExtraSmall, 0, 0, clip)
	labelX, labelW := r.X+16, r.W-32
	align := AlignStart
	if l.RTL {
		align = AlignEnd
	}
	action := c.Action.Get()
	if sn, ok := c.Node().(*tree.Snackbar); ok {
		sn.ActionRect = tree.Rect{}
	}
	if action != "" {
		style := l.style("labelLarge")
		actionW := textWidth(l, action, style) + 24
		labelW -= actionW + 8
		rect := tree.Rect{X: r.Right() - 16 - actionW, Y: r.Y, W: actionW, H: r.H}
		if l.RTL {
			rect.X = r.X + 16
			labelX += actionW + 8
		}
		if sn, ok := c.Node().(*tree.Snackbar); ok {
			sn.ActionRect = rect
		}
		l.textIn(action, style, col.InversePrimary, rect, AlignCenter, clip)
	}
	l.textIn(c.Label.Get(), l.style("bodyMedium"), col.InverseOnSurface,
		tree.Rect{X: labelX, Y: r.Y, W: labelW, H: r.H}, align, clip)
}
