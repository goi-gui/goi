package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintOTPField draws one rounded cell per digit: the filled ones carry the
// code, the active one takes the primary outline and a blinking caret, and an
// error paints every outline in the error role.
func (l *List) paintOTPField(c *tree.Component, r tree.Rect, clip tree.Rect) {
	of, ok := c.Node().(*tree.OTPField)
	if !ok {
		return
	}
	col := l.Theme.Colors
	box := TextFieldBox(r, c.Supporting.Get() != "")
	errState := c.Error.Get() && !c.Disabled.Get()
	ink := disabledAlpha(c, col.OnSurface)
	fill := col.SurfaceContainerHighest
	border := col.Outline
	if errState {
		border = col.Error
	}
	if c.Disabled.Get() {
		fill = withAlpha(fill, m3.DisabledContainerOpacity)
		border = withAlpha(border, m3.DisabledContainerOpacity)
	}
	radii := [4]float64{8, 8, 8, 8}
	text := of.Text.Get()
	active := of.ActiveCell()
	cells := of.CellsDir(box, l.RTL)
	for i, cell := range cells {
		bw := 1.0
		bc := border
		if c.Focused && i == active && !c.Disabled.Get() {
			bc, bw = col.Primary, 2
		}
		l.fillShape(cell, fill, nil, radii, bc, bw, clip)
		if i < len(text) {
			l.textIn(string(rune(text[i])), l.style("titleLarge"), ink, cell, AlignCenter, clip)
		}
	}
	if c.Focused && c.CaretBlink && !c.Disabled.Get() && c.ReadOnly.Get() == false {
		if active < len(cells) && active >= len(text) {
			cell := cells[active]
			l.Ops = append(l.Ops, Op{
				Kind:  Fill,
				Shape: RoundedRect,
				Rect:  [4]float32{float32(cell.X + cell.W/2 - 1), float32(cell.Y + cell.H/2 - 12), 2, 24},
				Color: col.Primary,
				Clip:  clipArr(clip),
			})
		}
	}
	if c.Supporting.Get() != "" {
		tint := col.OnSurfaceVariant
		if errState {
			tint = col.Error
		}
		l.textIn(c.Supporting.Get(), l.style("bodySmall"), tint,
			tree.Rect{X: r.X + 16, Y: box.Bottom() + 4, W: r.W, H: 16}, AlignStart, clip)
	}
}
