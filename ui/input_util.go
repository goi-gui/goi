package ui

import (
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// clampRune clamps a byte index and moves it back to a rune boundary.
func clampRune(s string, i int) int {
	if i <= 0 {
		return 0
	}
	if i >= len(s) {
		return len(s)
	}
	for i > 0 && s[i]&0xC0 == 0x80 {
		i--
	}
	return i
}

// focusNode returns the tree node wrapping a component.
func (i *interactor) focusNode(f *tree.Component) tree.Node {
	var found tree.Node
	i.tree.Walk(func(n tree.Node) {
		if found == nil && comp(n) == f {
			found = n
		}
	})
	return found
}

// absoluteRect returns a node's rectangle in window coordinates.
func absoluteRect(n tree.Node) tree.Rect {
	r := unshiftedAbsoluteRect(n)
	if n == nil {
		return r
	}
	// A popover panel shifts to stay inside the window in paint and in the hit
	// walk. Internal controls (a colour square, a date/day grid, a slider) also
	// use their node's absolute box, so the same shift has to reach this helper;
	// otherwise a click on the drawn panel lands where the unshifted layout put
	// it, which is a large miss once the panel moves.
	for child := n; child != nil; {
		parent := child.Base().Parent()
		if parent == nil {
			break
		}
		if fp, ok := parent.(interface {
			PanelNode() tree.Node
			ShiftPanel(anchor, panel tree.Rect, winW, winH float64) (dx, dy float64)
		}); ok && fp.PanelNode() != nil && fp.PanelNode().Base() == child.Base() {
			anchor := unshiftedAbsoluteRect(parent)
			panel := unshiftedAbsoluteRect(child)
			w, h := child.Base().TreeRef().Viewport()
			dx, dy := fp.ShiftPanel(anchor, panel, w, h)
			r.X += dx
			r.Y += dy
		}
		child = parent
	}
	return r
}

// unshiftedAbsoluteRect is the layout box of n in window space, before a
// popover panel shift.
func unshiftedAbsoluteRect(n tree.Node) tree.Rect {
	if n == nil {
		return tree.Rect{}
	}
	b := n.Base().Bounds()
	x, y := b.X, b.Y
	child := n
	for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
		pb := p.Base().Bounds()
		x += pb.X
		y += pb.Y
		sx, sy := p.Base().ScrollShift()
		x += sx
		y += sy
		if d, ok := p.(*tree.Dismissible); ok {
			x += d.OffsetX
			y += d.OffsetY
		}
		if dw, ok := p.(*tree.DrawerWrapper); ok {
			if side := dw.SideOf(child.Base()); side != "" {
				x += dw.PanelOffset(side)
			} else {
				x += dw.ContentOffset()
			}
		}
		child = p
	}
	return tree.Rect{X: x, Y: y, W: b.W, H: b.H}
}

// hitRect reports whether a point falls in a box.
func hitRect(r tree.Rect, x, y float64) bool {
	return x >= r.X && x < r.Right() && y >= r.Y && y < r.Bottom()
}

func intersectRect(a, b tree.Rect) tree.Rect {
	x0 := maxf(a.X, b.X)
	y0 := maxf(a.Y, b.Y)
	x1 := minf(a.Right(), b.Right())
	y1 := minf(a.Bottom(), b.Bottom())
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	return tree.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func prevRune(s string, i int) int {
	if i <= 0 {
		return 0
	}
	if i > len(s) {
		i = len(s)
	}
	for j := i - 1; j > 0 && s[j]&0xC0 == 0x80; j-- {
		i = j
	}
	return i - 1
}

func nextRune(s string, i int) int {
	if i >= len(s) {
		return len(s)
	}
	i++
	for i < len(s) && s[i]&0xC0 == 0x80 {
		i++
	}
	return i
}

func toTreeKey(k platform.Key) tree.Key {
	switch k {
	case platform.KeyBackspace:
		return tree.KeyBackspace
	case platform.KeyDelete:
		return tree.KeyDelete
	case platform.KeyLeft:
		return tree.KeyLeft
	case platform.KeyRight:
		return tree.KeyRight
	case platform.KeyHome:
		return tree.KeyHome
	case platform.KeyEnd:
		return tree.KeyEnd
	case platform.KeyEnter:
		return tree.KeyEnter
	case platform.KeyTab:
		return tree.KeyTab
	case platform.KeyEscape:
		return tree.KeyEscape
	case platform.KeyUp:
		return tree.KeyUp
	case platform.KeyDown:
		return tree.KeyDown
	case platform.KeyA:
		return tree.KeyA
	case platform.KeyB:
		return tree.KeyB
	case platform.KeyC:
		return tree.KeyC
	case platform.KeyD:
		return tree.KeyD
	case platform.KeyE:
		return tree.KeyE
	case platform.KeyF:
		return tree.KeyF
	case platform.KeyG:
		return tree.KeyG
	case platform.KeyH:
		return tree.KeyH
	case platform.KeyI:
		return tree.KeyI
	case platform.KeyJ:
		return tree.KeyJ
	case platform.KeyK:
		return tree.KeyK
	case platform.KeyL:
		return tree.KeyL
	case platform.KeyM:
		return tree.KeyM
	case platform.KeyN:
		return tree.KeyN
	case platform.KeyO:
		return tree.KeyO
	case platform.KeyP:
		return tree.KeyP
	case platform.KeyQ:
		return tree.KeyQ
	case platform.KeyR:
		return tree.KeyR
	case platform.KeyS:
		return tree.KeyS
	case platform.KeyT:
		return tree.KeyT
	case platform.KeyU:
		return tree.KeyU
	case platform.KeyV:
		return tree.KeyV
	case platform.KeyW:
		return tree.KeyW
	case platform.KeyX:
		return tree.KeyX
	case platform.KeyY:
		return tree.KeyY
	case platform.KeyZ:
		return tree.KeyZ
	}
	return tree.KeyNone
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// webviewNavKey reports a key that edits or moves in the page rather than
// producing a character. Printable keys arrive through Char and must not be
// forwarded twice.
func webviewNavKey(k platform.Key) bool {
	switch k {
	case platform.KeyBackspace, platform.KeyDelete, platform.KeyLeft, platform.KeyRight,
		platform.KeyUp, platform.KeyDown, platform.KeyHome, platform.KeyEnd,
		platform.KeyEnter, platform.KeyTab, platform.KeyEscape:
		return true
	}
	return false
}
