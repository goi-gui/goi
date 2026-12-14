package tree

import "time"

// AccordionOpenDuration is how long the body takes to open or close.
const AccordionOpenDuration = 200 * time.Millisecond

// EffectiveProgress is the open share the layout reserves right now. The first
// layout settles it from the design's own state, so a page that loads with
// `expanded: true` starts open instead of playing an opening animation, and a
// later change is what animates.
func (a *Accordion) EffectiveProgress() float64 {
	if a == nil {
		return 0
	}
	if !a.posed {
		a.posed = true
		a.Progress = 0
		if a.Expanded.Get() {
			a.Progress = 1
		}
	}
	return clamp01(a.Progress)
}

// AdvanceAccordions steps every accordion whose `expanded` differs from the
// share it shows, and reports whether one is still moving. It runs before
// layout, so the body's room changes on the same frame the picture does. A press
// in the middle retargets from the share already open rather than restarting.
func (t *Tree) AdvanceAccordions(dt float64) bool {
	if t == nil || len(t.accordions) == 0 {
		return false
	}
	running := false
	elapsed := time.Duration(dt * float64(time.Second))
	live := t.accordions[:0]
	for _, a := range t.accordions {
		if a.Base().Parent() == nil {
			// The node left the tree; its pointer does not stay in the list.
			continue
		}
		live = append(live, a)
		target := 0.0
		if a.Expanded.Get() {
			target = 1
		}
		if t.ReducedMotion() {
			if a.Progress != target {
				a.Progress = target
				a.animating = false
				a.Base().MarkDirty(DirtyLayout)
				running = true
			}
			a.posed = true
			continue
		}
		if !a.posed {
			a.posed = true
			a.Progress = target
		}
		if !a.animating {
			if a.Progress == target {
				continue
			}
			a.animating = true
			a.animTarget = target
			a.animFrom = a.Progress
			a.animElapsed = 0
		} else if target != a.animTarget {
			// The design flipped back before the motion ended: carry on from
			// where the body is, towards the new state.
			a.animTarget = target
			a.animFrom = a.Progress
			a.animElapsed = 0
		}
		running = true
		a.animElapsed += elapsed
		p := 0.0
		if AccordionOpenDuration > 0 {
			p = float64(a.animElapsed) / float64(AccordionOpenDuration)
		}
		if p > 1 {
			p = 1
		}
		eased := timingCurve("ease-in-out", p)
		a.Progress = a.animFrom + (a.animTarget-a.animFrom)*eased
		a.Base().MarkDirty(DirtyLayout)
		if p >= 1 {
			a.Progress = a.animTarget
			a.animating = false
		}
	}
	t.accordions = live
	return running
}
