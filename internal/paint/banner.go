package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintBanner draws a message with a severity, an optional supporting line and
// one action at the end. The severity only tints the icon and the action; the
// surface stays the same so two banners on a page read side by side.
func (l *List) paintBanner(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	role, icon := col.Primary, "info"
	switch c.Variant.Get() {
	case "success":
		role, icon = col.Tertiary, "check_circle"
	case "warning":
		role, icon = col.Error, "warning"
	case "error":
		role, icon = col.Error, "error"
	}
	if name := c.Icon.Get(); name != "" {
		icon = name
	}
	radii := componentRadii(c.Base(), m3.ShapeMedium)
	l.fillShape(r, col.SurfaceContainerHigh, nil, radii, col.OutlineVariant, 1, clip)
	l.leadingIconIn(icon, 24, role, r.X+28, r.Y+r.H/2, clip)

	label := c.Label.Get()
	supporting := c.Supporting.Get()
	textX := r.X + 52
	textW := r.W - (textX - r.X) - 16
	action := c.Action.Get()
	actionW := 0.0
	if action != "" {
		style := l.style("labelLarge")
		actionW = textWidth(l, action, style) + 24
		textW -= actionW + 8
		rect := tree.Rect{X: r.Right() - 16 - actionW, Y: r.Y + (r.H-48)/2, W: actionW, H: 48}
		if bn, ok := c.Node().(*tree.Banner); ok {
			bn.ActionRect = rect
		}
		l.textIn(action, style, role, rect, AlignCenter, clip)
	} else if bn, ok := c.Node().(*tree.Banner); ok {
		bn.ActionRect = tree.Rect{}
	}

	labelStyle := l.style("bodyMedium")
	supportStyle := l.style("bodySmall")
	if supporting != "" {
		l.textIn(label, labelStyle, col.OnSurface,
			tree.Rect{X: textX, Y: r.Y + 12, W: textW, H: 22}, AlignStart, clip)
		l.textIn(supporting, supportStyle, col.OnSurfaceVariant,
			tree.Rect{X: textX, Y: r.Y + 34, W: textW, H: 18}, AlignStart, clip)
		return
	}
	l.textIn(label, labelStyle, col.OnSurface,
		tree.Rect{X: textX, Y: r.Y, W: textW, H: r.H}, AlignStart, clip)
}
