package tree

import "time"

// Drawer side names. Leading is the left panel in a left-to-right window and
// trailing the right one; reverse and RTL swap which physical edge each takes.
const (
	DrawerSideLeading  = "leading"
	DrawerSideTrailing = "trailing"
)

// DrawerWrapper wraps content with up to two drawer panels: `$leading` slides
// in from one side and `$trailing` from the other. Only one drawer is open at a
// time. A horizontal drag follows the pointer and a release snaps open or
// closed; while open the scrim dims and blocks the content underneath unless
// scrim is false.
type DrawerWrapper struct {
	Container
	// Shown is the `open` property: whether a drawer is open.
	Shown Prop[bool]
	// Reverse swaps the physical sides of the leading and trailing slots.
	Reverse Prop[bool]
	// Mode is the `mode` property: overlay (default) slides over the content,
	// push translates the content along with the drawer, and resize narrows the
	// content by the drawer's visible width.
	Mode Prop[string]
	// Scrim is the `scrim` property: whether the content is dimmed and blocked
	// while the drawer is open.
	Scrim Prop[bool]
	// SwipeDisabled is the `swipeDisabled` property: it blocks swipe gestures
	// that open or close a drawer; programmatic calls and the scrim still work.
	SwipeDisabled Prop[bool]
	// OpenChange fires with the new open state after a user gesture settles.
	OpenChange Event[bool]
	// OpenLeadingChange and OpenTrailingChange fire when the user's gesture
	// changes that side's state.
	OpenLeadingChange  Event[bool]
	OpenTrailingChange Event[bool]
	// Leading and Trailing are the panels built from the `$leading` and
	// `$trailing` slots, nil when the design wrote none.
	Leading  Node
	Trailing Node
	// Progress is the visible share of the active drawer, 0 closed to 1 open.
	// Paint, layout and hit-testing all read it.
	Progress     float64
	active       string
	pendingSide  string
	handoff      bool
	suppressOpen bool
	lastShown    bool
	leadingW     float64
	trailingW    float64
	measured     bool
	rtl          bool
	posed        bool
	dragging     bool
	animating    bool
	animFrom     float64
	animTarget   float64
	animElapsed  time.Duration
}

// Kind implements Node.
func (*DrawerWrapper) Kind() string { return "DrawerWrapper" }

func (d *DrawerWrapper) namedProps() []NamedProp {
	return append(d.Container.namedProps(),
		BoolProp(&d.NodeBase, "open", DirtyPaint, &d.Shown),
		BoolProp(&d.NodeBase, "reverse", DirtyLayout, &d.Reverse),
		EnumProp(&d.NodeBase, "mode", DirtyLayout, &d.Mode, DrawerModeValues),
		BoolProp(&d.NodeBase, "scrim", DirtyPaint, &d.Scrim),
		BoolProp(&d.NodeBase, "swipeDisabled", DirtyPaint, &d.SwipeDisabled))
}

// DrawerModeValues are the ways a drawer moves the content.
var DrawerModeValues = []string{"overlay", "push", "resize"}

// IsPush reports whether the drawer translates the content.
func (d *DrawerWrapper) IsPush() bool { return d != nil && d.Mode.Get() == "push" }

// IsResize reports whether the drawer narrows the content instead of covering it.
func (d *DrawerWrapper) IsResize() bool { return d != nil && d.Mode.Get() == "resize" }

// ScrimOn reports whether the scrim dims and blocks the content.
func (d *DrawerWrapper) ScrimOn() bool { return d != nil && d.Scrim.Get() }

// markProgress marks the frame dirty: a resize changes the content width, so
// its layout must run again, while the other modes only move paint boxes.
func (d *DrawerWrapper) markProgress() {
	if d.IsResize() {
		d.Base().MarkDirty(DirtyLayout)
	} else {
		d.Base().MarkDirty(DirtyPaint)
	}
}

// Panel returns the panel for a side, or nil.
func (d *DrawerWrapper) Panel(side string) Node {
	if d == nil {
		return nil
	}
	switch side {
	case DrawerSideLeading:
		return d.Leading
	case DrawerSideTrailing:
		return d.Trailing
	}
	return nil
}

// PanelBase returns a side's panel node base, or nil.
func (d *DrawerWrapper) PanelBase(side string) *NodeBase {
	if n := d.Panel(side); n != nil {
		return n.Base()
	}
	return nil
}

// HasPanel reports whether the design filled a side's slot.
func (d *DrawerWrapper) HasPanel(side string) bool { return d.Panel(side) != nil }

// SetPanelWidth records the width layout gave a side's panel. Layout calls it
// for both slots on every pass, so hidden or empty panels read as zero.
func (d *DrawerWrapper) SetPanelWidth(side string, w float64) {
	if d == nil {
		return
	}
	if w < 0 {
		w = 0
	}
	if side == DrawerSideLeading {
		d.leadingW = w
	} else if side == DrawerSideTrailing {
		d.trailingW = w
	}
}

// PanelWidth returns the width layout gave a side's panel.
func (d *DrawerWrapper) PanelWidth(side string) float64 {
	if d == nil {
		return 0
	}
	switch side {
	case DrawerSideLeading:
		return d.leadingW
	case DrawerSideTrailing:
		return d.trailingW
	}
	return 0
}

// MarkMeasured records that layout has filled both panel widths, so a zero
// width is a real empty panel rather than "not laid out yet".
func (d *DrawerWrapper) MarkMeasured() {
	if d != nil {
		d.measured = true
	}
}

// UsablePanel reports whether a side has a visible panel with room to show.
func (d *DrawerWrapper) UsablePanel(side string) bool {
	n := d.Panel(side)
	if n == nil || !n.Base().TakesSpace() {
		return false
	}
	if d.measured && d.PanelWidth(side) <= 0 {
		return false
	}
	return true
}

// SideOf names the slot a panel base belongs to, or "" for anything else.
func (d *DrawerWrapper) SideOf(k *NodeBase) string {
	if d == nil || k == nil {
		return ""
	}
	if d.Leading != nil && d.Leading.Base() == k {
		return DrawerSideLeading
	}
	if d.Trailing != nil && d.Trailing.Base() == k {
		return DrawerSideTrailing
	}
	return ""
}

// ActiveSide returns the side currently carrying the progress, or "" when no
// usable panel is active.
func (d *DrawerWrapper) ActiveSide() string {
	if d == nil || d.active == "" || !d.UsablePanel(d.active) {
		return ""
	}
	return d.active
}

func (d *DrawerWrapper) ensureActive() {
	if d == nil || d.UsablePanel(d.active) {
		return
	}
	if d.UsablePanel(DrawerSideLeading) {
		d.active = DrawerSideLeading
	} else if d.UsablePanel(DrawerSideTrailing) {
		d.active = DrawerSideTrailing
	} else {
		d.active = ""
	}
}

// PanelOnLeft reports whether a side's panel opens from the physical left edge.
// Leading is on the left in LTR and on the right in RTL; reverse flips both.
func (d *DrawerWrapper) PanelOnLeft(side string) bool {
	if d == nil {
		return side == DrawerSideLeading
	}
	leadingLeft := !d.rtl
	if d.Reverse.Get() {
		leadingLeft = !leadingLeft
	}
	if side == DrawerSideLeading {
		return leadingLeft
	}
	return !leadingLeft
}

// OnToggle subscribes to user-driven open changes on either side.
func (d *DrawerWrapper) OnToggle(fn func(bool)) (off func()) { return d.OpenChange.On(fn) }

// OnToggleLeading subscribes to user-driven leading-side open changes.
func (d *DrawerWrapper) OnToggleLeading(fn func(bool)) (off func()) {
	return d.OpenLeadingChange.On(fn)
}

// OnToggleTrailing subscribes to user-driven trailing-side open changes.
func (d *DrawerWrapper) OnToggleTrailing(fn func(bool)) (off func()) {
	return d.OpenTrailingChange.On(fn)
}

// IsOpen reports the target state, false when no usable panel exists.
func (d *DrawerWrapper) IsOpen() bool {
	if d == nil || !d.Shown.Get() {
		return false
	}
	return d.ActiveSide() != "" || d.pendingSide != ""
}

// Open opens the active drawer, or the leading slot when none is active.
func (d *DrawerWrapper) Open() { d.setOpen(true, false) }

// Close closes the open drawer with a slide.
func (d *DrawerWrapper) Close() { d.setOpen(false, false) }

// Toggle flips the open state and returns the new state.
func (d *DrawerWrapper) Toggle() bool {
	if d == nil {
		return false
	}
	on := !d.IsOpen()
	d.setOpen(on, false)
	return d.IsOpen()
}

// OpenLeading opens the leading slot, closing the other side first when needed.
func (d *DrawerWrapper) OpenLeading() { d.openSide(DrawerSideLeading, false) }

// OpenTrailing opens the trailing slot, closing the other side first when needed.
func (d *DrawerWrapper) OpenTrailing() { d.openSide(DrawerSideTrailing, false) }

// ToggleLeading opens or closes the leading slot and returns its new state.
func (d *DrawerWrapper) ToggleLeading() bool { return d.toggleSide(DrawerSideLeading) }

// ToggleTrailing opens or closes the trailing slot and returns its new state.
func (d *DrawerWrapper) ToggleTrailing() bool { return d.toggleSide(DrawerSideTrailing) }

func (d *DrawerWrapper) toggleSide(side string) bool {
	if d == nil || !d.UsablePanel(side) {
		return false
	}
	target := d.active
	if d.pendingSide != "" {
		target = d.pendingSide
	}
	if d.Shown.Get() && target == side {
		d.setOpen(false, false)
		return false
	}
	d.openSide(side, false)
	return d.IsOpen() && (d.pendingSide == side || d.active == side)
}

func (d *DrawerWrapper) emitOpenChange(side string, open bool) {
	d.OpenChange.Emit(open)
	switch side {
	case DrawerSideLeading:
		d.OpenLeadingChange.Emit(open)
	case DrawerSideTrailing:
		d.OpenTrailingChange.Emit(open)
	}
}

func (d *DrawerWrapper) openSide(side string, byUser bool) bool {
	if d == nil || !d.UsablePanel(side) {
		return false
	}
	d.suppressOpen = false
	prevShown := d.Shown.Get()
	if d.active == side && d.pendingSide == "" {
		if !prevShown {
			d.Shown.Set(true)
			if byUser {
				d.emitOpenChange(side, true)
			}
		}
		d.dragging = false
		d.animateTo(1)
		d.markProgress()
		return true
	}
	// Closed, no usable current side, or already switching away: open directly.
	if !d.UsablePanel(d.active) || (!d.Shown.Get() && d.Progress <= 0.001 && d.pendingSide == "") {
		d.active = side
		d.pendingSide = ""
		d.handoff = false
		d.Progress = 0
		d.animating = false
		if !prevShown {
			d.Shown.Set(true)
			if byUser {
				d.emitOpenChange(side, true)
			}
		}
		d.dragging = false
		d.animateTo(1)
		d.markProgress()
		return true
	}
	if d.Shown.Get() && d.pendingSide == side && d.handoff {
		return true
	}
	// Another drawer is open: close it first, then open the requested side.
	if !d.Shown.Get() {
		d.Shown.Set(true)
	}
	d.pendingSide = side
	d.handoff = true
	d.dragging = false
	d.posed = true
	if tr := d.Base().TreeRef(); tr != nil && tr.ReducedMotion() {
		d.active = side
		d.pendingSide = ""
		d.handoff = false
		d.Progress = 1
		d.animating = false
		d.markProgress()
		return true
	}
	if d.Progress <= 0.001 {
		d.active = side
		d.pendingSide = ""
		d.Progress = 0
		d.animating = false
		d.animateTo(1)
		d.markProgress()
		return true
	}
	d.animateTo(0)
	d.markProgress()
	return true
}

// Settle ends a user gesture: it writes the open state, starts the snap and
// emits the toggle events when the state actually changed.
func (d *DrawerWrapper) Settle(open bool) { d.setOpen(open, true) }

func (d *DrawerWrapper) setOpen(open, byUser bool) {
	if d == nil {
		return
	}
	if open {
		d.suppressOpen = false
		d.ensureActive()
		if !d.UsablePanel(d.active) {
			return
		}
	}
	prev := d.Shown.Get()
	prevSide := d.active
	if open != prev {
		d.Shown.Set(open)
		if byUser {
			side := prevSide
			if open {
				side = d.active
			}
			d.emitOpenChange(side, open)
		}
	}
	if open {
		d.pendingSide = ""
		d.handoff = false
		d.animateTo(1)
	} else {
		d.pendingSide = ""
		d.handoff = false
		d.animateTo(0)
	}
	d.markProgress()
}

func (d *DrawerWrapper) animateTo(target float64) {
	d.dragging = false
	d.posed = true
	if d.Progress == target {
		d.animating = false
		return
	}
	if tr := d.Base().TreeRef(); tr != nil && tr.ReducedMotion() {
		d.Progress = target
		d.animating = false
		return
	}
	d.animating = true
	d.animFrom = clamp01(d.Progress)
	d.animTarget = target
	d.animElapsed = 0
}

// BeginDrag freezes the animation while the pointer owns the progress. A side
// switches the active panel when the gesture starts from the other side.
func (d *DrawerWrapper) BeginDrag(side string) {
	if d == nil {
		return
	}
	d.pendingSide = ""
	d.handoff = false
	d.suppressOpen = false
	if side != "" && d.active != side {
		d.active = side
		d.Progress = 0
	}
	d.dragging = true
	d.animating = false
	d.posed = true
	d.markProgress()
}

// DragTo writes the share the pointer moved to.
func (d *DrawerWrapper) DragTo(p float64) {
	if d == nil {
		return
	}
	d.Progress = clamp01(p)
	d.markProgress()
}

// EndDrag settles a drag the user released.
func (d *DrawerWrapper) EndDrag(open bool) {
	if d == nil {
		return
	}
	d.dragging = false
	d.setOpen(open, true)
}

// CancelDrag drops a press that never became a drag and resumes the animation.
func (d *DrawerWrapper) CancelDrag() {
	if d == nil {
		return
	}
	d.dragging = false
	d.pendingSide = ""
	d.handoff = false
	if tr := d.Base().TreeRef(); tr != nil && tr.ReducedMotion() {
		target := 0.0
		if d.Shown.Get() && d.UsablePanel(d.active) {
			target = 1
		}
		d.Progress = target
	}
	d.markProgress()
}

func (d *DrawerWrapper) syncShown() {
	cur := d.Shown.Get()
	if cur != d.lastShown {
		d.lastShown = cur
		if cur {
			d.suppressOpen = false
		}
	}
}

// EffectiveProgress settles the first layout from the design's open state, so
// a page that loads open does not play an opening slide.
func (d *DrawerWrapper) EffectiveProgress() float64 {
	if d == nil {
		return 0
	}
	first := !d.posed
	if first {
		d.posed = true
		d.Progress = 0
	}
	d.syncShown()
	if d.active != "" && !d.UsablePanel(d.active) {
		// The active panel was hidden, emptied or removed: close safely rather
		// than picking another side behind the app's back.
		d.active = ""
		d.pendingSide = ""
		d.handoff = false
		d.Progress = 0
		d.animating = false
		d.dragging = false
		d.suppressOpen = true
	}
	if d.pendingSide != "" && !d.UsablePanel(d.pendingSide) {
		d.pendingSide = ""
		d.handoff = false
	}
	if d.active == "" && d.pendingSide == "" && d.Shown.Get() && !d.suppressOpen {
		d.ensureActive()
		if d.active != "" && first {
			d.Progress = 1
		}
	}
	if !d.UsablePanel(d.active) && d.pendingSide == "" {
		if d.Progress > 0.001 {
			d.Progress = 0
			d.animating = false
		}
	}
	return clamp01(d.Progress)
}

// SetRTL records the window direction.
func (d *DrawerWrapper) SetRTL(rtl bool) { d.rtl = rtl }

// RTL reports whether the window lays its content out right to left.
func (d *DrawerWrapper) RTL() bool { return d != nil && d.rtl }

// ScrimProgress is the share the scrim is drawn at. A side switch keeps it at
// full strength between the closing and opening slides.
func (d *DrawerWrapper) ScrimProgress() float64 {
	if d == nil {
		return 0
	}
	if d.handoff {
		return 1
	}
	return clamp01(d.Progress)
}

// BlocksContent reports whether the scrim should block presses to the content.
func (d *DrawerWrapper) BlocksContent() bool {
	if d == nil || !d.ScrimOn() {
		return false
	}
	if d.handoff {
		return true
	}
	return d.Progress > 0.001 && d.ActiveSide() != ""
}

// PanelOffset is the paint/hit offset of a side's panel relative to its open
// position in layout. An inactive panel sits fully outside its edge.
func (d *DrawerWrapper) PanelOffset(side string) float64 {
	if d == nil {
		return 0
	}
	pb := d.PanelBase(side)
	if pb == nil {
		return 0
	}
	w := pb.Bounds().W
	if w <= 0 {
		return 0
	}
	closed := w
	if side == d.active {
		closed = (1 - clamp01(d.Progress)) * w
	}
	if d.PanelOnLeft(side) {
		return -closed
	}
	return closed
}

// ContentOffset is the paint/hit shift of the content children in push mode.
// The content moves away from the active panel's edge by its visible width,
// without resizing.
func (d *DrawerWrapper) ContentOffset() float64 {
	if d == nil || !d.IsPush() {
		return 0
	}
	side := d.ActiveSide()
	if side == "" {
		return 0
	}
	pb := d.PanelBase(side)
	if pb == nil {
		return 0
	}
	w := pb.Bounds().W
	if w <= 0 {
		return 0
	}
	shift := clamp01(d.Progress) * w
	if d.PanelOnLeft(side) {
		return shift
	}
	return -shift
}

// DrawerSnapThreshold is the open share a release must pass to open.
const DrawerSnapThreshold = 0.5

// DrawerSlideDuration is how long the open or close slide takes.
const DrawerSlideDuration = 250 * time.Millisecond

// AdvanceDrawers steps every drawer whose progress differs from its target, and
// reports whether one is still moving.
func (t *Tree) AdvanceDrawers(dt float64) bool {
	if t == nil || len(t.drawers) == 0 {
		return false
	}
	running := false
	elapsed := time.Duration(dt * float64(time.Second))
	live := t.drawers[:0]
	for _, d := range t.drawers {
		if d.Base().Parent() == nil {
			continue
		}
		live = append(live, d)
		if d.dragging {
			continue
		}
		d.EffectiveProgress()
		target := 0.0
		if d.Shown.Get() && d.pendingSide == "" && d.UsablePanel(d.active) {
			target = 1
		}
		if t.ReducedMotion() {
			if d.pendingSide != "" && d.Shown.Get() {
				next := d.pendingSide
				d.pendingSide = ""
				d.handoff = false
				if d.UsablePanel(next) {
					d.active = next
					d.Progress = 1
				} else {
					d.Progress = 0
				}
				d.animating = false
				d.markProgress()
				running = true
				continue
			}
			if d.Progress != target {
				d.Progress = target
				d.animating = false
				d.handoff = false
				d.markProgress()
				running = true
			}
			continue
		}
		if !d.animating {
			if d.Progress == target {
				if target >= 1 && d.handoff {
					d.handoff = false
					d.markProgress()
				}
				continue
			}
			d.animating = true
			d.animTarget = target
			d.animFrom = d.Progress
			d.animElapsed = 0
		} else if target != d.animTarget {
			d.animTarget = target
			d.animFrom = d.Progress
			d.animElapsed = 0
		}
		running = true
		d.animElapsed += elapsed
		p := 0.0
		if DrawerSlideDuration > 0 {
			p = float64(d.animElapsed) / float64(DrawerSlideDuration)
		}
		if p > 1 {
			p = 1
		}
		// Opening leaves fast and closing finishes fast, so the drawer spends
		// less time half open (and the scrim covers less of the content).
		easing := "ease-out"
		if d.animTarget < d.animFrom {
			easing = "ease-in"
		}
		eased := timingCurve(easing, p)
		d.Progress = d.animFrom + (d.animTarget-d.animFrom)*eased
		d.markProgress()
		if p >= 1 {
			d.Progress = d.animTarget
			d.animating = false
			if d.pendingSide != "" && d.Shown.Get() && d.animTarget == 0 {
				next := d.pendingSide
				d.pendingSide = ""
				if d.UsablePanel(next) {
					d.active = next
					d.Progress = 0
				}
			} else if d.animTarget >= 1 {
				d.handoff = false
			}
			d.markProgress()
		}
	}
	t.drawers = live
	return running
}
