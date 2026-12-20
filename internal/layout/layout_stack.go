// Package layout computes a rectangle for every node. It is pure: no GPU, no
// windowing, no globals, so it runs in headless tests.
//
// The model is a small subset of flexbox: Column stacks vertically, Row lays out
// horizontally, Stack and Window overlay. Children may declare a fixed size, a
// flex grow factor, or nothing (auto). Material 3 components report their own
// intrinsic size through m3.MetricsFor.
package layout

import (
	"github.com/goi-gui/goi/internal/tree"
)

// centeredChildren places every child at its own size in the middle of the box,
// which is what a progress ring's icon or label wants.
func (e *Engine) centeredChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	for _, k := range kids {
		mw, mh := e.natural(k, w, h)
		if v := k.Width(); v >= 0 {
			mw = v
		}
		if v := k.Height(); v >= 0 {
			mh = v
		}
		x := insetL + (w-mw)/2
		y := insetT + (h-mh)/2
		k.SetBounds(tree.Rect{X: x, Y: y, W: mw, H: mh})
		e.children(k, mw, mh)
	}
}

// equalRow gives each child an equal share of the row, which is what
// navigation bars and tab bars do.
func (e *Engine) equalRow(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX, offsetY float64) {
	n := float64(len(kids))
	if n == 0 {
		return
	}
	w := availW / n
	start := offsetX
	for _, k := range kids {
		k.ResolveSize(availW, availH)
		if v := k.Width(); v >= 0 {
			w = v
		}
		h := availH
		if v := k.Height(); v >= 0 {
			h = v
		}
		x := offsetX
		if e.rtl {
			x = start + availW - (x - start) - w
		}
		k.SetBounds(tree.Rect{X: x, Y: offsetY, W: w, H: h})
		e.children(k, w, h)
		offsetX += w
	}
}

// stackChildren overlays every visible child, defaulting each to fill the
// parent. Window uses it so a dialog can cover the content.
func (e *Engine) stackChildren(b *tree.NodeBase, w, h, insetL, insetT, insetR, insetB float64) {
	// An overlay has no flow direction of its own, so it borrows the Column
	// convention: the main axis runs down, the cross axis across.
	cross, main := "start", "start"
	if c, ok := containerKind(b); ok {
		cross, main = c.CrossAlign.Get(), c.MainAlign.Get()
	}
	if e.rtl {
		switch cross {
		case "start":
			cross = "end"
		case "end":
			cross = "start"
		}
	}
	for _, k := range b.Kids() {
		if !k.TakesSpace() {
			continue
		}
		innerW, innerH := maxf(w-insetL-insetR, 0), maxf(h-insetT-insetB, 0)
		if k.Node().Kind() == "Positioned" {
			r := e.positionedFrame(k, innerW, innerH, insetL, insetT, cross, main)
			k.SetBounds(r)
			e.children(k, r.W, r.H)
			continue
		}
		mw, mh := e.natural(k, innerW, innerH)
		cw, ch := mw, mh
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		// Stack and Window overlay: an undeclared child fills the area, which
		// is what a background or a dialog expects.
		if k.Width() < 0 {
			cw = innerW
		}
		if k.Height() < 0 {
			ch = innerH
		}
		a, b2 := k.AlignSelf(), k.AlignSelf()
		if a == "" {
			a, b2 = cross, main
		}
		me := k.MarginEdges()
		r := tree.Rect{
			X: insetL + crossAlign(a, innerW, cw) + me.Left,
			Y: insetT + crossAlign(b2, innerH, ch) + me.Top,
			W: cw,
			H: ch,
		}
		k.SetBounds(r)
		e.children(k, cw, ch)
	}
}

// positionedFrame places a Positioned child in a Stack content box. A negative
// offset is auto: the declared or intrinsic size is used and the Stack's align
// decides where the box sits. left+right (or top+bottom) without a declared
// size stretches the box between the two edges.
func (e *Engine) positionedFrame(k *tree.NodeBase, availW, availH, offsetX, offsetY float64, cross, main string) tree.Rect {
	p, ok := k.Node().(*tree.Positioned)
	if !ok {
		return tree.Rect{X: offsetX, Y: offsetY, W: availW, H: availH}
	}
	w, h := e.natural(k, availW, availH)
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	left, top, right, bottom := p.Left.Get(), p.Top.Get(), p.Right.Get(), p.Bottom.Get()
	hasLeft, hasTop := p.Left.Written(), p.Top.Written()
	hasRight, hasBottom := p.Right.Written(), p.Bottom.Written()

	x := 0.0
	switch {
	case hasLeft && hasRight && k.Width() < 0:
		w = maxf(availW-left-right, 0)
		x = left
	case hasLeft:
		x = left
	case hasRight:
		x = availW - right - w
	default:
		if cross == "stretch" && k.Width() < 0 {
			w = availW
		} else {
			x = crossAlign(cross, availW, w)
		}
	}

	y := 0.0
	switch {
	case hasTop && hasBottom && k.Height() < 0:
		h = maxf(availH-top-bottom, 0)
		y = top
	case hasTop:
		y = top
	case hasBottom:
		y = availH - bottom - h
	default:
		if main == "stretch" && k.Height() < 0 {
			h = availH
		} else {
			y = crossAlign(main, availH, h)
		}
	}

	// A translate is the enter/exit animation offset, applied after anchoring.
	if v := p.TranslateX.Get(); v != 0 {
		x += v
	}
	if v := p.TranslateY.Get(); v != 0 {
		y += v
	}

	// Margin shrinks the box and shifts it inward, like everywhere else.
	me := k.MarginEdges()
	return tree.Rect{
		X: offsetX + x + me.Left,
		Y: offsetY + y + me.Top,
		W: maxf(w-me.Left-me.Right, 0),
		H: maxf(h-me.Top-me.Bottom, 0),
	}
}

// positionedExtent is how much room a Positioned child takes from its Stack's
// auto size: the anchored edges plus its own size.
func (e *Engine) positionedExtent(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	p, ok := k.Node().(*tree.Positioned)
	if !ok {
		return e.natural(k, availW, availH)
	}
	w, h := e.natural(k, availW, availH)
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	left, top, right, bottom := p.Left.Get(), p.Top.Get(), p.Right.Get(), p.Bottom.Get()
	switch {
	case p.Left.Written() && p.Right.Written() && k.Width() < 0:
		w = left + right
	case p.Left.Written():
		w += left
	case p.Right.Written():
		w += right
	}
	switch {
	case p.Top.Written() && p.Bottom.Written() && k.Height() < 0:
		h = top + bottom
	case p.Top.Written():
		h += top
	case p.Bottom.Written():
		h += bottom
	}
	me := k.MarginEdges()
	return w + me.Left + me.Right, h + me.Top + me.Bottom
}
