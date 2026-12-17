package paint

import "github.com/goi-gui/goi/internal/tree"

// paintDrawerScrim dims the content beside an open or opening drawer. Its
// strength follows the drawer's progress so a drag fades it with the finger,
// while a side switch keeps it steady between the two slides. It covers only
// the part of the wrapper the drawer does not already hide, so a full-screen
// alpha blend does not overdraw behind an opaque panel every frame.
func (l *List) paintDrawerScrim(dw *tree.DrawerWrapper, r tree.Rect, clip tree.Rect) {
	if dw == nil {
		return
	}
	p := dw.ScrimProgress()
	if p <= 0 {
		return
	}
	side := dw.ActiveSide()
	if side == "" {
		return
	}
	pb := dw.PanelBase(side)
	if pb == nil {
		return
	}
	visible := dw.Progress
	if visible < 0 {
		visible = 0
	} else if visible > 1 {
		visible = 1
	}
	visible *= pb.Bounds().W
	if visible > r.W {
		visible = r.W
	}
	area := r
	if dw.PanelOnLeft(side) {
		area.X += visible
		area.W -= visible
	} else {
		area.W -= visible
	}
	if area.W <= 0 || area.H <= 0 {
		return
	}
	scrim := uint32(0x00000052)
	if l.Theme != nil {
		scrim = withAlpha(l.Theme.Colors.Scrim, 0.32*p)
	} else {
		scrim = uint32(float64(scrim&0xFF)*p+0.5) | scrim&0xFFFFFF00
	}
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Scrim, Rect: rectArr(area), Color: scrim, Clip: clipArr(clip),
	})
}
