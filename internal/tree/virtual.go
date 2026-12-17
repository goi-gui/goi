package tree

import (
	"math"
	"reflect"
	"sort"

	"github.com/goi-gui/goi/internal/syntax"
)

// virtualEstimate is the row size a window assumes before it has measured one.
// It is only a guess for the scrollbar and for the first window; layout replaces
// it as soon as a row is on screen.
const virtualEstimate = 48.0

// virtualEach is the window state of a range loop whose scroll container asked
// for "virtual: auto". The loop builds only [first,last) of its rows; the rows
// above the window are represented by a blank leading node and the full content
// extent tells the scrollbar how much list is left.
type virtualEach struct {
	axis Axis
	// count is how many items the range has, independent of the window.
	count int
	first int
	last  int
	// sizes and known hold the measured main-axis size of each item, indexed by
	// the item's position. An unknown item uses est until it is on screen.
	sizes []float64
	known []bool
	est   float64
	gap   float64
	// measured marks that est came from a real row, so later windows do not
	// keep changing it.
	measured bool
	// bit is a Fenwick tree of sizeAt(i)+gap, so a measured row updates in
	// O(log n) instead of rebuilding a prefix array over the whole list. model
	// counts count/gap/estimate changes that still need a full rebuild.
	bit    []float64
	bitVer uint64
	bitGap float64
	model  uint64
	total  float64
	lead   *NodeBase
	trail  *NodeBase
	// keys caches a map range's sorted keys for one store write, so scrolling
	// does not sort the whole map on every window move.
	keys    []string
	keysVer uint64
	// pinned holds rows that left the window while they contained the focused
	// node. They stay in the tree hidden, so focus and IME state survive, and
	// the row is reused when its key enters the window again.
	pinned []*loopRow
}

// virtualFlow reports whether a container lays its children out as one linear
// run, which is what the leading and trailing window extents assume.
func virtualFlow(b *NodeBase) bool {
	switch b.Node().Kind() {
	case "Column", "Row", "Flex", "TitleBar",
		"List", "Menu", "NavigationRail", "NavigationDrawer",
		"Toolbar", "ButtonGroup", "Breadcrumb":
		return true
	}
	return false
}

// flowSpacing is the gap a linear container puts between children. It is the
// same cell layout reads, so the window's pitch math matches what layout does.
func flowSpacing(b *NodeBase) float64 {
	if c, ok := b.Node().(interface{ M3() *Component }); ok {
		return c.M3().Spacing.Get()
	}
	switch n := b.Node().(type) {
	case *Column:
		return n.Spacing.Get()
	case *Row:
		return n.Spacing.Get()
	case *Flex:
		return n.Spacing.Get()
	case *TitleBar:
		return n.Spacing.Get()
	}
	return 0
}

// containerMainAlign is "start" or empty for a linear container, the only
// alignment a window can honor: centering or spacing the built rows would place
// them by their own short count instead of the whole list.
func containerMainAlign(b *NodeBase) string {
	if c, ok := b.Node().(interface{ M3() *Component }); ok {
		return c.M3().MainAlign.Get()
	}
	switch n := b.Node().(type) {
	case *Column:
		return n.MainAlign.Get()
	case *Row:
		return n.MainAlign.Get()
	case *Flex:
		return n.MainAlign.Get()
	case *TitleBar:
		return n.MainAlign.Get()
	}
	return ""
}

// initVirtual decides whether a range loop can be windowed. It is deliberately
// conservative: a loop the window math cannot place falls back to building
// every row, with one warning, instead of painting rows in the wrong place.
func (t *Tree) initVirtual(eb *eachBlock) {
	p := eb.parent
	if p == nil || p.virtual.Get() != "auto" {
		return
	}
	axis := p.ScrollAxis()
	if axis == AxisNone {
		t.warnf("virtual: %s is not scrolling; give it scroll: true and a bounded size", p.Node().Kind())
		return
	}
	if axis == AxisBoth {
		axis = AxisY
	}
	if eb.owner != nil {
		t.warnf("virtual: only a top-level for loop can be windowed, not one inside another row")
		return
	}
	if hasControl(eb.arm) {
		t.warnf("virtual: a loop with continue or break cannot be windowed")
		return
	}
	if callsHandler(eb.rng) {
		t.warnf("virtual: a loop over a store handler result cannot be windowed; store the list first")
		return
	}
	if p.Snapping() {
		// A snap point is a child edge; the rows outside the window have no
		// nodes to snap to, so the wheel would settle on the wrong row.
		t.warnf("virtual: scroll snap needs every row position; remove scrollSnapType or virtual")
		return
	}
	_, table := p.Node().(*Table)
	if table && p.AST != nil {
		// The window model owns every row; a row written outside the loop
		// would shift the built rows without being part of the extent.
		for _, m := range p.AST.Members {
			if el, ok := m.(*syntax.Element); ok && el.Name == "TableRow" {
				t.warnf("virtual: a table windows one loop; put every TableRow inside it")
				return
			}
		}
	}
	if !table && !virtualFlow(p) {
		t.warnf("virtual: %s cannot window a loop yet; use a Column, Row, Flex, List or Table", p.Node().Kind())
		return
	}
	if ma := containerMainAlign(p); ma != "" && ma != "start" {
		t.warnf("virtual: mainAxisAlign %q cannot window a loop; the rows are positioned from the start", ma)
		return
	}
	eb.virtual = &virtualEach{axis: axis, est: virtualEstimate}
	p.virtualLoop = true
}

// sizeAt is the main-axis size of item i: what layout measured, or the estimate
// for an item that has not been on screen yet.
func (v *virtualEach) sizeAt(i int) float64 {
	s := v.est
	if i < len(v.known) && v.known[i] {
		s = v.sizes[i]
	}
	// A row that takes no room cannot move the window forward; one pixel keeps
	// the search finite without changing where a real row lands.
	if s < 1 {
		s = 1
	}
	return s
}

// ensure makes the per-item slices match count, keeping the sizes already
// measured for the items that remain.
func (v *virtualEach) ensure(count int) {
	if len(v.sizes) == count {
		return
	}
	sizes := make([]float64, count)
	known := make([]bool, count)
	copy(sizes, v.sizes)
	copy(known, v.known)
	v.sizes, v.known = sizes, known
	if v.first > count {
		v.first = count
	}
	if v.last > count {
		v.last = count
	}
}

// virtualBase is where the loop's children start along the scroll axis: the
// container's leading padding, a table's header band, and any static siblings
// written before the loop. The siblings move the window with the content, so
// leaving them out would pick rows as if the loop started at the edge.
func virtualBase(p *NodeBase, at int, gap float64) float64 {
	pe, be := p.PaddingEdges(), p.BorderEdges()
	if t, ok := p.Node().(*Table); ok {
		return pe.Top + be.Top + t.HeaderBand()
	}
	if p.ScrollAxis() == AxisX {
		base := pe.Left + be.Left
		end, before := base, false
		for i := 0; i < at && i < len(p.kids); i++ {
			k := p.kids[i]
			if !k.TakesSpace() {
				continue
			}
			b := k.Bounds()
			if e := b.X + b.W + k.MarginEdges().Right; e > end {
				end = e
			}
			before = true
		}
		if before {
			end += gap
		}
		return end
	}
	base := pe.Top + be.Top
	end, before := base, false
	for i := 0; i < at && i < len(p.kids); i++ {
		k := p.kids[i]
		if !k.TakesSpace() {
			continue
		}
		b := k.Bounds()
		if e := b.Y + b.H + k.MarginEdges().Bottom; e > end {
			end = e
		}
		before = true
	}
	if before {
		end += gap
	}
	return end
}

// virtualView is the length of the container's viewport along axis. It mirrors
// the extent computeScrollMax compares against, so the window covers exactly
// what a scroll offset can show.
func virtualView(p *NodeBase, axis Axis) float64 {
	pe, be := p.PaddingEdges(), p.BorderEdges()
	if axis == AxisX {
		return maxf(p.bounds.W-pe.Right-be.Right, 0)
	}
	return maxf(p.bounds.H-pe.Bottom-be.Bottom, 0)
}

// virtualWindow measures the content model and returns the item range the
// viewport shows, with a quarter screen of overscan on each side. It updates the
// full extent the scrollbar needs, so a window is cheap to move.
func (t *Tree) virtualWindow(eb *eachBlock, count int) (first, last int) {
	v := eb.virtual
	if v.count != count {
		v.count = count
		v.ensure(count)
		v.model++
	}
	p := eb.parent
	gap := flowSpacing(p)
	if _, ok := p.Node().(*Table); ok {
		gap = 0
	}
	if gap != v.gap {
		v.gap = gap
		v.model++
	}
	base := virtualBase(p, eb.at, v.gap)
	view := virtualView(p, v.axis)
	if view <= 0 {
		// The first window is measured before layout has run. A screen-sized
		// guess keeps the first frame cheap and is replaced on the same pass.
		view = 600
	}

	if v.bitVer != v.model || len(v.bit) != count+1 || v.bitGap != v.gap {
		v.buildBit(count)
	}
	v.total = v.bitSum(count) - v.gap
	if v.total < 0 {
		v.total = 0
	}
	// Static siblings after the loop (a footer, a load-more button) are part
	// of the content too; their laid-out end is the honest extent.
	extent := base + v.total
	for _, k := range p.kids {
		if !k.TakesSpace() || eb.ownsNode(k) {
			continue
		}
		b := k.Bounds()
		e := b.Y + b.H
		if v.axis == AxisX {
			e = b.X + b.W
		}
		if e > extent {
			extent = e
		}
	}
	p.setVirtualExtent(extent, v.axis)
	// The viewport can change size without the extent changing, so the offset
	// below must clamp against this pass, not the cached one.
	p.scrollMaxAt = 0

	offset := p.ScrollOffsetFor(v.axis)
	pad := view * 0.25
	lo := offset - pad
	hi := offset + view + pad
	first = sort.Search(count, func(i int) bool {
		return base+v.bitSum(i)+v.sizeAt(i) > lo
	})
	if first > count {
		first = count
	}
	last = first
	for last < count && base+v.bitSum(last) < hi {
		last++
	}
	if count > 0 && last == first && first < count {
		last = first + 1
	}
	return first, last
}

// PrepareVirtual refills a loop whose viewport moved to a different window. It
// runs before layout, when the scroll offsets and the last measurements are up
// to date, so the rows that appear are the ones this frame will draw.
func (t *Tree) PrepareVirtual() {
	if t == nil {
		return
	}
	t.quiet = true
	defer func() { t.quiet = false }()
	for _, eb := range append([]*eachBlock(nil), t.eachs...) {
		v := eb.virtual
		if v == nil || eb.dead || !t.live(eb.parent) {
			continue
		}
		count, ok := t.rangeCount(eb)
		if !ok {
			continue
		}
		first, last := t.virtualWindow(eb, count)
		if first != v.first || last != v.last {
			t.virtualScroll = true
			t.fillEach(eb)
			t.virtualScroll = false
		} else if t.sizeVirtualGaps(eb) {
			// A new spacer has to join the flow; the rows themselves are fine.
			t.placeVirtual(eb, t.virtualRows(eb))
		}
	}
}

// HasVirtual reports whether the tree windows any loop, so layout can take the
// multi-pass path only when it matters.
func (t *Tree) HasVirtual() bool {
	if t == nil {
		return false
	}
	for _, eb := range t.eachs {
		if eb.virtual != nil && !eb.dead {
			return true
		}
	}
	return false
}

// FinishVirtual records the sizes layout just gave the window rows. It reports
// whether the window should move, so the layout pass can settle it before the
// frame paints.
func (t *Tree) FinishVirtual() bool {
	if t == nil || !t.HasVirtual() {
		return false
	}
	moved := false
	for _, eb := range append([]*eachBlock(nil), t.eachs...) {
		v := eb.virtual
		if v == nil || eb.dead || !t.live(eb.parent) {
			continue
		}
		count, ok := t.rangeCount(eb)
		if !ok || count == 0 {
			continue
		}
		if tab, ok := eb.parent.Node().(*Table); ok {
			// An expression can set a row's selected flag, so the data-index
			// selection is refreshed after the expression pass.
			tab.syncVirtualSelection()
			for _, row := range eb.rows {
				for _, n := range row.nodes {
					if tr, ok := n.Node().(*TableRow); ok {
						tab.captureRowSelection(tr)
					}
				}
			}
		}
		sum, seen := 0.0, 0
		changed := false
		for i, row := range eb.rows {
			idx := v.first + i
			if idx >= count {
				break
			}
			size := v.rowSize(row)
			if size <= 0 {
				continue
			}
			v.ensure(count)
			if !v.known[idx] || math.Abs(v.sizes[idx]-size) > 0.5 {
				old := v.sizeAt(idx)
				v.sizes[idx] = size
				v.known[idx] = true
				if v.bitVer == v.model && idx < len(v.bit) {
					v.bitAdd(idx, size-old)
				} else {
					v.model++
				}
				changed = true
			}
			sum += size
			seen++
		}
		// The first measured window sets the estimate for items the scrollbar
		// still has to guess. Keeping it fixed afterwards stops unseen rows
		// from sliding around as the reader scrolls.
		if seen > 0 && sum > 0 && !v.measured {
			v.est = sum / float64(seen)
			v.measured = true
			v.model++
		}
		first, last := t.virtualWindow(eb, count)
		if first != v.first || last != v.last {
			moved = true
		}
		// A measured row that changed the model also moves the trailing
		// spacer, which only a refill re-inserts.
		if changed && v.trail != nil {
			moved = true
		}
	}
	return moved
}

// rowSize is the main-axis reach of one loop iteration, including its margins
// and the spacing between the iteration's own nodes. Two nodes in one row are
// one item, not two, so the span between them counts.
func (v *virtualEach) rowSize(row *loopRow) float64 {
	start, end := math.Inf(1), math.Inf(-1)
	for _, n := range row.nodes {
		if !n.TakesSpace() {
			continue
		}
		b := n.Bounds()
		me := n.MarginEdges()
		var a, z float64
		if v.axis == AxisX {
			a, z = b.X-me.Left, b.X+b.W+me.Right
		} else {
			a, z = b.Y-me.Top, b.Y+b.H+me.Bottom
		}
		if a < start {
			start = a
		}
		if z > end {
			end = z
		}
	}
	if end <= start {
		return 0
	}
	return end - start
}

// setVirtualExtent records the full content extent along axis. It replaces the
// scan over the built children, which only cover the window.
func (b *NodeBase) setVirtualExtent(extent float64, axis Axis) {
	if b.virtualExtent == extent && b.virtualExtentAxis == axis {
		return
	}
	b.virtualExtent, b.virtualExtentAxis = extent, axis
	b.scrollMaxAt = 0
}

// buildBit fills the Fenwick tree for count items in O(n).
func (v *virtualEach) buildBit(count int) {
	if cap(v.bit) < count+1 {
		v.bit = make([]float64, count+1)
	} else {
		v.bit = v.bit[:count+1]
		clear(v.bit)
	}
	bit := v.bit
	for i := 0; i < count; i++ {
		bit[i+1] += v.sizeAt(i) + v.gap
		if p := i + 1 + ((i + 1) & -(i + 1)); p <= count {
			bit[p] += bit[i+1]
		}
	}
	v.bitVer = v.model
	v.bitGap = v.gap
}

// bitAdd adds delta to item idx in the Fenwick tree.
func (v *virtualEach) bitAdd(idx int, delta float64) {
	if delta == 0 || idx < 0 {
		return
	}
	for j := idx + 1; j < len(v.bit); j += j & -j {
		v.bit[j] += delta
	}
}

// bitSum is where item i starts, before padding: the sum of the first i items.
func (v *virtualEach) bitSum(i int) float64 {
	if i <= 0 || len(v.bit) == 0 {
		return 0
	}
	if i >= len(v.bit) {
		i = len(v.bit) - 1
	}
	s := 0.0
	for j := i; j > 0; j -= j & -j {
		s += v.bit[j]
	}
	return s
}

// pos is where item i starts along the window model, before padding.
func (v *virtualEach) pos(i int) float64 {
	if i < 0 || i >= len(v.bit) {
		return 0
	}
	return v.bitSum(i)
}

// ownsNode reports whether a child belongs to the window, so the extent scan
// does not confuse a built row with a static sibling.
func (eb *eachBlock) ownsNode(k *NodeBase) bool {
	for _, n := range eb.nodes {
		if n == k {
			return true
		}
	}
	v := eb.virtual
	return v != nil && (v.lead == k || v.trail == k)
}

// sizeVirtualGaps sets the blank leading and trailing nodes from the current
// model. It reports whether it had to create one, which only placeVirtual can
// put into the flow.
func (t *Tree) sizeVirtualGaps(eb *eachBlock) bool {
	v := eb.virtual
	p := eb.parent
	if table, ok := p.Node().(*Table); ok {
		lead := 0.0
		if v.first > 0 && v.first < len(v.bit) {
			lead = v.bitSum(v.first)
		}
		table.VirtualLead = lead
		table.VirtualExtent = v.total
		return false
	}
	created := false
	leadSize := 0.0
	if v.first > 0 && v.first < len(v.bit) {
		leadSize = v.bitSum(v.first) - v.gap
	}
	if leadSize > 0 {
		if v.lead == nil {
			v.lead = t.newVirtualGap(p, leadSize, v.axis)
			created = true
		} else {
			t.setGapSize(v.lead, leadSize, v.axis)
		}
	} else {
		t.dropGap(&v.lead)
	}
	trailSize := 0.0
	if v.last < v.count {
		trailSize = v.total - v.pos(v.last)
	}
	if trailSize > 0 {
		if v.trail == nil {
			v.trail = t.newVirtualGap(p, trailSize, v.axis)
			created = true
		} else {
			t.setGapSize(v.trail, trailSize, v.axis)
		}
	} else {
		t.dropGap(&v.trail)
	}
	return created
}

// virtualRows collects the nodes of the active rows for a reinsert.
func (t *Tree) virtualRows(eb *eachBlock) []*NodeBase {
	rows := make([]*NodeBase, 0, len(eb.nodes))
	for _, row := range eb.rows {
		rows = append(rows, row.nodes...)
	}
	return rows
}

// placeVirtual puts the window's rows in the loop slot, with a blank node above
// the first one when the list is scrolled into its middle. A table has no
// spacer nodes: its own virtual lead and extent place the rows.
func (t *Tree) placeVirtual(eb *eachBlock, rows []*NodeBase) {
	v := eb.virtual
	p := eb.parent
	if t.sizeVirtualGaps(eb) {
		// A new spacer joins the flow, so the rows are reinserted around it.
		rows = t.virtualRows(eb)
	}

	seq := make([]*NodeBase, 0, len(rows)+2)
	if v.lead != nil {
		seq = append(seq, v.lead)
	}
	seq = append(seq, rows...)
	if v.trail != nil {
		seq = append(seq, v.trail)
	}

	loop := make(map[*NodeBase]bool, len(seq)+len(eb.nodes))
	for _, n := range eb.nodes {
		loop[n] = true
	}
	if v.lead != nil {
		loop[v.lead] = true
	}
	if v.trail != nil {
		loop[v.trail] = true
	}
	base := make([]*NodeBase, 0, len(p.kids))
	for _, k := range p.kids {
		if !loop[k] {
			base = append(base, k)
		}
	}
	at := min(eb.at, len(base))
	out := make([]*NodeBase, 0, len(base)+len(seq))
	out = append(out, base[:at]...)
	out = append(out, seq...)
	out = append(out, base[at:]...)
	p.kids = out
}

// newVirtualGap makes the invisible box that stands in for the rows above or
// below the window. It is a plain flow node with a declared main size, so the
// existing linear layout places it exactly like a row while paint draws nothing.
func (t *Tree) newVirtualGap(parent *NodeBase, size float64, axis Axis) *NodeBase {
	n := newNode("Column")
	b := n.Base()
	b.node = n
	b.parent = parent
	b.tree = t
	b.properties()
	b.visible.Set(true)
	b.pointerEvents.Set("none")
	t.setGapSize(b, size, axis)
	return b
}

// setGapSize gives a spacer its main-axis size.
func (t *Tree) setGapSize(g *NodeBase, size float64, axis Axis) {
	if axis == AxisX {
		g.height.Clear()
		g.width.Set(size)
		return
	}
	g.width.Clear()
	g.height.Set(size)
}

// dropGap removes a spacer that no longer has room to represent.
func (t *Tree) dropGap(g **NodeBase) {
	if *g == nil {
		return
	}
	if t.live(*g) {
		t.Remove((*g).node)
	}
	*g = nil
}

// rangeSeq is a lazy view of a loop's range. A windowed loop must know how many
// items there are and read one at a time; copying the list into pairs on every
// scroll frame would make the window O(n) again.
type rangeSeq struct {
	slice  reflect.Value
	mapv   reflect.Value
	keys   []string
	n      int
	number bool
}

// seqOf turns a range value into a lazy sequence. It mirrors rangePairs: a
// slice or array gives index and element, a string-keyed map gives key and
// value, and a number counts from zero.
func seqOf(v any) (rangeSeq, bool) {
	if v == nil {
		return rangeSeq{}, false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return rangeSeq{}, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		return rangeSeq{slice: rv, n: rv.Len()}, true
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return rangeSeq{}, false
		}
		keys := make([]string, 0, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			keys = append(keys, iter.Key().String())
		}
		sort.Strings(keys)
		return rangeSeq{mapv: rv, keys: keys, n: len(keys)}, true
	}
	if n, ok := normalize(v); ok {
		f, isNum := n.(float64)
		if !isNum {
			return rangeSeq{}, false
		}
		count := int(f)
		if count < 0 {
			count = 0
		}
		return rangeSeq{n: count, number: true}, true
	}
	return rangeSeq{}, false
}

// at reads one iteration.
func (s *rangeSeq) at(i int) rangePair {
	if i < 0 || i >= s.n {
		return rangePair{}
	}
	if s.number {
		return rangePair{key: float64(i), value: float64(i)}
	}
	if s.mapv.IsValid() {
		k := s.keys[i]
		kv := reflect.ValueOf(k)
		if kv.Type() != s.mapv.Type().Key() {
			kv = kv.Convert(s.mapv.Type().Key())
		}
		return rangePair{key: k, value: s.mapv.MapIndex(kv).Interface()}
	}
	return rangePair{key: float64(i), value: s.slice.Index(i).Interface()}
}

// rangeCount is the number of items a loop walks, without building the pairs.
func (t *Tree) rangeCount(eb *eachBlock) (int, bool) {
	seq, ok := t.virtualSeq(eb)
	if !ok {
		return 0, false
	}
	return seq.n, true
}

// virtualSeq returns the lazy range a windowed loop walks. A map's keys are
// sorted once per store write, not once per scroll.
func (t *Tree) virtualSeq(eb *eachBlock) (rangeSeq, bool) {
	v, ok := t.rangeValue(eb)
	if !ok {
		return rangeSeq{}, false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return rangeSeq{}, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Map {
		return seqOf(v)
	}
	if rv.Type().Key().Kind() != reflect.String {
		return rangeSeq{}, false
	}
	keys := eb.virtual.keys
	if eb.virtual.keysVer != t.dataVersion || len(keys) != rv.Len() {
		keys = keys[:0]
		iter := rv.MapRange()
		for iter.Next() {
			keys = append(keys, iter.Key().String())
		}
		sort.Strings(keys)
		eb.virtual.keys = keys
		eb.virtual.keysVer = t.dataVersion
	}
	return rangeSeq{mapv: rv, keys: keys, n: len(keys)}, true
}

// fillVirtual is the windowed fill path. It returns false when the range cannot
// be read lazily, so the caller falls back to building every row once.
func (t *Tree) fillVirtual(eb *eachBlock) bool {
	seq, ok := t.virtualSeq(eb)
	if !ok {
		if !eb.virtualWarned {
			eb.virtualWarned = true
			t.warnf("virtual: the for loop's range is not a list or a count; building every row")
		}
		return false
	}
	count := seq.n
	v := eb.virtual
	if count == 0 {
		first, last := t.virtualWindow(eb, 0)
		v.first, v.last = first, last
		old := eb.rows
		eb.rows, eb.nodes = nil, nil
		t.dropLeaving(eb)
		for _, row := range old {
			t.removeRow(row)
		}
		for _, row := range v.pinned {
			t.removeRow(row)
		}
		v.pinned = nil
		t.dropGap(&v.lead)
		t.dropGap(&v.trail)
		if tab, ok := eb.parent.Node().(*Table); ok {
			tab.VirtualLead, tab.VirtualExtent = 0, 0
			tab.Virtual, tab.VirtualCount = false, 0
			tab.virtualSelection = nil
		}
		t.placeVirtual(eb, nil)
		t.prune()
		eb.parent.mark(DirtyLayout)
		eb.initialized = true
		return true
	}

	first, last := t.virtualWindow(eb, count)
	iters, keyed := t.windowIters(eb, &seq, first, last)
	old := eb.rows
	// A pinned row keeps the node focus lives on. Forget the ones focus left.
	pinnedByKey := make(map[string]*loopRow, len(v.pinned))
	keptPins := v.pinned[:0]
	for _, row := range v.pinned {
		if t.rowNodesLive(row) && rowFocused(row) {
			keptPins = append(keptPins, row)
			if row.key != "" {
				pinnedByKey[row.key] = row
			}
			continue
		}
		row.dead = true
		t.removeRow(row)
	}
	v.pinned = keptPins
	tab, isTable := eb.parent.Node().(*Table)
	if isTable {
		tab.syncVirtualSelection()
		// A row leaving the window keeps its selection in the table, so
		// rebuilding it later does not forget the flag.
		for _, row := range old {
			for _, n := range row.nodes {
				if tr, ok := n.Node().(*TableRow); ok {
					tab.captureRowSelection(tr)
				}
			}
		}
	}
	byKey := make(map[string]*loopRow, len(old))
	if keyed {
		for _, row := range old {
			if row.key != "" {
				if _, exists := byKey[row.key]; !exists {
					byKey[row.key] = row
				}
			}
		}
	}
	used := make(map[*loopRow]bool, len(old))
	seenKeys := make(map[string]bool, len(iters))
	active := make([]*loopRow, 0, last-first)
	rows := make([]*NodeBase, 0, last-first)
	for _, it := range iters {
		if keyed {
			if seenKeys[it.key] {
				t.warnf("for: duplicate key %q; the first row wins", it.key)
			}
			seenKeys[it.key] = true
			if row, ok := pinnedByKey[it.key]; ok && !used[row] {
				used[row] = true
				delete(pinnedByKey, it.key)
				row.dead = false
				t.updateRowScope(row, it)
				if _, ok := t.refreshControls(row); ok {
					for _, n := range row.nodes {
						n.SetVisible(true)
					}
					active = append(active, row)
					rows = append(rows, row.nodes...)
					t.refillNested(row)
					continue
				}
				row.dead = true
				t.removeRow(row)
			}
			if row, ok := byKey[it.key]; ok && !used[row] {
				used[row] = true
				row.dead = false
				t.updateRowScope(row, it)
				if _, ok := t.refreshControls(row); ok {
					active = append(active, row)
					rows = append(rows, row.nodes...)
					t.refillNested(row)
					continue
				}
				row.dead = true
				t.removeRow(row)
			}
		}
		row := t.buildRow(eb, it)
		t.applyLoopControls(row)
		if eb.initialized && t.syncDone && !t.virtualScroll {
			for _, n := range row.nodes {
				n.startEnterOnBuild()
			}
		}
		active = append(active, row)
		rows = append(rows, row.nodes...)
	}
	for _, row := range old {
		if used[row] {
			continue
		}
		if keyed && row.key != "" && rowFocused(row) {
			// Keep the focused row alive but out of the flow until its key is
			// back in the window.
			for _, n := range row.nodes {
				n.SetVisible(false)
			}
			v.pinned = append(v.pinned, row)
			continue
		}
		row.dead = true
		t.removeRow(row)
	}
	t.dropLeaving(eb)
	eb.rows = active
	eb.nodes = eb.nodes[:0]
	for i, row := range active {
		for _, n := range row.nodes {
			if tr, ok := n.Node().(*TableRow); ok {
				tr.VirtualIndex = first + i
				if isTable {
					if tab.virtualSelection[tr.VirtualIndex] {
						tr.Selected.Set(true)
					}
					// A design can seed a row's selected flag, so the first window
					// records it in the data-index selection too.
					tab.captureRowSelection(tr)
				}
			}
		}
		eb.nodes = append(eb.nodes, row.nodes...)
	}
	if isTable {
		tab.Virtual = true
		tab.VirtualCount = count
	}
	v.first, v.last = first, last
	t.placeVirtual(eb, rows)
	t.prune()
	eb.parent.mark(DirtyLayout)
	eb.initialized = true
	return true
}

// windowIters prepares the iterations in [first,last). It evaluates a key per
// item only when the design wrote one; without keys the window rebuilds its
// rows, because there is no identity to carry state across a scroll.
func (t *Tree) windowIters(eb *eachBlock, seq *rangeSeq, first, last int) ([]eachIter, bool) {
	keyed := eb.keyable
	iters := make([]eachIter, 0, last-first)
	for i := first; i < last; i++ {
		pair := seq.at(i)
		sc := eb.scope
		var idxSc, valSc *scope
		if eb.val != "" {
			valSc = &scope{name: eb.val, value: pair.value, parent: sc}
			sc = valSc
		}
		if eb.key != "" {
			idxSc = &scope{name: eb.key, value: pair.key, parent: sc}
			sc = idxSc
		}
		it := eachIter{pair: pair, sc: sc, idxSc: idxSc, valSc: valSc}
		if keyed {
			k, ok := t.rowKey(eb, sc)
			if !ok {
				keyed = false
				continue
			}
			it.key = k
		}
		iters = append(iters, it)
	}
	if keyed {
		return iters, true
	}
	// A key was written but one row could not produce it. Rebuild without keys
	// so the fill still agrees on one path.
	iters = iters[:0]
	for i := first; i < last; i++ {
		iters = append(iters, t.plainIter(eb, seq.at(i)))
	}
	return iters, false
}

// plainIter is windowIters without key evaluation.
func (t *Tree) plainIter(eb *eachBlock, pair rangePair) eachIter {
	sc := eb.scope
	var idxSc, valSc *scope
	if eb.val != "" {
		valSc = &scope{name: eb.val, value: pair.value, parent: sc}
		sc = valSc
	}
	if eb.key != "" {
		idxSc = &scope{name: eb.key, value: pair.key, parent: sc}
		sc = idxSc
	}
	return eachIter{pair: pair, sc: sc, idxSc: idxSc, valSc: valSc}
}

// syncVirtualSelection makes the data-index selection map ready.
func (t *Table) syncVirtualSelection() {
	if t.virtualSelection == nil {
		t.virtualSelection = map[int]bool{}
	}
}

// captureRowSelection records a built row's selected flag against its data
// index, so the flag survives the row leaving the window.
func (t *Table) captureRowSelection(row *TableRow) {
	if row.VirtualIndex < 0 {
		return
	}
	if row.Selected.Get() {
		t.virtualSelection[row.VirtualIndex] = true
	} else {
		delete(t.virtualSelection, row.VirtualIndex)
	}
}

// rowFocused reports whether the focus lives in one of the row's nodes.
func rowFocused(row *loopRow) bool {
	for _, n := range row.nodes {
		if nodeFocused(n) {
			return true
		}
	}
	return false
}

func nodeFocused(b *NodeBase) bool {
	if b.StateFocused() {
		return true
	}
	for _, k := range b.kids {
		if nodeFocused(k) {
			return true
		}
	}
	return false
}
