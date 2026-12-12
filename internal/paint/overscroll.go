package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/tree"
)

// overscrollBand is how deep the edge glow reaches, in dp, and overscrollFull
// is the pull at which it reaches full strength.
const (
	overscrollBand = 36.0
	overscrollFull = 56.0
)

// paintOverscroll draws the glow a finger leaves at a scrollable's edge when it
// pulls past the end, the way a phone answers a scroll it cannot follow. It
// fades with the pull and disappears as the decay brings the pull to zero.
func (l *List) paintOverscroll(b *tree.NodeBase, frame tree.Rect, clip tree.Rect) {
	amount, axis := b.Overscroll()
	if amount == 0 || axis == tree.AxisNone {
		return
	}
	strength := math.Min(math.Abs(amount)/overscrollFull, 1)
	col := withAlpha(l.Theme.Colors.Primary, 0.32*strength)
	switch axis {
	case tree.AxisY:
		band := minf(overscrollBand, frame.H/2)
		if amount > 0 {
			l.gradient(tree.Rect{X: frame.X, Y: frame.Y, W: frame.W, H: band}, col, gradDown, b.Radius(), clip)
			return
		}
		l.gradient(tree.Rect{X: frame.X, Y: frame.Bottom() - band, W: frame.W, H: band}, col, gradUp, b.Radius(), clip)
	case tree.AxisX:
		band := minf(overscrollBand, frame.W/2)
		if amount > 0 {
			l.gradient(tree.Rect{X: frame.X, Y: frame.Y, W: band, H: frame.H}, col, gradRight, b.Radius(), clip)
			return
		}
		l.gradient(tree.Rect{X: frame.Right() - band, Y: frame.Y, W: band, H: frame.H}, col, gradLeft, b.Radius(), clip)
	}
}
