package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func (l *List) paintCarousel(c *tree.Component, r tree.Rect, clip tree.Rect) {
	// Items are children, offset horizontally by ScrollX; the list clips.
	_ = c
	_ = r
	_ = clip
}

// paintCarouselItem draws the card the child content sits on. The label and
// scrim are an overlay, painted after the child so they stay readable.
func (l *List) paintCarouselItem(c *tree.Component, r tree.Rect, clip tree.Rect) {
	radius := c.Radius()
	l.fillRect(r, l.Theme.Colors.SurfaceContainerHigh, radius, 0, 0, clip)
}

// paintCarouselItemOverlay is paintComponentBorder's sibling for a carousel
// item: after the image and before the rounded clip, the card gets its scrim,
// press state and labels.
func (l *List) paintCarouselItemOverlay(c *tree.Component, r tree.Rect, clip tree.Rect) {
	radius := c.Radius()
	label, supporting := c.Label.Get(), c.Supporting.Get()
	if label != "" || supporting != "" {
		radii := [4]float64{radius, radius, radius, radius}
		l.fillShape(r, 0, carouselScrimGradient, radii, 0, 0, clip)
	}
	l.stateLayer(c, r, radius, l.Theme.Colors.Primary, clip)
	if label == "" && supporting == "" {
		return
	}
	const pad = 14.0
	labelColor := c.LabelColor.Get()
	if labelColor == 0 {
		labelColor = 0xFFFFFFFF
	}
	supportColor := c.SupportingColor.Get()
	if supportColor == 0 {
		supportColor = 0xFFFFFFCC
	}
	bottom := r.Bottom() - pad
	align := AlignStart
	if l.RTL {
		align = AlignEnd
	}
	if supporting != "" {
		l.textIn(supporting, l.style("bodySmall"), supportColor,
			tree.Rect{X: r.X + pad, Y: bottom - 18, W: r.W - 2*pad, H: 18}, align, clip)
		bottom -= 18
	}
	if label != "" {
		l.textIn(label, l.style("labelLarge"), labelColor,
			tree.Rect{X: r.X + pad, Y: bottom - 22, W: r.W - 2*pad, H: 22}, align, clip)
	}
}

func (l *List) paintToolbar(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	l.shadow(r, radiusFor(m3.ShapeFull, r), m3.Elevation2)
	l.fillRect(r, col.SurfaceContainer, radiusFor(m3.ShapeFull, r), 0, 0, clip)
}
