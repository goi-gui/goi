package tree

import "time"

// flipState is one node's move to a new slot after a keyed fill reordered the
// rows around it. The offset is paint-only, so layout keeps the node where the
// new order put it and the picture slides home over the design's flip time.
type flipState struct {
	// pending marks a node whose old position is recorded and whose new slot is
	// not laid out yet.
	pending bool
	active  bool
	listed  bool
	stepped bool
	dur     time.Duration
	elapsed time.Duration
	// fromX, fromY is where the node sat on screen before the fill.
	fromX, fromY float64
	// x0, y0 is the offset the slide starts at; dx, dy is what is left.
	x0, y0 float64
	dx, dy float64
}

// FlipOffset is the paint-time translation that keeps a reordered row at its
// old slot until the slide finishes.
func (b *NodeBase) FlipOffset() (dx, dy float64) {
	if !b.fs.active {
		return 0, 0
	}
	return b.fs.dx, b.fs.dy
}

// recordFlip remembers where the block's rows sat before a keyed fill reorders
// them. Layout has not run since the last frame, so the bounds are the ones on
// screen; a slide already running adds its offset so a second reorder starts
// from the pixels the reader sees.
func (t *Tree) recordFlip(rows []*loopRow) {
	for _, row := range rows {
		for _, n := range row.nodes {
			dur := n.flip.Get()
			if dur <= 0 || n.fs.pending || n.parent == nil {
				continue
			}
			n.fs.fromX, n.fs.fromY = n.bounds.X+n.fs.dx, n.bounds.Y+n.fs.dy
			n.fs.pending, n.fs.dur = true, dur
			t.flipPending = append(t.flipPending, n)
		}
	}
}

// StartFlip turns the rows a fill moved into slides. It runs after layout, when
// the new bounds are known, and starts each row at the offset it had before the
// fill. A row that did not move is dropped without an animation.
func (t *Tree) StartFlip() bool {
	if len(t.flipPending) == 0 {
		return false
	}
	if t.ReducedMotion() {
		for _, b := range t.flipPending {
			b.fs.pending = false
		}
		t.flipPending = t.flipPending[:0]
		return false
	}
	started := false
	for _, b := range t.flipPending {
		b.fs.pending = false
		if b.parent == nil {
			continue
		}
		dx, dy := b.fs.fromX-b.bounds.X, b.fs.fromY-b.bounds.Y
		if dx == 0 && dy == 0 {
			// The new slot is the one it was in, or the one a running slide is
			// already heading to.
			continue
		}
		b.fs.x0, b.fs.y0 = dx, dy
		b.fs.dx, b.fs.dy = dx, dy
		b.fs.elapsed, b.fs.stepped = 0, false
		b.fs.active = true
		if !b.fs.listed {
			b.fs.listed = true
			t.flipActive = append(t.flipActive, b)
		}
		b.mark(DirtyPaint)
		started = true
	}
	t.flipPending = t.flipPending[:0]
	return started
}

// AdvanceFlip steps the rows that are sliding to their new slots. It runs after
// layout, so the offset is measured from the slot the fill gave the row.
func (t *Tree) AdvanceFlip(dt float64) bool {
	if len(t.flipActive) == 0 {
		return false
	}
	if t.ReducedMotion() {
		for _, b := range t.flipActive {
			b.fs.active, b.fs.listed = false, false
			b.fs.dx, b.fs.dy = 0, 0
			b.mark(DirtyPaint)
		}
		t.flipActive = t.flipActive[:0]
		return false
	}
	elapsed := time.Duration(dt * float64(time.Second))
	running := false
	keep := t.flipActive[:0]
	for _, b := range t.flipActive {
		fs := &b.fs
		if !fs.stepped {
			// The first painted frame is the old slot, not one step in.
			fs.stepped = true
		} else {
			fs.elapsed += elapsed
		}
		p := 1.0
		if fs.dur > 0 {
			p = float64(fs.elapsed) / float64(fs.dur)
			if p > 1 {
				p = 1
			}
		}
		if p >= 1 {
			fs.active, fs.listed = false, false
			fs.dx, fs.dy = 0, 0
			b.mark(DirtyPaint)
			continue
		}
		eased := timingCurve("ease-out", p)
		fs.dx = fs.x0 * (1 - eased)
		fs.dy = fs.y0 * (1 - eased)
		b.mark(DirtyPaint)
		keep = append(keep, b)
		running = true
	}
	t.flipActive = keep
	return running
}
