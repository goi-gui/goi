package ui

import (
	"math"
	"time"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// scrollStep is the distance one wheel notch moves, in logical pixels. It is the
// usual desktop notch, so a list moves a few lines per click of the wheel.
const scrollStep = 48

// Scroll turns wheel and touchpad input into a scroll offset.
//
// A notched wheel only goes up and down; Shift turns it into a horizontal
// wheel. A touchpad reports real dx and dy, so a two-finger sideways swipe
// drives a horizontal area without Shift. Each node takes the delta along its
// own axis and nothing else: scrolling down over a sideways row under the
// pointer keeps scrolling the page, which is what the hand is doing.
//
// The step goes to the nearest scrollable ancestor of the pointer, then to the
// next one up when it has no room left. A short TextArea or a list at its end
// must not swallow the wheel, or the pointer looks stuck over that component.
func (i *interactor) Scroll(dx, dy float64, shift bool) {
	if e := i.app.webviewAt(i.cursorX, i.cursorY); e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			e.view.ForwardPointer(platform.PointerScroll, i.cursorX-frame.X, i.cursorY-frame.Y, 0, dx, dy, shift)
		}
		return
	}
	i.event("Scroll", "dx", dx, "dy", dy, "shift", shift)
	if m, ok := i.hit(i.cursorX, i.cursorY).(*tree.Model3D); ok {
		m.ZoomBy(dy * 0.12)
		i.markDirty()
		return
	}
	precise := preciseWheel(dx) || preciseWheel(dy)
	if !precise {
		// A notched wheel is one step on one axis. Shift turns the vertical
		// wheel into a horizontal one, which is how a sideways area is reached
		// without a touchpad, and a sideways wheel into a vertical one.
		if shift {
			dx, dy = -dy, dx
		} else if dy != 0 {
			dx = 0
		}
	}
	// SDL's x is already a scroll direction (positive to the right), while its
	// y is positive away from the user, so only y flips.
	panX, panY := dx*scrollStep, -dy*scrollStep
	if i.windowRTL() {
		panX = -panX
	}
	if panX == 0 && panY == 0 {
		return
	}
	// A modal command palette owns the wheel while it is open.
	if cp := tree.OpenCommandPalette(i.tree); cp != nil {
		list := cp.Sync()
		lay := paint.CommandLayoutOf(i.windowW(), i.windowH(), len(list))
		step := int(math.Round(panY / paint.CommandRowHeight))
		if step == 0 {
			if panY > 0 {
				step = 1
			} else if panY < 0 {
				step = -1
			}
		}
		rows := lay.Rows
		if rows < 1 {
			rows = 1
		}
		maxScroll := len(list) - rows
		if maxScroll < 0 {
			maxScroll = 0
		}
		cp.Scroll += step
		if cp.Scroll < 0 {
			cp.Scroll = 0
		}
		if cp.Scroll > maxScroll {
			cp.Scroll = maxScroll
		}
		if cp.Active < cp.Scroll {
			cp.Active = cp.Scroll
		}
		if cp.Active >= cp.Scroll+rows {
			cp.Active = cp.Scroll + rows - 1
		}
		i.markDirty()
		return
	}
	// A wheel over an open select's list scrolls that list, not the page under
	// it: the panel is painted over the page, so the wheel belongs to it.
	if _, sel := i.openSelectAt(i.cursorX, i.cursorY); sel != nil {
		rows := sel.VisibleRows
		if rows <= 0 {
			rows = tree.SelectMaxRows
		}
		step := int(math.Round(panY / tree.SelectRowHeight))
		if step == 0 {
			if panY > 0 {
				step = 1
			} else {
				step = -1
			}
		}
		sel.Scroll += step
		if sel.Scroll < 0 {
			sel.Scroll = 0
		}
		if last := len(sel.Options.Get()) - rows; sel.Scroll > last {
			sel.Scroll = max(last, 0)
		}
		i.markDirty()
		return
	}
	// A zoomable cartesian chart takes the wheel around the pointer's
	// category; when the range would not change, the wheel falls through.
	if c := chartCore(i.hit(i.cursorX, i.cursorY)); c != nil && c.Zoomable.Get() && dy != 0 {
		total := c.TotalCategories()
		if total >= 3 {
			r := absoluteRect(i.hit(i.cursorX, i.cursorY))
			lay := chart.LayoutOf(c, r)
			if lay.Plot.W > 0 && lay.Plot.H > 0 && lay.Plot.Contains(i.cursorX, i.cursorY) {
				lo, hi := c.ZoomRange()
				n := hi - lo
				pos, start, length := i.cursorX, lay.Plot.X, lay.Plot.W
				if lay.Horizontal {
					pos, start, length = i.cursorY, lay.Plot.Y, lay.Plot.H
				}
				frac := (pos - start) / length
				if frac < 0 {
					frac = 0
				}
				if frac > 1 {
					frac = 1
				}
				want := n
				if dy > 0 {
					want = int(math.Round(float64(n) * 0.75))
					if want < 2 {
						want = 2
					}
					if want >= n && n > 2 {
						want = n - 1
					}
				} else {
					want = int(math.Ceil(float64(n) * 1.33))
					if want <= n && n < total {
						want = n + 1
					}
					if want > total {
						want = total
					}
				}
				if want >= 2 && want <= total && want != n {
					anchor := lo + int(frac*float64(n))
					if anchor >= hi {
						anchor = hi - 1
					}
					newLo := anchor - int(math.Round(frac*float64(want)))
					newHi := newLo + want
					if newLo < 0 {
						newLo, newHi = 0, want
					}
					if newHi > total {
						newHi = total
						newLo = total - want
					}
					c.SetZoomRange(newLo, newHi)
					i.markDirty()
					return
				}
			}
		}
	}
	// A wheel over a transfer list's pane scrolls that pane's rows; at an end
	// it falls through so the page behind keeps moving.
	if tl := transferListAt(i.hit(i.cursorX, i.cursorY)); tl != nil &&
		!tl.Disabled.Get() && !tl.ReadOnly.Get() {
		r := absoluteRect(tl)
		lay := tree.TransferLayoutOf(r, i.windowRTL())
		step := int(math.Round(panY / tree.TransferRow))
		if step == 0 {
			if panY > 0 {
				step = 1
			} else if panY < 0 {
				step = -1
			}
		}
		if step != 0 {
			if lay.SourcePane.Contains(i.cursorX, i.cursorY) {
				before := tl.SourceScroll
				tl.SourceScroll += step
				tl.ClampScroll(lay.Rows)
				if tl.SourceScroll != before {
					i.markDirty()
					return
				}
			} else if lay.TargetPane.Contains(i.cursorX, i.cursorY) {
				before := tl.TargetScroll
				tl.TargetScroll += step
				tl.ClampScroll(lay.Rows)
				if tl.TargetScroll != before {
					i.markDirty()
					return
				}
			}
		}
	}
	// The wheel zooms the map under the pointer, around the point under it,
	// instead of scrolling the page behind it. A notch away from the user zooms
	// in, which is the reverse of the usual scroll direction.
	if m := mapAt(i.hit(i.cursorX, i.cursorY)); m != nil && !m.DisableZoom.Get() && dy != 0 {
		ar := absoluteRect(m)
		dz := dy * 0.5
		if dz > 1 {
			dz = 1
		} else if dz < -1 {
			dz = -1
		}
		m.ZoomAt(i.cursorX-ar.X, i.cursorY-ar.Y, dz)
		i.markDirty()
		return
	}
	hit := i.hit(i.cursorX, i.cursorY)
	if term := terminalAt(hit); term != nil && dy != 0 {
		if term.MouseReporting() {
			if row, col, ok := i.terminalCellAt(term, i.cursorX, i.cursorY); ok {
				button := 65
				if dy > 0 {
					button = 64
				}
				term.WriteMouse(button, row, col, true, false)
				return
			}
		}
		if term.ScrollBy(int(dy) * 3) {
			i.markDirty()
			return
		}
	}
	if code := codeAt(hit); code != nil && panY != 0 {
		comp := code.M3()
		box := paint.CodeTextRect(comp, absoluteRect(code))
		st := paint.CodeStyleFor(comp)
		visible := int(box.H / st.LineHeight)
		if visible < 1 {
			visible = 1
		}
		rawLines := paint.CodeLines(code.Text.Get())
		rows := len(rawLines)
		if code.Editable.Get() && code.WordWrap.Get() {
			rows = len(paint.CodeWrapRows(comp, rawLines, box.W, func(t string) float64 {
				return i.fieldWidth(comp, t)
			}))
		}
		maxScroll := float64(max(rows-visible, 0)) * st.LineHeight
		before := code.TextScroll
		next := min(max(before+panY, 0), maxScroll)
		if next != before {
			code.TextScroll = next
			code.ScrollFree = true
			code.Base().MarkDirty(tree.DirtyPaint)
			i.showScrollbar(code)
			return
		}
	}
	start := scrollableAt(hit)
	if start == nil {
		return
	}
	last, used, axis := scrollChain(start, panX, panY)
	if last == nil {
		return
	}
	i.snapNode = nil
	// Only a touchpad coasts. A wheel notch is one deliberate step and must
	// stop where it lands; letting it fling too made every click of the wheel
	// travel several times as far as the notch.
	if precise {
		i.startFling(last, used, axis)
	} else {
		i.flingNode, i.flingV = nil, 0
		// A snapping container takes a notch as one snap point, whichever way
		// the wheel turned, instead of a few pixels that the settle would undo.
		if b := last.Base(); b.Snapping() {
			dir := 1.0
			if (axis == tree.AxisX && panX < 0) || (axis == tree.AxisY && panY < 0) {
				dir = -1
			}
			if to, ok := b.SnapNext(axis, b.ScrollOffsetFor(axis)-used, dir); ok {
				i.startSnap(last, axis, to)
			}
		}
	}
	// The content moved under a stationary pointer, so the shape may be stale.
	i.pointerAt(i.hit(i.cursorX, i.cursorY))
	i.showScrollbar(last)
	i.markDirty()
}

// scrollChain moves a gesture in logical pixels, starting at start and walking
// up the scrollable ancestors: each node takes the part along its own axis and
// the rest goes to the next one, so a child at its end does not swallow the
// gesture. A table takes both axes at once. It returns the outermost node that
// moved, the pixels it absorbed and the axis they went to.
func scrollChain(start tree.Node, panX, panY float64) (tree.Node, float64, tree.Axis) {
	var last tree.Node
	var used float64
	var usedAxis tree.Axis
	for n := start; n != nil; n = n.Base().Parent() {
		b := n.Base()
		moved := 0.0
		axis := tree.AxisNone
		if b.ScrollAxis() != tree.AxisNone && panX != 0 {
			off := b.ScrollOffsetFor(tree.AxisX)
			after := min(max(off+panX, 0), b.ScrollMaxFor(tree.AxisX))
			if after != off {
				b.SetScrollOffsetForBy(tree.AxisX, after, true)
				panX -= after - off
				moved, axis = after-off, tree.AxisX
			}
		}
		if b.ScrollAxis() != tree.AxisNone && panY != 0 {
			off := b.ScrollOffsetFor(tree.AxisY)
			after := min(max(off+panY, 0), b.ScrollMaxFor(tree.AxisY))
			if after != off {
				b.SetScrollOffsetForBy(tree.AxisY, after, true)
				panY -= after - off
				moved, axis = after-off, tree.AxisY
			}
		}
		if axis == tree.AxisNone {
			continue
		}
		b.MarkDirty(tree.DirtyPaint)
		used, usedAxis = moved, axis
		last = n
		if panX == 0 && panY == 0 {
			break
		}
	}
	return last, used, usedAxis
}

// preciseWheel reports whether a wheel delta comes from a touchpad or another
// smooth-scrolling device instead of a notched wheel. libinput reports a notch
// as a whole step and a touchpad as a fraction of one, so the fraction is what
// separates them.
func preciseWheel(delta float64) bool {
	if delta == 0 {
		return false
	}
	return math.Abs(delta) < 0.999 || math.Abs(delta-math.Round(delta)) > 0.001
}

// startFling turns the last touchpad step into a velocity, so a fast flick
// coasts. A step that arrives after a pause starts a new gesture instead of
// adding to a stale one.
func (i *interactor) startFling(n tree.Node, moved float64, axis tree.Axis) {
	now := time.Now()
	dt := now.Sub(i.lastWheel).Seconds()
	i.lastWheel = now
	if dt <= 0 || dt > 0.25 {
		dt = 0.05 // one step is about a 20 Hz gesture
	}
	i.beginFling(n, axis, moved/dt)
}

// beginFling starts a coast with a known pan velocity. The snap limit is the
// next stop point, so a snapStop container refuses to coast past one card.
func (i *interactor) beginFling(n tree.Node, axis tree.Axis, velocity float64) {
	i.flingNode, i.flingAxis = n, axis
	// A flick faster than this coasts further than the page is tall, which
	// reads as the scroll running away from the finger.
	i.flingV = min(max(velocity, -flingMaxSpeed), flingMaxSpeed)
	i.flingLimit = math.Inf(1)
	if b := n.Base(); b.Snapping() && b.SnapStop() {
		dir := 1.0
		if velocity < 0 {
			dir = -1
		}
		if to, ok := b.SnapNext(axis, b.ScrollOffsetFor(axis), dir); ok {
			i.flingLimit = to
		}
	}
}

// dragFlingMinSpeed is the slowest release that still coasts. Slower releases
// stop where the finger left the content.
const dragFlingMinSpeed = 80.0

// startDragCoast turns a touch or mouse drag's last velocity into a fling.
// A release after a pause, or against the edge the drag already reached, does
// not coast; the normal snap settle handles it instead.
func (i *interactor) startDragCoast() bool {
	n := i.scrollLast
	if n == nil || i.dragVelAt.IsZero() || n.Base().Snapping() {
		return false
	}
	elapsed := time.Since(i.dragVelAt).Seconds()
	if elapsed > 0.1 {
		return false
	}
	v := i.dragVel * math.Exp(-elapsed/0.04)
	if math.Abs(v) < dragFlingMinSpeed {
		return false
	}
	axis := i.dragAxis
	if axis == tree.AxisNone {
		axis = i.scrollLastAxis
	}
	if axis == tree.AxisNone {
		return false
	}
	i.beginFling(n, axis, v)
	return true
}

// flingFriction is the exponential decay per second. 6 is a short M3-like
// coast: about 400ms to a stop from a fast flick.
const flingFriction = 6.0

// flingMaxSpeed caps a coast at flingMaxSpeed/flingFriction logical pixels,
// about 430, so a hard flick glides without throwing the content past what the
// reader aimed at.
const flingMaxSpeed = 2600.0

// tickFling advances a coasting scroll and reports whether the loop must keep
// drawing. It stops at the end of the content instead of bouncing.
func (i *interactor) tickFling(dt float64) bool {
	if i.flingNode == nil || i.flingV == 0 {
		return false
	}
	panX, panY := 0.0, 0.0
	if i.flingAxis == tree.AxisX {
		panX = i.flingV * dt
	} else {
		panY = i.flingV * dt
	}
	// A stop container refuses to coast past its next snap point: the coast is
	// cut short there and the settle below takes over.
	if !math.IsInf(i.flingLimit, 1) {
		b := i.flingNode.Base()
		room := i.flingLimit - b.ScrollOffsetFor(i.flingAxis)
		if i.flingAxis == tree.AxisX && math.Abs(panX) >= math.Abs(room) {
			panX, i.flingV = room, 0
		}
		if i.flingAxis == tree.AxisY && math.Abs(panY) >= math.Abs(room) {
			panY, i.flingV = room, 0
		}
	}
	last, _, _ := scrollChain(i.flingNode, panX, panY)
	node, axis := i.flingNode, i.flingAxis
	i.flingV *= math.Exp(-flingFriction * dt)
	// Hitting an edge kills the momentum; otherwise the offset would keep
	// asking for frames while nothing moves. The chain hands a coast that
	// reaches the end of a child to the page above it.
	if last == nil || math.Abs(i.flingV) < 20 {
		i.flingNode = nil
		i.flingV = 0
		i.flingLimit = math.Inf(1)
		if last != nil {
			node = last
		}
		i.settleSnap(node, axis)
		return false
	}
	i.flingNode = last
	i.showScrollbar(last)
	i.markDirty()
	return true
}

// snapDur is how long a scroll takes to settle onto a snap point.
const snapDur = 0.18

// settleSnap eases n onto the snap point nearest its current offset, when the
// container snaps and the point counts for its type.
func (i *interactor) settleSnap(n tree.Node, axis tree.Axis) {
	if n == nil {
		return
	}
	b := n.Base()
	if !b.Snapping() {
		return
	}
	if axis == tree.AxisNone || axis == tree.AxisBoth {
		axis = snapAxisOf(b)
	}
	to, ok := b.SnapOffset(axis, b.ScrollOffsetFor(axis))
	if !ok {
		return
	}
	i.startSnap(n, axis, to)
}

// startSnap begins the eased move to one snap point. A move shorter than half a
// pixel is not worth a frame.
func (i *interactor) startSnap(n tree.Node, axis tree.Axis, to float64) {
	from := n.Base().ScrollOffsetFor(axis)
	if math.Abs(to-from) < 0.5 {
		return
	}
	i.snapNode, i.snapAxis = n, axis
	i.snapFrom, i.snapTo = from, to
	i.snapT, i.snapDur = 0, snapDur
	i.markDirty()
}

// tickSnap advances a settle and reports whether another frame is needed.
func (i *interactor) tickSnap(dt float64) bool {
	n := i.snapNode
	if n == nil {
		return false
	}
	i.snapT += dt
	p := min(i.snapT/i.snapDur, 1)
	off := i.snapFrom + (i.snapTo-i.snapFrom)*Standard(p)
	n.Base().SetScrollOffsetForBy(i.snapAxis, off, true)
	if p >= 1 {
		i.snapNode = nil
	}
	i.markDirty()
	return true
}

// snapAxisOf picks the axis a settle uses for a container that scrolls both
// ways, where the vertical one is the page's.
func snapAxisOf(b *tree.NodeBase) tree.Axis {
	if b.ScrollAxis() == tree.AxisX {
		return tree.AxisX
	}
	return tree.AxisY
}

// dragScroll follows the pointer while a press inside a scroll area moves. It
// reports whether it consumed the move, which also suppresses hover.
func (i *interactor) dragScroll(x, y float64) bool {
	n := i.scrollNode
	if n == nil {
		return false
	}
	dx, dy := x-i.dragLastX, y-i.dragLastY
	i.dragLastX, i.dragLastY = x, y
	now := time.Now()
	dt := now.Sub(i.dragMoveAt).Seconds()
	i.dragMoveAt = now
	if !i.scrolled {
		if math.Abs(x-i.dragFromX) < 4 && math.Abs(y-i.dragFromY) < 4 {
			return false
		}
		// Past the slop: this is a scroll, not a click. A drag locks to the
		// axis the hand moved along, the way touch scrolling does; a two-axis
		// table takes both, because that is the one surface where a diagonal
		// pull is meant literally.
		i.scrolled = true
		i.dragAxis = tree.AxisNone
		if n.Base().ScrollAxis() != tree.AxisBoth {
			i.dragAxis = tree.AxisX
			if math.Abs(y-i.dragFromY) > math.Abs(x-i.dragFromX) {
				i.dragAxis = tree.AxisY
			}
		}
		if target := i.pressed; target != nil {
			target.Base().SetStatePressed(false)
			target.Base().MarkDirty(tree.DirtyPaint)
			if c := comp(target); c != nil && c.Pressed {
				c.Pressed = false
			}
		}
		i.pressed = nil
		i.dragging = false
	}
	// Dragging pulls the content with the hand, and it chains to the page the
	// same way the wheel does, so the pointer never sticks at a child's end.
	// The cross-axis part of the movement is dropped: a hand that drags a
	// carousel sideways also moves a few pixels down, and that must not walk
	// the page under it.
	i.snapNode = nil
	panX, panY := -dx, -dy
	if i.dragAxis == tree.AxisX {
		panY = 0
	} else if i.dragAxis == tree.AxisY {
		panX = 0
	}
	if i.windowRTL() && panX != 0 {
		panX = -panX
	}
	// A RefreshIndicator owns a downward pull at the top of its own scrollable
	// before the chain can hand the drag to an outer page scroller.
	if i.dragAxis == tree.AxisY {
		if i.refreshPull != nil ||
			(panY < 0 && scrollsVertically(n) && n.Base().ScrollOffsetFor(tree.AxisY) <= 0.5) {
			if i.pullRefresh(n, panY) {
				i.flingNode, i.flingV = nil, 0
				i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
				i.dragVel, i.dragVelAt = 0, time.Time{}
				return i.scrolled
			}
		}
	}
	last, _, axis := scrollChain(n, panX, panY)
	if last == nil {
		i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
		i.dragVel, i.dragVelAt = 0, time.Time{}
		if i.pullRefresh(n, panY) {
			return i.scrolled
		}
		// Nothing moved: the drag is pulling past an edge, and the glow at that
		// edge is what answers it.
		i.pullEdge(n, panX, panY)
		return i.scrolled
	}
	if i.overscrollNode != nil {
		i.overscrollNode.Base().ClearOverscroll()
		i.overscrollNode = nil
	}
	i.flingNode, i.flingV = nil, 0
	// Track the hand's pan velocity (logical px/s along the locked axis) so a
	// release coasts with the same direction the drag was moving.
	if dt <= 0 {
		dt = 1.0 / 120
	} else if dt > 0.12 {
		dt = 1.0 / 120
		i.dragVel = 0
	}
	pan := panY
	if axis == tree.AxisX || (axis == tree.AxisNone && i.dragAxis == tree.AxisX) {
		pan = panX
	}
	sample := pan / dt
	if i.dragVel == 0 {
		i.dragVel = sample
	} else {
		alpha := 1 - math.Exp(-dt/0.045)
		i.dragVel += (sample - i.dragVel) * alpha
	}
	i.dragVelAt = now
	i.scrollLast = last
	i.scrollLastAxis = axis
	if i.scrollLastAxis == tree.AxisNone {
		i.scrollLastAxis = i.dragAxis
	}
	i.showScrollbar(last)
	return true
}

// terminalCellAt maps a window point to a terminal cell.
func (i *interactor) terminalCellAt(term *tree.Terminal, x, y float64) (row, col int, ok bool) {
	cw, ch := term.CellSize()
	if cw <= 0 || ch <= 0 {
		return 0, 0, false
	}
	r := absoluteRect(term)
	pad := term.Base().PaddingEdges()
	x -= r.X + pad.Left
	y -= r.Y + pad.Top
	if x < 0 || y < 0 {
		return 0, 0, false
	}
	grid := term.Grid()
	col, row = int(x/cw), int(y/ch)
	if col >= grid.Cols {
		col = grid.Cols - 1
	}
	if row >= grid.Rows {
		row = grid.Rows - 1
	}
	if col < 0 || row < 0 {
		return 0, 0, false
	}
	return row, col, true
}

// terminalAt returns the terminal at or above n.
func terminalAt(n tree.Node) *tree.Terminal {
	for n != nil {
		if t, ok := n.(*tree.Terminal); ok {
			return t
		}
		n = n.Base().Parent()
	}
	return nil
}

// codeAt returns the Code block at or above n.
func codeAt(n tree.Node) *tree.Code {
	for n != nil {
		if c, ok := n.(*tree.Code); ok {
			return c
		}
		n = n.Base().Parent()
	}
	return nil
}

// scrollableAt returns the nearest node at or above n that scrolls.
func scrollableAt(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if n.Base().ScrollAxis() != tree.AxisNone {
			return n
		}
	}
	return nil
}

// scrollbarAt finds the visible scrollbar thumb under the pointer. The thumb is
// only 4dp wide, so the grab area is padded by 8dp on each side across the axis:
// easy to hit without stealing presses from content further in.
func (i *interactor) scrollbarAt(x, y float64) (tree.Node, tree.Axis, tree.Rect) {
	if i.tree.Root == nil {
		return nil, tree.AxisNone, tree.Rect{}
	}
	var (
		found  tree.Node
		foundA tree.Axis
		inner  tree.Rect
	)
	var walk func(b *tree.NodeBase, ox, oy float64, clip tree.Rect)
	walk = func(b *tree.NodeBase, ox, oy float64, clip tree.Rect) {
		if !b.Visible() || found != nil {
			return
		}
		br := b.Bounds()
		ox += br.X
		oy += br.Y
		box := tree.Rect{X: ox, Y: oy, W: br.W, H: br.H}
		innerBox := b.ScrollClip(box)
		kidClip := clip
		if b.ClipsChildren() {
			kidClip = intersectRect(clip, innerBox)
		}
		kids := b.PaintOrder()
		// Children first, so a nested area's bar wins over the page's.
		for n := len(kids) - 1; n >= 0 && found == nil; n-- {
			kb := kids[n].Bounds()
			kx, ky := b.ChildScrollShift(kids[n])
			kb.X += kx
			kb.Y += ky
			walk(kids[n], ox, oy, b.ChildClip(kids[n], box, kidClip))
		}
		if found != nil || b.ScrollAxis() == tree.AxisNone || !b.ScrollbarVisible() {
			return
		}
		view := b.ScrollViewport(box)
		// The vertical thumb is painted last, so it wins where they cross.
		for _, axis := range [...]tree.Axis{tree.AxisY, tree.AxisX} {
			thumb, ok := b.ScrollbarThumbFor(view, axis)
			if !ok {
				continue
			}
			const pad = 8.0
			hit := thumb
			if axis == tree.AxisX {
				hit.Y -= pad
				hit.H += pad * 2
			} else {
				hit.X -= pad
				hit.W += pad * 2
			}
			if hit.Contains(x, y) && clip.Contains(x, y) {
				found, foundA, inner = b.Node(), axis, innerBox
				return
			}
		}
	}
	walk(i.tree.Root.Base(), 0, 0, tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()})
	return found, foundA, inner
}

// dragScrollbar moves the grabbed thumb with the pointer. The thumb is the
// handle, so the content follows it 1:1 over the track instead of by a delta.
func (i *interactor) dragScrollbar(x, y float64) {
	n := i.scrollbar
	if n == nil {
		return
	}
	b := n.Base()
	thumb, ok := b.ScrollbarThumbFor(i.scrollbarIn, i.scrollbarAxis)
	if !ok {
		return
	}
	var track, pos float64
	if i.scrollbarAxis == tree.AxisX {
		track = i.scrollbarIn.W - thumb.W
		pos = x - i.scrollbarGrab - i.scrollbarIn.X
	} else {
		track = i.scrollbarIn.H - thumb.H
		pos = y - i.scrollbarGrab - i.scrollbarIn.Y
	}
	if track <= 0 {
		return
	}
	frac := pos / track
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	if i.scrollbarAxis == tree.AxisX && b.RTL() {
		frac = 1 - frac
	}
	b.SetScrollOffsetForBy(i.scrollbarAxis, frac*b.ScrollMaxFor(i.scrollbarAxis), true)
	i.flingNode, i.flingV = nil, 0
	i.showScrollbar(n)
	i.markDirty()
}

// Pinch zooms a map under the pointer. SDL reports a relative scale and no
// position, so the pointer is the anchor: on a trackpad that is where the
// gesture is aimed.
func (i *interactor) Pinch(scale float64) {
	if scale <= 0 || scale == 1 {
		return
	}
	m := mapAt(i.hit(i.cursorX, i.cursorY))
	if m == nil || m.DisableZoom.Get() {
		return
	}
	ar := absoluteRect(m)
	m.ZoomAt(i.cursorX-ar.X, i.cursorY-ar.Y, math.Log2(scale))
	i.markDirty()
}

// scrollbarAreaAt returns the node whose scrollbar the pointer is over: a Code
// block draws its own bar, otherwise the nearest scrolling container.
func scrollbarAreaAt(hit tree.Node) tree.Node {
	if code := codeAt(hit); code != nil {
		return code
	}
	return scrollableAt(hit)
}

// PointerTouch tells the UI whether pointer events come from a touch screen or
// a hovering mouse, so a touch tap does not leave the pointer hovered over a
// scroll area forever.
func (i *interactor) PointerTouch(touch bool) {
	i.pointerTouch = touch
	if touch && i.hoverScroll != nil {
		i.hoverScroll.Base().SetScrollbarHover(false)
		i.hoverScroll = nil
		i.markDirty()
	}
}

// updateScrollHover keeps the area under the pointer marked, so its bar is up
// while the pointer is inside and fades on the grace period after it leaves.
func (i *interactor) updateScrollHover(hit tree.Node) {
	if i.pointerTouch {
		return
	}
	hover := scrollbarAreaAt(hit)
	if hover == i.hoverScroll {
		return
	}
	if i.hoverScroll != nil {
		i.hoverScroll.Base().SetScrollbarHover(false)
		i.showScrollbar(i.hoverScroll)
	}
	i.hoverScroll = hover
	if hover != nil {
		hover.Base().SetScrollbarHover(true)
		i.showScrollbar(hover)
	}
}

// showScrollbar starts the grace period and asks for one repaint when it ends,
// so an auto-hiding bar disappears even if nothing else changes.
func (i *interactor) showScrollbar(n tree.Node) {
	if n == nil {
		return
	}
	n.Base().ShowScrollbar()
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	if i.hideTimer == nil {
		i.hideTimer = time.AfterFunc(tree.ScrollbarHideDelay, i.scrollbarHideTick)
	} else {
		i.hideTimer.Stop()
		i.hideTimer.Reset(tree.ScrollbarHideDelay)
	}
}

// scrollbarHideTick requests the repaint that clears a scrollbar after its
// grace period. One timer is kept and reset, so dragging a scrollable does not
// allocate a timer and closure for every pointer move.
func (i *interactor) scrollbarHideTick() {
	if i.app != nil {
		i.app.Post(func() { i.markDirty() })
	}
}

// MouseLeave clears the hovered area when the pointer leaves the window.
func (i *interactor) MouseLeave() {
	i.pointerInside = false
	i.event("MouseLeave")
	// The pointer left while holding a button over the view: the release will
	// not arrive, so do not let it swallow the next one.
	i.app.pressWebview = nil
	if i.hoverScroll != nil {
		i.hoverScroll.Base().SetScrollbarHover(false)
		i.showScrollbar(i.hoverScroll)
		i.hoverScroll = nil
	}
	i.updateCodeHover(nil, 0, 0)
	i.updateKbdHover(nil, 0, 0)
	i.hover = nil
	if len(i.mouseNodes) > 0 {
		ev := tree.MouseEvent{X: i.cursorX, Y: i.cursorY}
		for _, g := range i.mouseNodes {
			g.MouseLeave.Emit(ev)
		}
		i.mouseNodes = i.mouseNodes[:0]
	}
	i.cancelDrag()
	i.markDirty()
}
