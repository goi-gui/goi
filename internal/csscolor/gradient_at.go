package csscolor

import "math"

// At returns the colour the gradient paints at a point inside a box of w by h,
// following the shader's own geometry. It is what the system bar icons read from
// a gradient, which cannot be sampled on the GPU before the frame is drawn.
func (g *Gradient) At(x, y, w, h float64) uint32 {
	if g == nil || len(g.Stops) == 0 {
		return 0
	}
	for _, st := range g.Stops {
		if st.At < 0 {
			g.Resolve(w, h)
			break
		}
	}
	var t float64
	if g.Kind == Radial {
		radius := math.Max(math.Hypot(w, h)/2, 0.001)
		t = math.Hypot((x-w/2)/radius, (y-h/2)/radius)
	} else {
		a := g.Angle * math.Pi / 180
		dirX, dirY := math.Sin(a), -math.Cos(a)
		length := math.Max(math.Abs(w*math.Sin(a))+math.Abs(h*math.Cos(a)), 0.001)
		t = ((x-w/2)*dirX+(y-h/2)*dirY)/length + 0.5
	}
	stops := g.Stops
	if t <= stops[0].At {
		return stops[0].Color
	}
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].At {
			span := math.Max(stops[i].At-stops[i-1].At, 0.0001)
			f := math.Min(math.Max((t-stops[i-1].At)/span, 0), 1)
			return mixColor(stops[i-1].Color, stops[i].Color, f)
		}
	}
	return stops[len(stops)-1].Color
}

// mixColor blends two packed colours, channel by channel, the way the shader's
// mix() does.
func mixColor(from, to uint32, f float64) uint32 {
	mix := func(shift uint) uint32 {
		a := float64(from >> shift & 0xFF)
		b := float64(to >> shift & 0xFF)
		return uint32(math.Round(a + (b-a)*f))
	}
	return mix(24)<<24 | mix(16)<<16 | mix(8)<<8 | mix(0)
}
