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

// wrap flows children left to right and starts a new run when the next child
// would cross the right edge. spacing separates children in a run and runs from
// each other; align places shorter children inside their run.
func (e *Engine) wrap(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX, offsetY float64) {
	c := containerOf(b)
	spacing := c.Spacing.Get()
	align := e.containerCrossAlign(b)
	mainAlign := e.containerMainAlign(b)

	type item struct {
		k        *tree.NodeBase
		x, w, h  float64
		fw, fh   float64
		run, idx int
	}
	// Most Wrap containers hold a handful of children. Keeping the working
	// slices on the stack until they outgrow the inline capacity avoids one
	// heap allocation per wrap per frame.
	const inline = 16
	var itemBuf [inline]item
	items := itemBuf[:0]
	var runBuf, runWBuf [inline]float64
	var runNBuf [inline]int
	runs, runW, runN := runBuf[:0], runWBuf[:0], runNBuf[:0]
	x := 0.0
	for _, k := range kids {
		mw, mh := e.natural(k, availW, availH)
		if v := k.Width(); v >= 0 {
			mw = v
		}
		if v := k.Height(); v >= 0 {
			mh = v
		}
		if mw > availW {
			mw = availW
		}
		fw, fh := mw, mh
		space := k.LayoutSpace()
		mw *= space
		mh *= space
		if x > 0 && x+mw > availW {
			x = 0
		}
		if x == 0 {
			runs = append(runs, 0)
			runW = append(runW, 0)
			runN = append(runN, 0)
		}
		run := len(runs) - 1
		if mh > runs[run] {
			runs[run] = mh
		}
		runW[run] = x + mw
		items = append(items, item{k: k, x: x, w: mw, h: mh, fw: fw, fh: fh, run: run, idx: runN[run]})
		runN[run]++
		x += mw + spacing*space
	}

	y, run := offsetY, 0
	for _, it := range items {
		for run < it.run {
			y += runs[run] + spacing
			run++
		}
		a := it.k.AlignSelf()
		if a == "" {
			a = align
		}
		h := it.h
		if a == "stretch" && it.k.Height() < 0 {
			h = runs[it.run]
		}
		// A run is usually narrower than the row, so mainAxisAlign can centre
		// it or spread it out, the same set a Row offers.
		lead, extra := distribute(mainAlign, availW-runW[it.run], runN[it.run])
		me := it.k.MarginEdges()
		yy := y + crossAlign(a, runs[it.run], h)
		xx := offsetX + lead + it.x + float64(it.idx)*extra + me.Left
		if e.rtl {
			xx = offsetX + availW - (xx - offsetX) - it.w
		}
		// The cell content keeps its full size; only the exposed box shrinks.
		it.k.SetBounds(tree.Rect{X: xx, Y: yy + me.Top, W: it.fw, H: it.fh})
		e.children(it.k, it.fw, it.fh)
		it.k.SetBounds(tree.Rect{X: xx, Y: yy + me.Top, W: it.w, H: h})
	}
}

// grid places children in equal-width columns; each row is as tall as its
// tallest child. A container child fills the cell, a sized one is aligned in it.
func (e *Engine) grid(b *tree.NodeBase, kids []*tree.NodeBase, availW, availH, offsetX, offsetY float64) {
	if gridVariant(b) == "masonry" {
		e.masonry(b, kids, availW, offsetX, offsetY)
		return
	}
	c := containerOf(b)
	cols := gridColumns(b)
	spacing := c.Spacing.Get()
	align := e.containerCrossAlign(b)
	mainAlign := e.containerMainAlign(b)
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	slots, rowH := e.gridSlots(kids, availW, availH, cols, spacing)
	var gridH float64
	for _, h := range rowH {
		gridH += h + spacing
	}
	if len(rowH) > 0 {
		gridH -= spacing
	}
	lead, extra := distribute(mainAlign, availH-gridH, len(rowH))
	rowTop := make([]float64, len(rowH))
	y := offsetY + lead
	for r, h := range rowH {
		rowTop[r] = y
		y += h + spacing + extra
	}
	for i, k := range kids {
		s := slots[i]
		a := k.AlignSelf()
		if a == "" {
			a = align
		}
		h := s.height
		if a == "stretch" && k.Height() < 0 {
			if s.rowSpan == 1 {
				h = rowH[s.row]
			} else {
				h = 0
				for r := s.row; r < s.row+s.rowSpan; r++ {
					h += rowH[r]
				}
				h += float64(s.rowSpan-1) * (spacing + extra)
			}
		}
		me := k.MarginEdges()
		spanW := float64(s.colSpan)*cellW + float64(s.colSpan-1)*spacing
		x := offsetX + float64(s.col)*(cellW+spacing) + crossAlign(a, spanW, s.width)
		if e.rtl {
			x = offsetX + availW - (x - offsetX) - s.width
		}
		k.SetBounds(tree.Rect{X: x + me.Left, Y: rowTop[s.row] + me.Top, W: s.width, H: h})
		e.children(k, s.width, h)
	}
}

// gridSlot is where one Grid child lands, including its span.
type gridSlot struct {
	row, col, rowSpan, colSpan int
	width, height              float64
}

// gridSlots places children in row-major order, skipping cells occupied by
// earlier spans, and returns the row heights needed for the result. A child
// spanning rows taller than the rows it covers grows its last row.
func (e *Engine) gridSlots(kids []*tree.NodeBase, availW, availH float64, cols int, spacing float64) ([]gridSlot, []float64) {
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	// A bitset avoids the per-cell map entries and growth allocations of a
	// map[[2]int]bool for the common small grids; large grids grow a slice.
	var occSmall [16]uint64
	occ := occSmall[:]
	ensureOcc := func(cell int) {
		need := cell/64 + 1
		for len(occ) < need {
			occ = append(occ, 0)
		}
	}
	isOcc := func(r, c int) bool {
		cell := r*cols + c
		if cell/64 >= len(occ) {
			return false
		}
		return occ[cell/64]&(uint64(1)<<uint(cell%64)) != 0
	}
	setOcc := func(r, c int) {
		cell := r*cols + c
		ensureOcc(cell)
		occ[cell/64] |= uint64(1) << uint(cell%64)
	}
	free := func(r, c, rs, cs int) bool {
		for rr := r; rr < r+rs; rr++ {
			for cc := c; cc < c+cs; cc++ {
				if isOcc(rr, cc) {
					return false
				}
			}
		}
		return true
	}
	slots := make([]gridSlot, len(kids))
	row, col := 0, 0
	maxRow := 0
	for i, k := range kids {
		cs := k.ColSpan()
		if cs > cols {
			cs = cols
		}
		rs := k.RowSpan()
		for {
			if col+cs > cols {
				row++
				col = 0
				continue
			}
			if free(row, col, rs, cs) {
				break
			}
			col++
		}
		for rr := row; rr < row+rs; rr++ {
			for cc := col; cc < col+cs; cc++ {
				setOcc(rr, cc)
			}
		}
		if end := row + rs; end > maxRow {
			maxRow = end
		}
		spanW := float64(cs)*cellW + float64(cs-1)*spacing
		mw := spanW
		if v := k.Width(); v >= 0 {
			mw = minf(v, spanW)
		}
		_, mh := e.natural(k, spanW, availH)
		if v := k.Height(); v >= 0 {
			mh = v
		}
		slots[i] = gridSlot{row: row, col: col, rowSpan: rs, colSpan: cs, width: mw, height: mh}
		col += cs
		if col >= cols {
			row++
			col = 0
		}
	}
	rowH := make([]float64, maxRow)
	for _, s := range slots {
		if s.rowSpan == 1 && s.height > rowH[s.row] {
			rowH[s.row] = s.height
		}
	}
	for _, s := range slots {
		if s.rowSpan <= 1 {
			continue
		}
		sum := float64(s.rowSpan-1) * spacing
		for r := s.row; r < s.row+s.rowSpan; r++ {
			sum += rowH[r]
		}
		if s.height > sum {
			rowH[s.row+s.rowSpan-1] += s.height - sum
		}
	}
	return slots, rowH
}

// gridColumns reads the column count, defaulting to one for a bad value.
// aspectRatio is the ratio an AspectRatio node asks for; anything else, or a
// ratio the design left at zero, reads as 1.
func aspectRatio(b *tree.NodeBase) float64 {
	if a, ok := b.Node().(*tree.AspectRatio); ok {
		if r := a.Ratio.Get(); r > 0 {
			return r
		}
	}
	return 1
}

// aspectNatural is the intrinsic size of an AspectRatio: the declared axis wins,
// and the other follows the ratio. With neither declared, the parent's width
// decides; a width-unbounded context falls back to the height.
func (e *Engine) aspectNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	r := aspectRatio(k)
	w, h := k.Width(), k.Height()
	switch {
	case w >= 0 && h < 0:
		h = w / r
	case h >= 0 && w < 0:
		w = h * r
	case w < 0 && h < 0:
		if availW > 0 {
			w, h = availW, availW/r
		} else if availH > 0 {
			w, h = availH*r, availH
		}
	}
	return clampSize(w, minSize(k, true), maxSize(k, true)),
		clampSize(h, minSize(k, false), maxSize(k, false))
}

// gridVariant reads a Grid's layout style: "normal" unless the design asks for
// masonry.
func gridVariant(b *tree.NodeBase) string {
	g, ok := b.Node().(*tree.Grid)
	if !ok || g.Variant.Get() == "" {
		return "normal"
	}
	return g.Variant.Get()
}

func gridColumns(b *tree.NodeBase) int {
	g, ok := b.Node().(*tree.Grid)
	if !ok {
		return 1
	}
	if n := int(g.Columns.Get()); n > 0 {
		return n
	}
	return 1
}

// wrapHeight is the height of a wrapped run of children at the given width.
func (e *Engine) wrapHeight(kids []*tree.NodeBase, availW, spacing float64) float64 {
	x, total, run := 0.0, 0.0, 0.0
	for _, k := range kids {
		mw, mh := e.natural(k, availW, 0)
		if v := k.Width(); v >= 0 {
			mw = v
		}
		if v := k.Height(); v >= 0 {
			mh = v
		}
		mw = minf(mw, availW)
		if x > 0 && x+mw > availW {
			total += run + spacing
			x, run = 0, 0
		}
		run = maxf(run, mh)
		x += mw + spacing
	}
	if len(kids) > 0 {
		total += run
	}
	return total
}

// masonry places each child in the shortest column top to bottom, so boxes of
// mixed heights pack without the ragged rows a normal grid forces. A child keeps
// its natural height at the column width; the columns share the width and the
// gap between them.
func (e *Engine) masonry(b *tree.NodeBase, kids []*tree.NodeBase, availW, offsetX, offsetY float64) {
	c := containerOf(b)
	cols := gridColumns(b)
	spacing := c.Spacing.Get()
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	colH := make([]float64, cols)
	for _, k := range kids {
		col := 0
		for i := 1; i < cols; i++ {
			if colH[i] < colH[col] {
				col = i
			}
		}
		w := cellW
		if v := k.Width(); v >= 0 {
			w = minf(v, cellW)
		}
		_, h := e.natural(k, w, 0)
		if v := k.Height(); v >= 0 {
			h = v
		}
		me := k.MarginEdges()
		x := offsetX + float64(col)*(cellW+spacing)
		if e.rtl {
			x = offsetX + availW - (x - offsetX) - w
		}
		y := offsetY + colH[col]
		k.SetBounds(tree.Rect{X: x + me.Left, Y: y + me.Top, W: w, H: h})
		e.children(k, w, h)
		colH[col] += h + me.Top + me.Bottom + spacing
	}
}

// masonryHeight is the tallest column, which is the height a masonry grid needs
// at the given width.
func (e *Engine) masonryHeight(kids []*tree.NodeBase, availW float64, cols int, spacing float64) float64 {
	cellW := (availW - spacing*float64(cols-1)) / float64(cols)
	if cellW < 0 {
		cellW = 0
	}
	colH := make([]float64, cols)
	for _, k := range kids {
		col := 0
		for i := 1; i < cols; i++ {
			if colH[i] < colH[col] {
				col = i
			}
		}
		w := cellW
		if v := k.Width(); v >= 0 {
			w = minf(v, cellW)
		}
		_, h := e.natural(k, w, 0)
		if v := k.Height(); v >= 0 {
			h = v
		}
		me := k.MarginEdges()
		colH[col] += h + me.Top + me.Bottom + spacing
	}
	tallest := 0.0
	for _, h := range colH {
		tallest = maxf(tallest, h-spacing)
	}
	return maxf(tallest, 0)
}

// gridHeight is the total height of the grid rows at the given width.
func (e *Engine) gridHeight(kids []*tree.NodeBase, availW float64, cols int, spacing float64) float64 {
	_, rowH := e.gridSlots(kids, availW, 0, cols, spacing)
	total := 0.0
	for i, h := range rowH {
		if i > 0 {
			total += spacing
		}
		total += h
	}
	return total
}

// gridNaturalWidth is the sum of the widest child in each column.
func (e *Engine) gridNaturalWidth(kids []*tree.NodeBase, availW float64, cols int, spacing float64) float64 {
	colW := make([]float64, cols)
	col := 0
	for _, k := range kids {
		w, _ := e.natural(k, availW, 0)
		if v := k.Width(); v >= 0 {
			w = v
		}
		cs := k.ColSpan()
		if cs > cols {
			cs = cols
		}
		share := maxf((w-spacing*float64(cs-1))/float64(cs), 0)
		for j := 0; j < cs && col+j < cols; j++ {
			colW[col+j] = maxf(colW[col+j], share)
		}
		col += cs
		if col >= cols {
			col = 0
		}
	}
	total := spacing * float64(cols-1)
	for _, w := range colW {
		total += w
	}
	return total
}
