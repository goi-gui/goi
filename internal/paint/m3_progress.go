package paint

import (
	"math"
	"time"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/tree"
)

func (l *List) paintLinearProgress(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	wavy := variant(c, "normal") == "wavy"
	// thickness sizes the stroke; a box shorter than the stroke wins, so the
	// bar never draws outside the space layout gave it.
	trackH := strokeOr(c.Thickness.Get(), 4)
	if wavy {
		trackH = waveStroke(c.Thickness.Get(), r.H)
	}
	if r.H > 0 && r.H < trackH {
		trackH = r.H
	}
	tr := tree.Rect{X: r.X, Y: r.Y + (r.H-trackH)/2, W: r.W, H: trackH}
	lo, hi := c.Min.Get(), c.Max.Get()
	frac := 0.0
	if hi > lo {
		frac = (c.Value.Get() - lo) / (hi - lo)
	}
	frac = clamp01(frac)
	w := tr.W * frac
	if wavy {
		l.paintWavyBar(tr, frac, trackH, clip)
	} else if w > 0 {
		l.fillRect(tree.Rect{X: tr.X, Y: tr.Y, W: w, H: tr.H}, col.Primary, trackH/2, 0, 0, clip)
	}
	// The track is the part that is left, not a full line under the progress:
	// the two never touch, and the space between them is a gap the width of the
	// stroke.
	start := tr.X + w
	if w > 0 {
		start += gapFor(trackH)
	}
	// The track runs to the end of the bar; the design asks for no stop
	// indicator dot at the far end.
	if rem := tr.Right() - start; rem > 0 {
		l.fillRect(tree.Rect{X: start, Y: tr.Y, W: rem, H: tr.H}, col.SecondaryContainer, trackH/2, 0, 0, clip)
	}
}

// gapFor is the space between the active part and the track: a stroke's width,
// never less than 3dp, which is what keeps the two ends from touching.
func gapFor(stroke float64) float64 { return math.Max(3, stroke) }

// waveStroke is a wave's stroke width: the property's thickness, or the
// component's own 6dp, scaled down when the box is shorter than the ribbon.
func waveStroke(thickness, boxH float64) float64 {
	stroke := strokeOr(thickness, 6)
	// The ribbon is the stroke plus a quarter of it above and below.
	if boxH > 0 && boxH < stroke*1.75 {
		stroke = boxH / 1.75
	}
	return stroke
}

// wavePhase is how far a wave has travelled: one wavelength every 1.6s, which
// reads as a slow flow rather than a twitch.
func (l *List) wavePhase() float64 {
	if l.ReducedMotion {
		return 0
	}
	return l.Clock.Seconds() / 1.6 * 2 * math.Pi
}

// paintWavyBar draws the active part as a ribbon: a sine along the track,
// sampled and joined with the rounded segments the charts use, so the wave has
// the same anti-aliased join as a chart line. The phase rides the list's clock,
// so the wave travels and the caller keeps drawing frames.
func (l *List) paintWavyBar(tr tree.Rect, frac, stroke float64, clip tree.Rect) {
	col := l.Theme.Colors
	if frac <= 0 {
		return
	}
	l.Animating = !l.ReducedMotion
	w := tr.W * frac
	if w < 2 {
		return
	}
	amplitude := stroke * 0.375
	wavelength := stroke * 4.25
	phase := l.wavePhase()
	cx, cy := tr.X, tr.Y+tr.H/2
	mid := cy
	point := func(x float64) chart.Point {
		return chart.Point{X: cx + x, Y: mid + amplitude*math.Sin(x/wavelength*2*math.Pi-phase)}
	}
	if w <= stroke {
		l.chartDot(point(w/2), stroke/2, col.Primary, clip)
		return
	}
	step := math.Max(0.75, 2.0/l.deviceScale())
	var prev chart.Point
	for x := 0.0; ; x += step {
		p := point(x)
		if x > 0 {
			l.chartSegment(prev, p, col.Primary, stroke, clip)
		}
		prev = p
		if x >= w {
			break
		}
	}
	l.chartDot(point(0), stroke/2, col.Primary, clip)
	l.chartDot(point(w), stroke/2, col.Primary, clip)
}

func (l *List) paintCircularProgress(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	size := minf(r.W, r.H)
	lo, hi := c.Min.Get(), c.Max.Get()
	frac := 0.0
	if hi > lo {
		frac = (c.Value.Get() - lo) / (hi - lo)
	}
	frac = clamp01(frac)
	if variant(c, "normal") == "wavy" {
		l.paintWavyRing(r, frac, c.Thickness.Get(), clip)
		return
	}
	thickness := strokeOr(c.Thickness.Get(), 4)
	if thickness > size {
		thickness = size
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	mid := size/2 - thickness/2
	end := frac * 2 * math.Pi
	l.progressArc(cx, cy, mid, thickness, 0, end, col.Primary, clip)
	// The track is what is left of the ring, with a gap at each end of the
	// filled part, so the two never touch and nothing runs under the arc. The
	// angle has to carry the two round caps as well as the gap: each band ends
	// half a stroke past the angle it is cut at.
	gap := (thickness + gapFor(thickness)) / mid
	switch {
	case end <= 0:
		l.progressArc(cx, cy, mid, thickness, 0, 2*math.Pi, col.SecondaryContainer, clip)
	case 2*math.Pi-gap > end+gap:
		l.progressArc(cx, cy, mid, thickness, end+gap, 2*math.Pi-gap, col.SecondaryContainer, clip)
	}
}

// progressArc draws one band of a ring: the arc itself and, unless it closes the
// circle, a round cap at each end. The sweep is a straight cut in the shader, so
// the caps are what make an end read as soft rather than square. mid is the
// centreline radius.
func (l *List) progressArc(cx, cy, mid, thickness, start, end float64, color uint32, clip tree.Rect) {
	if end-start <= 0.001 {
		return
	}
	outer := mid + thickness/2
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Arc,
		Rect:       rectArr(tree.Rect{X: cx - outer, Y: cy - outer, W: outer * 2, H: outer * 2}),
		Color:      color,
		Thickness:  float32(thickness),
		StartAngle: float32(start),
		EndAngle:   float32(end),
		Clip:       clipArr(clip),
	})
	if end-start >= 2*math.Pi-0.01 {
		return
	}
	for _, a := range []float64{start, end} {
		l.chartDot(chart.Point{X: cx + mid*math.Sin(a), Y: cy - mid*math.Cos(a)}, thickness/2, color, clip)
	}
}

// paintWavyRing draws the active part of a circular progress as a ribbon: the
// arc's radius pulses as it goes round, sampled into rounded segments the way
// the charts draw a curve. The track is the plain ring that is left, with the
// same gap the bar leaves, so the wave never sits on top of it.
func (l *List) paintWavyRing(r tree.Rect, frac, thickness float64, clip tree.Rect) {
	col := l.Theme.Colors
	size := minf(r.W, r.H)
	if size <= 0 || frac <= 0 {
		return
	}
	l.Animating = !l.ReducedMotion
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	const waves = 7.0
	stroke := strokeOr(thickness, 5)
	// The ring carries its wave inward, so the box caps the stroke.
	if limit := size / 2.5; stroke > limit {
		stroke = limit
	}
	amplitude := stroke * 0.34
	rr := size/2 - stroke/2 - amplitude
	if rr <= 0 {
		return
	}
	end := frac * 2 * math.Pi
	phase := l.wavePhase()
	point := func(t float64) chart.Point {
		rad := rr + amplitude*math.Sin(t*waves-phase)
		return chart.Point{X: cx + rad*math.Sin(t), Y: cy - rad*math.Cos(t)}
	}
	// A step of about two device pixels of arc keeps the ribbon smooth whatever
	// the ring's size and the panel's ratio.
	step := math.Max(2*math.Pi/240, (2.0/l.deviceScale())/rr)
	var prev chart.Point
	for t := 0.0; ; t += step {
		p := point(t)
		if t > 0 {
			l.chartSegment(prev, p, col.Primary, stroke, clip)
		}
		prev = p
		if t >= end {
			break
		}
	}
	l.chartDot(point(0), stroke/2, col.Primary, clip)
	l.chartDot(point(end), stroke/2, col.Primary, clip)
	// The track: a plain 4dp ring for the rest of the circle, a gap away from
	// each end of the ribbon. The angle carries the ribbon's cap and the
	// track's own.
	const trackW = 4.0
	gap := (stroke/2 + trackW/2 + gapFor(trackW)) / rr
	if 2*math.Pi-gap > end+gap {
		l.progressArc(cx, cy, rr, trackW, end+gap, 2*math.Pi-gap, col.SecondaryContainer, clip)
	}
}

// paintIcon draws a standalone glyph: it fills the shorter side of its box and
// is centred, so a square `size` gives the M3 icon and a wider box pads it. With
// no colour named it takes the M3 icon role.
func (l *List) paintIcon(c *tree.Component, r tree.Rect, clip tree.Rect) {
	ic, ok := c.Node().(*tree.Icon)
	if !ok || r.W <= 0 || r.H <= 0 {
		return
	}
	col := l.Theme.Colors.OnSurfaceVariant
	if v := ic.Color.Get(); v != 0 {
		col = v
	}
	l.iconIn(c.Icon.Get(), minf(r.W, r.H), col, r.X+r.W/2, r.Y+r.H/2, clip)
}

// paintLoadingIndicator draws the M3 loading shape: a rounded star whose lobe
// count morphs while it turns. The shape is a signed distance in the renderer,
// so it stays sharp at any size and needs no bitmap; the list only says where
// the morph and the turn are, and keeps drawing frames while it plays.
func (l *List) paintLoadingIndicator(c *tree.Component, r tree.Rect, clip tree.Rect) {
	if minf(r.W, r.H) <= 0 {
		return
	}
	col := l.Theme.Colors.Primary
	if li, ok := c.Node().(*tree.LoadingIndicator); ok {
		if v := li.Color.Get(); v != 0 {
			col = v
		}
	}
	l.Animating = !l.ReducedMotion
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Loading, Rect: rectArr(r),
		Color: col,
		// The turn rides the list's clock, like a wave's phase.
		StartAngle: float32(l.loadingTurn()),
		Depth:      float32(l.loadingDepth()),
		Square:     float32(l.loadingSquare()),
		Squash:     float32(l.loadingSquash()),
		Clip:       clipArr(clip),
	})
}

// paintSkeleton draws the placeholder: a rounded block in the base colour with
// either a highlight band sweeping across it or the whole block breathing, which
// is what tells a reader the content is on its way rather than missing.
func (l *List) paintSkeleton(c *tree.Component, r tree.Rect, clip tree.Rect) {
	sk, ok := c.Node().(*tree.Skeleton)
	if !ok || r.W <= 0 || r.H <= 0 {
		return
	}
	base := sk.Color.Get()
	if base == 0 {
		base = l.Theme.Colors.SurfaceContainerHighest
	}
	rad := l.shapeRadius(c.Base(), r)
	radii := componentRadii(c.Base(), rad)
	if l.ReducedMotion {
		l.fillShape(r, base, nil, radii, 0, 0, clip)
		return
	}
	if sk.Animated.Get() && variant(c, "shimmer") == "pulse" {
		// Pulse breathes the whole block instead of sweeping a band across it:
		// it settles towards the surface behind it and comes back, so a card
		// reads as one surface rather than as a moving stripe.
		l.Animating = true
		phase := 0.5 - 0.5*math.Cos(float64(l.Clock)/float64(skeletonPeriod)*2*math.Pi)
		l.fillShape(r, withAlpha(base, 1-0.55*phase), nil, radii, 0, 0, clip)
		return
	}
	l.fillShape(r, base, nil, radii, 0, 0, clip)
	if !sk.Animated.Get() {
		return
	}
	l.Animating = true
	hi := sk.Highlight.Get()
	if hi == 0 {
		hi = l.shimmerHighlight(base)
	}
	l.paintShimmerBand(r, hi, float32(rad), clip)
}

// shimmerHighlight is the band colour a skeleton uses when the design named
// none: the block lifted towards white. No role is lighter than the surface in
// both schemes, so this reads in light and dark; a light block has less room to
// lift and takes the larger step.
func (l *List) shimmerHighlight(base uint32) uint32 {
	lift := 0.45
	if !l.Theme.Dark {
		lift = 0.8
	}
	return blend(base, 0xFFFFFFFF, lift)
}

// paintShimmerBand draws the moving highlight of a loading placeholder. The
// band is a third of the block, swept from just off one edge to just off the
// other, so the highlight enters and leaves instead of popping. It keeps the
// frame loop awake while the content is on its way.
func (l *List) paintShimmerBand(r tree.Rect, hi uint32, rad float32, clip tree.Rect) {
	l.Animating = true
	band := math.Max(48, r.W/3)
	span := r.W + band
	phase := math.Mod(float64(l.Clock)/float64(skeletonPeriod), 1)
	g := &tree.Gradient{Kind: tree.LinearKind, Angle: 90, Stops: []tree.GradientStop{
		{At: 0, Color: withAlpha(hi, 0)},
		{At: 0.5, Color: withAlpha(hi, 0.75)},
		{At: 1, Color: withAlpha(hi, 0)},
	}}
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: CSSGradient, Gradient: g,
		Rect:       rectArr(tree.Rect{X: r.X - band + span*phase, Y: r.Y, W: band, H: r.H}),
		Color:      hi,
		Clip:       clipArr(intersect(clip, r)),
		ClipRadius: rad,
		ClipBox:    rectArr(r),
	})
}

// skeletonPeriod is one sweep of the highlight. 1.4s reads as loading without
// pulling the eye away from the rest of the page.
const skeletonPeriod = 1400 * time.Millisecond

// loadingMorphDur is one breath of the loading shape, in seconds. 4.55s is the
// timing the M3 indicator morphs on.
const loadingMorphDur = 4.55

// loadingSquare is how far the shape has moved from its twelve-lobed star to
// the four-lobed rounded square: a cosine breath, so the two shapes trade places
// once a cycle without a jump at the seam.
func (l *List) loadingSquare() float64 {
	if l.ReducedMotion {
		return 0
	}
	s := l.Clock.Seconds() / loadingMorphDur * 2 * math.Pi
	return 0.5 - 0.5*math.Cos(s)
}

// loadingSquash narrows the shape only while it is the square: a cubic keeps
// the star untouched and turns the square into the M3 indicator's pill.
func (l *List) loadingSquash() float64 {
	s := l.loadingSquare()
	return 0.34 * s * s * s
}

// loadingDepth is how deep the lobes are at this moment. The M3 indicator's
// depth runs about twice as fast as its shape morph, which is what makes a
// turning shape read as breathing rather than as a slow pulse.
func (l *List) loadingDepth() float64 {
	if l.ReducedMotion {
		return 0.7
	}
	s := l.Clock.Seconds() / (loadingMorphDur / 2) * 2 * math.Pi
	return 0.85 - 0.15*math.Cos(s)
}

// loadingTurn is the shape's rotation: 900 degrees every six seconds, which is
// the speed the M3 indicator turns at.
func (l *List) loadingTurn() float64 {
	if l.ReducedMotion {
		return 0
	}
	return l.Clock.Seconds() * (900.0 / 6.0) * math.Pi / 180
}
