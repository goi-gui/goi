package tree

import "math"

// Dismissible wraps one child that can be swiped away. The child follows the
// finger along the allowed axis; a release past DismissThreshold slides it off,
// hides the wrapper and emits Dismiss with the direction. A shorter swipe eases
// back. The background behind the sliding child is painted by the framework.
type Dismissible struct {
	Container
	// Direction is horizontal (both ways), vertical (both ways), or one of
	// left, right, up and down.
	Direction Prop[string]
	Disabled  Prop[bool]
	// OffsetX and OffsetY are the child's current paint offset.
	OffsetX, OffsetY float64
	// Dismiss fires with the direction the child left in.
	Dismiss Event[string]
}

// Kind implements Node.
func (*Dismissible) Kind() string { return "Dismissible" }

func (d *Dismissible) namedProps() []NamedProp {
	return append(d.Container.namedProps(),
		EnumProp(&d.NodeBase, "direction", DirtyLayout, &d.Direction, DismissDirectionValues),
		BoolProp(&d.NodeBase, "disabled", DirtyPaint, &d.Disabled),
	)
}

// OnDismiss subscribes to a completed dismissal.
func (d *Dismissible) OnDismiss(fn func(direction string)) (off func()) {
	return d.Dismiss.On(fn)
}

// Reset restores a dismissed wrapper so a later rebuild or retry can show it
// again at rest.
func (d *Dismissible) Reset() {
	if d == nil {
		return
	}
	d.OffsetX, d.OffsetY = 0, 0
	d.Base().SetVisible(true)
	d.Base().MarkDirty(DirtyLayout)
}

// DismissDirectionValues are the axes and sides a Dismissible accepts.
var DismissDirectionValues = []string{"horizontal", "vertical", "left", "right", "up", "down"}

// DismissThreshold is the fraction of the wrapper a swipe must travel before it
// dismisses; a shorter release eases back.
const DismissThreshold = 0.4

// DismissDur is how long the slide off or back takes.
const DismissDur = 0.18

// Allows reports whether a drag along horizontal (otherwise vertical) may move
// the child. A zero sign is the press before the direction is known.
func (d *Dismissible) Allows(horizontal bool, sign float64) bool {
	if d == nil {
		return false
	}
	switch d.Direction.Get() {
	case "left":
		return horizontal && sign <= 0
	case "right":
		return horizontal && sign >= 0
	case "up":
		return !horizontal && sign <= 0
	case "down":
		return !horizontal && sign >= 0
	case "vertical":
		return !horizontal
	case "horizontal", "":
		return horizontal
	}
	return false
}

// ClampOffset keeps a drag on the side the direction allows. Horizontal and
// vertical allow both signs; a side allows only that side.
func (d *Dismissible) ClampOffset(horizontal bool, v float64) float64 {
	if d == nil || !d.Allows(horizontal, math.Copysign(1, v)) {
		if v == 0 {
			return 0
		}
		return 0
	}
	switch d.Direction.Get() {
	case "left":
		if v > 0 {
			return 0
		}
	case "right":
		if v < 0 {
			return 0
		}
	case "up":
		if v > 0 {
			return 0
		}
	case "down":
		if v < 0 {
			return 0
		}
	}
	return v
}

// DismissName names the side a child left in.
func DismissName(horizontal bool, offset float64) string {
	if horizontal {
		if offset < 0 {
			return "left"
		}
		return "right"
	}
	if offset < 0 {
		return "up"
	}
	return "down"
}

// RefreshThreshold is how far a pull must travel before the refresh fires, and
// RefreshMaxPull is where the spinner stops following the finger.
const (
	RefreshThreshold = 64.0
	RefreshMaxPull   = 96.0
)

// RefreshIndicator wraps a scrollable child and turns a pull at its top edge
// into a refresh. While Refreshing is true it draws a spinner; the app clears
// that property when the work is done. Pull is the live drag distance written
// by the input layer.
type RefreshIndicator struct {
	Container
	Refreshing Prop[bool]
	Disabled   Prop[bool]
	Pull       float64
	Refresh    Event[struct{}]
}

// Kind implements Node.
func (*RefreshIndicator) Kind() string { return "RefreshIndicator" }

func (r *RefreshIndicator) namedProps() []NamedProp {
	return append(r.Container.namedProps(),
		BoolProp(&r.NodeBase, "refreshing", DirtyPaint, &r.Refreshing),
		BoolProp(&r.NodeBase, "disabled", DirtyPaint, &r.Disabled),
	)
}

// OnRefresh subscribes to a completed pull; the handler runs when the release
// passes RefreshThreshold.
func (r *RefreshIndicator) OnRefresh(fn func()) (off func()) {
	return r.Refresh.On(func(struct{}) { fn() })
}

// RefreshSpinnerRadius is the spinner's radius in logical pixels.
const RefreshSpinnerRadius = 18.0

// RefreshSpinSpeed is the spinner's angular speed, radians per second.
const RefreshSpinSpeed = 4 * math.Pi
