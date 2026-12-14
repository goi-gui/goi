package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/tree"
)

// paintInspector draws the hovered node's outline and its kind/id/size label
// above every other surface. It is a debug overlay: colors follow the active
// scheme and the label stays inside the window.
func (l *List) paintInspector() {
	if l.Theme == nil || l.InspectLabel == "" {
		return
	}
	r := l.InspectRect
	if r.W <= 0 || r.H <= 0 {
		return
	}
	clip := l.window
	if clip.W <= 0 || clip.H <= 0 {
		return
	}
	col := l.Theme.Colors
	l.fillRect(r, withAlpha(col.Primary, 0.14), 0, col.Primary, 2, clip)

	st := l.style("labelSmall")
	textW := textWidth(l, l.InspectLabel, st)
	boxW := textW + 12
	boxH := st.Size + 8
	if boxW > clip.W-8 {
		boxW = clip.W - 8
	}
	x := math.Max(4, math.Min(r.X, clip.W-boxW-4))
	y := r.Y - boxH - 4
	if y < 4 {
		y = r.Y + 4
	}
	if y+boxH > clip.H-4 {
		y = math.Max(4, clip.H-boxH-4)
	}
	box := tree.Rect{X: x, Y: y, W: boxW, H: boxH}
	l.fillRect(box, withAlpha(col.SurfaceContainerHighest, 0.96), 4, col.Primary, 1, clip)
	l.textIn(l.InspectLabel, st, col.OnSurface, box, AlignCenter, clip)
}
