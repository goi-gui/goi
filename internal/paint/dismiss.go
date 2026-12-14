package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/tree"
)

// paintDismissible draws the surface a swiped child uncovers. It follows the
// offset, so the delete glyph sits at the edge the child is leaving.
func (l *List) paintDismissible(d *tree.Dismissible, r tree.Rect, clip tree.Rect) {
	if d == nil || (d.OffsetX == 0 && d.OffsetY == 0) {
		return
	}
	col := l.Theme.Colors
	l.fillRect(r, col.ErrorContainer, 0, 0, 0, clip)
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	if math.Abs(d.OffsetX) >= math.Abs(d.OffsetY) {
		if d.OffsetX < 0 {
			cx = r.Right() - 32
		} else {
			cx = r.X + 32
		}
	} else if d.OffsetY < 0 {
		cy = r.Bottom() - 32
	} else {
		cy = r.Y + 32
	}
	l.iconIn("delete", 24, col.OnErrorContainer, cx, cy, clip)
}

// paintRefreshIndicator draws the pull-to-refresh spinner above the child. A
// drag fills the ring as it approaches the threshold; a refresh spins it while
// the app does the work.
func (l *List) paintRefreshIndicator(ri *tree.RefreshIndicator, r tree.Rect, clip tree.Rect) {
	if ri == nil {
		return
	}
	refreshing := ri.Refreshing.Get()
	if !refreshing && ri.Pull <= 0 {
		return
	}
	progress := 0.0
	if refreshing {
		progress = 1
	} else {
		progress = math.Min(ri.Pull/tree.RefreshThreshold, 1)
	}
	if progress <= 0 {
		return
	}
	col := l.Theme.Colors
	radius := tree.RefreshSpinnerRadius
	cx := r.X + r.W/2
	cy := r.Y + 18 + progress*18
	circle := tree.Rect{X: cx - radius, Y: cy - radius, W: radius * 2, H: radius * 2}
	// A small surface keeps the ring readable over any scroll content.
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Circle, Rect: rectArr(circle),
		Color: col.SurfaceContainerHigh, Clip: clipArr(clip),
	})
	start := -math.Pi / 2
	if refreshing {
		if !l.ReducedMotion {
			l.Animating = true
			start = l.Clock.Seconds() * tree.RefreshSpinSpeed
		}
	}
	end := start + progress*2*math.Pi
	if refreshing {
		end = start + 1.6*math.Pi
	}
	l.progressArc(cx, cy, radius-4, 3, start, end, col.Primary, clip)
}
