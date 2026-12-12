package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintSelectionMenu draws the copy/paste/select-all bar a long press opened,
// floating above the field. It is framework chrome rather than the design's, so
// it takes the scheme's surface roles and its own shape.
func (l *List) paintSelectionMenu(c *tree.Component, r tree.Rect, clip tree.Rect) {
	if !c.ShowSelMenu {
		return
	}
	if _, _, ok := c.Selection(); !ok {
		return
	}
	col := l.Theme.Colors
	bar, buttons := tree.SelectionMenuRects(r)
	l.fillRect(bar, col.SurfaceContainerHigh, m3.ShapeSmall, col.OutlineVariant, 1, clip)
	names := [3]string{"content_copy", "content_paste", "select_all"}
	for i, b := range buttons {
		l.iconIn(names[i], 20, col.OnSurface, b.X+b.W/2, b.Y+b.H/2, clip)
	}
}
