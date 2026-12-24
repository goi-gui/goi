package ui

import (
	"math"
	"time"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// Gesture timings, the ones Flutter uses: a press that stays inside the slop for
// half a second is a long press, and a second tap within a third of a second of
// the first is a double tap.
const (
	gestureLongPress = 500 * time.Millisecond
	gestureDoubleTap = 300 * time.Millisecond
	gestureSlop      = 8.0
)

// gestureAt returns the nearest GestureDetector at or above n, and the node the
// pointer actually landed on.
func gestureAt(n tree.Node) (*tree.GestureDetector, tree.Node) {
	for ; n != nil; n = n.Base().Parent() {
		if g, ok := n.(*tree.GestureDetector); ok {
			return g, n
		}
	}
	return nil, nil
}

// armGesture records a press for the detector above it and starts the long-press
// clock. The clock posts to the UI goroutine, which is the only one that reads
// the interactor.
func (i *interactor) armGesture(hit tree.Node, x, y float64) {
	g, n := gestureAt(hit)
	i.stopGestureTimer()
	i.gesture, i.gestureNode = g, n
	i.gestureDown = g != nil
	i.gesturePanned, i.gestureLong = false, false
	if g == nil {
		return
	}
	i.gestureStartX, i.gestureStartY = x, y
	i.gestureLastX, i.gestureLastY = x, y
	i.gestureTimer = time.AfterFunc(gestureLongPress, func() {
		if i.app != nil {
			i.app.Post(func() { i.fireLongPress(g) })
		}
	})
}

func (i *interactor) stopGestureTimer() {
	if i.gestureTimer != nil {
		i.gestureTimer.Stop()
		i.gestureTimer = nil
	}
}

// resetPointerState drops every node the pointer holds, and the timers closure
// over those nodes. A hot reload replaces the tree, so a drag that spans it
// must not keep writing to the nodes it started on.
func (i *interactor) resetPointerState() {
	i.stopGestureTimer()
	i.stopMenuTimer()
	i.stopTooltipTimer()
	i.tipPinned = nil
	i.menuLong = false
	if i.hideTimer != nil {
		i.hideTimer.Stop()
	}
	i.hover, i.pressed = nil, nil
	i.mouseNodes = nil
	i.focus, i.kbd = nil, nil
	i.textSel = nil
	i.ripples = nil
	i.scrollNode, i.scrollbar, i.hoverScroll = nil, nil, nil
	i.dragAxis = tree.AxisNone
	i.dragMoveAt, i.dragVelAt = time.Time{}, time.Time{}
	i.dragVel = 0
	i.scrollLast, i.scrollLastAxis = nil, tree.AxisNone
	i.flingNode, i.snapNode = nil, nil
	i.flingV = 0
	i.gesture, i.gestureNode, i.lastGesture = nil, nil, nil
	i.seekNode = nil
	i.pickNode, i.pickField = nil, 0
	i.colorNode, i.colorMode = nil, 0
	i.mapNode = nil
	i.chartDrag, i.chartDragNode = nil, nil
	i.chartBrushAnchor = -1
	i.textField, i.lastField, i.textClickNode = nil, nil, nil
	i.termSel, i.termMouse = nil, nil
	i.termSelOn, i.termSelMoved = false, false
	i.dragging, i.selecting, i.scrolled = false, false, false
	i.stopFieldTimer()
	i.selMenu = nil
	if i.overscrollNode != nil {
		i.overscrollNode.Base().ClearOverscroll()
		i.overscrollNode = nil
	}
	if i.editingCell != nil {
		i.editingCell.CancelEdit()
		i.editingCell = nil
	}
	i.dismissNode, i.dismissAnim = nil, nil
	i.dismissMoved, i.dismissFire = false, false
	i.dismissDir = ""
	if i.drawerNode != nil {
		i.drawerNode.CancelDrag()
	}
	i.drawerNode, i.drawerMoved, i.drawerScrim = nil, false, false
	i.drawerHit, i.drawerDir = nil, 0
	i.routerNode, i.routerHit = nil, nil
	i.routerMoved = false
	i.routerVel, i.routerVelAt = 0, time.Time{}
	i.refreshPull = nil
	i.gestureDown, i.gesturePanned, i.gestureLong = false, false, false
	i.resizeCol = nil
	i.dragCandidate, i.dragNode, i.dragLast = nil, nil, nil
	i.dragActive = false
	i.fileDrag = false
	i.filePaths = nil
	if i.tree != nil {
		*i.tree.Drag() = tree.DragState{}
	}
}

// fireLongPress runs on the UI goroutine once the pointer has rested on the
// detector for half a second without becoming a pan.
func (i *interactor) fireLongPress(g *tree.GestureDetector) {
	if !i.gestureDown || i.gesture != g || i.gesturePanned || i.gestureLong {
		return
	}
	i.gestureLong = true
	g.LongPress.Emit(tree.ClickEvent{X: i.cursorX, Y: i.cursorY})
	i.markDirty()
}

// gestureMove turns a press that has left the slop into a pan and reports
// whether it consumed the move. A pan owns the gesture, so a scroll view under
// the detector does not also scroll.
func (i *interactor) gestureMove(x, y float64) bool {
	if i.gesture == nil || !i.gestureDown {
		return false
	}
	if !i.gesturePanned {
		dx, dy := x-i.gestureStartX, y-i.gestureStartY
		if math.Hypot(dx, dy) < gestureSlop {
			return false
		}
		i.gesturePanned = true
		i.stopGestureTimer()
		// Start carries no movement; the update that follows carries everything
		// since the press, so a handler only ever adds a delta.
		i.gesture.PanStart.Emit(tree.PanEvent{X: x, Y: y})
	}
	i.gesture.PanUpdate.Emit(tree.PanEvent{
		X: x, Y: y, DX: x - i.gestureLastX, DY: y - i.gestureLastY,
	})
	i.gestureLastX, i.gestureLastY = x, y
	i.markDirty()
	return true
}

// gestureRelease ends a gesture and reports whether the click that MouseUp would
// otherwise run belongs to a double tap, which fires instead of the second click.
func (i *interactor) gestureRelease(x, y float64) bool {
	g := i.gesture
	if g == nil || !i.gestureDown {
		return false
	}
	i.gestureDown = false
	i.stopGestureTimer()
	swallow := false
	switch {
	case i.gesturePanned:
		g.PanEnd.Emit(tree.PanEvent{
			X: x, Y: y, DX: x - i.gestureLastX, DY: y - i.gestureLastY,
		})
		i.markDirty()
	case i.gestureLong:
		// The long press already answered this gesture; a click on release
		// would run the action a second time.
		swallow = true
	default:
		now := time.Now()
		if i.lastGesture == i.gestureNode && now.Sub(i.lastGestureAt) < gestureDoubleTap {
			g.DoubleTap.Emit(tree.ClickEvent{X: x, Y: y})
			i.lastGesture = nil
			i.lastGestureAt = time.Time{}
			swallow = true
			i.markDirty()
		} else {
			i.lastGesture, i.lastGestureAt = i.gestureNode, now
		}
	}
	i.gesture, i.gestureNode = nil, nil
	return swallow
}

// comp returns the Material component behind a node, if it has one.
func comp(n tree.Node) *tree.Component {
	if n == nil {
		return nil
	}
	if m, ok := n.(interface{ M3() *tree.Component }); ok {
		return m.M3()
	}
	return nil
}

// readOnly reports whether a component shows its value without letting input
// change it.
func readOnly(c *tree.Component) bool { return c != nil && c.ReadOnly.Get() }

// interactive reports whether a component kind reacts to the pointer.
func interactive(n tree.Node) bool {
	switch n.Kind() {
	case "Button", "IconButton", "FAB", "FABMenu", "SplitButton", "SegmentedButton",
		"Chip", "Checkbox", "RadioButton", "Switch", "Slider", "TextField", "NumberField", "OTPField",
		"SearchBar", "Select", "TransferList", "Pagination", "Rating", "Stepper", "Step", "TreeItem", "ListItem", "MenuItem", "MenuButton", "CommandPalette", "Accordion", "Tab", "Card", "NavigationItem",
		"DatePicker", "DateRangePicker", "TimePicker", "ColorPicker", "Terminal",
		"LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart",
		"GaugeChart", "CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart", "SankeyChart", "Audio", "Video":
		return true
	}
	return false
}

// activatable reports whether a press at x,y on n does something: an
// interactive component, a sortable header or a table cell, a click handler,
// or a link under the pointer. A `ripple: true` box is not included: the
// feedback must not claim the pointing-hand cursor by itself.
func (i *interactor) activatable(n tree.Node, x, y float64) bool {
	if sn, ok := n.(*tree.Snackbar); ok {
		// Only the action is pressable; the message around it is not a button.
		return sn.Action.Get() != "" && sn.ActionRect.Contains(x, y)
	}
	if bn, ok := n.(*tree.Banner); ok {
		return bn.Action.Get() != "" && bn.ActionRect.Contains(x, y)
	}
	if acc, ok := n.(*tree.Accordion); ok {
		if acc.Disabled.Get() {
			return false
		}
		r := absoluteRect(n)
		return y >= r.Y && y < r.Y+acc.HeaderHeight()
	}
	if step, ok := n.(*tree.Step); ok {
		st, idx := step.ParentStepper()
		if st == nil {
			return false
		}
		return st.StepClickable(idx, step.Disabled.Get())
	}
	if ti, ok := n.(*tree.TreeItem); ok {
		if ti.Disabled.Get() {
			return false
		}
		r := absoluteRect(n)
		return y >= r.Y && y < r.Y+tree.TreeItemHeader
	}
	if c := comp(n); c != nil {
		if c.Disabled.Get() {
			return false
		}
		if interactive(n) || tableTarget(n) {
			return true
		}
	}
	if n.Base().Click.Len() > 0 {
		return true
	}
	_, ok := i.linkAt(n, x, y)
	return ok
}

// clickable reports whether a press at x,y on n activates it or answers it with
// press feedback, which is what the press walk needs.
func (i *interactor) clickable(n tree.Node, x, y float64) bool {
	if i.activatable(n, x, y) {
		return true
	}
	// `ripple: true` asks for press feedback, which means the element has to
	// take the press even without a click handler.
	if c := comp(n); c != nil && c.Disabled.Get() {
		return false
	}
	return n.Base().RippleSet() && n.Base().WantsRipple()
}

// tableTarget reports whether a table part reacts to a press: a sortable header
// or a selectable cell. They are deliberately not in `interactive`, so they
// never enter the keyboard focus order.
func tableTarget(n tree.Node) bool {
	switch n.Kind() {
	case "TableColumn":
		if tc, ok := n.(*tree.TableColumn); ok && tc.Sortable.Get() {
			_, isTable := n.Base().Parent().(*tree.Table)
			return isTable
		}
	default:
		if cell := cellAt(n); cell != nil {
			if t := tableOf(cell); t != nil {
				return t.SelectableMode() != tree.SelectNone || cell.Editable.Get()
			}
			if tt, row := tree.TreeTableOfCell(cell); tt != nil {
				if row.Disabled.Get() {
					return false
				}
				return tt.SelectableMode() != tree.SelectNone || row.HasTreeChildren()
			}
		}
	}
	return false
}

// cellAt returns the nearest TableCell at or above n. A cell is a container, so
// a press lands on the Text or icon inside it rather than on the cell itself.
func cellAt(n tree.Node) *tree.TableCell {
	for ; n != nil; n = n.Base().Parent() {
		if c, ok := n.(*tree.TableCell); ok {
			return c
		}
	}
	return nil
}

// tableOf returns the table a cell belongs to, or nil.
func tableOf(cell *tree.TableCell) *tree.Table {
	p := cell.Base().Parent()
	if p == nil {
		return nil
	}
	row, ok := p.(*tree.TableRow)
	if !ok {
		return nil
	}
	gp := row.Base().Parent()
	if gp == nil {
		return nil
	}
	t, _ := gp.(*tree.Table)
	return t
}

// tableResizeMin is the narrowest a column can be dragged; a design can still
// declare something narrower.
const tableResizeMin = 24.0

// tableResizeSlop is how close to a column's right border the pointer must be.
const tableResizeSlop = 4.0

// tableResizeAt reports the column whose right border is under x,y. The header
// columns are the reference when there is a header; otherwise the first row's
// cells are, so a headerless table resizes too. The table's horizontal scroll
// shift is added because the layout bounds do not carry it.
func tableResizeAt(hit tree.Node, x, y float64) (*tree.Table, *tree.TableColumn, float64, bool) {
	var table *tree.Table
	for n := hit; n != nil; n = n.Base().Parent() {
		if t, ok := n.(*tree.Table); ok {
			table = t
			break
		}
	}
	if table == nil || !table.Resizable.Get() {
		return nil, nil, 0, false
	}
	r := absoluteRect(table)
	if x < r.X || x > r.Right() || y < r.Y || y > r.Bottom() {
		return nil, nil, 0, false
	}
	cols := table.TableColumns()
	if len(cols) == 0 {
		return nil, nil, 0, false
	}
	ox, _ := table.Base().ScrollShift()
	rtl := rtlNode(table)
	if table.HeaderBand() > 0 && cols[0].Base().Bounds().W > 0 {
		for _, col := range cols {
			b := col.Base().Bounds()
			edge := r.X + b.X + b.W + ox
			if rtl {
				edge = r.X + b.X + ox
			}
			if math.Abs(x-edge) <= tableResizeSlop {
				return table, col, b.W, true
			}
		}
		return nil, nil, 0, false
	}
	rows := table.TableRows()
	if len(rows) == 0 {
		return nil, nil, 0, false
	}
	row := rows[0]
	rowX := r.X + row.Base().Bounds().X + ox
	for i, cell := range tree.CellNodes(row) {
		if i >= len(cols) {
			break
		}
		b := cell.Base().Bounds()
		edge := rowX + b.X + b.W
		if rtlNode(table) {
			edge = rowX + b.X
		}
		if math.Abs(x-edge) <= tableResizeSlop {
			return table, cols[i], b.W, true
		}
	}
	return nil, nil, 0, false
}

// pressTarget maps a hit inside a table cell to the cell, unless the hit is a
// control of its own: a button in a cell keeps its click, and the cell around it
// does not also select the row.
func pressTarget(hit tree.Node) tree.Node {
	if hit == nil {
		return nil
	}
	cell := cellAt(hit)
	if cell == nil || hit == cell {
		return hit
	}
	if c := comp(hit); c != nil && interactive(hit) {
		return hit
	}
	if hit.Base().Click.Len() > 0 {
		return hit
	}
	if !tableTarget(cell) {
		return hit
	}
	return cell
}

// rippleHost is the nearest node that asked for press feedback, so a press on
// one of its children starts the ripple on the surface that draws it.
func rippleHost(n tree.Node) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if b := n.Base(); b.RippleSet() && b.WantsRipple() {
			return n
		}
	}
	return nil
}

// actionAt is the node a click at x,y activates: the hit itself when it has a
// handler or an interactive component, otherwise the nearest ancestor that
// does. A ripple on a child is feedback, not an action, so a label or icon
// inside an onClick row still presses the row. A disabled component stops the
// walk: its own press is swallowed rather than handed to an ancestor.
func (i *interactor) actionAt(n tree.Node, x, y float64) tree.Node {
	for ; n != nil; n = n.Base().Parent() {
		if c := comp(n); c != nil && c.Disabled.Get() {
			return nil
		}
		if i.activatable(n, x, y) {
			return n
		}
	}
	return nil
}

// dragRegionAt reports whether n or an ancestor moves the window on a press.
func dragRegionAt(n tree.Node) bool {
	for ; n != nil; n = n.Base().Parent() {
		if d, ok := n.(interface{ DragRegion() bool }); ok && d.DragRegion() {
			return true
		}
	}
	return false
}

// resizeMargin is how close to the edge a borderless window starts resizing.
const resizeMargin = 6

// chromeHitTest tells the platform what a press at x,y means. A borderless
// window owns its title bar and edges, so the compositor is asked to move the
// window on a drag area and to resize it on the outer pixels; such a press
// never reaches the input layer, which is why nothing here has to track it.
func (i *interactor) chromeHitTest(x, y float64) platform.HitTest {
	hit := i.hit(x, y)
	// A real control wins over the frame: a window button parked in the corner
	// is still a button.
	if hit != nil && (i.clickable(hit, x, y) || fieldAt(hit) != nil || selectableAt(hit) != nil) {
		return platform.HitTestNormal
	}
	if i.resizeEdges {
		if e := i.resizeEdge(x, y); e != platform.HitTestNormal {
			return e
		}
	}
	if dragRegionAt(hit) {
		return platform.HitTestDrag
	}
	return platform.HitTestNormal
}

// resizeEdge maps a point in the outer ring of the window to the edge it grabs.
func (i *interactor) resizeEdge(x, y float64) platform.HitTest {
	w, h := i.windowW(), i.windowH()
	if w <= 0 || h <= 0 || x < 0 || y < 0 || x >= w || y >= h {
		return platform.HitTestNormal
	}
	left, right := x < resizeMargin, x >= w-resizeMargin
	top, bottom := y < resizeMargin, y >= h-resizeMargin
	switch {
	case top && left:
		return platform.HitTestResizeTopLeft
	case top && right:
		return platform.HitTestResizeTopRight
	case bottom && left:
		return platform.HitTestResizeBottomLeft
	case bottom && right:
		return platform.HitTestResizeBottomRight
	case top:
		return platform.HitTestResizeTop
	case bottom:
		return platform.HitTestResizeBottom
	case left:
		return platform.HitTestResizeLeft
	case right:
		return platform.HitTestResizeRight
	}
	return platform.HitTestNormal
}

// event logs one input event when DEBUG_UI is on. Pointer motion is left out on
// purpose: it fires at the display rate and would drown every other line.
func (i *interactor) event(name string, fields ...any) {
	if i.app == nil || !i.app.debugUI {
		return
	}
	logg().Debug(logCtx, "ui: input", append([]any{"event", name}, fields...)...)
}

func (i *interactor) MouseMove(x, y float64) {
	// The wheel has no position of its own, so it uses the last one seen.
	i.cursorX, i.cursorY = x, y
	i.pointerInside = true
	if i.modelDrag != nil {
		dx, dy := x-i.modelLastX, y-i.modelLastY
		if math.Hypot(x-i.modelStartX, y-i.modelStartY) > 3 {
			i.modelMoved = true
		}
		r := absoluteRect(i.modelDrag)
		if i.modelPan {
			i.modelDrag.PanPixels(dx, dy, r.W, r.H)
		} else {
			i.modelDrag.OrbitPixels(dx, dy)
		}
		i.modelLastX, i.modelLastY = x, y
		i.markDirty()
		return
	}
	if i.tipNode != nil && math.Hypot(x-i.tipX, y-i.tipY) > gestureSlop {
		i.stopTooltipTimer()
	}
	if i.splitDrag != nil {
		r := absoluteRect(i.splitNode)
		thick := i.splitDrag.DividerThickness()
		if i.splitDrag.Orientation.Get() == "vertical" {
			avail := maxf(r.H-thick, 0)
			i.splitDrag.SetRatio((y - r.Y - thick/2) / avail)
			i.pointer(platform.CursorResizeNS)
		} else {
			avail := maxf(r.W-thick, 0)
			ratio := (x - r.X - thick/2) / avail
			if i.splitDrag.RTL() {
				ratio = 1 - ratio
			}
			i.splitDrag.SetRatio(ratio)
			i.pointer(platform.CursorResizeEW)
		}
		return
	}
	if i.selDrag != nil {
		sel := i.selDrag
		if dy := y - i.selDragY; dy > 4 || dy < -4 {
			i.selDragMoved = true
		}
		if i.selDragMoved {
			rows := int(math.Round((i.selDragY - y) / tree.SelectRowHeight))
			scroll := i.selDragBase + rows
			if scroll < 0 {
				scroll = 0
			}
			visible := sel.VisibleRows
			if visible <= 0 {
				visible = tree.SelectMaxRows
			}
			if last := len(sel.Matches()) - visible; scroll > last {
				scroll = max(last, 0)
			}
			if scroll != sel.Scroll {
				sel.Scroll = scroll
				i.markDirty()
			}
		}
		return
	}
	if e := i.app.webviewAt(x, y); e != nil {
		if frame, _, ok := i.app.webviewFrame(e.node); ok {
			e.view.ForwardPointer(platform.PointerMove, x-frame.X, y-frame.Y, 0, 0, 0, false)
		}
		return
	}
	if i.resizeCol != nil {
		w := i.resizeW + (x - i.resizeX)
		if rtlNode(i.resizeCol) {
			w = i.resizeW - (x - i.resizeX)
		}
		if w < tableResizeMin {
			w = tableResizeMin
		}
		i.resizeCol.SetWidthPixels(w)
		i.markDirty()
		i.pointer(platform.CursorResizeEW)
		return
	}
	if i.termSelOn && i.termSel != nil {
		i.termSelMoved = true
		if row, col, ok := i.terminalCellAt(i.termSel, x, y); ok {
			i.termSel.SelectionExtend(row, col)
		}
		return
	}
	if i.termMouse != nil {
		if mode := i.termMouse.MouseMode(); mode == 1002 || mode == 1003 {
			if row, col, ok := i.terminalCellAt(i.termMouse, x, y); ok {
				i.termMouseRow, i.termMouseCol = row, col
			}
			i.termMouse.WriteMouse(i.termMouseBtn, i.termMouseRow, i.termMouseCol, true, true)
		}
		return
	}
	if i.chartDrag != nil {
		c := i.chartDrag
		if math.Abs(x-i.chartDragStartX) >= 4 || math.Abs(y-i.chartDragStartY) >= 4 {
			i.chartDragMoved = true
		}
		if i.chartDragMoved {
			r := absoluteRect(i.chartDragNode)
			if c.Brushable.Get() && i.chartBrushAnchor >= 0 {
				if idx, ok := chartCategoryAt(c, r, x, y); ok {
					orig := c.OriginalCategory(idx)
					lo, hi := i.chartBrushAnchor, orig
					if lo > hi {
						lo, hi = hi, lo
					}
					c.SetBrushRange(lo, hi)
				}
			} else if c.Zoomable.Get() && c.Zoomed() {
				lay := chart.LayoutOf(c, r)
				total := c.TotalCategories()
				n := i.chartPanHi - i.chartPanLo
				if n < 1 {
					n = 1
				}
				if lay.Plot.W > 0 {
					shift := int(math.Round((i.chartDragStartX - x) * float64(n) / lay.Plot.W))
					lo, hi := i.chartPanLo+shift, i.chartPanHi+shift
					if lo < 0 {
						lo, hi = 0, n
					}
					if hi > total {
						hi = total
						lo = total - n
					}
					c.SetZoomRange(lo, hi)
				}
			}
			i.updateChartHover(x, y)
			i.markDirty()
		}
		i.chartDragLastX = x
		return
	}
	if i.mapNode != nil {
		if m, ok := i.mapNode.(*tree.Map); ok {
			dx, dy := x-i.mapLastX, y-i.mapLastY
			if dx != 0 || dy != 0 {
				// A drag is not half of a double click, so a quick second press
				// after moving the map must not zoom.
				i.mapClickAt = time.Time{}
			}
			m.PanBy(dx, dy)
			i.markDirty()
		}
		i.mapLastX, i.mapLastY = x, y
		return
	}
	if i.scrollbar != nil {
		i.dragScrollbar(x, y)
		i.pointer(platform.CursorPointer)
		return
	}
	if i.pickNode != nil {
		if c := comp(i.pickNode); c != nil {
			if tp := timePickerAt(i.pickNode); tp != nil {
				i.pickAt(i.pickNode, c, tp, x, y)
			}
		}
		return
	}
	if i.colorNode != nil {
		i.dragColor(x, y)
		return
	}
	hit := i.hit(x, y)
	i.hoverSubmenus(hit)
	i.trackMouse(hit, x, y)
	i.updateCodeHover(hit, x, y)
	if i.seekNode != nil {
		if m, ok := tree.MediaNode(i.seekNode); ok {
			i.scrubTo(i.seekNode, m, x)
		}
		return
	}
	// Any movement over a player brings its bar back and restarts the clock
	// that hides it again.
	i.showMediaControls(mediaAt(hit))
	i.updateScrollHover(hit)
	i.updateSliderHover(hit, x, y)
	i.updateKbdHover(hit, x, y)
	// A chart highlights the point under the pointer, which changes without the
	// hovered node changing.
	i.updateChartHover(x, y)
	if i.selecting && i.textSel != nil {
		i.pointer(platform.CursorText)
		a, _ := selRange(i.textSel)
		setSel(i.textSel, a, i.selIndexAt(i.textSel, x, y))
		i.markDirty()
		return
	}
	i.pointerAt(hit)
	if i.dragMove(x, y) {
		return
	}
	if i.gestureMove(x, y) {
		return
	}
	if i.selecting && i.textField != nil {
		if i.fieldTimer != nil &&
			(math.Abs(x-i.fieldPressX) > gestureSlop || math.Abs(y-i.fieldPressY) > gestureSlop) {
			i.stopFieldTimer()
		}
		// A touch emits a motion event at the press point itself; extending the
		// selection there would collapse the word a long press just selected.
		if x != i.dragX || y != i.dragY {
			i.dragX, i.dragY = x, y
			i.caretFromPoint(i.textField, x, y, true)
		}
		return
	}
	if i.dismissMove(x, y) {
		return
	}
	if i.routerMove(x, y) {
		return
	}
	if i.drawerMove(x, y) {
		return
	}
	if i.dragScroll(x, y) {
		return
	}
	if hit == i.hover && !i.dragging {
		return
	}
	i.hover = hit
	changed := false
	i.tree.Walk(func(n tree.Node) {
		want := isDescendantOf(hit, n)
		// A plain element can carry a state modifier too, so it follows the
		// pointer even when it is not a control.
		if n.Base().StateHover() != want {
			n.Base().SetStateHover(want)
			n.Base().MarkDirty(tree.DirtyPaint)
			changed = true
		}
		c := comp(n)
		if c == nil {
			return
		}
		// A tooltip is not a control, so it takes no focus and no press, but it
		// follows the pointer the way a control does: its hint is shown while
		// any part of the child under it is hovered.
		want = want && (interactive(n) || n.Kind() == "Tooltip")
		if c.Hover != want {
			c.Hover = want
			c.Base().MarkDirty(tree.DirtyPaint)
			changed = true
		}
	})
	if i.dragging {
		i.drag(x, y)
	}
	if changed {
		i.markDirty()
	}
}

// trackMouse reports the pointer to the GestureDetectors under it: enter for the
// ones it just reached, leave for the ones it left, and a move for every one it
// is over. The chain is innermost first, so a nested detector hears before its
// parent on the way in and after it on the way out.
func (i *interactor) trackMouse(hit tree.Node, x, y float64) {
	var chain []*tree.GestureDetector
	for n := hit; n != nil; n = n.Base().Parent() {
		if g, ok := n.(*tree.GestureDetector); ok {
			chain = append(chain, g)
		}
	}
	ev := tree.MouseEvent{X: x, Y: y}
	for _, g := range i.mouseNodes {
		if !hasMouseNode(chain, g) {
			g.MouseLeave.Emit(ev)
		}
	}
	for k := len(chain) - 1; k >= 0; k-- {
		if g := chain[k]; !hasMouseNode(i.mouseNodes, g) {
			g.MouseEnter.Emit(ev)
		}
	}
	for _, g := range chain {
		g.MouseMove.Emit(ev)
	}
	i.mouseNodes = append(i.mouseNodes[:0], chain...)
}

// hasMouseNode reports whether g is in chain.
func hasMouseNode(chain []*tree.GestureDetector, g *tree.GestureDetector) bool {
	for _, c := range chain {
		if c == g {
			return true
		}
	}
	return false
}

// pointer sets the native pointer shape when a driver is attached.
func (i *interactor) pointer(c platform.Cursor) {
	if i.setCursor != nil {
		i.setCursor(c)
	}
}

// cursorFor resolves the CSS `cursor` a node or its nearest ancestor declares.
// "auto" and an unset property are the framework's own affordance, so they
// report false and pointerAt falls through to the M3 shapes.
func cursorFor(hit tree.Node) (platform.Cursor, bool) {
	for n := hit; n != nil; n = n.Base().Parent() {
		name := n.Base().Cursor()
		if name == "" {
			continue // unset inherits from the parent, like CSS
		}
		if name == "auto" {
			// An explicit auto asks for the framework's own shape again instead
			// of inheriting an ancestor's choice.
			return 0, false
		}
		switch name {
		case "default", "context-menu", "help", "zoom-in", "zoom-out", "alias", "copy":
			// SDL has no shape for these; a browser falls back to the arrow for
			// a cursor the system lacks, and so do we.
			return platform.CursorArrow, true
		case "none":
			return platform.CursorNone, true
		case "pointer":
			return platform.CursorPointer, true
		case "progress":
			return platform.CursorProgress, true
		case "wait":
			return platform.CursorWait, true
		case "text", "vertical-text":
			return platform.CursorText, true
		case "cell", "crosshair":
			return platform.CursorCrosshair, true
		case "move", "grab", "grabbing", "all-scroll":
			return platform.CursorMove, true
		case "no-drop", "not-allowed":
			return platform.CursorNotAllowed, true
		case "col-resize", "ew-resize":
			return platform.CursorResizeEW, true
		case "row-resize", "ns-resize":
			return platform.CursorResizeNS, true
		case "n-resize":
			return platform.CursorResizeN, true
		case "e-resize":
			return platform.CursorResizeE, true
		case "s-resize":
			return platform.CursorResizeS, true
		case "w-resize":
			return platform.CursorResizeW, true
		case "ne-resize":
			return platform.CursorResizeNE, true
		case "nw-resize":
			return platform.CursorResizeNW, true
		case "se-resize":
			return platform.CursorResizeSE, true
		case "sw-resize":
			return platform.CursorResizeSW, true
		case "nesw-resize":
			return platform.CursorResizeNESW, true
		case "nwse-resize":
			return platform.CursorResizeNWSE, true
		}
	}
	return 0, false
}

// pointerAt picks the shape M3 shows: an I-beam over text a reader can edit or
// select, a pointing hand over anything clickable. An element's own `cursor`
// wins over both, the way CSS does.
func (i *interactor) pointerAt(hit tree.Node) {
	if hit == nil {
		i.pointer(platform.CursorArrow)
		return
	}
	if i.resizeCol != nil {
		i.pointer(platform.CursorResizeEW)
		return
	}
	if _, _, _, ok := tableResizeAt(hit, i.cursorX, i.cursorY); ok {
		i.pointer(platform.CursorResizeEW)
		return
	}
	if sv, ok := hit.(*tree.SplitView); ok {
		if _, div, _ := sv.Panes(absoluteRect(sv)); div.Contains(i.cursorX, i.cursorY) {
			if sv.Orientation.Get() == "vertical" {
				i.pointer(platform.CursorResizeNS)
			} else {
				i.pointer(platform.CursorResizeEW)
			}
			return
		}
	}
	if c, ok := cursorFor(hit); ok {
		i.pointer(c)
		return
	}
	if tableTarget(hit) {
		i.pointer(platform.CursorPointer)
		return
	}
	if n := mediaAt(hit); n != nil {
		if m, ok := tree.MediaNode(n); ok && m.Controls.Get() {
			i.pointer(platform.CursorPointer)
			return
		}
	}
	if codeCopyAt(hit, i.cursorX, i.cursorY) != nil {
		i.pointer(platform.CursorPointer)
		return
	}
	if _, _, _, ok := colorFieldAt(hit, i.cursorX, i.cursorY); ok {
		i.pointer(platform.CursorText)
		return
	}
	if n, _, ok := colorAt(hit, i.cursorX, i.cursorY); ok && n != nil {
		i.pointer(platform.CursorCrosshair)
		return
	}
	if term := terminalAt(hit); term != nil {
		if row, col, ok := i.terminalCellAt(term, i.cursorX, i.cursorY); ok {
			grid := term.Grid()
			if term.LinkAt(grid.Rows, row, col) != "" {
				i.pointer(platform.CursorPointer)
				return
			}
		}
		i.pointer(platform.CursorText)
		return
	}
	if selectableAt(hit) != nil {
		i.pointer(platform.CursorText)
		return
	}
	if nf := numberFieldAt(hit); nf != nil {
		if !nf.Disabled.Get() && !nf.ReadOnly.Get() {
			r := paint.TextFieldBox(absoluteRect(nf), nf.Supporting.Get() != "")
			up, down := nf.SteppersDir(r, i.windowRTL())
			if up.Contains(i.cursorX, i.cursorY) || down.Contains(i.cursorX, i.cursorY) {
				i.pointer(platform.CursorPointer)
				return
			}
		}
	}
	if f := fieldAt(hit); f != nil {
		if !f.Disabled.Get() {
			i.pointer(platform.CursorText)
			return
		}
		i.pointer(platform.CursorArrow)
		return
	}
	if m := mapAt(hit); m != nil && !m.DisablePan.Get() {
		i.pointer(platform.CursorMove)
		return
	}
	if i.actionAt(hit, i.cursorX, i.cursorY) != nil {
		i.pointer(platform.CursorPointer)
		return
	}
	i.pointer(platform.CursorArrow)
}
