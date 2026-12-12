package ui

import "math"

// imeOmega is how fast the design follows the keyboard. A critically damped
// spring at this rate settles in about a quarter of a second, the keyboard's own
// pace, and it starts from rest: the first frame moves a few pixels instead of
// most of the way there, which is what an exponential response did. A phone
// reports the final height when the keyboard is still sliding, so the design
// trails it and is revealed from under it, never ahead of it with a gap.
const imeOmega = 18.0

// advanceIme steps the keyboard height the design leaves towards the reported
// one, and reports the value and whether it moved. The phone reports the
// keyboard's final height while it slides, so a design that took each report as
// a step jumped a frame ahead of the keyboard; the spring makes the design
// follow it. A keyboard dragged away reports many heights, and a per-frame step
// follows them without restarting a fixed slide.
func (d *gpuDriver) advanceIme(target, dt float64) (height float64, moved bool) {
	// A report that arrives after an idle window carries a long frame with it;
	// one frame's worth keeps the step stable.
	if dt <= 0 || dt > 1.0/30 {
		dt = 1.0 / 60
	}
	prev := d.imeNow
	// Critically damped: it never overshoots the reported height, so the design
	// never leaves more room than the keyboard takes.
	accel := (target-d.imeNow)*imeOmega*imeOmega - 2*imeOmega*d.imeVel
	d.imeVel += accel * dt
	d.imeNow += d.imeVel * dt
	if d.imeNow < 0 {
		d.imeNow, d.imeVel = 0, 0
	}
	// Below half a pixel with no speed left is at rest: snapping ends the
	// frames instead of asymptotic creeping.
	if math.Abs(target-d.imeNow) < 0.5 && math.Abs(d.imeVel) < 25 {
		d.imeNow = target
		d.imeVel = 0
	}
	return d.imeNow, d.imeNow != prev
}
