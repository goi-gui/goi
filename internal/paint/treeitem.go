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

	if ti.HasChildren() {
		arrow := "chevron_right"
		if c.Expanded.Get() {
			arrow = "expand_more"
		}
		l.leadingIconIn(arrow, 24, iconColor, r.X+20, r.Y+header.H/2, clip)
	}
	x := r.X + 48
	if c.Icon.Get() != "" {
		l.leadingIconIn(c.Icon.Get(), 24, iconColor, r.X+60, r.Y+header.H/2, clip)
		x = r.X + 88
	} else if ti.LeadingNode != nil {
		x = r.X + 88
	}
	textW := header.Right() - x - 16
	if c.Trailing.Get() != "" {
		l.trailingIconIn(c.Trailing.Get(), 24, iconColor, header.Right()-28, header.Y+header.H/2, clip)
		textW -= 40
	} else if ti.TrailingNode != nil {
		textW -= 40
	}
	l.textIn(c.Label.Get(), l.style("bodyLarge"), labelColor,
		tree.Rect{X: x, Y: header.Y, W: textW, H: header.H}, AlignStart, clip)
}
