package paint

import (
	"github.com/goi-gui/goi/internal/tree"
)

// paintMenuBar draws the bar the titles sit on: a surface with a hairline along
// the bottom, so the bar reads as a band even on a same-coloured page.
func (l *List) paintMenuBar(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	l.fillRect(r, col.SurfaceContainer, 0, 0, 0, clip)
	l.Ops = append(l.Ops, Op{
		Kind:  Fill,
		Shape: RoundedRect,
		Rect:  [4]float32{float32(r.X), float32(r.Bottom() - 1), float32(r.W), 1},
		Color: col.OutlineVariant,
		Clip:  clipArr(clip),
	})
}

// paintMenuButton draws one menubar title: a state layer, a tonal fill while
// its panel is open, and the label in the middle of the 40dp band.
func (l *List) paintMenuButton(c *tree.Component, r tree.Rect, clip tree.Rect) {
	mb, ok := c.Node().(*tree.MenuButton)
	if !ok {
		return
	}
	col := l.Theme.Colors
	open := mb.Open.Get()
	if open {
		l.fillRect(r, col.SecondaryContainer, 0, 0, 0, clip)
	}
	l.stateLayer(c, r, 0, col.OnSurface, clip)
	color := col.OnSurface
	if open {
		color = col.OnSecondaryContainer
	}
	color = disabledAlpha(c, color)
	l.textIn(c.Label.Get(), l.style("labelLarge"), color, r, AlignCenter, clip)
}
