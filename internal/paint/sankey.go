package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

const (
	sankeyPad         = 12.0
	sankeyLabelGutter = 92.0
	sankeyNodeW       = 14.0
	sankeyGap         = 10.0
)

// SankeyNodeBox is one laid-out node: its column level, label and total flow.
type SankeyNodeBox struct {
	Label string
	Value float64
	Level int
	Rect  tree.Rect
}

// SankeyLinkBox is one routed flow band between two nodes. Index is the link's
// position in SankeyChart.Data. Y1Top/Y1Bot are the source edge span and
// Y2Top/Y2Bot the target edge span.
type SankeyLinkBox struct {
	Index            int
	Source, Target   int
	Value            float64
	X1, Y1Top, Y1Bot float64
	X2, Y2Top, Y2Bot float64
}

// SankeyLayout is the pure geometry of a SankeyChart, shared by paint and
// hit-testing.
type SankeyLayout struct {
	Box, Plot  tree.Rect
	Nodes      []SankeyNodeBox
	Links      []SankeyLinkBox
	MaxLevel   int
	ColumnStep float64
}

type sankeyGraphNode struct {
	label   string
	level   int
	in, out float64
	inUsed  float64
	outUsed float64
	rect    tree.Rect
}

type sankeyGraphLink struct {
	dataIndex int
	source    int
	target    int
	value     float64
}

// SankeyLayoutOf computes the node columns and link bands of a SankeyChart.
// Nodes are placed left to right by longest-path level; links must flow to a
// higher level, so cycles and self-links are ignored.
func SankeyLayoutOf(c *tree.SankeyChart, r tree.Rect) SankeyLayout {
	l := SankeyLayout{Box: r}
	if c == nil || r.W <= 0 || r.H <= 0 {
		return l
	}
	inner := tree.Rect{
		X: r.X + sankeyPad, Y: r.Y + sankeyPad,
		W: maxf(r.W-2*sankeyPad, 0), H: maxf(r.H-2*sankeyPad, 0),
	}
	gutter := sankeyLabelGutter
	if inner.W < 360 {
		gutter = maxf(inner.W*0.2, 36)
	}
	plot := tree.Rect{
		X: inner.X + gutter, Y: inner.Y,
		W: maxf(inner.W-2*gutter, 0), H: inner.H,
	}
	l.Plot = plot
	if plot.W <= sankeyNodeW || plot.H <= 0 {
		return l
	}

	index := map[string]int{}
	var nodes []*sankeyGraphNode
	addNode := func(label string) int {
		if i, ok := index[label]; ok {
			return i
		}
		i := len(nodes)
		index[label] = i
		nodes = append(nodes, &sankeyGraphNode{label: label})
		return i
	}
	var links []sankeyGraphLink
	for di, d := range c.Data {
		if d.Value <= 0 || d.From == "" || d.To == "" || d.From == d.To {
			continue
		}
		src := addNode(d.From)
		dst := addNode(d.To)
		links = append(links, sankeyGraphLink{dataIndex: di, source: src, target: dst, value: d.Value})
		nodes[src].out += d.Value
		nodes[dst].in += d.Value
	}
	if len(nodes) == 0 {
		return l
	}

	// Longest-path levels with Kahn's algorithm. Nodes left in cycles keep a
	// level after the processed graph; links to equal/earlier levels are skipped.
	adj := make([][]int, len(nodes))
	indeg := make([]int, len(nodes))
	for i, lk := range links {
		adj[lk.source] = append(adj[lk.source], i)
		indeg[lk.target]++
	}
	queue := make([]int, 0, len(nodes))
	done := make([]bool, len(nodes))
	for i := range nodes {
		if indeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	for head := 0; head < len(queue); head++ {
		u := queue[head]
		done[u] = true
		for _, li := range adj[u] {
			v := links[li].target
			if nodes[v].level < nodes[u].level+1 {
				nodes[v].level = nodes[u].level + 1
			}
			indeg[v]--
			if indeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	maxLevel := 0
	for _, n := range nodes {
		if n.level > maxLevel {
			maxLevel = n.level
		}
	}
	for i, n := range nodes {
		if !done[i] {
			n.level = maxLevel
		}
	}

	// Group nodes by level and pick one unit scale that fits every column.
	byLevel := make([][]int, maxLevel+1)
	for i, n := range nodes {
		byLevel[n.level] = append(byLevel[n.level], i)
	}
	unit := math.Inf(1)
	for _, group := range byLevel {
		if len(group) == 0 {
			continue
		}
		total := 0.0
		for _, ni := range group {
			total += math.Max(nodes[ni].in, nodes[ni].out)
		}
		if total <= 0 {
			continue
		}
		avail := plot.H - sankeyGap*float64(len(group)-1)
		if avail <= 0 {
			continue
		}
		if u := avail / total; u < unit {
			unit = u
		}
	}
	if math.IsInf(unit, 1) {
		return l
	}

	columnStep := 0.0
	if maxLevel > 0 {
		columnStep = (plot.W - sankeyNodeW) / float64(maxLevel)
	}
	for level, group := range byLevel {
		if len(group) == 0 {
			continue
		}
		x := plot.X + (plot.W-sankeyNodeW)/2
		if maxLevel > 0 {
			x = plot.X + float64(level)*columnStep
		}
		total := 0.0
		for _, ni := range group {
			total += math.Max(nodes[ni].in, nodes[ni].out) * unit
		}
		total += sankeyGap * float64(len(group)-1)
		y := plot.Y + (plot.H-total)/2
		for _, ni := range group {
			n := nodes[ni]
			h := math.Max(math.Max(n.in, n.out)*unit, 2)
			n.rect = tree.Rect{X: x, Y: y, W: sankeyNodeW, H: h}
			y += h + sankeyGap
		}
	}

	// Route every forward link as a band between source-right and target-left.
	for _, lk := range links {
		src, dst := nodes[lk.source], nodes[lk.target]
		if dst.level <= src.level {
			continue
		}
		thick := lk.value * unit
		if thick <= 0 {
			continue
		}
		srcRoom := src.rect.H - src.outUsed
		dstRoom := dst.rect.H - dst.inUsed
		if thick > srcRoom {
			thick = srcRoom
		}
		if thick > dstRoom {
			thick = dstRoom
		}
		if thick <= 0 {
			continue
		}
		y1 := src.rect.Y + src.outUsed
		y2 := dst.rect.Y + dst.inUsed
		src.outUsed += thick
		dst.inUsed += thick
		l.Links = append(l.Links, SankeyLinkBox{
			Index: lk.dataIndex, Source: lk.source, Target: lk.target, Value: lk.value,
			X1: src.rect.Right(), Y1Top: y1, Y1Bot: y1 + thick,
			X2: dst.rect.X, Y2Top: y2, Y2Bot: y2 + thick,
		})
	}
	l.Nodes = make([]SankeyNodeBox, len(nodes))
	for i, n := range nodes {
		l.Nodes[i] = SankeyNodeBox{
			Label: n.label, Value: math.Max(n.in, n.out), Level: n.level, Rect: n.rect,
		}
	}
	l.MaxLevel = maxLevel
	l.ColumnStep = columnStep
	return l
}

// sankeyBezierX evaluates the x coordinate of a cubic flow curve whose control
// points pull smoothly out of the source and into the target.
func sankeyBezierX(x1, x2, t float64) float64 {
	dx := x2 - x1
	mt := 1 - t
	return mt*mt*mt*x1 + 3*mt*mt*t*(x1+dx*0.5) + 3*mt*t*t*(x2-dx*0.5) + t*t*t*x2
}

func sankeyBezierY(y1, y2, t float64) float64 {
	mt := 1 - t
	return mt*mt*mt*y1 + 3*mt*mt*t*y1 + 3*mt*t*t*y2 + t*t*t*y2
}

func sankeyLinkAt(lk SankeyLinkBox, t float64) (top, bottom float64) {
	return sankeyBezierY(lk.Y1Top, lk.Y2Top, t), sankeyBezierY(lk.Y1Bot, lk.Y2Bot, t)
}

// fillSankeyBand paints one link band as overlapping opaque vertical strips
// sampled along its two cubic edges. The strips overlap slightly to avoid gaps;
// the caller pre-blends the band's alpha against the background so the overlap
// cannot show as darker vertical seams.
func (l *List) fillSankeyBand(lk SankeyLinkBox, color uint32, clip tree.Rect) {
	dx := lk.X2 - lk.X1
	if dx <= 0 || color&0xFF == 0 {
		return
	}
	steps := int(math.Ceil(dx / 1.5))
	if steps < 8 {
		steps = 8
	}
	for s := 0; s < steps; s++ {
		t0 := float64(s) / float64(steps)
		t1 := float64(s+1) / float64(steps)
		x0, x1 := sankeyBezierX(lk.X1, lk.X2, t0), sankeyBezierX(lk.X1, lk.X2, t1)
		y0t, y0b := sankeyLinkAt(lk, t0)
		y1t, y1b := sankeyLinkAt(lk, t1)
		if x1 <= x0 {
			continue
		}
		for x := x0; x < x1; x += 1 {
			f := (x - x0) / (x1 - x0)
			top := y0t + (y1t-y0t)*f
			bot := y0b + (y1b-y0b)*f
			if bot-top <= 0.2 {
				continue
			}
			l.Ops = append(l.Ops, Op{
				Kind: Fill, Shape: RoundedRect,
				Rect:  [4]float32{float32(x), float32(top), 1.15, float32(bot - top)},
				Color: color, Clip: clipArr(clip),
			})
		}
	}
}

// paintSankey draws link bands, node bars and their labels, plus a tooltip for
// the hovered node or link.
func (l *List) paintSankey(c *tree.Component, r tree.Rect, clip tree.Rect) {
	sk, ok := c.Node().(*tree.SankeyChart)
	if !ok {
		return
	}
	if sk.Background() != 0 || sk.BorderThickness() > 0 {
		l.paintBox(sk.Base(), r, clip)
	}
	lay := SankeyLayoutOf(sk, r)
	if len(lay.Nodes) == 0 {
		return
	}
	col := l.Theme.Colors
	pal := seriesPalette(*l.Theme)
	cl := intersect(clip, lay.Box)

	bg := l.bg
	if own := sk.Background(); own != 0 {
		bg = own
	}
	for _, lk := range lay.Links {
		color := pal[lk.Source%len(pal)]
		alpha := 0.28
		if sk.SelectedLink == lk.Index {
			alpha = 0.55
		} else if sk.HoverLink == lk.Index {
			alpha = 0.45
		}
		bandColor := blend(bg, color, alpha)
		if bg&0xFF != 0xFF {
			bandColor = withAlpha(color, alpha)
		}
		l.fillSankeyBand(lk, bandColor, cl)
	}
	style := l.style("labelSmall")
	textFg := col.OnSurface
	if v := sk.TextColor.Get(); v != 0 {
		textFg = v
	}
	for i, n := range lay.Nodes {
		color := pal[i%len(pal)]
		if sk.HoverNode == i {
			color = lighten(color, 0.18)
		}
		border, bw := uint32(0), 0.0
		if sk.SelectedNode == i {
			border, bw = col.OnSurface, 1.5
		}
		l.fillRect(n.Rect, color, 3, border, bw, cl)

		label := n.Label
		if sk.Values.Get() {
			label += "  " + chart.ValueLabel(n.Value)
		}
		var box tree.Rect
		align := AlignStart
		if n.Level == 0 {
			avail := n.Rect.X - lay.Box.X - 12
			if avail < 20 {
				continue
			}
			box = tree.Rect{X: n.Rect.X - 8 - avail, Y: n.Rect.Y + n.Rect.H/2 - 8, W: avail, H: 16}
			align = AlignEnd
		} else if n.Level == lay.MaxLevel {
			avail := lay.Box.Right() - n.Rect.Right() - 12
			if avail < 20 {
				continue
			}
			box = tree.Rect{X: n.Rect.Right() + 8, Y: n.Rect.Y + n.Rect.H/2 - 8, W: avail, H: 16}
		} else {
			avail := lay.ColumnStep - n.Rect.W - 16
			if avail < 20 {
				avail = 80
			}
			box = tree.Rect{X: n.Rect.Right() + 8, Y: n.Rect.Y + n.Rect.H/2 - 8, W: avail, H: 16}
		}
		label = l.ellipsize(label, box.W-4, style)
		lw := textWidth(l, label, style) + 6
		pillX := box.X
		if align == AlignEnd {
			pillX = box.Right() - lw
		}
		l.fillRect(tree.Rect{X: pillX, Y: box.Y - 1, W: lw, H: 18}, withAlpha(col.Surface, 0.86), 4, 0, 0, cl)
		l.textIn(label, style, textFg, box, align, cl)
	}

	// Hover tooltip.
	if sk.HoverNode >= 0 && sk.HoverNode < len(lay.Nodes) {
		n := lay.Nodes[sk.HoverNode]
		text := n.Label + ": " + chart.ValueLabel(n.Value)
		anchor := chart.Point{X: n.Rect.X + n.Rect.W/2, Y: n.Rect.Y}
		l.paintSankeyTooltip(lay.Box, text, anchor, cl, style)
	} else if sk.HoverLink >= 0 {
		for _, lk := range lay.Links {
			if lk.Index != sk.HoverLink {
				continue
			}
			text := lay.Nodes[lk.Source].Label + " → " + lay.Nodes[lk.Target].Label + ": " + chart.ValueLabel(lk.Value)
			anchor := chart.Point{
				X: (lk.X1 + lk.X2) / 2,
				Y: (sankeyBezierY(lk.Y1Top, lk.Y2Top, 0.5) + sankeyBezierY(lk.Y1Bot, lk.Y2Bot, 0.5)) / 2,
			}
			l.paintSankeyTooltip(lay.Box, text, anchor, cl, style)
			break
		}
	}
}

func (l *List) paintSankeyTooltip(boxBound tree.Rect, text string, anchor chart.Point, clip tree.Rect, style m3.TextStyle) {
	col := l.Theme.Colors
	tw := textWidth(l, text, style)
	w, h := tw+16, 26.0
	x, y := anchor.X-w/2, anchor.Y-h-10
	if x < boxBound.X+2 {
		x = boxBound.X + 2
	}
	if x+w > boxBound.Right()-2 {
		x = boxBound.Right() - 2 - w
	}
	if y < boxBound.Y+2 {
		y = anchor.Y + 12
	}
	l.fillRect(tree.Rect{X: x, Y: y, W: w, H: h}, col.InverseSurface, 6, 0, 0, clip)
	l.textIn(text, style, col.InverseOnSurface, tree.Rect{X: x + 8, Y: y, W: w - 16, H: h}, AlignCenter, clip)
}

// SankeyHit returns the node under x,y (display index) and/or the link under
// it (Data index). Node hits win over links; either result is -1 when absent.
func SankeyHit(c *tree.SankeyChart, r tree.Rect, x, y float64) (node, link int) {
	lay := SankeyLayoutOf(c, r)
	if !lay.Box.Contains(x, y) {
		return -1, -1
	}
	for i := len(lay.Nodes) - 1; i >= 0; i-- {
		if lay.Nodes[i].Rect.Contains(x, y) {
			return i, -1
		}
	}
	for i := len(lay.Links) - 1; i >= 0; i-- {
		lk := lay.Links[i]
		if x < lk.X1 || x > lk.X2 {
			continue
		}
		// x is monotonic along the cubic; bisect for t, then compare y with
		// the band's top and bottom curves.
		lo, hi := 0.0, 1.0
		for iter := 0; iter < 24; iter++ {
			mid := (lo + hi) / 2
			if sankeyBezierX(lk.X1, lk.X2, mid) < x {
				lo = mid
			} else {
				hi = mid
			}
		}
		top, bot := sankeyLinkAt(lk, (lo+hi)/2)
		if y >= top && y <= bot {
			return -1, lk.Index
		}
	}
	return -1, -1
}
