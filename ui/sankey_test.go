package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

func TestSankeyChartClickAndHover(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
		SankeyChart {
			id:     flow
			width:  480
			height: 280
			SankeyLink { from: "Visit"  to: "Signup" value: 60 }
			SankeyLink { from: "Visit"  to: "Bounce" value: 40 }
			SankeyLink { from: "Signup" to: "Paid"   value: 25 }
			SankeyLink { from: "Signup" to: "Trial"  value: 35 }
		}
	}`, 520, 320)
	n, ok := win.tree.ByID("flow")
	if !ok {
		t.Fatal("no SankeyChart")
	}
	sk := n.(*tree.SankeyChart)
	var nodes []int
	var links []int
	sk.OnSelect(func(i int) { nodes = append(nodes, i) })
	sk.OnLinkSelect(func(i int) { links = append(links, i) })

	r := absoluteRect(sk)
	lay := paint.SankeyLayoutOf(sk, tree.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H})
	node := lay.Nodes[1]
	clickAt(in, node.Rect.X+node.Rect.W/2, node.Rect.Y+node.Rect.H/2)
	if len(nodes) != 1 || nodes[0] != 1 || sk.SelectedNode != 1 || len(links) != 0 {
		t.Fatalf("node click = nodes %v links %v selected %d/%d", nodes, links, sk.SelectedNode, sk.SelectedLink)
	}

	lk := lay.Links[2]
	x := (lk.X1 + lk.X2) / 2
	y := (lk.Y1Top + lk.Y1Bot + lk.Y2Top + lk.Y2Bot) / 4
	in.MouseMove(x, y)
	if sk.HoverLink != lk.Index || sk.HoverNode != -1 {
		t.Fatalf("hover = node %d link %d, want link %d", sk.HoverNode, sk.HoverLink, lk.Index)
	}
	clickAt(in, x, y)
	if len(links) != 1 || links[0] != lk.Index || sk.SelectedLink != lk.Index || sk.SelectedNode != -1 {
		t.Fatalf("link click = links %v selected %d/%d", links, sk.SelectedNode, sk.SelectedLink)
	}
	in.MouseMove(r.X+r.W+20, r.Y+r.H+20)
	if sk.HoverNode != -1 || sk.HoverLink != -1 {
		t.Fatalf("hover after leaving = %d/%d", sk.HoverNode, sk.HoverLink)
	}
}
