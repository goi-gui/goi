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

// carouselChildren lays a carousel out from its scroll offset: every card before
// the leading one keeps the full width, the leading one is full, the next grows
// from shrink to full as the strip scrolls, and the rest stay shrunk. That is
// what makes the incoming card widen while the outgoing card leaves.
func (e *Engine) carouselChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	c, ok := b.Node().(*tree.Carousel)
	if !ok {
		e.linear(b, kids, w, h, insetL, true, insetT)
		return
	}
	shrink := c.Shrink.Get()
	if shrink < 0 {
		shrink = 0
	}
	if shrink > 1 {
		shrink = 1
	}
	spacing := c.Spacing.Get()
	offset := b.ScrollOffsetFor(tree.AxisX)
	align := c.CrossAlign.Get()

	large := func(k *tree.NodeBase) float64 {
		if v := k.Width(); v >= 0 {
			return v
		}
		mw, _ := e.natural(k, w, h)
		if mw < 0 {
			mw = 0
		}
		return mw
	}

	// The items before the leading one are full width, so their starts are
	// independent of the animated cards. Find the last start the leading edge
	// has passed.
	lead, leadStart := 0, 0.0
	x := 0.0
	for i, k := range kids {
		if x <= offset+0.5 {
			lead, leadStart = i, x
		}
		x += large(k) + spacing
	}
	progress := 0.0
	if lead < len(kids) {
		if pitch := large(kids[lead]) + spacing; pitch > 0 {
			progress = (offset - leadStart) / pitch
			progress = maxf(0, minf(1, progress))
		}
	}

	type slot struct {
		x, w, h, top float64
	}
	var slotBuf [16]slot
	var slots []slot
	if len(kids) <= len(slotBuf) {
		slots = slotBuf[:len(kids)]
	} else {
		slots = make([]slot, len(kids))
	}
	x = 0
	for i, k := range kids {
		width := large(k)
		if i > lead {
			small := width * shrink
			width = small
			if i == lead+1 {
				width = small + (large(k)-small)*progress
			}
		}
		height := k.Height()
		if height < 0 {
			if align == "stretch" {
				height = h
			} else {
				_, height = e.natural(k, width, h)
			}
		}
		me := k.MarginEdges()
		y := insetT + crossAlign(align, h, height)
		slots[i] = slot{x: x + me.Left, w: maxf(width, 0), h: maxf(height, 0), top: y + me.Top}
		x += me.Left + maxf(width, 0) + me.Right + spacing
	}
	contentW := x - spacing
	if contentW < 0 {
		contentW = 0
	}
	for i, k := range kids {
		s := slots[i]
		rx := insetL + s.x
		if e.rtl {
			// A right-to-left carousel mirrors the whole strip inside its content
			// width, so the leading card starts at the right edge.
			rx = insetL + contentW - (s.x + s.w)
		}
		r := tree.Rect{X: rx, Y: s.top, W: s.w, H: s.h}
		k.SetBounds(r)
		e.children(k, r.W, r.H)
	}
}

// listItemSlots places a row's $leading and $trailing bodies in the icon squares
// the built-in icons occupy, centred. An explicit icon property wins over the
// slot, so while it is set the slot keeps no bounds: nothing of it paints or
// takes a press.
func (e *Engine) listItemSlots(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	li, ok := b.Node().(*tree.ListItem)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	place := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, h)
		if size < 0 {
			size = 0
		}
		x += insetL
		if x < insetL {
			x = insetL
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-size)/2, W: 40, H: size})
		e.children(n.Base(), 40, size)
	}
	if e.rtl {
		if li.Icon.Get() == "" {
			place(li.LeadingNode, w-40)
		}
		if li.Trailing.Get() == "" {
			place(li.TrailingNode, 0)
		}
		return
	}
	if li.Icon.Get() == "" {
		place(li.LeadingNode, 0)
	}
	if li.Trailing.Get() == "" {
		place(li.TrailingNode, w-40)
	}
}

// textFieldSlots puts a field's $leading and $trailing bodies in the 40dp
// columns its icons take, centred in the box the field draws (the supporting
// line is not part of it). An explicit icon wins over the slot, so while it is
// set the slot keeps no bounds: nothing of it paints or takes a press.
func (e *Engine) textFieldSlots(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	tf, ok := b.Node().(*tree.TextField)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	if tf.Supporting.Get() != "" && h > 20 {
		h -= 20
	}
	place := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, h)
		if size < 0 {
			size = 0
		}
		x += insetL
		if x < insetL {
			x = insetL
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-size)/2, W: 40, H: size})
		e.children(n.Base(), 40, size)
	}
	if e.rtl {
		if tf.Icon.Get() == "" {
			place(tf.LeadingNode, w-48)
		}
		if tf.Trailing.Get() == "" {
			place(tf.TrailingNode, 8)
		}
		return
	}
	if tf.Icon.Get() == "" {
		place(tf.LeadingNode, 8)
	}
	if tf.Trailing.Get() == "" {
		place(tf.TrailingNode, w-48)
	}
}

// searchBarSlots places the bar's $leading and $trailing bodies in the same
// icon squares the built-in glyphs use. A $leading body replaces the search
// glyph, and a trailingIcon wins over the trailing body.
func (e *Engine) searchBarSlots(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	sb, ok := b.Node().(*tree.SearchBar)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	place := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, h)
		if size < 0 {
			size = 0
		}
		x += insetL
		if x < insetL {
			x = insetL
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-size)/2, W: 40, H: size})
		e.children(n.Base(), 40, size)
	}
	if e.rtl {
		place(sb.LeadingNode, w-48)
		if sb.Trailing.Get() == "" {
			place(sb.TrailingNode, 8)
		}
		return
	}
	place(sb.LeadingNode, 8)
	if sb.Trailing.Get() == "" {
		place(sb.TrailingNode, w-48)
	}
}

// buttonChildren places a button's end slots and centres the default children
// between them. An explicit leading or trailing icon wins over its slot, which
// keeps no bounds while the icon is set. The children are one horizontal run,
// centred as a group; a design that needs another arrangement wraps them in a
// Row or Column of its own.
func (e *Engine) buttonChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	btn, ok := b.Node().(*tree.Button)
	if !ok || btn.LabelText == nil {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	const (
		side = 16.0
		slot = 24.0
	)
	gap := maxf(btn.Gap.Get(), 0)
	if btn.LeadingNode != nil {
		btn.LeadingNode.Base().SetVisible(btn.Icon.Get() == "")
	}
	if btn.TrailingNode != nil {
		btn.TrailingNode.Base().SetVisible(btn.Trailing.Get() == "")
	}

	iconSize := func(v float64) float64 {
		if v <= 0 {
			return 18
		}
		return v
	}
	leadSize, trailSize := 0.0, 0.0
	if btn.Icon.Get() != "" {
		leadSize = iconSize(btn.LeadingIconSize.Get())
	} else if btn.LeadingNode != nil {
		leadSize = minf(slot, h)
	}
	if btn.Trailing.Get() != "" {
		trailSize = iconSize(btn.TrailingIconSize.Get())
	} else if btn.TrailingNode != nil {
		trailSize = minf(slot, h)
	}
	leadZone, trailZone := 0.0, 0.0
	if leadSize > 0 {
		leadZone = leadSize + gap
	}
	if trailSize > 0 {
		trailZone = trailSize + gap
	}

	// Slots only take bounds when they are the visible side; the icon is drawn
	// by paint and the slot must not paint over it.
	if btn.Icon.Get() == "" && btn.LeadingNode != nil && leadSize > 0 {
		n := btn.LeadingNode
		x := insetL + side
		if e.rtl {
			x = insetL + w - side - leadSize
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-leadSize)/2, W: leadSize, H: leadSize})
		e.children(n.Base(), leadSize, leadSize)
	}
	if btn.Trailing.Get() == "" && btn.TrailingNode != nil && trailSize > 0 {
		n := btn.TrailingNode
		x := insetL + w - side - trailSize
		if e.rtl {
			x = insetL + side
		}
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (h-trailSize)/2, W: trailSize, H: trailSize})
		e.children(n.Base(), trailSize, trailSize)
	}

	var content []*tree.NodeBase
	for _, k := range kids {
		if btn.LeadingNode != nil && k == btn.LeadingNode.Base() {
			continue
		}
		if btn.TrailingNode != nil && k == btn.TrailingNode.Base() {
			continue
		}
		content = append(content, k)
	}
	if len(content) == 0 {
		return
	}
	contentX, contentW := insetL, w
	if leadZone > 0 || trailZone > 0 {
		contentX = insetL + side + leadZone
		if e.rtl {
			contentX = insetL + side + trailZone
		}
		contentW = w - 2*side - leadZone - trailZone
		contentW = maxf(contentW, 0)
	}

	type item struct {
		k    *tree.NodeBase
		w, h float64
	}
	items := make([]item, 0, len(content))
	total, tallest := 0.0, 0.0
	for _, k := range content {
		cw, ch := e.natural(k, contentW, h)
		if v := k.Width(); v >= 0 {
			cw = v
		}
		if v := k.Height(); v >= 0 {
			ch = v
		}
		cw = minf(cw, contentW)
		if ch > tallest {
			tallest = ch
		}
		total += cw
		items = append(items, item{k: k, w: cw, h: ch})
	}
	if len(items) > 1 {
		total += gap * float64(len(items)-1)
	}
	x := contentX + (contentW-total)/2
	if x < contentX {
		x = contentX
	}
	y := insetT + (h-tallest)/2
	for _, it := range items {
		ix := x
		if e.rtl {
			ix = contentX + contentW - (x - contentX) - it.w
		}
		it.k.SetBounds(tree.Rect{X: ix, Y: y + (tallest-it.h)/2, W: it.w, H: it.h})
		e.children(it.k, it.w, it.h)
		x += it.w + gap
	}
}
