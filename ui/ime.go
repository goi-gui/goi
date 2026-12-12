package ui

import "math"

// imeRate is how fast the design follows the keyboard, per second: it covers
// 1-e^-1 of what is left in 1/imeRate seconds, so a slide lands in about a
// quarter of a second, roughly the keyboard's own pace.
const imeRate = 14.0

// advanceIme steps the keyboard height the design leaves towards the reported
// one, and reports the value and whether it moved. The phone reports the
// keyboard's final height while it slides, so a design that took each report as
// a step jumped a frame ahead of the keyboard; easing it makes the design move
// with the keyboard. A keyboard dragged away reports many heights, and a
// per-frame step follows them without restarting a fixed slide.
func (d *gpuDriver) advanceIme(target, dt float64) (height float64, moved bool) {
	// A report that arrives after an idle window carries a long frame with it;
	// one frame's worth keeps the first step from jumping most of the way.
	if dt <= 0 || dt > 1.0/30 {
		dt = 1.0 / 60
	}
	f := 1 - math.Exp(-dt*imeRate)
	prev := d.imeNow
	d.imeNow += (target - d.imeNow) * f
	if math.Abs(target-d.imeNow) < 0.5 {
		d.imeNow = target
	}
	return d.imeNow, d.imeNow != prev
}
