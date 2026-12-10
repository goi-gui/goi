package paint

import "github.com/goi-gui/goi/internal/tree"

// dragFinish copies the dragged subtree's ops into a floating ghost and leaves
// the source in place, faded. The copy is taken after the node's own transforms
// so the ghost matches what is on screen, then translated by the pointer and
// given the window as its clip, so a scroll viewport or a card does not cut it.
func (l *List) dragFinish(b *tree.NodeBase, r tree.Rect, from int) {
	d := l.drag
	if d == nil || !d.Active || d.Files || d.Source == nil || b != d.Source.Base() || from >= len(l.Ops) {
		return
	}
	dx := float32(d.X - (r.X + d.GrabX))
	dy := float32(d.Y - (r.Y + d.GrabY))
	ghost := append([]Op(nil), l.Ops[from:]...)
	for i := range ghost {
		op := &ghost[i]
		op.Rect[0] += dx
		op.Rect[1] += dy
		op.TextX += dx
		op.TextY += dy
		if op.ClipBox[2] != 0 || op.ClipBox[3] != 0 {
			op.ClipBox[0] += dx
			op.ClipBox[1] += dy
		}
		op.PivotX += dx
		op.PivotY += dy
		op.Clip = clipArr(l.window)
		op.ClipRadius = 0
		op.ClipBox = [4]float32{}
	}
	l.dragOps = append(l.dragOps, ghost...)
	// The source stays as a placeholder for the row that is following the
	// pointer. A design that hides it entirely can set visible: false itself.
	l.applyOpacity(from, 0.35)
}

// paintDragTarget draws the default target highlight: a faint primary wash and
// a two-pixel outline. A design that wants its own feedback can also subscribe
// to onDragEnter/onDragLeave and change a property.
func (l *List) paintDragTarget(b *tree.NodeBase, r tree.Rect, clip tree.Rect) {
	d := l.drag
	if d == nil || !d.Active || d.Target == nil || b != d.Target.Base() {
		return
	}
	if r.W <= 0 || r.H <= 0 || l.Theme == nil {
		return
	}
	primary := l.Theme.Colors.Primary
	l.fillRect(r, scaleAlpha(primary, 0.08), 8, primary, 2, clip)
}
