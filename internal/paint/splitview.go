package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintSplitView draws the divider between the panes and the grip in its
// middle. The panes themselves are children and paint normally.
func (l *List) paintSplitView(sv *tree.SplitView, r tree.Rect, clip tree.Rect) {
	_, divider, _ := sv.Panes(r)
	if divider.W <= 0 || divider.H <= 0 {
		return
	}
	col := l.Theme.Colors
	l.fillRect(divider, col.SurfaceContainerHighest, 0, 0, 0, clip)
	var grip tree.Rect
	if sv.Orientation.Get() == "vertical" {
		grip = tree.Rect{
			X: divider.X + divider.W/2 - 16,
			Y: divider.Y + divider.H/2 - 2,
			W: 32,
			H: 4,
		}
	} else {
		grip = tree.Rect{
			X: divider.X + divider.W/2 - 2,
			Y: divider.Y + divider.H/2 - 16,
			W: 4,
			H: 32,
		}
	}
	l.fillRect(grip, withAlpha(col.OnSurfaceVariant, 0.6), 2, 0, 0, clip)
	l.shadow(grip, m3.ShapeExtraSmall, 0)
}
