package ui

import (
	"fmt"
	"math"

	"github.com/goi-gui/goi/internal/tree"
)

// NodeInfo identifies one laid-out element in the live tree, for the inspector
// and for tests that need to know what sits under a point. Bounds are in window
// coordinates in logical pixels.
type NodeInfo struct {
	Kind   string
	ID     string
	Bounds tree.Rect
}

// InspectAt returns the topmost visible node at a window point, using the same
// hit testing as pointers and screen readers. The bool is false when nothing
// occupies that point.
func (w *Window) InspectAt(x, y float64) (NodeInfo, bool) {
	if w == nil || w.tree == nil || w.tree.Root == nil {
		return NodeInfo{}, false
	}
	in := &interactor{app: w.app, tree: w.tree}
	if d, ok := w.app.driver.(*gpuDriver); ok && d != nil {
		in.viewportW, in.viewportH = d.windowLogicalW(), d.windowLogicalH()
	} else if b := w.tree.Root.Base().Bounds(); b.W > 0 && b.H > 0 {
		in.viewportW, in.viewportH = b.W, b.H
	}
	n := in.hit(x, y)
	if n == nil {
		return NodeInfo{}, false
	}
	return nodeInfo(n), true
}

func nodeInfo(n tree.Node) NodeInfo {
	return NodeInfo{
		Kind:   n.Kind(),
		ID:     n.Base().ID(),
		Bounds: absoluteRect(n),
	}
}

// inspectLabel is the short label the overlay shows for a node: kind, optional
// #id, and rounded logical size.
func inspectLabel(n tree.Node, r tree.Rect) string {
	if n == nil {
		return ""
	}
	label := n.Kind()
	if id := n.Base().ID(); id != "" {
		label += " #" + id
	}
	return label + fmt.Sprintf("  %g×%g", math.Round(r.W), math.Round(r.H))
}
