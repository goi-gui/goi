package paint

import "math"

// Strip returns the mean sRGB colour a horizontal band of the window shows,
// 0..1, walking the display list in draw order. It is what decides whether the
// status and navigation bar icons should be light or dark: the bars sit over the
// band, and their icons have to contrast with whatever is behind them.
//
// ok is false when nothing draws in the band, which means the window background
// (the scheme's surface) shows through: the scheme's own mood is the right
// answer then.
func Strip(list *List, y0, y1 float64) (r, g, b float64, ok bool) {
	if list == nil || y1 <= y0 {
		return 0, 0, 0, false
	}
	var (
		accR, accG, accB, accA float64
		drawn                  bool
	)
	for i := range list.Ops {
		op := &list.Ops[i]
		top := math.Max(float64(op.Rect[1]), y0)
		bottom := math.Min(float64(op.Rect[1]+op.Rect[3]), y1)
		// What the op paints is cut at its clip, so an op scrolled out of view
		// must not tint a bar it cannot reach.
		if op.Clip[2] > 0 && op.Clip[3] > 0 {
			top = math.Max(top, float64(op.Clip[1]))
			bottom = math.Min(bottom, float64(op.Clip[1]+op.Clip[3]))
		}
		if bottom <= top {
			continue
		}
		cr, cg, cb, ca := opColor(op, (top+bottom)/2)
		if ca <= 0 {
			continue
		}
		// The band's share of this op: its height inside the band over the
		// band's own height. A bar is wide and short, so that is its area share
		// to a good approximation.
		cover := (bottom - top) / (y1 - y0)
		ca *= cover
		if ca <= 0 {
			continue
		}
		drawn = true
		// Composite the op over what is already there.
		outA := ca + accA*(1-ca)
		if outA <= 0 {
			continue
		}
		accR = (cr*ca + accR*accA*(1-ca)) / outA
		accG = (cg*ca + accG*accA*(1-ca)) / outA
		accB = (cb*ca + accB*accA*(1-ca)) / outA
		accA = outA
	}
	if !drawn || accA <= 0 {
		return 0, 0, 0, false
	}
	// What is left over shows the clear colour, which is the scheme's surface.
	if accA < 1 {
		sr, sg, sb := clearColor(list)
		accR = accR*accA + sr*(1-accA)
		accG = accG*accA + sg*(1-accA)
		accB = accB*accA + sb*(1-accA)
	}
	return accR, accG, accB, true
}

// opColor is the colour an op paints the band with: its fill, a gradient at the
// band's middle, or a bitmap's mean. Shadows, text and the post-process ops are
// skipped: they cover little of a bar, and a blur reads as its own backdrop.
func opColor(op *Op, y float64) (r, g, b, a float64) {
	switch op.Kind {
	case Shadow, Text, Backdrop, Wipe:
		return 0, 0, 0, 0
	}
	color := op.Color
	if op.Gradient != nil {
		x := float64(op.Rect[0] + op.Rect[2]/2)
		color = op.Gradient.At(x, y, float64(op.Rect[2]), float64(op.Rect[3]))
	}
	r, g, b, a = splitRGBA(color)
	if op.Kind == Bitmap && op.Src != nil {
		r, g, b = op.Src.Average()
		if a == 0 {
			a = 1
		}
	}
	return r, g, b, a
}

// clearColor is the colour the frame is cleared with, which is the scheme's
// surface behind anything a design does not cover.
func clearColor(list *List) (r, g, b float64) {
	if list.Theme == nil {
		return 0, 0, 0
	}
	return splitRGB(list.Theme.Colors.Surface)
}

func splitRGBA(c uint32) (r, g, b, a float64) {
	return float64(c>>24&0xFF) / 255, float64(c>>16&0xFF) / 255, float64(c>>8&0xFF) / 255, float64(c&0xFF) / 255
}

func splitRGB(c uint32) (r, g, b float64) {
	return float64(c>>16&0xFF) / 255, float64(c>>8&0xFF) / 255, float64(c&0xFF) / 255
}
