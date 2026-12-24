package ui

import "github.com/goi-gui/goi/internal/tree"

// lazyNode reports whether an element defers its content until it is on screen.
func lazyNode(n tree.Node) bool {
	switch x := n.(type) {
	case *tree.Image:
		return x.Lazy.Get()
	case *tree.SVG:
		return x.Lazy.Get()
	case *tree.Audio:
		return x.Media.Lazy.Get()
	case *tree.Video:
		return x.Media.Lazy.Get()
	}
	return false
}

// nodeOnScreen reports whether any part of n is inside the window and every
// clipping ancestor's frame. The previous layout pass supplies the bounds, so
// callers run before layout and see the boxes the last frame drew.
func (a *App) nodeOnScreen(n tree.Node) bool {
	if a.win == nil || a.win.tree == nil || n == nil {
		return false
	}
	if !n.Base().Visible() {
		return false
	}
	vw, vh := a.win.tree.Viewport()
	if vw <= 0 || vh <= 0 {
		return false
	}
	r := absoluteRect(n)
	if r.W <= 0 || r.H <= 0 {
		return false // not placed: hidden or collapsed, not on screen
	}
	clip := tree.Rect{W: vw, H: vh}
	var chain []tree.Node
	for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
		if !p.Base().Visible() {
			return false
		}
		chain = append(chain, p)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		p := chain[i]
		if p.Base().ClipsChildren() {
			clip = intersectRect(clip, p.Base().ScrollClip(absoluteRect(p)))
		}
	}
	vis := intersectRect(r, clip)
	return vis.W > 0 && vis.H > 0
}

// shownInTree reports whether n and every ancestor still take space: a hidden
// page stops counting once its exit effect ends, while a node playing its out
// effect keeps its bitmap until the effect is over.
func shownInTree(n tree.Node) bool {
	for ; n != nil; n = n.Base().Parent() {
		b := n.Base()
		if b == nil || !b.TakesSpace() {
			return false
		}
	}
	return true
}

// lazyDeferred reports whether a lazy element should still wait. The box is
// laid out first, so this only asks whether any part of it is inside the window
// and the clipping ancestors' frames. A zero-sized box is not deferred: its
// content is what gives it a size (an Image or SVG with no declared width and
// height), and waiting would never end.
func (a *App) lazyDeferred(n tree.Node) bool {
	if !lazyNode(n) {
		return false
	}
	if a.win == nil || a.win.tree == nil {
		return false
	}
	vw, vh := a.win.tree.Viewport()
	if vw <= 0 || vh <= 0 {
		a.viewportWait = true // ask for the frame after the first layout
		return true
	}
	r := absoluteRect(n)
	if r.W <= 0 || r.H <= 0 {
		if hasDeclaredSize(n) {
			// Both sides are declared, so layout will place the box without
			// reading the file; wait for that layout instead of loading every
			// lazy picture in a freshly built list at once.
			a.viewportWait = true
			return true
		}
		return false
	}
	return !a.nodeOnScreen(n)
}

func hasDeclaredSize(n tree.Node) bool {
	b := n.Base()
	if b == nil {
		return false
	}
	width, height := b.DeclaredSize()
	return width && height
}
