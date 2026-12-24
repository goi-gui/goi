// Package layout computes a rectangle for every node. It is pure: no GPU, no
// windowing, no globals, so it runs in headless tests.
//
// The model is a small subset of flexbox: Column stacks vertically, Row lays out
// horizontally, Stack and Window overlay. Children may declare a fixed size, a
// flex grow factor, or nothing (auto). Material 3 components report their own
// intrinsic size through m3.MetricsFor.
package layout

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// natural returns the intrinsic size of a node, memoized for the current pass.
//
// A leaf is cheap to measure and most trees are wide rather than deep, so only a
// subtree is worth a map slot: the lookup on a flat row of 10k children would
// cost more than the answers it saves.
func (e *Engine) natural(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	if len(k.Kids()) == 0 {
		return e.naturalSize(k, availW, availH)
	}
	key := naturalKey{node: k, availW: availW, availH: availH}
	if got, ok := e.memo[key]; ok {
		return got.w, got.h
	}
	w, h := e.naturalSize(k, availW, availH)
	if e.memo == nil {
		e.memo = make(map[naturalKey]naturalSize, 64)
	}
	e.memo[key] = naturalSize{w, h}
	return w, h
}

// naturalSize is natural without the cache. It only reads properties, padding,
// margins and children's intrinsic sizes, never bounds, so a cached answer stays
// valid for the rest of the pass.
func (e *Engine) naturalSize(k *tree.NodeBase, availW, availH float64) (float64, float64) {
	k.ResolveSize(availW, availH)
	if m, ok := k.Node().(*tree.Mermaid); ok {
		w, h := m.IntrinsicW, m.IntrinsicH
		if w <= 0 || h <= 0 {
			// Before the first render (headless layout or an empty source) a
			// 16:9 placeholder keeps the box measurable.
			w, h = 320, 180
		}
		dw, dh := k.Width(), k.Height()
		switch {
		case dw >= 0 && dh >= 0:
			w, h = dw, dh
		case dw >= 0:
			h = dw * h / w
			w = dw
		case dh >= 0:
			w = dh * w / h
			h = dh
		case availW > 0 && w > availW:
			// Without a declared size, a diagram wider than its column shrinks
			// to fit and its height follows.
			h = availW * h / w
			w = availW
		}
		return w, h
	}
	if r, ok := k.Node().(*tree.Router); ok {
		r.Sync()
	}
	if k.Node().Kind() == "FABMenu" {
		return e.fabMenuNatural(k, availW, availH)
	}
	if k.Node().Kind() == "Table" {
		return e.tableNatural(k, availW, availH)
	}
	if _, ok := k.Node().(*tree.TreeTable); ok {
		return e.treeTableNatural(k, availW, availH)
	}
	if k.Node().Kind() == "AspectRatio" {
		return e.aspectNatural(k, availW, availH)
	}
	if ti, ok := k.Node().(*tree.TreeItem); ok {
		return e.treeItemNatural(k, ti, availW)
	}
	if _, ok := k.Node().(*tree.Stepper); ok {
		return e.stepperNatural(k, availW, availH)
	}
	if tl, ok := k.Node().(*tree.TransferList); ok {
		return e.transferListNatural(k, tl, availW)
	}
	if _, ok := k.Node().(*tree.QRCode); ok {
		return e.qrCodeNatural(k)
	}
	if _, ok := k.Node().(*tree.Barcode); ok {
		return e.barcodeNatural(k)
	}
	if _, ok := k.Node().(*tree.Timeline); ok {
		return e.timelineNatural(k, availW)
	}
	if it, ok := k.Node().(*tree.TimelineItem); ok {
		pe, be := k.PaddingEdges(), k.BorderEdges()
		w, h := 200.0, it.BoxHeight()
		if v := k.Width(); v >= 0 {
			w = v
		}
		if v := k.Height(); v >= 0 {
			h = v
		}
		return w + pe.Left + pe.Right + be.Left + be.Right,
			h + pe.Top + pe.Bottom + be.Top + be.Bottom
	}
	if st, ok := k.Node().(*tree.Step); ok {
		pe, be := k.PaddingEdges(), k.BorderEdges()
		w, h := 120.0, st.BoxHeight(false)
		if v := k.Width(); v >= 0 {
			w = v
		}
		if v := k.Height(); v >= 0 {
			h = v
		}
		return w + pe.Left + pe.Right + be.Left + be.Right,
			h + pe.Top + pe.Bottom + be.Top + be.Bottom
	}
	if dw, ok := k.Node().(*tree.DrawerWrapper); ok {
		return e.drawerNatural(k, dw, availW, availH)
	}
	if k.Node().Kind() == "Popover" {
		return e.popoverNatural(k, availW, availH)
	}
	if cm, ok := k.Node().(*tree.ContextMenu); ok {
		return e.contextMenuNatural(k, cm, availW, availH)
	}
	if otp, ok := k.Node().(*tree.OTPField); ok {
		w, h := otp.Natural()
		if v := k.Width(); v >= 0 {
			w = v
		}
		if v := k.Height(); v >= 0 {
			h = v
		}
		return w, h
	}
	if cv, ok := e.componentOf(k); ok {
		mt := e.metricsFor(k, cv)
		w, h := mt.W, mt.H
		if mt.FillW {
			w = availW
		}
		if mt.FillH {
			h = availH
		}
		// Components with children and no declared height hug their content.
		if h == 0 && len(k.Kids()) > 0 {
			if acc, ok := k.Node().(*tree.Accordion); ok {
				// The header is always there; the body reserves its share of the
				// animation, so the rows below move with the motion.
				body := e.contentHeight(k, availW, m3.Metrics{})
				h = mt.Top + mt.Bottom + body*acc.EffectiveProgress()
			} else {
				h = e.contentHeight(k, availW, mt)
			}
		}
		if w == 0 && len(k.Kids()) > 0 {
			w = e.contentWidth(k, availW, h, mt)
		}
		// The component's own metrics do not know the design's padding, so an
		// auto-sized box grows around its content, the way a padded Text does.
		pe, be := k.PaddingEdges(), k.BorderEdges()
		if !mt.FillW && k.Width() < 0 {
			w += pe.Left + pe.Right + be.Left + be.Right
		}
		if !mt.FillH && k.Height() < 0 {
			h += pe.Top + pe.Bottom + be.Top + be.Bottom
		}
		return w, h
	}
	switch n := k.Node().(type) {
	case *tree.Text:
		return e.textSize(n.Text.Get(), n, availW)
	case *tree.RichText:
		return e.richTextSize(n, availW)
	case *tree.SVG:
		// An SVG knows its own viewBox size, so width and height can be left out.
		return n.IntrinsicW, n.IntrinsicH
	}
	if k.Node().Kind() == "Window" {
		return availW, availH
	}
	return e.containerNatural(k, availW, availH)
}

// flowHorizontal reports containers whose children run left to right. A Flex
// asks its own direction, since that is a property rather than a kind.
func flowHorizontal(b *tree.NodeBase) bool {
	switch b.Node().Kind() {
	case "Row", "TitleBar", "ButtonGroup", "Toolbar", "Carousel", "Tabs", "NavigationBar", "Breadcrumb":
		return true
	case "Flex":
		return b.Node().(*tree.Flex).Direction.Get() != "column"
	}
	return false
}

// contentHeight is the intrinsic height: the sum for a column, the tallest
// child for a row.
func (e *Engine) contentHeight(k *tree.NodeBase, availW float64, mt m3.Metrics) float64 {
	spacing := e.containerSpacing(k)
	total := mt.Top + mt.Bottom
	horizontal := flowHorizontal(k)
	first, prev := true, 1.0
	for _, c := range visibleChildren(k) {
		_, h := e.natural(c, availW-mt.Left-mt.Right, 0)
		if v := c.Height(); v >= 0 {
			h = v
		}
		me := c.MarginEdges()
		if horizontal {
			total = maxf(total, h+mt.Top+mt.Bottom+me.Top+me.Bottom)
			continue
		}
		space := c.LayoutSpace()
		if !first {
			total += spacing * prev
		}
		// An enter/exit space animation shrinks the room the row reserves, and
		// a hugging parent must follow it or the content behind it jumps when
		// the animation ends.
		total += h*space + me.Top + me.Bottom
		prev, first = space, false
	}
	return total
}

// contentWidth is the intrinsic width: the widest child for a column, the sum
// for a row.
func (e *Engine) contentWidth(k *tree.NodeBase, availW, h float64, mt m3.Metrics) float64 {
	spacing := e.containerSpacing(k)
	total := mt.Left + mt.Right
	horizontal := flowHorizontal(k)
	first, prev := true, 1.0
	for _, c := range visibleChildren(k) {
		w, _ := e.natural(c, availW-mt.Left-mt.Right, h)
		if v := c.Width(); v >= 0 {
			w = v
		}
		// Placement lays a child out inside its margins, so the intrinsic width
		// must include them or the last child of a row hangs past its parent.
		me := c.MarginEdges()
		if !horizontal {
			total = maxf(total, w+mt.Left+mt.Right+me.Left+me.Right)
			continue
		}
		space := c.LayoutSpace()
		if !first {
			total += spacing * prev
		}
		total += w*space + me.Left + me.Right
		prev, first = space, false
	}
	return total
}

// containerCrossAlign reads a flow container's cross-axis alignment. A component
// keeps it in its own cell, so reading only the plain Container would always say
// "start".
func (e *Engine) containerCrossAlign(k *tree.NodeBase) string {
	if c, ok := e.componentOf(k); ok && c.CrossAlign != "" {
		return c.CrossAlign
	}
	return containerOf(k).CrossAlign.Get()
}

// containerMainAlign reads the main-axis alignment, which places the whole run
// along the container's own direction.
func (e *Engine) containerMainAlign(k *tree.NodeBase) string {
	if c, ok := e.componentOf(k); ok && c.MainAlign != "" {
		return c.MainAlign
	}
	return containerOf(k).MainAlign.Get()
}

// containerSpacing reads spacing from a component or a Container.
func (e *Engine) containerSpacing(k *tree.NodeBase) float64 {
	if c, ok := e.componentOf(k); ok {
		return c.Spacing
	}
	return containerOf(k).Spacing.Get()
}

// textSize measures a Text node, honouring fontSize, role and wrap. availW is
// the space the parent offers, which is the wrap column when the node declares
// no width of its own.
func (e *Engine) textSize(s string, t *tree.Text, availW float64) (float64, float64) {
	st := m3.RoleStyle(t.Role.Get())
	size := t.FontSize.Get()
	lineHeight := 0.0
	if size <= 0 {
		// Role-based size: the metrics helper knows the type scale.
		size, lineHeight = st.Size, st.LineHeight
	}
	// The role's weight is the base even when fontSize overrides the size, and
	// both layout and paint resolve fontWeight through WeightFor.
	weight := t.WeightFor(st.Weight)
	if lineHeight <= 0 {
		lineHeight = size * 1.2
	}
	family := t.FontFamily()
	// A Text's padding and border are part of its box; the glyphs live inside,
	// so the wrap column is the box minus those insets.
	padX, padY := textInsets(t)
	maxLines := int(t.MaxLines.Get())
	if maxLines < 0 {
		maxLines = 0
	}
	if t.Truncate.Get() {
		// One line, cut to the box: the glyphs beyond it are never drawn, so the
		// reserved size stops at the edge.
		w, _ := e.measureFamily(s, size, weight, family)
		boxW := textLimit(t, availW)
		inner := boxW - padX
		if inner > 0 {
			if w > inner {
				w = inner
			}
			if t.Width() >= 0 {
				w = boxW
			} else {
				w += padX
			}
		}
		return w, lineHeight + padY
	}
	if !t.Wrap.Get() && maxLines == 0 {
		w, _ := e.measureFamily(s, size, weight, family)
		return w + padX, lineHeight + padY
	}
	limit := textLimit(t, availW)
	inner := limit - padX
	if limit <= 0 || inner <= 0 {
		// No column yet: reserve one line at the line height paint will draw
		// with, not the measurer's ascent+descent, which is a few pixels less and
		// left a wrapped card short by that much per line.
		w, _ := e.measureFamily(s, size, weight, family)
		return w + padX, lineHeight + padY
	}
	// Layout and paint must break in the same places or the reserved height is
	// wrong, so both use the shared greedy wrap with the same advances.
	key := wrapKey{s: s, width: inner, size: size, weight: weight, family: family}
	n, ok := e.wraps[key]
	if !ok {
		n = len(text.WrapRanges(s, inner, func(run string) float64 {
			w, _ := e.measureFamily(run, size, weight, key.family)
			return w
		}))
		if e.wraps == nil || len(e.wraps) >= maxWrapCounts {
			e.wraps = make(map[wrapKey]int, maxWrapCounts)
		}
		e.wraps[key] = n
	}
	if maxLines > 0 && n > maxLines {
		n = maxLines
	}
	return limit, float64(n)*lineHeight + padY
}

// textInsets is the horizontal and vertical room a Text's padding and border
// take from its box.
func textInsets(t *tree.Text) (x, y float64) {
	pe, be := t.PaddingEdges(), t.BorderEdges()
	return pe.Left + pe.Right + be.Left + be.Right, pe.Top + pe.Bottom + be.Top + be.Bottom
}

// textLimit is the column a wrapped or truncated Text measures against: its own
// width when the design pins one, the space the parent offers otherwise.
func textLimit(t *tree.Text, availW float64) float64 {
	if v := t.Width(); v >= 0 {
		return v
	}
	return availW
}

// measureFamily measures one run in a design's font family, falling back to the
// measured face when the app registered none or the measurer cannot ask.
func (e *Engine) measureFamily(s string, size float64, weight int, family string) (float64, float64) {
	if family != "" {
		if fm, ok := e.Measurer.(FamilyMeasurer); ok {
			return fm.MeasureFamily(s, size, weight, family)
		}
	}
	return e.Measurer.MeasureWeight(s, size, weight)
}

// containerOf returns the Container embedded in a Column/Row/Stack, or an empty
// one so callers never need a nil check.
func containerOf(b *tree.NodeBase) *tree.Container {
	switch n := b.Node().(type) {
	case *tree.Column:
		return &n.Container
	case *tree.Row:
		return &n.Container
	case *tree.Flex:
		return &n.Container
	case *tree.TitleBar:
		return &n.Container
	case *tree.Stack:
		return &n.Container
	case *tree.Wrap:
		return &n.Container
	case *tree.Grid:
		return &n.Container
	case *tree.AspectRatio:
		return &n.Container
	case *tree.GestureDetector:
		return &n.Container
	case *tree.Dismissible:
		return &n.Container
	case *tree.Form:
		return &n.Container
	case *tree.RefreshIndicator:
		return &n.Container
	case *tree.Hero:
		return &n.Container
	case *tree.TreeView:
		return &n.Container
	case *tree.ContextMenu:
		return &n.Container
	}
	// A node that is not a container has no spacing or alignment of its own.
	// Its zero value answers both questions; sharing one avoids an allocation
	// per call, which happens for every component in the tree.
	return &zeroContainer
}

// zeroContainer is the read-only answer for nodes without a Container. Nothing
// ever writes through it.
var zeroContainer tree.Container

// containerKind reports whether the node has a Container with alignment.
func containerKind(b *tree.NodeBase) (*tree.Container, bool) {
	switch n := b.Node().(type) {
	case *tree.Column:
		return &n.Container, true
	case *tree.Row:
		return &n.Container, true
	case *tree.Flex:
		return &n.Container, true
	case *tree.TitleBar:
		return &n.Container, true
	case *tree.Stack:
		return &n.Container, true
	case *tree.Wrap:
		return &n.Container, true
	case *tree.Grid:
		return &n.Container, true
	case *tree.AspectRatio:
		return &n.Container, true
	case *tree.GestureDetector:
		return &n.Container, true
	case *tree.Dismissible:
		return &n.Container, true
	case *tree.Form:
		return &n.Container, true
	case *tree.RefreshIndicator:
		return &n.Container, true
	case *tree.Hero:
		return &n.Container, true
	}
	return nil, false
}

// componentOf fills the engine's scratch view with the Material component state
// behind a node and returns it. The result is only valid until the next call and
// must not be held across one: it exists so a layout pass does not allocate a
// view per component per pass, which was most of its garbage.
func (e *Engine) componentOf(b *tree.NodeBase) (*m3.ComponentView, bool) {
	type m3er interface{ M3() *tree.Component }
	m, ok := b.Node().(m3er)
	if !ok {
		return nil, false
	}
	c := m.M3()
	cv := &e.view
	*cv = m3.ComponentView{
		Label:       c.Label.Get(),
		Supporting:  c.Supporting.Get(),
		Action:      c.Action.Get(),
		Text:        c.Text.Get(),
		Placeholder: c.Placeholder.Get(),
		Icon:        c.Icon.Get(),
		Keys:        c.Keys.Get(),
		Trailing:    c.Trailing.Get(),
		Variant:     c.Variant.Get(),
		Thickness:   c.Thickness.Get(),
		Disabled:    c.Disabled.Get(),
		Checked:     c.Checked.Get(),
		Selected:    c.Selected.Get(),
		Expanded:    c.Expanded.Get(),
		Value:       c.Value.Get(),
		Min:         c.Min.Get(),
		Max:         c.Max.Get(),
		Step:        c.Step.Get(),
		Spacing:     c.Spacing.Get(),
		CrossAlign:  c.CrossAlign.Get(),
		MainAlign:   c.MainAlign.Get(),
	}
	if s, ok := b.Node().(*tree.Slider); ok {
		cv.Orientation = s.Orientation.Get()
	}
	if pg, ok := b.Node().(*tree.Pagination); ok {
		cv.Page = pg.Page.Get()
		cv.Pages = pg.Pages.Get()
	}
	if rt, ok := b.Node().(*tree.Rating); ok {
		cv.Stars = rt.Stars.Get()
	}
	if btn, ok := b.Node().(*tree.Button); ok && btn.LabelText != nil {
		lt := btn.LabelText
		cv.LabelRole = lt.Role.Get()
		cv.LabelFontSize = lt.FontSize.Get()
		cv.LabelWeight = lt.Weight.Get()
		cv.LeadingIconSize = btn.LeadingIconSize.Get()
		cv.TrailingIconSize = btn.TrailingIconSize.Get()
		cv.Gap = btn.Gap.Get()
		cv.LeadingSlot = btn.LeadingNode != nil
		cv.TrailingSlot = btn.TrailingNode != nil
	}
	if sw, ok := b.Node().(*tree.Switch); ok && sw.LabelText != nil {
		lt := sw.LabelText
		cv.LabelRole = lt.Role.Get()
		cv.LabelFontSize = lt.FontSize.Get()
		cv.LabelWeight = lt.Weight.Get()
	}
	return cv, true
}

// metricsFor returns a component's M3 metrics, once per pass.
func (e *Engine) metricsFor(k *tree.NodeBase, cv *m3.ComponentView) m3.Metrics {
	if mt, ok := e.metrics[k]; ok {
		return mt
	}
	family := k.FontFamily()
	mt := m3.MetricsFor(k.Node().Kind(), cv, func(s string, size float64, weight int) (float64, float64) {
		return e.measureFamily(s, size, weight, family)
	})
	if e.metrics == nil {
		e.metrics = make(map[*tree.NodeBase]m3.Metrics, 32)
	}
	e.metrics[k] = mt
	return mt
}
