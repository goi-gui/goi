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

// drawerNatural measures the content only: the drawer floats over it and takes
// no room in the flow.
func (e *Engine) drawerNatural(k *tree.NodeBase, dw *tree.DrawerWrapper, availW, availH float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	innerW := maxf(availW-pe.Left-pe.Right-be.Left-be.Right, 0)
	innerH := maxf(availH-pe.Top-pe.Bottom-be.Top-be.Bottom, 0)
	var w, h float64
	for _, c := range visibleChildren(k) {
		if dw.SideOf(c) != "" {
			continue
		}
		cw, ch := e.natural(c, innerW, innerH)
		if v := c.Width(); v >= 0 {
			cw = v
		}
		if v := c.Height(); v >= 0 {
			ch = v
		}
		me := c.MarginEdges()
		w = maxf(w, cw+me.Left+me.Right)
		h = maxf(h, ch+me.Top+me.Bottom)
	}
	return w + pe.Left + pe.Right + be.Left + be.Right,
		h + pe.Top + pe.Bottom + be.Top + be.Bottom
}

// drawerChildren lays the content like a Stack and stretches the drawer over
// the wrapper's full height. Its width comes from the slot content's declared
// or natural width, clamped to the wrapper.
func (e *Engine) drawerChildren(b *tree.NodeBase, dw *tree.DrawerWrapper, kids []*tree.NodeBase, w, h float64) {
	pe, be := b.PaddingEdges(), b.BorderEdges()
	innerX, innerY := pe.Left+be.Left, pe.Top+be.Top
	innerW := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	innerH := maxf(h-pe.Top-pe.Bottom-be.Top-be.Bottom, 0)
	dw.SetRTL(e.rtl)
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
	type drawerPanel struct {
		side string
		b    *tree.NodeBase
		w    float64
	}
	var panels []drawerPanel
	for _, side := range []string{tree.DrawerSideLeading, tree.DrawerSideTrailing} {
		p := dw.PanelBase(side)
		pw := 0.0
		if p != nil && p.TakesSpace() {
			pw, _ = e.natural(p, innerW, innerH)
			if v := p.Width(); v >= 0 {
				pw = v
			}
			if pw > innerW {
				pw = innerW
			}
			if pw < 0 {
				pw = 0
			}
			panels = append(panels, drawerPanel{side: side, b: p, w: pw})
		}
		dw.SetPanelWidth(side, pw)
	}
	dw.MarkMeasured()
	progress := dw.EffectiveProgress()
	contentX, contentW := innerX, innerW
	if dw.IsResize() {
		side := dw.ActiveSide()
		for _, p := range panels {
			if p.side == side && p.w > 0 {
				visible := minf(maxf(progress, 0), 1) * p.w
				contentW = maxf(innerW-visible, 0)
				if dw.PanelOnLeft(side) {
					contentX = innerX + visible
				}
				break
			}
		}
	}
	for _, k := range kids {
		if dw.SideOf(k) != "" {
			continue
		}
		mw, mh := e.natural(k, contentW, innerH)
		cw, ch := mw, mh
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		if k.Width() < 0 {
			cw = contentW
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
			X: contentX + crossAlign(a, contentW, cw) + me.Left,
			Y: innerY + crossAlign(b2, innerH, ch) + me.Top,
			W: cw, H: ch,
		}
		k.SetBounds(r)
		e.children(k, cw, ch)
	}
	for _, p := range panels {
		x := innerX
		if !dw.PanelOnLeft(p.side) {
			x = innerX + innerW - p.w
		}
		p.b.SetBounds(tree.Rect{X: x, Y: innerY, W: p.w, H: innerH})
		e.children(p.b, p.w, innerH)
	}
}

// splitChildren lays a split view's two panes and the divider between them. A
// child fills its pane, so a scrolled list or a canvas sits exactly in it.
func (e *Engine) splitChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h float64) {
	sv, ok := b.Node().(*tree.SplitView)
	if !ok {
		e.linear(b, kids, w, h, 0, false, 0)
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	inner := tree.Rect{
		X: pe.Left + be.Left,
		Y: pe.Top + be.Top,
		W: maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0),
		H: maxf(h-pe.Top-pe.Bottom-be.Top-be.Bottom, 0),
	}
	sv.SetRTL(e.rtl)
	start, _, end := sv.Panes(inner)
	for i, k := range kids {
		pane := start
		if i == 1 {
			pane = end
		} else if i > 1 {
			k.SetBounds(tree.Rect{})
			continue
		}
		if pane.W <= 0 || pane.H <= 0 {
			k.SetBounds(tree.Rect{})
			continue
		}
		k.SetBounds(pane)
		e.children(k, pane.W, pane.H)
	}
}

// mapChildren places a map's overlays: a Geom or Path covers the map so its
// painter can project anywhere, while a Point keeps the size of its children
// and is moved to its coordinate at paint time.
func (e *Engine) mapChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h float64) {
	for _, k := range kids {
		if k.Node().Kind() == "Geom" || k.Node().Kind() == "Path" {
			k.SetBounds(tree.Rect{W: w, H: h})
			e.children(k, w, h)
			continue
		}
		cw, ch := e.natural(k, w, h)
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		k.SetBounds(tree.Rect{W: cw, H: ch})
		e.children(k, cw, ch)
	}
}
