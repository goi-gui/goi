package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintNumberSteppers draws the trailing up/down column of a number field: a
// hairline, then the two chevrons. The geometry comes from the node, so the
// press that steps the value lands on the same boxes.
func (l *List) paintNumberSteppers(c *tree.Component, nf *tree.NumberField, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	ink := col.OnSurfaceVariant
	if c.Focused {
		ink = col.Primary
	}
	if c.ReadOnly.Get() {
		ink = withAlpha(ink, m3.DisabledOpacity)
	}
	ink = disabledAlpha(c, ink)
	dividerX := r.Right() - tree.NumberStepperWidth
	if l.RTL {
		dividerX = r.X
	}
	l.Ops = append(l.Ops, Op{
		Kind:  Fill,
		Shape: RoundedRect,
		Rect:  [4]float32{float32(dividerX), float32(r.Y + 8), 1, float32(r.H - 16)},
		Color: col.OutlineVariant,
		Clip:  clipArr(clip),
	})
	up, down := nf.SteppersDir(r, l.RTL)
	l.leadingIconIn("keyboard_arrow_up", 20, ink, up.X+up.W/2, up.Y+up.H/2, clip)
	l.leadingIconIn("keyboard_arrow_down", 20, ink, down.X+down.W/2, down.Y+down.H/2, clip)
}
