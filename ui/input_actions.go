package ui

import (
	"math"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// activate runs the component's click behaviour.
func (i *interactor) activate(n tree.Node, c *tree.Component, x, y float64) {
	// A handler may open or close a command palette; move keyboard focus before
	// the next event, so the platform text input is on for the first character.
	defer i.syncPaletteFocus()
	i.clearFormError(n)
	// A link takes the click before the node's own handler: a run is what the
	// reader pointed at, and the paragraph around it is not the target.
	if link, ok := i.linkAt(n, x, y); ok {
		i.clickLink(n, link)
		i.markDirty()
		return
	}
	if c == nil {
		// A plain node with a click handler (a scrim, a custom hit area).
		n.Base().Click.Emit(tree.ClickEvent{X: x, Y: y, Button: 0})
		i.markDirty()
		return
	}
	if c.Disabled.Get() {
		return
	}
	switch n.Kind() {
	case "Checkbox", "Switch":
		if readOnly(c) {
			break
		}
		c.Checked.Set(!c.Checked.Get())
		c.Toggle.Emit(c.Checked.Get())
	case "RadioButton":
		if readOnly(c) {
			break
		}
		if !c.Checked.Get() {
			c.Checked.Set(true)
			c.Toggle.Emit(true)
		}
	case "Chip":
		if c.Variant.Get() == "filter" || c.Variant.Get() == "input" {
			c.Selected.Set(!c.Selected.Get())
			c.Toggle.Emit(c.Selected.Get())
		}
	case "Tab":
		// Tabs are a radio group: picking one clears its siblings, so the
		// underline and the label colour cannot disagree.
		if p := n.Base().Parent(); p != nil {
			for idx, kid := range p.Base().Kids() {
				if kid.Base() == n.Base() {
					if pc := comp(p); pc != nil {
						pc.SelectedIndex = idx
						pc.Select.Emit(idx)
					}
					continue
				}
				if kc := comp(kid.Node()); kc != nil && kc.Selected.Get() {
					kc.Selected.Set(false)
				}
			}
		}
		c.Selected.Set(true)
	case "MenuItem", "ListItem":
		if p := n.Base().Parent(); p != nil {
			if pc := comp(p); pc != nil {
				for idx, kid := range p.Base().Kids() {
					if kid.Base() == n.Base() {
						pc.SelectedIndex = idx
						pc.Select.Emit(idx)
					}
				}
			}
		}
		if n.Kind() == "MenuItem" {
			if mi, ok := n.(*tree.MenuItem); ok && mi.Panel != nil {
				// A submenu row opens its branch; the panel's items are the
				// actions that end the menu.
				if !mi.Open.Get() {
					mi.Open.Set(true)
					i.markDirty()
				}
				return
			}
			// A menu item is the end of the menu it was picked from.
			i.closeAllMenus()
		}
	case "MenuButton":
		if mb, ok := n.(*tree.MenuButton); ok && !c.Disabled.Get() {
			i.toggleMenuButton(mb)
		}
	case "CommandPalette":
		if cp, ok := n.(*tree.CommandPalette); ok {
			i.paletteClick(cp, x, y)
		}
		return
	case "SegmentedButton":
		i.activateSegment(n, c)
	case "TableColumn":
		i.toggleSort(n)
	case "TableCell":
		if cell, ok := n.(*tree.TableCell); ok {
			if tt, row := tree.TreeTableOfCell(cell); tt != nil {
				i.treeTableCellActivate(tt, row, cell, x, y)
			} else {
				i.selectRow(n)
				if cell.Editable.Get() {
					i.startCellEdit(cell)
				}
			}
		}
	case "LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart", "GaugeChart",
		"CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart":
		i.selectChartPoint(n, x, y)
	case "SankeyChart":
		i.selectSankeyPoint(n, x, y)
	case "NavigationItem":
		i.activateDestination(n, c)
	case "DatePicker":
		if !readOnly(c) {
			i.pickDate(n, c, x, y)
		}
	case "DateRangePicker":
		if !readOnly(c) {
			i.pickDateRange(n, c, x, y)
		}
	case "TimePicker":
		if !readOnly(c) {
			i.pickTime(n, c, x, y)
		}
	case "ColorPicker":
		if !readOnly(c) {
			i.pickColorAction(n, x, y)
		}
	case "Select":
		if sel, ok := n.(*tree.Select); ok && !readOnly(c) {
			i.selectActivate(n, sel, x, y)
		}
	case "Snackbar":
		// Only the action label does anything; a press on the message itself
		// is not an action.
		if sn, ok := n.(*tree.Snackbar); ok && sn.Action.Get() != "" &&
			sn.ActionRect.Contains(x, y) {
			sn.ActionClick.Emit(sn.Action.Get())
		}
	case "Banner":
		if bn, ok := n.(*tree.Banner); ok && bn.Action.Get() != "" &&
			bn.ActionRect.Contains(x, y) {
			bn.ActionClick.Emit(bn.Action.Get())
		}
	case "TreeItem":
		if ti, ok := n.(*tree.TreeItem); ok && !c.Disabled.Get() {
			r := absoluteRect(n)
			if y >= r.Y && y < r.Y+tree.TreeItemHeader {
				arrowZone := x-r.X < 36
				if i.windowRTL() {
					arrowZone = r.Right()-x < 36
				}
				if ti.HasChildren() && arrowZone {
					c.Expanded.Set(!c.Expanded.Get())
					c.Toggle.Emit(c.Expanded.Get())
				} else {
					i.selectTreeItem(n, c)
				}
			}
		}
	case "Rating":
		if rt, ok := n.(*tree.Rating); ok && !readOnly(c) {
			r := absoluteRect(n)
			at := x - r.X
			if i.windowRTL() {
				at = r.Right() - x
			}
			star := int(at / (tree.RatingStar + tree.RatingGap))
			if star < 0 {
				star = 0
			}
			if star >= rt.StarCount() {
				star = rt.StarCount() - 1
			}
			rt.SetRating(star + 1)
		}
	case "Accordion":
		if acc, ok := n.(*tree.Accordion); ok && !c.Disabled.Get() {
			r := absoluteRect(n)
			if y >= r.Y && y < r.Y+acc.HeaderHeight() {
				acc.Expanded.Set(!acc.Expanded.Get())
				c.Toggle.Emit(acc.Expanded.Get())
			}
		}
	case "Pagination":
		if pg, ok := n.(*tree.Pagination); ok {
			if btn := pg.ButtonAtDir(absoluteRect(n), x, y, i.windowRTL()); btn != nil {
				switch btn.Index {
				case tree.PrevButton:
					pg.SetPage(pg.CurrentPage() - 1)
				case tree.NextButton:
					pg.SetPage(pg.CurrentPage() + 1)
				case tree.GapButton:
				default:
					pg.SetPage(btn.Index)
				}
			}
		}
	case "TransferList":
		if tl, ok := n.(*tree.TransferList); ok && !readOnly(c) {
			i.transferActivate(n, tl, x, y)
		}
	case "Step":
		if step, ok := n.(*tree.Step); ok {
			if st, idx := step.ParentStepper(); st != nil {
				st.SelectStep(idx, step.Disabled.Get())
			}
		}
	}
	c.Click.Emit(tree.ClickEvent{X: x, Y: y})
	i.markDirty()
}

// mediaRect is a player's box in window coordinates. A fullscreen video is the
// whole window rather than its own little box in the tree.
func (i *interactor) mediaRect(n tree.Node) tree.Rect {
	if v, ok := n.(*tree.Video); ok && v.Fullscreen.Get() {
		return tree.Rect{X: 0, Y: 0, W: i.windowW(), H: i.windowH()}
	}
	return absoluteRect(n)
}

// mapAt returns the Map at or above n.
func mapAt(n tree.Node) *tree.Map {
	for ; n != nil; n = n.Base().Parent() {
		if m, ok := n.(*tree.Map); ok {
			return m
		}
	}
	return nil
}

// mediaAt returns the Audio or Video at or above n.
func mediaAt(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if _, ok := tree.MediaNode(n); ok {
			return n
		}
	}
	return nil
}

// hideMediaCursor hides the pointer while a video plays untouched: a picture is
// watched, not pointed at. Only the video under the pointer counts, and the next
// move brings the cursor back through pointerAt.
func (i *interactor) hideMediaCursor(n tree.Node) {
	if i.hover == nil || n == nil || mediaAt(i.hover) != n {
		return
	}
	if _, ok := n.(*tree.Video); !ok {
		return
	}
	i.pointer(platform.CursorNone)
}

// showMediaControls brings a player's bar back and restarts the idle clock that
// hides it again. The ui layer advances that clock and hides the bar, so the
// bar disappears whether the pointer rested on the picture or left it.
func (i *interactor) showMediaControls(n tree.Node) {
	if n == nil {
		return
	}
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	m.ControlsIdle = 0
	if !m.ControlsShown {
		m.ControlsShown = true
		m.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
	}
}

// pressMediaBar handles a press inside a player's control bar. It reports
// whether the press belonged to the bar, so a press on the picture can still
// toggle playback through onClick.
func (i *interactor) pressMediaBar(n tree.Node, x, y float64) bool {
	m, ok := tree.MediaNode(n)
	if !ok || !m.Controls.Get() {
		return false
	}
	r := i.mediaRect(n)
	lay := paint.MediaLayoutOf(m, r)
	if lay.Bar.H == 0 || !hitRect(lay.Bar, x, y) {
		return false
	}
	switch {
	case hitRect(lay.Button, x, y):
		i.toggleMediaPlayback(n, m)
	case hitRect(lay.Track, x, y) || hitRect(lay.Thumb, x, y):
		if m.Duration > 0 {
			// A press starts a scrub: the thumb follows the pointer and the
			// decoder is only moved once, on release, so a drag does not reopen
			// the file at every step.
			i.seekNode = n
			m.Scrubbing = true
			i.scrubTo(n, m, x)
		}
	default:
		return true // the bar swallows the press, it is not the picture
	}
	return true
}

// scrubTo moves the displayed position to the pointer without seeking yet.
func (i *interactor) scrubTo(n tree.Node, m *tree.Media, x float64) {
	lay := paint.MediaLayoutOf(m, i.mediaRect(n))
	f, ok := lay.MediaSeekFraction(x)
	if !ok || m.Duration <= 0 {
		return
	}
	m.Position = time.Duration(f * float64(m.Duration))
	m.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// finishSeek commits the dragged position to the decoder and ends the scrub.
func (i *interactor) finishSeek() {
	n := i.seekNode
	i.seekNode = nil
	if n == nil {
		return
	}
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	m.Scrubbing = false
	i.seekMedia(n, m.Position)
	i.markDirty()
}

// pressFullscreenMedia handles a press on a fullscreen picture, outside the bar:
// the way out of a player is the same everywhere, a click toggles it.
func (i *interactor) pressFullscreenMedia(n tree.Node) bool {
	v, ok := n.(*tree.Video)
	if !ok || !v.Fullscreen.Get() {
		return false
	}
	i.toggleMediaPlayback(n, &v.Media)
	return true
}

// toggleMediaPlayback is the play button: it asks the app to start or pause.
func (i *interactor) toggleMediaPlayback(n tree.Node, m *tree.Media) {
	if i.app != nil {
		if m.Playing && !m.Paused {
			i.app.pauseMedia(n)
		} else {
			i.app.playMedia(n)
		}
	}
}

// seekMedia asks the app for a new position, which restarts the decoder.
func (i *interactor) seekMedia(n tree.Node, at time.Duration) {
	if i.app != nil {
		i.app.seekMedia(n, at)
	}
}

// chartCore returns the shared chart state behind n, or nil.
func chartCore(n tree.Node) *tree.Chart {
	h, ok := n.(interface{ ChartCore() *tree.Chart })
	if !ok {
		return nil
	}
	return h.ChartCore()
}

// chartCategoryAt maps a pointer to the nearest visible category in the
// chart's plot, returning false outside its category axis.
func chartCategoryAt(c *tree.Chart, r tree.Rect, x, y float64) (int, bool) {
	lay := chart.LayoutOf(c, r)
	if len(lay.CatPos) == 0 || lay.Plot.W <= 0 || lay.Plot.H <= 0 {
		return 0, false
	}
	pos, start, end := x, lay.Plot.X, lay.Plot.Right()
	if lay.Horizontal {
		pos, start, end = y, lay.Plot.Y, lay.Plot.Bottom()
	}
	if pos < start || pos > end {
		return 0, false
	}
	best, bestD := 0, math.Inf(1)
	for i, p := range lay.CatPos {
		if d := math.Abs(p - pos); d < bestD {
			best, bestD = i, d
		}
	}
	return best, true
}

// updateCodeHover reports pointer movement over a Code block's text through its
// OnHover event, only when the byte offset or inside state changes.
func (i *interactor) updateCodeHover(hit tree.Node, x, y float64) {
	var code *tree.Code
	for n := hit; n != nil; n = n.Base().Parent() {
		if c, ok := n.(*tree.Code); ok {
			code = c
			break
		}
	}
	if code != i.hoverCode {
		if i.hoverCode != nil {
			i.hoverCode.Hover.Emit(tree.CodeHoverEvent{Offset: -1, Inside: false})
		}
		i.hoverCode = code
		i.hoverCodeOffset = -1
		i.hoverCodeInside = false
	}
	if code == nil {
		return
	}
	f := &code.Component
	box := paint.CodeTextRect(f, absoluteRect(code))
	inside := x >= box.X && x <= box.Right() && y >= box.Y && y <= box.Bottom()
	if !inside {
		if i.hoverCodeInside {
			i.hoverCodeInside = false
			i.hoverCodeOffset = -1
			code.Hover.Emit(tree.CodeHoverEvent{Offset: -1, X: x, Y: y, Inside: false})
		}
		return
	}
	offset := i.areaIndexAt(f, x, y)
	if !i.hoverCodeInside || offset != i.hoverCodeOffset {
		i.hoverCodeInside = true
		i.hoverCodeOffset = offset
		code.Hover.Emit(tree.CodeHoverEvent{Offset: offset, X: x, Y: y, Inside: true})
	}
}

// updateKbdHover records which keycap of a Kbd is under the pointer, so a
// symbol key can name itself in a tooltip.
func (i *interactor) updateKbdHover(hit tree.Node, x, y float64) {
	cur, _ := hit.(*tree.Kbd)
	prev, _ := i.hover.(*tree.Kbd)
	if prev != nil && prev != cur && prev.HoverKey != -1 {
		prev.HoverKey = -1
		prev.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
	}
	if cur == nil {
		return
	}
	idx := -1
	for j, r := range cur.KeyRects {
		if r.Contains(x, y) {
			idx = j
			break
		}
	}
	if cur.HoverKey != idx {
		cur.HoverKey = idx
		cur.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
	}
}

// updateChartHover hands every chart the point under the pointer. It runs on
// each move, because a chart's hot spot changes while the hovered node stays
// the same.
func (i *interactor) updateChartHover(x, y float64) {
	if i.tree == nil || i.tree.Root == nil {
		return
	}
	i.tree.Walk(func(n tree.Node) {
		if sk, ok := n.(*tree.SankeyChart); ok {
			r := absoluteRect(n)
			node, link := -1, -1
			if hitRect(r, x, y) {
				node, link = paint.SankeyHit(sk, r, x, y)
			}
			if node == sk.HoverNode && link == sk.HoverLink {
				return
			}
			sk.HoverNode, sk.HoverLink = node, link
			sk.Base().MarkDirty(tree.DirtyPaint)
			i.markDirty()
			return
		}
		c := chartCore(n)
		if c == nil {
			return
		}
		r := absoluteRect(n)
		series, index := -1, -1
		if hitRect(r, x, y) {
			series, index = chart.Hit(c, r, x, y)
		}
		if series == c.HoverSeries && index == c.HoverIndex {
			return
		}
		c.HoverSeries, c.HoverIndex = series, index
		c.Base().MarkDirty(tree.DirtyPaint)
		c.HoverPoint.Emit(index)
		i.markDirty()
	})
}

// selectChartPoint records the clicked point and fires onSelect with its index.
func (i *interactor) selectChartPoint(n tree.Node, x, y float64) {
	c := chartCore(n)
	if c == nil {
		return
	}
	// A click on the legend turns that entry off, which is the way a reader
	// asks a chart to drop a line; only a click on the plot selects a point.
	for i, r := range c.LegendHits {
		if hitRect(r, x, y) {
			c.ToggleHidden(i)
			return
		}
	}
	series, index := chart.Hit(c, absoluteRect(n), x, y)
	if index < 0 {
		return
	}
	c.SelectedSeries, c.SelectedIndex = series, index
	c.Select.Emit(index)
	c.Base().MarkDirty(tree.DirtyPaint)
}

// selectSankeyPoint records the node or link under a click and emits the
// matching event: OnSelect with the node index, or LinkSelect with the link's
// Data index.
func (i *interactor) selectSankeyPoint(n tree.Node, x, y float64) {
	sk, ok := n.(*tree.SankeyChart)
	if !ok {
		return
	}
	node, link := paint.SankeyHit(sk, absoluteRect(n), x, y)
	if node >= 0 {
		sk.SelectedNode, sk.SelectedLink = node, -1
		sk.Select.Emit(node)
		sk.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return
	}
	if link >= 0 {
		sk.SelectedLink, sk.SelectedNode = link, -1
		sk.LinkSelect.Emit(link)
		sk.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
	}
}

// pressTextNode places a selectable Text's selection. A second click inside the
// word selects the word and a third selects the paragraph, which is the desktop
// convention; the drag after a multi-click extends from there instead of
// collapsing to the caret.
func (i *interactor) pressTextNode(n tree.Node, x, y float64, shift bool) {
	now := time.Now()
	same := n == i.textClickNode && now.Sub(i.textClickAt) < 400*time.Millisecond &&
		math.Abs(x-i.textClickX) <= 6 && math.Abs(y-i.textClickY) <= 6
	if same {
		i.textClickCount++
	} else {
		i.textClickCount = 1
	}
	i.textClickAt, i.textClickX, i.textClickY, i.textClickNode = now, x, y, n

	idx := i.selIndexAt(n, x, y)
	s := selText(n)
	i.textSel = n
	switch {
	case same && i.textClickCount >= 3:
		a, b := paragraphBounds(s, idx)
		setSel(n, a, b)
		i.selecting = false
	case same && i.textClickCount == 2:
		a, b := wordBounds(s, idx)
		setSel(n, a, b)
		i.selecting = false
	default:
		setSel(n, idx, idx)
		i.selecting = true
	}
	_ = shift
	n.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

// paragraphBounds expands an index to the text between the surrounding
// newlines, which is what a triple click selects.
func paragraphBounds(s string, idx int) (int, int) {
	idx = clampRune(s, idx)
	a := strings.LastIndexByte(s[:idx], '\n') + 1
	b := strings.IndexByte(s[idx:], '\n')
	if b < 0 {
		b = len(s)
	} else {
		b += idx
	}
	return a, b
}
