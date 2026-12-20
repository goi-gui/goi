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

// A FAB menu is a 56dp FAB with its actions stacked above it, 16dp apart.
const (
	fabSize = 56.0
	fabGap  = 16.0
)

// fabMenuNatural is the size of a FAB menu: the FAB alone while closed, and the
// FAB plus every action while open.
func (e *Engine) fabMenuNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	cv, ok := e.componentOf(k)
	if !ok || !cv.Expanded {
		return fabSize, fabSize
	}
	w, h := fabSize, fabSize
	for _, kid := range visibleChildren(k) {
		kw, kh := e.natural(kid, availW, availH)
		if v := kid.Width(); v >= 0 {
			kw = v
		}
		if v := kid.Height(); v >= 0 {
			kh = v
		}
		w = maxf(w, kw)
		h += fabGap + kh
	}
	return w, h
}

// fabMenuChildren stacks the actions above the FAB, right-aligned, with the
// first declared action closest to the FAB. A closed menu gives its actions no
// bounds at all, so they neither draw nor take a click.
func (e *Engine) fabMenuChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h float64) {
	cv, ok := e.componentOf(b)
	if !ok || !cv.Expanded {
		for _, k := range kids {
			k.SetBounds(tree.Rect{})
			e.children(k, 0, 0)
		}
		return
	}
	pe, be := b.PaddingEdges(), b.BorderEdges()
	innerW := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	right := pe.Left + be.Left + innerW
	y := h - pe.Bottom - be.Bottom - fabSize
	for _, k := range kids {
		kw, kh := e.natural(k, innerW, y)
		if v := k.Width(); v >= 0 {
			kw = v
		}
		if v := k.Height(); v >= 0 {
			kh = v
		}
		y -= fabGap + kh
		k.SetBounds(tree.Rect{X: right - kw, Y: y, W: kw, H: kh})
		e.children(k, kw, kh)
	}
}

// popoverNatural is the anchor's own size: the panel floats over the page and
// takes no room in the flow, exactly like a tooltip's bubble.
func (e *Engine) popoverNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	p, ok := k.Node().(*tree.Popover)
	if !ok {
		return 0, 0
	}
	pe, be := k.PaddingEdges(), k.BorderEdges()
	innerW := maxf(availW-pe.Left-pe.Right-be.Left-be.Right, 0)
	innerH := maxf(availH-pe.Top-pe.Bottom-be.Top-be.Bottom, 0)
	spacing := e.containerSpacing(k)
	var sumW, maxH float64
	n := 0
	for _, c := range visibleChildren(k) {
		if p.Panel != nil && c == p.Panel.Base() {
			continue
		}
		cw, ch := e.natural(c, innerW, innerH)
		if v := c.Width(); v >= 0 {
			cw = v
		}
		if v := c.Height(); v >= 0 {
			ch = v
		}
		me := c.MarginEdges()
		if n > 0 {
			sumW += spacing
		}
		sumW += cw + me.Left + me.Right
		maxH = maxf(maxH, ch+me.Top+me.Bottom)
		n++
	}
	return sumW + pe.Left + pe.Right + be.Left + be.Right,
		maxH + pe.Top + pe.Bottom + be.Top + be.Bottom
}

// popoverChildren lays the anchor out as a row and hangs the panel under it,
// lined up with the anchor's own box rather than with the popover's.
func (e *Engine) popoverChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, offsetX, offsetY float64) {
	p, ok := b.Node().(*tree.Popover)
	if !ok || p.Panel == nil {
		e.linear(b, kids, w, h, offsetX, true, offsetY)
		return
	}
	panel := p.Panel.Base()
	// The `show` property is the single state: a design expression and the Go
	// Show/Toggle methods both land here, and paint and hit-testing follow the
	// panel's own visibility.
	panel.SetVisible(p.Shown.Get())
	anchors := make([]*tree.NodeBase, 0, len(kids))
	for _, k := range kids {
		if k != panel {
			anchors = append(anchors, k)
		}
	}
	area := tree.Rect{X: offsetX, Y: offsetY}
	if len(anchors) > 0 {
		e.linear(b, anchors, w, h, offsetX, true, offsetY)
		first := anchors[0].Bounds()
		area = tree.Rect{X: first.X, Y: first.Y, W: first.W, H: first.H}
		for _, k := range anchors[1:] {
			kb := k.Bounds()
			area.W = maxf(area.W, kb.Right()-area.X)
			area.H = maxf(area.H, kb.Bottom()-area.Y)
		}
	}
	pw, ph := e.natural(panel, maxf(w, area.W), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	x := area.X
	switch p.Align.Get() {
	case "center":
		x = area.X + (area.W-pw)/2
	case "end":
		x = area.X + area.W - pw
	}
	if e.rtl {
		switch p.Align.Get() {
		case "start":
			x = area.X + area.W - pw
		case "end":
			x = area.X
		}
	}
	y := area.Y + area.H + tree.PopoverGap
	panel.SetBounds(tree.Rect{X: x, Y: y, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// menuButtonChildren hides or shows the $menu panel and hangs it under the
// button. The panel takes no room: the button's box is the bar title.
func (e *Engine) menuButtonChildren(b *tree.NodeBase, mb *tree.MenuButton, w, h float64) {
	if mb.Panel == nil {
		return
	}
	panel := mb.Panel.Base()
	isOpen := mb.Open.Get()
	if isOpen != mb.PinnedOpen() {
		mb.SetPinnedOpen(isOpen)
		b.TreeRef().SyncPinned()
	}
	panel.SetVisible(isOpen)
	pe, be := b.PaddingEdges(), b.BorderEdges()
	innerW := maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0)
	pw, ph := e.natural(panel, maxf(innerW, 112), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	x := 0.0
	if e.rtl {
		x = b.Bounds().W - pw
	}
	panel.SetBounds(tree.Rect{X: x, Y: b.Bounds().H + tree.MenuGap, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// menuItemChildren hides or shows a submenu panel and hangs it beside the row:
// on the trailing side, mirrored in a right-to-left window. Paint and
// hit-testing shift it back inside the window when it would leave an edge.
func (e *Engine) menuItemChildren(b *tree.NodeBase, mi *tree.MenuItem, w, h float64) {
	panel := mi.Panel.Base()
	isOpen := mi.Open.Get()
	if isOpen != mi.PinnedOpen() {
		mi.SetPinnedOpen(isOpen)
		b.TreeRef().SyncPinned()
	}
	panel.SetVisible(isOpen)
	pw, ph := e.natural(panel, maxf(w, 112), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	x := b.Bounds().W + tree.MenuGap
	if e.rtl {
		x = -pw - tree.MenuGap
	}
	panel.SetBounds(tree.Rect{X: x, Y: 0, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// routerChildren shows the matched Route and gives it the router's content
// box. The routes themselves lay their page out as a Column.
func (e *Engine) routerChildren(b *tree.NodeBase, r *tree.Router, w, h float64) {
	r.Sync()
	pe, be := b.PaddingEdges(), b.BorderEdges()
	box := tree.Rect{
		X: pe.Left + be.Left,
		Y: pe.Top + be.Top,
		W: maxf(w-pe.Left-pe.Right-be.Left-be.Right, 0),
		H: maxf(h-pe.Top-pe.Bottom-be.Top-be.Bottom, 0),
	}
	// Both pages of a running transition take the box: the outgoing route is
	// no longer Visible, but still paints until its effect ends.
	for _, k := range b.Kids() {
		if !k.TakesSpace() {
			continue
		}
		k.SetBounds(box)
		e.children(k, box.W, box.H)
	}
}

// contextMenuNatural is the wrapper's content: the menu floats and takes no
// room in the page, so the panel is not measured.
func (e *Engine) contextMenuNatural(k *tree.NodeBase, cm *tree.ContextMenu, availW, availH float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	innerW := maxf(availW-pe.Left-pe.Right-be.Left-be.Right, 0)
	spacing := e.containerSpacing(k)
	var maxW, sumH float64
	n := 0
	for _, c := range visibleChildren(k) {
		if cm.Panel != nil && c == cm.Panel.Base() {
			continue
		}
		cw, ch := e.natural(c, innerW, availH)
		if v := c.Width(); v >= 0 {
			cw = v
		}
		if v := c.Height(); v >= 0 {
			ch = v
		}
		me := c.MarginEdges()
		maxW = maxf(maxW, cw+me.Left+me.Right)
		if n > 0 {
			sumH += spacing
		}
		sumH += ch + me.Top + me.Bottom
		n++
	}
	return maxW + pe.Left + pe.Right + be.Left + be.Right,
		sumH + pe.Top + pe.Bottom + be.Top + be.Bottom
}

// contextMenuChildren lays the wrapper's content out as a column and places
// the menu where the press landed. Paint and hit-testing slide the panel into
// the window, so layout keeps the preferred point.
func (e *Engine) contextMenuChildren(b *tree.NodeBase, cm *tree.ContextMenu, kids []*tree.NodeBase, w, h float64) {
	pe, be := b.PaddingEdges(), b.BorderEdges()
	insetL, insetT := pe.Left+be.Left, pe.Top+be.Top
	cw := maxf(w-insetL-pe.Right-be.Right, 0)
	ch := maxf(h-insetT-pe.Bottom-be.Bottom, 0)
	content := make([]*tree.NodeBase, 0, len(kids))
	for _, k := range kids {
		if cm.Panel == nil || k != cm.Panel.Base() {
			content = append(content, k)
		}
	}
	e.linear(b, content, cw, ch, insetL, false, insetT)
	if cm.Panel == nil {
		return
	}
	panel := cm.Panel.Base()
	isOpen := cm.Open.Get()
	if isOpen != cm.PinnedOpen() {
		cm.SetPinnedOpen(isOpen)
		b.TreeRef().SyncPinned()
	}
	panel.SetVisible(isOpen)
	pw, ph := e.natural(panel, maxf(w, 112), h)
	if v := panel.Width(); v >= 0 {
		pw = v
	}
	if v := panel.Height(); v >= 0 {
		ph = v
	}
	ox, oy := cm.OpenPoint()
	if e.rtl {
		ox -= pw
	}
	panel.SetBounds(tree.Rect{X: ox, Y: oy, W: pw, H: ph})
	e.children(panel, pw, ph)
}

// containerNatural is the auto size of Column, Row and Stack.
// timelineNatural measures a vertical Timeline: items stack their time, label
// and supporting lines; the Timeline fills the offered width.
func (e *Engine) timelineNatural(k *tree.NodeBase, availW float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	w := availW
	if v := k.Width(); v >= 0 {
		w = v
	}
	if availW <= 0 && k.Width() < 0 {
		w = 240
	}
	h := 0.0
	for _, kid := range visibleChildren(k) {
		it, ok := kid.Node().(*tree.TimelineItem)
		if !ok {
			continue
		}
		ih := it.BoxHeight()
		if v := kid.Height(); v >= 0 {
			ih = v
		}
		h += ih
	}
	return w, h + insetH
}

// timelineChildren stacks TimelineItem children full-width, each at its own
// content height.
func (e *Engine) timelineChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, offsetX, offsetY float64) {
	y := offsetY
	for _, k := range kids {
		it, ok := k.Node().(*tree.TimelineItem)
		if !ok {
			continue
		}
		ih := it.BoxHeight()
		if v := k.Height(); v >= 0 {
			ih = v
		}
		k.SetBounds(tree.Rect{X: offsetX, Y: y, W: w, H: ih})
		e.children(k, w, ih)
		y += ih
	}
}

// qrCodeNatural keeps a QR Code square: an undeclared box is 200dp and one
// declared side makes the other follow unless both are set.
func (e *Engine) qrCodeNatural(k *tree.NodeBase) (float64, float64) {
	w, h := 200.0, 200.0
	dw, dh := k.Width(), k.Height()
	switch {
	case dw >= 0 && dh >= 0:
		w, h = dw, dh
	case dw >= 0:
		w, h = dw, dw
	case dh >= 0:
		w, h = dh, dh
	}
	return w, h
}

// barcodeNatural reserves a 320x80 box by default; a declared width or height
// overrides its own side.
func (e *Engine) barcodeNatural(k *tree.NodeBase) (float64, float64) {
	w, h := 320.0, 80.0
	if v := k.Width(); v >= 0 {
		w = v
	}
	if v := k.Height(); v >= 0 {
		h = v
	}
	return w, h
}

// transferListNatural measures a dual-list selector: it fills the offered
// width and reserves a header plus up to five rows by default, unless the
// design declares a height.
func (e *Engine) transferListNatural(k *tree.NodeBase, tl *tree.TransferList, availW float64) (float64, float64) {
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	w := availW
	if v := k.Width(); v >= 0 {
		w = v
	}
	if availW <= 0 && k.Width() < 0 {
		w = 360
	}
	rows := len(tl.Options.Get())
	if rows < 1 {
		rows = 1
	}
	if rows > tree.TransferDefaultRows {
		rows = tree.TransferDefaultRows
	}
	h := tree.TransferHeader + float64(rows)*tree.TransferRow
	if v := k.Height(); v >= 0 {
		h = v
	}
	return w, h + insetH
}

// stepperNatural measures a Stepper: horizontal steps share one height, while
// vertical steps stack their own heights. A Stepper fills the width offered,
// like a chart or a bar.
func (e *Engine) stepperNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	st, ok := k.Node().(*tree.Stepper)
	if !ok {
		return 0, 0
	}
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	n := 0
	maxH, sumH := 0.0, 0.0
	for _, kid := range visibleChildren(k) {
		s, ok := kid.Node().(*tree.Step)
		if !ok {
			continue
		}
		n++
		h := s.BoxHeight(st.Vertical())
		if v := kid.Height(); v >= 0 {
			h = v
		}
		if h > maxH {
			maxH = h
		}
		sumH += h
	}
	w := availW
	if v := k.Width(); v >= 0 {
		w = v
	}
	if availW <= 0 && k.Width() < 0 {
		if st.Vertical() {
			w = 180
		} else {
			w = float64(max(n, 1)) * 120
		}
	}
	h := maxH
	if st.Vertical() {
		h = sumH
	}
	return w, h + insetH
}

// stepperChildren places steps: equal-width columns horizontally, full-width
// rows vertically. The step content paints its own indicator and label.
func (e *Engine) stepperChildren(b *tree.NodeBase, kids []*tree.NodeBase, w, h, offsetX, offsetY float64) {
	st, ok := b.Node().(*tree.Stepper)
	if !ok {
		return
	}
	steps := make([]*tree.NodeBase, 0, len(kids))
	for _, k := range kids {
		if _, ok := k.Node().(*tree.Step); ok {
			steps = append(steps, k)
		}
	}
	if len(steps) == 0 {
		return
	}
	if st.Vertical() {
		y := offsetY
		for _, k := range steps {
			s := k.Node().(*tree.Step)
			sh := s.BoxHeight(true)
			if v := k.Height(); v >= 0 {
				sh = v
			}
			k.SetBounds(tree.Rect{X: offsetX, Y: y, W: w, H: sh})
			e.children(k, w, sh)
			y += sh
		}
		return
	}
	colW := w / float64(len(steps))
	maxH := 0.0
	for _, k := range steps {
		s := k.Node().(*tree.Step)
		sh := s.BoxHeight(false)
		if v := k.Height(); v >= 0 {
			sh = v
		}
		if sh > maxH {
			maxH = sh
		}
	}
	for i, k := range steps {
		x := offsetX + float64(i)*colW
		if e.rtl {
			x = offsetX + w - float64(i+1)*colW
		}
		k.SetBounds(tree.Rect{X: x, Y: offsetY, W: colW, H: maxH})
		e.children(k, colW, maxH)
	}
}

func (e *Engine) containerNatural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	kids := visibleChildren(k)
	spacing := containerOf(k).Spacing.Get()
	pe, be := k.PaddingEdges(), k.BorderEdges()
	insetW := pe.Left + pe.Right + be.Left + be.Right
	insetH := pe.Top + pe.Bottom + be.Top + be.Bottom
	kind := k.Node().Kind()
	// The content is measured at the width the box will have, not the width
	// offered by the parent. A column with `maxWidth` laid its wrapped rows at
	// the smaller width while they were measured at the full one, so the saved
	// height was short by the extra lines.
	boxW := availW
	if dw := k.Width(); dw >= 0 {
		boxW = dw
	}
	if mx := k.MaxWidth(); mx >= 0 && boxW > mx {
		boxW = mx
	}
	if boxW < k.MinWidth() {
		boxW = k.MinWidth()
	}
	innerW := maxf(boxW-insetW, 0)

	switch kind {
	case "Positioned":
		var maxW, maxH float64
		innerH := maxf(availH-insetH, 0)
		for _, c := range kids {
			cw, ch := e.natural(c, innerW, innerH)
			if v := c.Width(); v >= 0 {
				cw = v
			}
			if v := c.Height(); v >= 0 {
				ch = v
			}
			maxW, maxH = maxf(maxW, cw), maxf(maxH, ch)
		}
		return maxW + insetW, maxH + insetH
	case "Wrap":
		total := 0.0
		for i, c := range kids {
			w, _ := e.natural(c, innerW, 0)
			if v := c.Width(); v >= 0 {
				w = v
			}
			if i > 0 {
				total += spacing
			}
			total += w
		}
		return minf(total, innerW) + insetW, e.wrapHeight(kids, innerW, spacing) + insetH
	case "Grid":
		cols := gridColumns(k)
		if gridVariant(k) == "masonry" {
			return minf(e.gridNaturalWidth(kids, innerW, cols, spacing), innerW) + insetW,
				e.masonryHeight(kids, innerW, cols, spacing) + insetH
		}
		return minf(e.gridNaturalWidth(kids, innerW, cols, spacing), innerW) + insetW,
			e.gridHeight(kids, innerW, cols, spacing) + insetH
	}

	horizontal := flowHorizontal(k)
	stack := kind == "Stack" || kind == "Hero" || kind == "GestureDetector" || kind == "Point" ||
		kind == "Draggable" || kind == "DropTarget" || kind == "Dismissible" || kind == "RefreshIndicator"
	innerH := maxf(availH-insetH, 0)
	var mainSum, maxW, maxH float64
	widths := make([]float64, len(kids))
	var usedMain, totalFlex, prev float64
	prev = 1
	for i, c := range kids {
		var cw, ch float64
		if stack && c.Node().Kind() == "Positioned" {
			cw, ch = e.positionedExtent(c, innerW, innerH)
		} else {
			// Children are measured inside this box's padding and border, the
			// same width they are laid out at. Measuring at the outer width made
			// a padded card reserve the wrong number of wrapped lines.
			cw, ch = e.natural(c, innerW, innerH)
			if v := c.Width(); v >= 0 {
				cw = clampSize(v, minSize(c, true), maxSize(c, true))
				// A declared width changes where the text wraps, so the height
				// has to be measured at that width too.
				_, ch = e.natural(c, cw, innerH)
			}
			if v := c.Height(); v >= 0 {
				ch = v
			}
		}
		widths[i] = cw
		// Margins take room in the flow, so a column with no declared height
		// must reserve them; without them its measured box was shorter than
		// the children it then laid out, and it chose to scroll instead of
		// hugging its content.
		me := c.MarginEdges()
		// Only the main axis opens or closes; the cross axis keeps its size.
		space := c.LayoutSpace()
		switch {
		case horizontal:
			mainSum += cw*space + me.Left + me.Right
			usedMain += cw + me.Left + me.Right
			totalFlex += c.Flex()
		case stack:
			mainSum = maxf(mainSum, cw)
		default:
			mainSum += ch*space + me.Top + me.Bottom
		}
		if stack {
			maxW = maxf(maxW, cw)
			maxH = maxf(maxH, ch)
		} else {
			maxW = maxf(maxW, cw+me.Left+me.Right)
			maxH = maxf(maxH, ch+me.Top+me.Bottom)
		}
		if i > 0 && !stack {
			if horizontal {
				mainSum += spacing * prev
				usedMain += spacing
			} else {
				mainSum += spacing * prev
			}
		}
		prev = space
	}
	if horizontal {
		// A flex child's width is its share, not the whole row. Measuring every
		// child at the full width undercounted a wrapped column's height, so a
		// row laid out taller than the box the parent reserved and the parent
		// chose to scroll instead of hugging its content.
		if totalFlex > 0 && !stack {
			delta := (innerW - usedMain) / totalFlex
			for i, c := range kids {
				if f := c.Flex(); f > 0 {
					widths[i] = clampSize(widths[i]+delta*f, minSize(c, true), maxSize(c, true))
				}
			}
			maxH = 0
			for i, c := range kids {
				_, ch := e.natural(c, widths[i], innerH)
				if v := c.Height(); v >= 0 {
					ch = v
				}
				me := c.MarginEdges()
				maxH = maxf(maxH, ch+me.Top+me.Bottom)
			}
		}
		return mainSum + insetW, maxH + insetH
	}
	if stack {
		return maxW + insetW, maxH + insetH
	}
	return maxW + insetW, mainSum + insetH
}

// isContainer reports whether a child fills its parent's cross axis. It lists
// the containers that are meant to span the space they are given: a Column or a
// page body, a sheet, a bar. A floating Toolbar is deliberately absent — it is a
// pill that hugs its actions, like a FAB menu.
func isContainer(k *tree.NodeBase) bool {
	switch k.Node().Kind() {
	case "Window", "Column", "Row", "Flex", "TreeView", "ContextMenu", "Menubar", "TitleBar", "Stack", "Positioned", "Wrap", "Grid",
		"AspectRatio", "GestureDetector", "Draggable", "DropTarget", "Dismissible", "RefreshIndicator", "Form",
		"Card", "Dialog", "BottomSheet", "SideSheet", "List", "Menu",
		"NavigationDrawer", "NavigationBar", "NavigationRail", "Tabs",
		"ButtonGroup", "Carousel":
		return true
	}
	return false
}

func declaredMain(k *tree.NodeBase, horizontal bool) float64 {
	if horizontal {
		return k.Width()
	}
	return k.Height()
}

func declaredCross(k *tree.NodeBase, horizontal bool) float64 {
	if horizontal {
		return k.Height()
	}
	return k.Width()
}

// distribute splits a free main-axis amount into a leading offset and an extra
// gap between children, which is what Flutter's MainAxisAlignment does. It is
// used by the row/column algorithm, by a wrap run and by a grid's rows, so the
// six names mean the same thing everywhere.
func distribute(a string, free float64, n int) (lead, gap float64) {
	if n <= 0 || free <= 0 {
		return 0, 0
	}
	switch a {
	case "center":
		return free / 2, 0
	case "end":
		return free, 0
	case "spaceBetween":
		if n == 1 {
			return 0, 0
		}
		return 0, free / float64(n-1)
	case "spaceAround":
		g := free / float64(n)
		return g / 2, g
	case "spaceEvenly":
		g := free / float64(n+1)
		return g, g
	}
	return 0, 0
}

func crossAlign(a string, avail, size float64) float64 {
	switch a {
	case "center":
		return (avail - size) / 2
	case "end":
		return avail - size
	default: // start, stretch
		return 0
	}
}

func minSize(b *tree.NodeBase, horizontal bool) float64 {
	if horizontal {
		return b.MinWidth()
	}
	return b.MinHeight()
}

func maxSize(b *tree.NodeBase, horizontal bool) float64 {
	m := b.MaxWidth()
	if !horizontal {
		m = b.MaxHeight()
	}
	if m >= 0 {
		return m
	}
	return 1e9
}

func clampSize(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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
