package ui

import (
	"math"

	"github.com/goi-gui/goi/internal/tree"
)

// armDrag records the Draggable under a press. A press outside its marked
// GestureDetector does nothing when the Draggable has one, so a card can keep
// scroll and click areas outside its handle.
func (i *interactor) armDrag(hit tree.Node, x, y float64) {
	i.dragCandidate = nil
	d := draggableAt(hit)
	if d == nil || d.Disabled.Get() || !dragHandleAllows(d, hit) {
		return
	}
	i.dragCandidate = d
	i.dragNode = d
	i.dragStartX, i.dragStartY = x, y
	// A press that can become a drag owns the movement: the list must not
	// scroll under it in the slop phase.
	i.scrollNode = nil
	i.scrolled = false
}

// draggableAt returns the nearest Draggable at or above n.
func draggableAt(n tree.Node) *tree.Draggable {
	for ; n != nil; n = n.Base().Parent() {
		if d, ok := n.(*tree.Draggable); ok {
			return d
		}
	}
	return nil
}

// dragHandleAllows reports whether hit may start a drag for d. A Draggable with
// no marked detector is grabbed anywhere; with one, only inside a marked
// detector.
func dragHandleAllows(d *tree.Draggable, hit tree.Node) bool {
	marked := false
	var walk func(*tree.NodeBase)
	walk = func(b *tree.NodeBase) {
		if marked || b == nil {
			return
		}
		if g, ok := b.Node().(*tree.GestureDetector); ok && g.DragHandle.Get() {
			marked = true
			return
		}
		for _, k := range b.Kids() {
			walk(k)
		}
	}
	walk(d.Base())
	if !marked {
		return true
	}
	for n := hit; n != nil && n != d; n = n.Base().Parent() {
		if g, ok := n.(*tree.GestureDetector); ok && g.DragHandle.Get() {
			return true
		}
	}
	return false
}

// dragMove advances a press that may become, or already is, a drag. It reports
// whether it consumed the move. A candidate consumes the slop phase so a scroll
// view under the handle does not start scrolling first.
func (i *interactor) dragMove(x, y float64) bool {
	if i.dragCandidate == nil {
		return false
	}
	if !i.dragActive {
		if math.Hypot(x-i.dragStartX, y-i.dragStartY) < gestureSlop {
			return true
		}
		i.startDrag(x, y)
	}
	d := i.tree.Drag()
	d.X, d.Y = x, y
	i.updateDragTarget(x, y)
	i.markDirty()
	return true
}

// startDrag lifts the candidate: it records the grab offset, emits the start
// event and clears the click press so a release does not also activate the card.
func (i *interactor) startDrag(x, y float64) {
	d := i.dragCandidate
	if d == nil || i.dragActive {
		return
	}
	r := absoluteRect(d)
	i.dragActive = true
	state := i.tree.Drag()
	state.Active = true
	state.Files = false
	state.Source = d
	state.Data = d.Data.Get()
	state.X, state.Y = x, y
	state.GrabX, state.GrabY = x-r.X, y-r.Y
	state.Target = nil
	state.Index = -1
	d.Start.Emit(tree.DragEvent{Data: state.Data, Source: d, X: x, Y: y})
	i.clearPressForDrag()
	i.markDirty()
}

// clearPressForDrag drops the press state a click would have used. The ripple
// may finish on its own; it is feedback, not an action.
func (i *interactor) clearPressForDrag() {
	if i.pressed != nil {
		i.pressed.Base().SetStatePressed(false)
		i.pressed.Base().MarkDirty(tree.DirtyPaint)
	}
	i.pressed = nil
	i.dragging = false
}

// updateDragTarget resolves the drop target under the pointer. Inside the
// source's own Flex it also emits live reorder steps, which is what makes the
// rows move under the pointer before the release.
func (i *interactor) updateDragTarget(x, y float64) {
	state := i.tree.Drag()
	target, index, ok := i.dropTargetAt(i.hit(x, y), state.Source, x, y, false)
	if !ok {
		target, index = nil, -1
	}
	i.setDragTarget(target, tree.DragEvent{Data: state.Data, Source: state.Source, Target: target, Index: index, X: x, Y: y})
	state.Target, state.Index = target, index
}

// setDragTarget emits leave and enter once when the target changes and marks the
// old and new boxes dirty so the default highlight follows.
func (i *interactor) setDragTarget(target tree.Node, ev tree.DragEvent) {
	if i.dragLast == target {
		return
	}
	if old, ok := i.dragLast.(*tree.DropTarget); ok {
		old.Leave.Emit(ev)
		old.Base().MarkDirty(tree.DirtyPaint)
	}
	if old, ok := i.dragLast.(*tree.Flex); ok {
		old.Base().MarkDirty(tree.DirtyPaint)
	}
	if next, ok := target.(*tree.DropTarget); ok {
		next.Enter.Emit(ev)
		next.Base().MarkDirty(tree.DirtyPaint)
	}
	if fl, ok := target.(*tree.Flex); ok {
		fl.Base().MarkDirty(tree.DirtyPaint)
	}
	i.dragLast = target
}

// dropTargetAt walks up from the pointer to the first Flex or DropTarget that
// accepts this drag. files selects an operating-system file drag, which never
// matches an internal target.
func (i *interactor) dropTargetAt(hit, source tree.Node, x, y float64, files bool) (tree.Node, int, bool) {
	for n := hit; n != nil; n = n.Base().Parent() {
		switch t := n.(type) {
		case *tree.DropTarget:
			if files {
				if tree.AcceptsFiles(t.Accepts.Get()) && t.DropFile.Len() > 0 {
					return n, -1, true
				}
				continue
			}
			if tree.AcceptsInternal(t.Accepts.Get()) && t.Drop.Len() > 0 {
				return n, -1, true
			}
		case *tree.Flex:
			if files {
				if !tree.AcceptsFiles(t.Accepts.Get()) || t.DropFile.Len() == 0 {
					continue
				}
				return n, flexIndex(t, nil, x, y), true
			}
			if !tree.AcceptsInternal(t.Accepts.Get()) {
				continue
			}
			same := source != nil && source.Base().Parent() == t
			if same && t.Move.Len() > 0 {
				from := flexIndexOf(t, source)
				to := flexIndex(t, source, x, y)
				if from >= 0 && to != from {
					t.Move.Emit(tree.ReorderEvent{From: from, To: to})
				}
				return n, to, true
			}
			if t.Drop.Len() > 0 {
				return n, flexIndex(t, source, x, y), true
			}
			if same {
				return n, flexIndex(t, source, x, y), true
			}
		}
	}
	return nil, -1, false
}

// flexIndex is the insertion slot among a Flex's direct Draggable children,
// with the dragged source removed from the count. Counting the other rows
// above the pointer is what keeps a drag from oscillating at a midpoint.
func flexIndex(f *tree.Flex, source tree.Node, x, y float64) int {
	horizontal := f.Direction.Get() == "row"
	to := 0
	for _, k := range f.Base().Kids() {
		if !k.Visible() || k.Node() == source {
			continue
		}
		if _, ok := k.Node().(*tree.Draggable); !ok {
			continue
		}
		r := absoluteRect(k.Node())
		if horizontal {
			if x > r.X+r.W/2 {
				to++
			}
		} else if y > r.Y+r.H/2 {
			to++
		}
	}
	return to
}

// flexIndexOf returns the source's index among the Flex's direct Draggable
// children, or -1 when it is not one of them.
func flexIndexOf(f *tree.Flex, source tree.Node) int {
	if source == nil {
		return -1
	}
	index := 0
	for _, k := range f.Base().Kids() {
		if !k.Visible() {
			continue
		}
		if _, ok := k.Node().(*tree.Draggable); !ok {
			continue
		}
		if k.Node() == source {
			return index
		}
		index++
	}
	return -1
}

// finishDrag releases the drag. dropped false is an Escape or a pointer that
// left the window; the start/end pair still fires, but no drop does.
func (i *interactor) finishDrag(dropped bool) {
	state := i.tree.Drag()
	source := state.Source
	if !i.dragActive {
		i.dragCandidate = nil
		i.dragNode = nil
		return
	}
	if dropped {
		target := state.Target
		ev := tree.DragEvent{Data: state.Data, Source: source, Target: target, Index: state.Index, X: state.X, Y: state.Y}
		switch t := target.(type) {
		case *tree.DropTarget:
			if tree.AcceptsInternal(t.Accepts.Get()) && t.Drop.Len() > 0 {
				t.Drop.Emit(ev)
			}
		case *tree.Flex:
			if !tree.AcceptsInternal(t.Accepts.Get()) || t.Drop.Len() == 0 {
				break
			}
			// A drop back onto the source list is the onMove path; a second
			// onDrop would reorder the same item twice.
			if source == nil || source.Base().Parent() != t || t.Move.Len() == 0 {
				t.Drop.Emit(ev)
			}
		}
	}
	if d, ok := source.(*tree.Draggable); ok {
		d.End.Emit(tree.DragEvent{Data: state.Data, Source: source, X: state.X, Y: state.Y})
	}
	i.setDragTarget(nil, tree.DragEvent{Source: source})
	*state = tree.DragState{}
	i.dragCandidate = nil
	i.dragNode = nil
	i.dragActive = false
	i.clearGesture()
	i.markDirty()
}

// cancelDrag ends a drag without a drop.
func (i *interactor) cancelDrag() {
	if i.dragCandidate == nil && !i.dragActive {
		return
	}
	i.finishDrag(false)
}

// clearGesture drops the detector state a drag consumed, so the release cannot
// also become a click or leave a long-press timer armed.
func (i *interactor) clearGesture() {
	i.stopGestureTimer()
	i.gesture = nil
	i.gestureNode = nil
	i.gestureDown = false
	i.gesturePanned = false
	i.gestureLong = false
}

// DropBegin starts an operating-system file drag. SDL sends it before the file
// events; the paths arrive one at a time and the complete event releases them.
func (i *interactor) DropBegin() {
	i.fileDrag = true
	i.filePaths = i.filePaths[:0]
	i.fileText = ""
	i.tree.Drag().Active = false
	i.tree.Drag().Target = nil
}

// DropPosition moves the file drag highlight.
func (i *interactor) DropPosition(x, y float64) {
	i.fileX, i.fileY = x, y
	i.updateFileTarget()
}

// DropFile records one path from the operating system.
func (i *interactor) DropFile(path string) {
	i.filePaths = append(i.filePaths, path)
}

// DropText keeps the text half of SDL's drop event. The first version delivers
// files; a text drop is carried so a target can still be added later.
func (i *interactor) DropText(text string) {
	i.fileText = text
}

// updateFileTarget highlights the Flex or DropTarget under the file drag.
func (i *interactor) updateFileTarget() {
	target, index, ok := i.dropTargetAt(i.hit(i.fileX, i.fileY), nil, i.fileX, i.fileY, true)
	if !ok {
		target, index = nil, -1
	}
	state := i.tree.Drag()
	state.Active = ok
	state.Files = true
	state.Source = nil
	state.Target, state.Index = target, index
	state.X, state.Y = i.fileX, i.fileY
	i.setDragTarget(target, tree.DragEvent{Target: target, Index: index, X: i.fileX, Y: i.fileY})
	i.markDirty()
}

// DropComplete delivers the collected files. A target with an onDropFile handler
// receives one event per path; otherwise the window's global handler does.
func (i *interactor) DropComplete() {
	state := i.tree.Drag()
	target := state.Target
	index := state.Index
	x, y := i.fileX, i.fileY
	for _, path := range i.filePaths {
		ev := tree.DropFileEvent{Path: path, X: x, Y: y, Target: target}
		switch t := target.(type) {
		case *tree.DropTarget:
			if t.DropFile.Len() > 0 {
				t.DropFile.Emit(ev)
				continue
			}
		case *tree.Flex:
			if t.DropFile.Len() > 0 {
				ev.Index = index
				t.DropFile.Emit(ev)
				continue
			}
		}
		if i.app != nil && i.app.win != nil {
			i.app.win.dropFiles.Emit(ev)
		}
	}
	i.fileDrag = false
	i.filePaths = i.filePaths[:0]
	i.fileText = ""
	i.setDragTarget(nil, tree.DragEvent{})
	*state = tree.DragState{}
	i.markDirty()
}

// dragAutoScroll keeps a list moving while the pointer rests near its edge. It
// runs from tick, so a held pointer keeps scrolling without another move event.
func (i *interactor) dragAutoScroll(dt float64) bool {
	if !i.dragActive && !i.fileDrag {
		return false
	}
	x, y := i.cursorX, i.cursorY
	if i.fileDrag {
		x, y = i.fileX, i.fileY
	}
	hit := i.hit(x, y)
	n := scrollableAt(hit)
	if n == nil && i.dragNode != nil {
		n = scrollableAt(i.dragNode)
	}
	if n == nil {
		return false
	}
	r := absoluteRect(n)
	const margin = 32.0
	const speed = autoScrollPx
	var delta float64
	axis := n.Base().ScrollAxis()
	if axis == tree.AxisBoth {
		axis = tree.AxisY
	}
	if axis == tree.AxisX {
		switch {
		case x < r.X+margin:
			delta = -speed * dt * (1 - (x-r.X)/margin)
		case x > r.Right()-margin:
			delta = speed * dt * (1 - (r.Right()-x)/margin)
		}
	} else {
		switch {
		case y < r.Y+margin:
			delta = -speed * dt * (1 - (y-r.Y)/margin)
		case y > r.Bottom()-margin:
			delta = speed * dt * (1 - (r.Bottom()-y)/margin)
		}
	}
	if delta == 0 {
		return false
	}
	off := n.Base().ScrollOffsetFor(axis)
	next := off + delta
	if max := n.Base().ScrollMaxFor(axis); next > max {
		next = max
	}
	if next < 0 {
		next = 0
	}
	if next == off {
		return false
	}
	n.Base().SetScrollOffsetForBy(axis, next, true)
	if i.dragActive {
		i.updateDragTarget(x, y)
	} else {
		i.updateFileTarget()
	}
	i.markDirty()
	return true
}
