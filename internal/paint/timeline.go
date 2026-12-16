package paint

import (
	"github.com/goi-gui/goi/internal/tree"
)

// timelineMarkerRadius is the solid disc or icon badge that masks the rail
// behind a TimelineItem.
func timelineMarkerRadius(n tree.Node) float64 {
	if it, ok := n.(*tree.TimelineItem); ok && it.Icon.Get() != "" {
		return 12
	}
	return 5
}

func timelineDotCenter(r tree.Rect, rtl bool) (cx, cy float64) {
	if rtl {
		cx = r.Right() - tree.TimelineRailX
	} else {
		cx = r.X + tree.TimelineRailX
	}
	cy = r.Y + tree.TimelinePad + tree.TimelineLabelLine/2
	return cx, cy
}

// paintTimeline draws the vertical rail behind its TimelineItem children.
func (l *List) paintTimeline(c *tree.Component, r tree.Rect, clip tree.Rect) {
	tl, ok := c.Node().(*tree.Timeline)
	if !ok {
		return
	}
	color := tl.LineColor.Get()
	if color == 0 {
		color = l.Theme.Colors.OutlineVariant
	}
	havePrev := false
	var prevRect tree.Rect
	prevRadius := 0.0
	for _, k := range tl.Base().Kids() {
		if _, ok := k.Node().(*tree.TimelineItem); !ok || !k.Visible() {
			continue
		}
		b := k.Bounds()
		curRect := tree.Rect{X: r.X + b.X, Y: r.Y + b.Y, W: b.W, H: b.H}
		if havePrev {
			ax, ay := timelineDotCenter(prevRect, l.RTL)
			_, by := timelineDotCenter(curRect, l.RTL)
			radius := timelineMarkerRadius(k.Node())
			// Mask the rail behind both markers instead of drawing through them.
			lo, hi := ay+prevRadius, by-radius
			if hi > lo {
				l.fillRect(tree.Rect{X: ax - 1, Y: lo, W: 2, H: hi - lo}, color, 0, 0, 0, clip)
			}
		}
		prevRect = curRect
		prevRadius = timelineMarkerRadius(k.Node())
		havePrev = true
	}
}

// paintTimelineItem draws one event: a rail marker (dot or icon) and its time,
// title and supporting text.
func (l *List) paintTimelineItem(c *tree.Component, r tree.Rect, clip tree.Rect) {
	it, ok := c.Node().(*tree.TimelineItem)
	if !ok {
		return
	}
	col := l.Theme.Colors
	accent := it.Color.Get()
	if it.Error.Get() {
		accent = col.Error
	} else if accent == 0 {
		accent = col.Primary
	}
	cx, cy := timelineDotCenter(r, l.RTL)
	if icon := it.Icon.Get(); icon != "" {
		l.fillRect(tree.Rect{X: cx - 12, Y: cy - 12, W: 24, H: 24}, withAlpha(accent, 0.16), 12, 0, 0, clip)
		l.iconIn(icon, 16, accent, cx, cy, clip)
	} else {
		l.fillRect(tree.Rect{X: cx - 5, Y: cy - 5, W: 10, H: 10}, accent, 5, 0, 0, clip)
	}

	textW := r.W - tree.TimelineTextX - 4
	x := r.X + tree.TimelineTextX
	align := AlignStart
	if l.RTL {
		x = r.X + 4
		textW = r.W - tree.TimelineTextX - 4
		align = AlignEnd
	}
	if textW < 0 {
		textW = 0
	}
	y := r.Y + tree.TimelinePad
	small := l.style("labelSmall")
	labelStyle := l.style("titleSmall")
	supportStyle := l.style("bodySmall")
	if tm := it.Time.Get(); tm != "" {
		l.textIn(l.ellipsize(tm, textW, small), small, col.OnSurfaceVariant,
			tree.Rect{X: x, Y: y, W: textW, H: tree.TimelineTimeLine}, align, clip)
		y += tree.TimelineTimeLine
	}
	labelColor := col.OnSurface
	if it.Error.Get() {
		labelColor = col.Error
	}
	if label := it.Label.Get(); label != "" {
		l.textIn(l.ellipsize(label, textW, labelStyle), labelStyle, labelColor,
			tree.Rect{X: x, Y: y, W: textW, H: tree.TimelineLabelLine}, align, clip)
		y += tree.TimelineLabelLine
	}
	if sup := it.Supporting.Get(); sup != "" {
		l.textIn(l.ellipsize(sup, textW, supportStyle), supportStyle, col.OnSurfaceVariant,
			tree.Rect{X: x, Y: y, W: textW, H: tree.TimelineSupportLine}, align, clip)
	}
}
