package paint

import (
	"math"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestSankeyChartLayoutHitAndPaint(t *testing.T) {
	src := `Window {
		SankeyChart {
			width:  520
			height: 300
			values: true
			SankeyLink { from: "Visit"  to: "Signup" value: 60 }
			SankeyLink { from: "Visit"  to: "Bounce" value: 40 }
			SankeyLink { from: "Signup" to: "Paid"   value: 25 }
			SankeyLink { from: "Signup" to: "Trial"  value: 35 }
		}
	}`
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 560, 340)
	var sk *tree.SankeyChart
	for _, n := range tr.All() {
		if s, ok := n.(*tree.SankeyChart); ok {
			sk = s
		}
	}
	if sk == nil {
		t.Fatal("no SankeyChart")
	}
	r := sk.Base().Bounds()
	lay := SankeyLayoutOf(sk, r)
	if len(lay.Nodes) != 5 {
		t.Fatalf("nodes = %d, want 5", len(lay.Nodes))
	}
	if len(lay.Links) != 4 {
		t.Fatalf("links = %d, want 4", len(lay.Links))
	}
	levels := map[string]int{}
	for _, n := range lay.Nodes {
		levels[n.Label] = n.Level
		if n.Rect.W <= 0 || n.Rect.H <= 0 {
			t.Fatalf("node %q has size %vx%v", n.Label, n.Rect.W, n.Rect.H)
		}
		if n.Rect.X < lay.Box.X || n.Rect.Right() > lay.Box.Right() {
			t.Fatalf("node %q outside chart: %+v", n.Label, n.Rect)
		}
	}
	if !(levels["Visit"] == 0 && levels["Signup"] == 1 && levels["Bounce"] == 1 &&
		levels["Paid"] == 2 && levels["Trial"] == 2) {
		t.Fatalf("levels = %v", levels)
	}
	// A node hit and a link hit at the curves' midpoint.
	for i, n := range lay.Nodes {
		ni, _ := SankeyHit(sk, r, n.Rect.X+n.Rect.W/2, n.Rect.Y+n.Rect.H/2)
		if ni != i {
			t.Fatalf("node %d hit = %d", i, ni)
		}
	}
	lk := lay.Links[0]
	midX := (lk.X1 + lk.X2) / 2
	midY := (lk.Y1Top + lk.Y1Bot + lk.Y2Top + lk.Y2Bot) / 4
	if node, link := SankeyHit(sk, r, midX, midY); node != -1 || link != lk.Index {
		t.Fatalf("link midpoint hit = node %d link %d, want link %d", node, link, lk.Index)
	}

	l := &List{}
	l.Build(tr, 560, 340)
	var texts []string
	for _, op := range l.Ops {
		if op.Kind == Text && !op.Icon {
			texts = append(texts, op.Text)
		}
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"Visit", "Signup", "Bounce", "Paid", "Trial", "100"} {
		if !strings.Contains(joined, want) {
			t.Errorf("sankey text %q missing from %v", want, texts)
		}
	}
	bands := 0
	for _, op := range l.Ops {
		if op.Kind == Fill && math.Abs(float64(op.Rect[2])-1.15) < 0.01 {
			bands++
			if op.Color&0xFF != 0xFF {
				t.Fatalf("sankey band strip is translucent (#%08x), overlapping strips will seam", op.Color)
			}
		}
	}
	if bands == 0 {
		t.Fatal("no sankey band strips were painted")
	}
	sk.HoverNode = 0
	l2 := &List{}
	l2.Build(tr, 560, 340)
	foundTip := false
	for _, op := range l2.Ops {
		if op.Kind == Text && strings.Contains(op.Text, "Visit: 100") {
			foundTip = true
		}
	}
	if !foundTip {
		t.Fatal("node hover tooltip was not painted")
	}
}
