package paint

import (
	"github.com/goi-gui/goi/internal/tree"
)

// paintAccordion draws the header: its surface, the leading icon, the title and
// optional supporting line, and the expanding arrow at the end. The body is the
// component's children and paints after it.
func (l *List) paintAccordion(c *tree.Component, r tree.Rect, clip tree.Rect) {
	acc, ok := c.Node().(*tree.Accordion)
	if !ok {
		return
	}
	col := l.Theme.Colors
	header := tree.Rect{X: r.X, Y: r.Y, W: r.W, H: acc.HeaderHeight()}
	l.fillRect(header, col.SurfaceContainerLow, 0, 0, 0, clip)
	l.fillRect(tree.Rect{
		X: header.X,
		Y: header.Bottom() - 1,
		W: header.W,
		H: 1,
	}, col.OutlineVariant, 0, 0, 0, clip)
	l.stateLayer(c, header, 0, col.OnSurface, clip)

	leadSpace, trailSpace := 16.0, 48.0
	if name := c.Icon.Get(); name != "" {
		cx := header.X + 28
		if l.RTL {
			cx = header.Right() - 28
		}
		l.leadingIconIn(name, 24, disabledAlpha(c, col.OnSurfaceVariant),
			cx, header.Y+header.H/2, clip)
		leadSpace = 56
	}
	x := header.X + leadSpace
	textW := header.W - leadSpace - trailSpace
	align := AlignStart
	if l.RTL {
		x = header.X + trailSpace
		align = AlignEnd
	}
	label := c.Label.Get()
	supporting := c.Supporting.Get()
	if supporting != "" {
		l.textIn(label, l.style("bodyLarge"), disabledAlpha(c, col.OnSurface),
			tree.Rect{X: x, Y: header.Y + 12, W: textW, H: 24}, align, clip)
		l.textIn(supporting, l.style("bodySmall"), disabledAlpha(c, col.OnSurfaceVariant),
			tree.Rect{X: x, Y: header.Y + 38, W: textW, H: 18}, align, clip)
	} else {
		l.textIn(label, l.style("bodyLarge"), disabledAlpha(c, col.OnSurface),
			tree.Rect{X: x, Y: header.Y, W: textW, H: header.H}, align, clip)
	}
	trailing := c.Trailing.Get()
	if trailing == "" {
		trailing = "expand_more"
		if acc.Expanded.Get() {
			trailing = "expand_less"
		}
	}
	cx := header.Right() - 28
	if l.RTL {
		cx = header.X + 28
	}
	l.trailingIconIn(trailing, 24, disabledAlpha(c, col.OnSurfaceVariant),
		cx, header.Y+header.H/2, clip)
}
