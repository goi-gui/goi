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

func visibleChildren(b *tree.NodeBase) []*tree.NodeBase {
	return b.VisibleKids()
}

// linear is the Column (vertical) and Row (horizontal) algorithm.
func (e *Engine) linear(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX float64, horizontal bool, offsetY float64) {
	spacing := e.containerSpacing(b)
	align := e.containerCrossAlign(b)
	mainAlign := e.containerMainAlign(b)

	main, cross := availH, availW
	if horizontal {
		main, cross = availW, availH
	}

	// Most rows and columns have a few children; the inline buffer keeps their
	// sizes off the heap without capping a large container.
	var sizeBuf [16]float64
	var sizes []float64
	if len(kids) <= len(sizeBuf) {
		sizes = sizeBuf[:len(kids)]
	} else {
		sizes = make([]float64, len(kids))
	}
	var totalFlex, used float64
	for i, k := range kids {
		mw, mh := e.natural(k, availW, availH)
		s := mw
		if !horizontal {
			s = mh
		}
		if declared := declaredMain(k, horizontal); declared >= 0 {
			s = declared
		}
		s = clampSize(s, minSize(k, horizontal), maxSize(k, horizontal))
		sizes[i] = s
		me := k.MarginEdges()
		if horizontal {
			used += s + me.Left + me.Right
		} else {
			used += s + me.Top + me.Bottom
		}
		// The gap after a child belongs to it, so it opens and closes with the
		// child's space instead of leaving the rows below one gap ahead.
		if i < len(kids)-1 {
			used += spacing * k.LayoutSpace()
		}
		totalFlex += k.Flex()
	}

	// Flex children take the leftover space, and give space back when the
	// content overflows, so a flex scroll container stays bounded by its parent.
	if totalFlex > 0 {
		delta := (main - used) / totalFlex
		for i, k := range kids {
			if f := k.Flex(); f > 0 {
				sizes[i] = clampSize(sizes[i]+delta*f, minSize(k, horizontal), maxSize(k, horizontal))
			}
		}
	}

	// The leftover along the main axis is what mainAxisAlign distributes: a
	// flex child already took it, and an overflowing scroller has none.
	var occupied float64
	for i, k := range kids {
		me := k.MarginEdges()
		// An enter/exit effect may still be opening or closing the room this
		// child takes; the main-axis alignment has to see that room.
		size := sizes[i] * k.LayoutSpace()
		if horizontal {
			occupied += size + me.Left + me.Right
		} else {
			occupied += size + me.Top + me.Bottom
		}
		if i < len(kids)-1 {
			occupied += spacing * k.LayoutSpace()
		}
	}
	lead, extra := distribute(mainAlign, main-occupied, len(kids))

	pos := offsetY + lead
	if horizontal {
		pos = offsetX + lead
	}
	for i, k := range kids {
		sz := sizes[i]
		// A row's child wraps its text at the width the flex share gives it, so
		// its cross size has to be measured at that width, not the whole row.
		measureW := availW
		if horizontal {
			measureW = sz
		}
		mw, mh := e.natural(k, measureW, availH)
		cs := mw
		if horizontal {
			cs = mh
		}
		if declared := declaredCross(k, horizontal); declared >= 0 {
			cs = declared
		}
		a := k.AlignSelf()
		if a == "" {
			a = align
		}
		fill := false
		if cv, ok := e.componentOf(k); ok {
			mt := e.metricsFor(k, cv)
			if horizontal && mt.FillH || !horizontal && mt.FillW {
				fill = true
			}
			// A flex child already took its share of the row, so a component
			// that fills must not be reset to the whole row: that is what a
			// chart or a list with `flex: 1` in a Row asks for.
			if k.Flex() <= 0 && declaredMain(k, horizontal) < 0 {
				if horizontal && mt.FillW {
					sz = availW
				}
				if !horizontal && mt.FillH {
					sz = availH
				}
			}
		}
		if (a == "stretch" || isContainer(k) || fill) && declaredCross(k, horizontal) < 0 {
			cs = cross
		}
		cs = clampSize(cs, minSize(k, !horizontal), maxSize(k, !horizontal))
		// A wrapped Text takes the column's width instead of keeping its
		// unwrapped one: a block that overflows a narrow column would paint
		// outside it and reserve a height for the wrong line count.
		if !horizontal && k.Height() < 0 {
			if tx, ok := k.Node().(*tree.Text); ok && tx.Width() < 0 &&
				(tx.Wrap.Get() || tx.MaxLines.Get() > 0) && cs > cross {
				cs = maxf(cross, 0)
				_, sz = e.textSize(tx.Text.Get(), tx, cs)
				sz = clampSize(sz, minSize(k, horizontal), maxSize(k, horizontal))
			}
		}
		// An AspectRatio takes its width from the parent and derives its height,
		// or its height in a Row and derives its width. A declared dimension
		// still wins for its own axis, and the other follows the ratio.
		if k.Node().Kind() == "AspectRatio" {
			r := aspectRatio(k)
			if horizontal {
				h := cs
				if v := k.Height(); v >= 0 {
					h = v
				}
				w := h * r
				if v := k.Width(); v >= 0 {
					w = v
				}
				sz, cs = w, h
			} else {
				w := cs
				if v := k.Width(); v >= 0 {
					w = v
				}
				h := w / r
				if v := k.Height(); v >= 0 {
					h = v
				}
				cs, sz = w, h
			}
		}
		// A Wrap or Grid wraps to the width it actually gets, which may be a
		// declared one rather than the parent's, so its height follows cs.
		if !horizontal && k.Height() < 0 && (k.Node().Kind() == "Wrap" || k.Node().Kind() == "Grid") {
			pe, be := k.PaddingEdges(), k.BorderEdges()
			inner := maxf(cs-pe.Left-pe.Right-be.Left-be.Right, 0)
			insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
			switch {
			case k.Node().Kind() == "Wrap":
				sz = e.wrapHeight(visibleChildren(k), inner, containerOf(k).Spacing.Get()) + insetH
			case gridVariant(k) == "masonry":
				sz = e.masonryHeight(visibleChildren(k), inner, gridColumns(k), containerOf(k).Spacing.Get()) + insetH
			default:
				sz = e.gridHeight(visibleChildren(k), inner, gridColumns(k), containerOf(k).Spacing.Get()) + insetH
			}
		}
		if !horizontal && e.rtl {
			// A column's cross axis is horizontal, so its start is the right
			// edge. Main-axis placement needs no swap: the lead mirror is what
			// puts "end" on the left.
			switch a {
			case "start":
				a = "end"
			case "end":
				a = "start"
			}
		}
		crossPos := 0.0
		if horizontal {
			crossPos = offsetY + crossAlign(a, availH, cs)
		} else {
			crossPos = offsetX + crossAlign(a, availW, cs)
		}

		me := k.MarginEdges()
		space := k.LayoutSpace()
		var r tree.Rect
		if horizontal {
			r = tree.Rect{X: pos + me.Left, Y: crossPos + me.Top, W: sz, H: cs}
		} else {
			r = tree.Rect{X: crossPos + me.Left, Y: pos + me.Top, W: cs, H: sz}
		}
		// Lay the content out in the full box, then expose only the share of
		// it the space animation has opened. The paint pass clips the rest.
		full := r
		if e.rtl && horizontal {
			span := availW
			ax := b.ScrollAxis()
			if (ax == tree.AxisX || ax == tree.AxisBoth) && used > span {
				span = used
			}
			r.X = offsetX + span - (r.X - offsetX) - r.W
		}
		k.SetBounds(r)
		e.children(k, r.W, r.H)
		shown := sz * space
		if horizontal {
			if e.rtl {
				span := availW
				ax := b.ScrollAxis()
				if (ax == tree.AxisX || ax == tree.AxisBoth) && used > span {
					span = used
				}
				r.X = offsetX + span - (full.X - offsetX) - full.W + full.W - shown
			}
			r.W = shown
			pos += me.Left + shown + me.Right + spacing*space + extra
		} else {
			r.H = shown
			pos += me.Top + shown + me.Bottom + spacing*space + extra
		}
		k.SetBounds(r)
	}
}

// treeItemNatural is a tree item's header plus the nested rows it shows. The
// row's own width comes from the tree, which stretches it; a declared width
// still wins.
func (e *Engine) treeItemNatural(k *tree.NodeBase, ti *tree.TreeItem, availW float64) (float64, float64) {
	h := tree.TreeItemHeader
	if ti.Expanded.Get() {
		ti.EachItemChild(func(c tree.Node) {
			_, ch := e.natural(c.Base(), maxf(availW-tree.TreeIndent, 0), 0)
			me := c.Base().MarginEdges()
			h += ch + me.Top + me.Bottom
		})
	}
	w := 0.0
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	return w, h
}

// treeItemChildren places the leading and trailing slots in the header band and
// the nested rows under it, indented one level. A closed item clears the whole
// nested subtree so none of it paints.
func (e *Engine) treeItemChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, insetL, insetT float64) {
	ti, ok := b.Node().(*tree.TreeItem)
	if !ok {
		e.linear(b, kids, w, h, insetL, false, insetT)
		return
	}
	header := tree.TreeItemHeader
	padRight := b.PaddingEdges().Right + b.BorderEdges().Right
	placeSlot := func(n tree.Node, x float64) {
		if n == nil {
			return
		}
		size := minf(40, header)
		n.Base().SetBounds(tree.Rect{X: x, Y: insetT + (header-size)/2, W: size, H: size})
		e.children(n.Base(), size, size)
	}
	if e.rtl {
		if ti.Icon.Get() == "" {
			placeSlot(ti.LeadingNode, w-padRight-80)
		}
		if ti.Trailing.Get() == "" {
			placeSlot(ti.TrailingNode, insetL)
		}
	} else {
		if ti.Icon.Get() == "" {
			placeSlot(ti.LeadingNode, insetL+40)
		}
		if ti.Trailing.Get() == "" {
			placeSlot(ti.TrailingNode, w-padRight-40)
		}
	}
	if !ti.Expanded.Get() {
		ti.EachItemChild(func(c tree.Node) { zeroBounds(c.Base()) })
		return
	}
	innerW := maxf(w-insetL-padRight-tree.TreeIndent, 0)
	x := insetL + tree.TreeIndent
	if e.rtl {
		x = insetL
	}
	y := insetT + header
	ti.EachItemChild(func(c tree.Node) {
		cb := c.Base()
		me := cb.MarginEdges()
		_, ch := e.natural(cb, maxf(innerW-me.Left-me.Right, 0), 0)
		if v := cb.Height(); v >= 0 {
			ch = v
		}
		cb.SetBounds(tree.Rect{X: x + me.Left, Y: y + me.Top, W: maxf(innerW-me.Left-me.Right, 0), H: ch})
		e.children(cb, maxf(innerW-me.Left-me.Right, 0), ch)
		y += me.Top + ch + me.Bottom
	})
}

// zeroBounds clears a subtree's boxes, so a closed accordion paints none of its
// body: paint still walks the children of a zero-size node, so the descendant
// boxes have to be cleared too.
func zeroBounds(b *tree.NodeBase) {
	b.SetBounds(tree.Rect{})
	for _, k := range b.Kids() {
		zeroBounds(k)
	}
}
