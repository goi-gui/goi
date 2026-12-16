package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintRating draws one star per point, filled up to the score. A disabled row
// keeps its shape and loses its colour, like every other disabled control.
func (l *List) paintRating(c *tree.Component, r tree.Rect, clip tree.Rect) {
	rt, ok := c.Node().(*tree.Rating)
	if !ok {
		return
	}
	col := l.Theme.Colors
	value := rt.RatingValue()
	disabled := c.Disabled.Get()
	n := rt.StarCount()
	for i := 0; i < n; i++ {
		x := r.X + float64(i)*(tree.RatingStar+tree.RatingGap)
		if l.RTL {
			x = r.Right() - float64(i+1)*tree.RatingStar - float64(i)*tree.RatingGap
		}
		name, filled := "star_border", false
		color := col.OnSurfaceVariant
		if i < value {
			name, filled, color = "star", true, col.Primary
		}
		if disabled {
			color = withAlpha(color, m3.DisabledOpacity)
		}
		l.iconInFilled(name, tree.RatingStar, color,
			x+tree.RatingStar/2, r.Y+tree.RatingStar/2, clip, filled)
	}
}
