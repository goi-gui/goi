package paint

import (
	"github.com/goi-gui/goi/internal/tree"
)

// paintTreeItem draws one tree row's header: the expanding arrow when it has
// nested rows, the leading icon or $leading body, the label, and the trailing
// icon or $trailing body. Nested rows are children and paint after it.
func (l *List) paintTreeItem(c *tree.Component, r tree.Rect, clip tree.Rect) {
	ti, ok := c.Node().(*tree.TreeItem)
	if !ok {
		return
	}
	col := l.Theme.Colors
	header := tree.Rect{X: r.X, Y: r.Y, W: r.W, H: tree.TreeItemHeader}
	if c.Selected.Get() {
		l.fillRect(header, col.SecondaryContainer, 0, 0, 0, clip)
	}
	l.stateLayer(c, header, 0, col.OnSurface, clip)

	iconColor, labelColor := col.OnSurfaceVariant, col.OnSurface
	if c.Selected.Get() {
		iconColor, labelColor = col.OnSecondaryContainer, col.OnSecondaryContainer
	}
	iconColor = disabledAlpha(c, iconColor)
	labelColor = disabledAlpha(c, labelColor)

	leadSpace, trailSpace := 48.0, 16.0
	if ti.HasChildren() {
		arrow := "chevron_right"
		if c.Expanded.Get() {
			arrow = "expand_more"
		}
		cx := r.X + 20
		if l.RTL {
			cx = r.Right() - 20
		}
		l.leadingIconIn(arrow, 24, iconColor, cx, r.Y+header.H/2, clip)
	}
	if c.Icon.Get() != "" {
		cx := r.X + 60
		if l.RTL {
			cx = r.Right() - 60
		}
		l.leadingIconIn(c.Icon.Get(), 24, iconColor, cx, r.Y+header.H/2, clip)
		leadSpace = 88
	} else if ti.LeadingNode != nil {
		leadSpace = 88
	}
	if c.Trailing.Get() != "" {
		cx := header.Right() - 28
		if l.RTL {
			cx = header.X + 28
		}
		l.trailingIconIn(c.Trailing.Get(), 24, iconColor, cx, header.Y+header.H/2, clip)
		trailSpace = 40
	} else if ti.TrailingNode != nil {
		trailSpace = 40
	}
	x := r.X + leadSpace
	align := AlignStart
	if l.RTL {
		x = r.X + trailSpace
		align = AlignEnd
	}
	l.textIn(c.Label.Get(), l.style("bodyLarge"), labelColor,
		tree.Rect{X: x, Y: header.Y, W: header.W - leadSpace - trailSpace, H: header.H}, align, clip)
}
