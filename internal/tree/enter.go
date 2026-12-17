package tree

import (
	"time"

	"github.com/goi-gui/goi/internal/syntax"
)

// Effect is one `in` or `out` definition: the visual state an element enters
// from or leaves to when its visibility changes, and how long the move takes.
//
// The values describe the far state. `in` starts there and eases to normal;
// `out` starts normal and eases there. A zero Kind means "no effect".
type Effect struct {
	Kind     string
	Delay    time.Duration
	Duration time.Duration
	// Easing is one of the timing functions; empty takes the direction's
	// default: ease-out for in, ease-in for out.
	Easing string
	// X and Y are the fly offset in logical pixels.
	X, Y float64
	// Opacity is the far opacity and HasOpacity records whether the design
	// wrote one; fade always uses 0.
	Opacity    float64
	HasOpacity bool
	// Start is the scale the effect starts or ends at.
	Start float64
	// Axis is "x" or "y" for slide.
	Axis string
	// Sign picks the side a slide comes from or leaves to: positive is the
	// end (right or bottom), negative the start (left or top).
	Sign float64
	// Amount is the blur radius; blur is not drawn yet.
	Amount float64
}

// DefaultEffectDuration is how long an effect runs when the design leaves the
// duration out.
const DefaultEffectDuration = 200 * time.Millisecond

// effectFromSyntax fills the defaults and reads the entries the design wrote.
// The checker has already rejected unknown names and keys; a value that does
// not fit is ignored here so a bad design still builds.
func effectFromSyntax(e *syntax.Effect) Effect {
	out := Effect{
		Kind:     e.Name,
		Duration: DefaultEffectDuration,
		Opacity:  1,
		Start:    0.9,
		Axis:     "x",
		Sign:     -1,
		Amount:   10,
	}
	switch e.Name {
	case "fade":
		out.Opacity = 0
		out.HasOpacity = true
	case "none", "":
		return Effect{}
	}
	for _, entry := range e.Entries {
		switch entry.Key {
		case "delay":
			if d, ok := entry.Value.(*syntax.Duration); ok {
				out.Delay = d.Val
			}
		case "duration":
			if d, ok := entry.Value.(*syntax.Duration); ok {
				out.Duration = d.Val
			}
		case "easing":
			if id, ok := entry.Value.(*syntax.Ident); ok {
				out.Easing = id.Val
			}
		case "x":
			if n, ok := entry.Value.(*syntax.Number); ok {
				out.X = n.Val
			}
		case "y":
			if n, ok := entry.Value.(*syntax.Number); ok {
				out.Y = n.Val
			}
		case "opacity":
			if n, ok := entry.Value.(*syntax.Number); ok {
				out.Opacity = n.Val
				out.HasOpacity = true
			}
		case "start":
			if n, ok := entry.Value.(*syntax.Number); ok {
				out.Start = n.Val
			}
		case "axis":
			if id, ok := entry.Value.(*syntax.Ident); ok {
				out.Axis = id.Val
			}
		case "amount":
			if n, ok := entry.Value.(*syntax.Number); ok {
				out.Amount = n.Val
			}
		}
	}
	return out
}

// off returns the visual state the effect moves away from or towards. The size
// is the node's box, which slide needs and the other effects ignore.
func (e Effect) off(w, h float64) (dx, dy, scale, opacity float64) {
	scale, opacity = 1, 1
	switch e.Kind {
	case "fade":
		opacity = 0
		return
	case "fly":
		dx, dy = e.X, e.Y
	case "scale":
		scale = e.Start
	case "slide":
		sign := e.Sign
		if sign == 0 {
			sign = -1
		}
		if e.Axis == "y" {
			dy = h * sign
		} else {
			dx = w * sign
		}
	}
	if e.HasOpacity {
		opacity = e.Opacity
	}
	return
}

// enterExitState is the live effect of one node. The values are paint-only: the
// layout box stays where it is, and an outgoing node keeps its space until the
// effect ends.
type enterExitState struct {
	synced      bool
	lastVisible bool
	pendingIn   bool

	active   bool
	entering bool
	leaving  bool
	stepped  bool
	scrub    bool

	delay, dur time.Duration
	easing     string
	elapsed    time.Duration
	needSlide  bool

	fx, fy, fs, fo float64
	tx, ty, ts, to float64
	opacity        float64
	dx, dy         float64
	scale          float64

	// space is the share of the row's main-axis box the node currently
	// reserves. An in effect opens it from 0 over SpaceDuration; an out
	// shrinks it after the picture is gone.
	space        float64
	spaceActive  bool
	spaceGrow    bool
	spaceStepped bool
	spaceElapsed time.Duration
	spaceFrom    float64
	spaceDur     time.Duration
	spaceWait    bool // an in with a delay has not opened its room yet
}

// NamedEffect builds the named prop for an `in` or `out` cell.
func NamedEffect(b *NodeBase, name string, p *Prop[Effect]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: DirtyPaint, kind: propEffect, cell: p}
}

// listEnterExit registers the node for the visibility pass once.
func (b *NodeBase) listEnterExit() {
	if b.tree == nil || b.enterExitListed {
		return
	}
	b.enterExitListed = true
	b.ee.opacity, b.ee.scale, b.ee.space = 1, 1, 1
	b.tree.enterExitNodes = append(b.tree.enterExitNodes, b)
}

// TakesSpace reports whether layout and paint still include the node. A node
// playing its out effect has already left Visible, but keeps its box and its
// picture until the effect ends.
func (b *NodeBase) TakesSpace() bool {
	return b.visible.Get() || b.ee.leaving
}

// EffectOpacity is the opacity the effect adds to the node's own opacity.
func (b *NodeBase) EffectOpacity() float64 {
	if !b.ee.active && !b.ee.leaving {
		return 1
	}
	return b.ee.opacity
}

// EffectScale is the scale the effect multiplies into the node's own scale.
func (b *NodeBase) EffectScale() float64 {
	if !b.ee.active && !b.ee.leaving {
		return 1
	}
	return b.ee.scale
}

// EffectOffset is the paint-time translation the effect adds, in logical
// pixels. Layout is untouched.
func (b *NodeBase) EffectOffset() (dx, dy float64) {
	if !b.ee.active && !b.ee.leaving {
		return 0, 0
	}
	return b.ee.dx, b.ee.dy
}

// LayoutSpace is the share of the node's box its parent's flow reserves while
// the enter/exit space animation runs. A value of 1 means the full box.
func (b *NodeBase) LayoutSpace() float64 {
	if b.flip.Get() <= 0 {
		// Without a flip duration the box changes in one frame: the room is a
		// separate decision from the picture's effect.
		return 1
	}
	if b.ee.spaceWait {
		// A delayed in has not started: the row keeps no room and shows
		// nothing until the effect begins.
		return 0
	}
	if b.ee.spaceActive {
		return clamp01(b.ee.space)
	}
	if b.ee.leaving && b.ee.space < 1 {
		return clamp01(b.ee.space)
	}
	return 1
}

// startSpaceGrow opens the row's space from from over the node's flip
// duration. A node without a flip keeps its room as it is.
func (b *NodeBase) startSpaceGrow(from float64) {
	ee := &b.ee
	if dur := b.flip.Get(); dur > 0 {
		ee.spaceDur = dur
	} else {
		return
	}
	if ee.spaceActive && ee.spaceGrow {
		return
	}
	ee.space = from
	ee.spaceFrom = from
	ee.spaceActive, ee.spaceGrow, ee.spaceStepped = true, true, false
	ee.spaceElapsed = 0
	b.mark(DirtyLayout)
}

// enterSpace starts the room an in effect needs. A fresh enter opens from
// nothing; a node that was still shrinking keeps the part already open, so
// showing it again does not jump the rows back up.
func (b *NodeBase) enterSpace() {
	ee := &b.ee
	if b.flip.Get() <= 0 {
		ee.spaceActive, ee.spaceWait, ee.space = false, false, 1
		return
	}
	if ee.spaceActive {
		if !ee.spaceGrow {
			b.startSpaceGrow(ee.space)
		}
		return
	}
	from := 0.0
	if ee.space < 1 {
		from = ee.space
	}
	b.startSpaceGrow(from)
}

// reopenSpace restores the room of a node that becomes visible again without
// an in effect of its own; a node that never closed its room stays put.
func (b *NodeBase) reopenSpace() {
	if b.flip.Get() <= 0 {
		b.ee.spaceActive, b.ee.space = false, 1
		return
	}
	if !b.ee.spaceActive && b.ee.space >= 1 {
		return
	}
	b.enterSpace()
}

// openEnterSpace starts the room an in effect needs. An effect with a delay
// waits until the delay is over, so the box is not empty while it has no
// picture to show.
func (b *NodeBase) openEnterSpace() {
	ee := &b.ee
	eff := b.enter.Get()
	if b.flip.Get() <= 0 {
		// No flip: the room appears with the picture, in one frame.
		ee.spaceWait, ee.spaceActive, ee.space = false, false, 1
		return
	}
	ee.spaceWait = eff.Delay > 0 && !ee.spaceActive && ee.space >= 1
	if !ee.spaceWait {
		b.enterSpace()
	}
}

// startSpaceShrink closes the row's space after its out has finished.
func (b *NodeBase) startSpaceShrink() {
	ee := &b.ee
	if dur := b.flip.Get(); dur > 0 {
		ee.spaceDur = dur
	} else {
		ee.spaceActive, ee.space = false, 1
		return
	}
	if ee.spaceActive && !ee.spaceGrow {
		return
	}
	ee.spaceFrom = ee.space
	ee.spaceActive, ee.spaceGrow, ee.spaceStepped = true, false, false
	ee.spaceElapsed = 0
	b.mark(DirtyLayout)
}

// AdvanceSpace steps the layout-box animation. It runs before layout, so the
// parent places the row at the size it has this frame.
func (t *Tree) AdvanceSpace(dt float64) bool {
	if len(t.enterExitNodes) == 0 {
		return false
	}
	running := false
	if t.ReducedMotion() {
		for _, b := range t.enterExitNodes {
			ee := &b.ee
			if !ee.spaceActive && !ee.spaceWait {
				continue
			}
			ee.spaceWait, ee.spaceActive = false, false
			if ee.spaceGrow {
				ee.space = 1
			} else {
				ee.space = 0
			}
			b.mark(DirtyLayout)
			running = true
			if !ee.spaceGrow {
				b.finishExit(t)
			}
		}
		return running
	}
	elapsed := time.Duration(dt * float64(time.Second))
	for _, b := range t.enterExitNodes {
		ee := &b.ee
		if ee.spaceWait {
			if ee.elapsed < ee.delay {
				continue
			}
			ee.spaceWait = false
			b.startSpaceGrow(0)
		}
		if !ee.spaceActive {
			continue
		}
		running = true
		if !ee.spaceStepped {
			ee.spaceStepped = true
		} else {
			ee.spaceElapsed += elapsed
		}
		p := 1.0
		if ee.spaceDur > 0 {
			p = float64(ee.spaceElapsed) / float64(ee.spaceDur)
			if p > 1 {
				p = 1
			}
		}
		if ee.spaceGrow {
			p = timingCurve("ease-out", p)
			ee.space = ee.spaceFrom + (1-ee.spaceFrom)*p
		} else {
			p = timingCurve("ease-in", p)
			ee.space = ee.spaceFrom * (1 - p)
		}
		b.mark(DirtyLayout)
		if ee.spaceDur > 0 && ee.spaceElapsed < ee.spaceDur {
			continue
		}
		ee.spaceActive = false
		if ee.spaceGrow {
			ee.space = 1
			continue
		}
		ee.space = 0
		b.finishExit(t)
	}
	return running
}

// scrubEffect drives a node's effect paint from an external progress, used by
// a Router swipe. The timed effect pass leaves a scrubbed node alone.
func (b *NodeBase) scrubEffect(dx, dy, scale, opacity float64) {
	b.listEnterExit()
	ee := &b.ee
	ee.scrub = true
	ee.active = true
	ee.entering = false
	ee.leaving = false
	ee.dx, ee.dy, ee.scale, ee.opacity = dx, dy, scale, opacity
	b.mark(DirtyPaint)
}

// endScrub hands a node's paint back to normal, with its visibility settled.
func (b *NodeBase) endScrub(visible bool) {
	ee := &b.ee
	ee.scrub = false
	ee.active, ee.entering, ee.leaving, ee.pendingIn = false, false, false, false
	b.resetPaint()
	ee.synced = true
	ee.lastVisible = visible
	b.mark(DirtyPaint)
}

// resetPaint puts the effect back at the identity transform.
func (b *NodeBase) resetPaint() {
	b.ee.opacity, b.ee.scale = 1, 1
	b.ee.dx, b.ee.dy = 0, 0
}

// SyncEnterExit watches the visibility cells and starts an effect when one
// changes. It runs before layout, so an outgoing node can keep its space.
func (t *Tree) SyncEnterExit() bool {
	t.syncDone = true
	changed := false
	// A row whose out ended on the previous frame leaves before this frame's
	// layout, so the gap closes in the same pass. Removing it after layout
	// would leave the other rows at their old positions until another layout.
	if len(t.removeOnExit) > 0 {
		for _, n := range t.removeOnExit {
			if t.live(n) {
				t.Remove(n.Node())
			}
		}
		t.removeOnExit = t.removeOnExit[:0]
		changed = true
	}
	for _, b := range t.enterExitNodes {
		vis := b.visible.Get()
		ee := &b.ee
		if ee.scrub {
			continue
		}
		if t.ReducedMotion() {
			if !ee.synced {
				ee.synced, ee.lastVisible = true, vis
				continue
			}
			if vis == ee.lastVisible && !ee.active && !ee.leaving && !ee.spaceActive && !ee.spaceWait {
				continue
			}
			ee.lastVisible = vis
			b.resetPaint()
			ee.active, ee.entering, ee.leaving, ee.pendingIn = false, false, false, false
			ee.spaceActive, ee.spaceWait, ee.space = false, false, 1
			b.mark(DirtyLayout)
			changed = true
			continue
		}
		if !ee.synced {
			ee.synced = true
			ee.lastVisible = vis
			continue
		}
		if vis == ee.lastVisible {
			continue
		}
		ee.lastVisible = vis
		if vis {
			ee.leaving = false
			if b.enterEffect().Kind == "" || b.enterEffect().Kind == "none" {
				b.resetPaint()
				ee.active, ee.entering, ee.pendingIn = false, false, false
				// An out that was cut short still owes the room it closed.
				b.reopenSpace()
				continue
			}
			// The box is only known after layout, so the enter starts there;
			// the space opens from this frame on.
			ee.pendingIn = true
			b.openEnterSpace()
			changed = true
			continue
		}
		if ee.pendingIn {
			// Shown and hidden before the first paint: there is nothing to
			// show, so no out is owed and the room was never seen.
			ee.pendingIn = false
			b.resetPaint()
			ee.active, ee.entering, ee.leaving = false, false, false
			ee.spaceActive, ee.spaceWait, ee.space = false, false, 1
			b.mark(DirtyLayout)
			b.queueRemoval(t)
			continue
		}
		if ee.spaceWait {
			// The in never began, so there is no picture to animate out and
			// the row should not pop open just to leave.
			ee.spaceWait = false
			b.resetPaint()
			ee.active, ee.entering, ee.leaving = false, false, false
			ee.spaceActive, ee.space = false, 1
			b.mark(DirtyLayout)
			b.queueRemoval(t)
			continue
		}
		if b.beginExit() {
			changed = true
		}
	}
	return changed
}

// beginEnter starts the enter effect from the current state, or from the
// effect's far state when nothing is running.
// enterEffect is the effect a node enters from: a Route the owning Router
// drives uses the page effect, every other node its design's in.
func (b *NodeBase) enterEffect() Effect {
	if r, ok := b.Node().(*Route); ok && r.hasPageFx {
		return r.pageEnter
	}
	return b.enter.Get()
}

// exitEffect is the matching out effect.
func (b *NodeBase) exitEffect() Effect {
	if r, ok := b.Node().(*Route); ok && r.hasPageFx {
		return r.pageExit
	}
	return b.exit.Get()
}

func (b *NodeBase) beginEnter() bool {
	eff := b.enterEffect()
	if eff.Kind == "" || eff.Kind == "none" {
		b.resetPaint()
		b.ee.active, b.ee.entering, b.ee.leaving = false, false, false
		return false
	}
	ee := &b.ee
	wasActive := ee.active
	ee.entering, ee.leaving, ee.active = true, false, true
	ee.delay, ee.dur, ee.easing = eff.Delay, eff.Duration, eff.Easing
	ee.elapsed, ee.stepped = 0, false
	ee.tx, ee.ty, ee.ts, ee.to = 0, 0, 1, 1
	if wasActive {
		// A reversal keeps the values the screen shows.
		ee.fx, ee.fy, ee.fs, ee.fo = ee.dx, ee.dy, ee.scale, ee.opacity
	} else {
		w, h := b.bounds.W, b.bounds.H
		ee.fx, ee.fy, ee.fs, ee.fo = eff.off(w, h)
		ee.dx, ee.dy, ee.scale, ee.opacity = ee.fx, ee.fy, ee.fs, ee.fo
	}
	ee.needSlide = eff.Kind == "slide"
	if ee.delay <= 0 && ee.dur <= 0 {
		ee.dx, ee.dy, ee.scale, ee.opacity = 0, 0, 1, 1
		ee.active, ee.entering = false, false
		return true
	}
	b.mark(DirtyPaint)
	return true
}

// beginExit starts the out effect from whatever the node currently shows.
func (b *NodeBase) beginExit() bool {
	eff := b.exitEffect()
	ee := &b.ee
	if eff.Kind == "" || eff.Kind == "none" {
		b.resetPaint()
		ee.active, ee.entering, ee.leaving, ee.pendingIn = false, false, false, false
		return false
	}
	wasActive := ee.active
	ee.entering, ee.leaving, ee.active = false, true, true
	ee.spaceWait = false
	ee.delay, ee.dur, ee.easing = eff.Delay, eff.Duration, eff.Easing
	ee.elapsed, ee.stepped = 0, false
	if wasActive {
		// A reversal keeps the values the screen shows.
		ee.fx, ee.fy, ee.fs, ee.fo = ee.dx, ee.dy, ee.scale, ee.opacity
	} else {
		// No live enter: start from the identity, even if a previous effect
		// left the paint values somewhere else.
		ee.fx, ee.fy, ee.fs, ee.fo = 0, 0, 1, 1
		ee.dx, ee.dy, ee.scale, ee.opacity = 0, 0, 1, 1
	}
	ee.tx, ee.ty, ee.ts, ee.to = eff.off(b.bounds.W, b.bounds.H)
	ee.needSlide = eff.Kind == "slide"
	if ee.delay <= 0 && ee.dur <= 0 {
		b.resetPaint()
		ee.leaving, ee.active = false, false
		b.mark(DirtyLayout)
		return true
	}
	b.mark(DirtyPaint)
	return true
}

// AdvanceEnterExit steps every live effect one frame forward and reports
// whether a frame is still needed. It runs after layout, so a slide can use the
// box the node just got.
func (t *Tree) AdvanceEnterExit(dt float64) bool {
	if len(t.enterExitNodes) == 0 {
		return false
	}
	changed := false
	elapsed := time.Duration(dt * float64(time.Second))
	if t.ReducedMotion() {
		for _, b := range t.enterExitNodes {
			ee := &b.ee
			if ee.scrub {
				continue
			}
			if !ee.active && !ee.leaving && !ee.pendingIn {
				continue
			}
			b.resetPaint()
			ee.active, ee.entering, ee.leaving, ee.pendingIn = false, false, false, false
			ee.spaceActive, ee.spaceWait, ee.space = false, false, 1
			b.mark(DirtyLayout)
			changed = true
		}
		return changed
	}
	for _, b := range t.enterExitNodes {
		ee := &b.ee
		if ee.scrub {
			continue
		}
		if ee.pendingIn {
			ee.pendingIn = false
			b.beginEnter()
		}
		if !ee.active {
			continue
		}
		changed = true
		if !ee.stepped {
			// The first painted frame is the start state, not one step in.
			ee.stepped = true
		} else {
			ee.elapsed += elapsed
		}
		p := 1.0
		if ee.elapsed < ee.delay {
			p = 0
		} else if ee.dur > 0 {
			p = float64(ee.elapsed-ee.delay) / float64(ee.dur)
			if p > 1 {
				p = 1
			}
		}
		if p > 0 {
			easing := ee.easing
			if easing == "" {
				if ee.entering {
					easing = "ease-out"
				} else {
					easing = "ease-in"
				}
			}
			p = timingCurve(easing, p)
		}
		ee.dx = ee.fx + (ee.tx-ee.fx)*p
		ee.dy = ee.fy + (ee.ty-ee.fy)*p
		ee.scale = ee.fs + (ee.ts-ee.fs)*p
		ee.opacity = ee.fo + (ee.to-ee.fo)*p
		b.mark(DirtyPaint)
		if ee.elapsed >= ee.delay && (ee.dur <= 0 || ee.elapsed >= ee.delay+ee.dur) {
			if ee.entering {
				b.resetPaint()
				ee.active, ee.entering = false, false
			} else if b.flip.Get() <= 0 {
				// No flip: the row leaves as its picture goes, and the room
				// collapses in the same frame.
				b.resetPaint()
				ee.active, ee.entering = false, false
				b.finishExit(t)
			} else {
				// The picture stays gone while the gap closes: the out's far
				// values remain on screen until the space shrink ends.
				ee.opacity = 0
				ee.active, ee.entering = false, false
				b.startSpaceShrink()
				b.mark(DirtyPaint)
			}
		}
	}
	// A loop row that finished its out leaves the tree now; the walk above must
	// not be mutated under itself, so the removals land here.
	return changed
}

// startEnterOnBuild makes a row that a data fill just inserted play its in
// effect. A node that is already in the tree at startup does not animate; a
// later insert does.
func (b *NodeBase) startEnterOnBuild() {
	if b.enter.Get().Kind == "" || b.enter.Get().Kind == "none" || !b.Visible() {
		return
	}
	b.listEnterExit()
	b.ee.synced = true
	b.ee.lastVisible = true
	b.ee.pendingIn = true
	b.openEnterSpace()
}

// finishExit ends an out: the node hides, or leaves the tree when a fill
// already dropped it.
func (b *NodeBase) finishExit(t *Tree) {
	b.ee.leaving = false
	b.mark(DirtyLayout)
	b.queueRemoval(t)
}

// queueRemoval takes a row the fill already dropped out of the tree once the
// effect pass ends.
func (b *NodeBase) queueRemoval(t *Tree) {
	if b.removeAfterExit {
		b.removeAfterExit = false
		t.removeOnExit = append(t.removeOnExit, b)
	}
}

// hasExit reports whether the node has an out effect to play when a keyed loop
// drops it.
func (b *NodeBase) hasExit() bool {
	e := b.exit.Get()
	return e.Kind != "" && e.Kind != "none"
}
