package tree

import (
	"math"
	"time"
)

// defaultHeroDuration is how long a shared element flies when the design does
// not name a duration.
const defaultHeroDuration = 300 * time.Millisecond

// Hero is a shared-element wrapper. Two Heroes with the same tag on the two
// sides of a page switch share one flight: the destination content starts at the
// old box and eases into its own. The wrapper hugs its children; it draws
// nothing of its own.
type Hero struct {
	Container
	Tag      Prop[string]
	Duration Prop[time.Duration]
}

// Kind implements Node.
func (*Hero) Kind() string { return "Hero" }

func (h *Hero) namedProps() []NamedProp {
	return append(h.Container.namedProps(),
		StringProp(&h.NodeBase, "tag", &h.Tag),
		DurationProp(&h.NodeBase, "duration", DirtyPaint, &h.Duration),
	)
}

// heroSnapshot is one visible Hero in a painted frame. The next frame compares
// the tag's node to know that a page switched under it.
type heroSnapshot struct {
	node *NodeBase
	rect Rect
}

// HeroFlight is one shared element in flight. From and To are the two Hero
// nodes; FromRect is where the old one was drawn, ToRect where the new one is
// laid out.
type HeroFlight struct {
	Tag      string
	From     *NodeBase
	To       *NodeBase
	FromRect Rect
	ToRect   Rect
	Start    time.Duration
	Duration time.Duration
}

// HeroMode tells paint what to do with a Hero this frame.
type HeroMode uint8

// Hero modes.
const (
	// HeroNormal paints the Hero in place.
	HeroNormal HeroMode = iota
	// HeroFly removes the Hero from its page and adds the flight copy.
	HeroFly
	// HeroHide removes the Hero because it is the flight's source.
	HeroHide
)

// BeginHeroFrame starts collecting the visible Heroes for one painted frame.
func (t *Tree) BeginHeroFrame() {
	if t == nil {
		return
	}
	// The map is reused across frames: clearing it is cheaper than allocating
	// one on every paint, and most frames carry no Hero at all.
	if t.heroNow == nil {
		t.heroNow = map[string]heroSnapshot{}
	} else {
		clear(t.heroNow)
	}
}

// EndHeroFrame remembers this frame's Heroes and drops flights whose
// destination did not paint (for example, the page was switched back).
func (t *Tree) EndHeroFrame() {
	if t == nil {
		return
	}
	for tag, f := range t.heroFlights {
		if snap, ok := t.heroNow[tag]; !ok || snap.node != f.To {
			delete(t.heroFlights, tag)
		}
	}
	// Keep both maps, so the next frame reuses the one this frame did not.
	t.heroPrev, t.heroNow = t.heroNow, t.heroPrev
}

// HeroAt places one visible Hero in the frame. It starts a flight when the tag
// moved to a different node since the last frame, and returns the mode paint
// should use and the flight's current box.
func (t *Tree) HeroAt(h *Hero, n *NodeBase, r Rect, clock time.Duration) (*HeroFlight, HeroMode, Rect) {
	if t == nil || h == nil || n == nil {
		return nil, HeroNormal, Rect{}
	}
	tag := h.Tag.Get()
	if tag == "" {
		return nil, HeroNormal, Rect{}
	}
	// A Router swipe is driven by the finger, not the clock: pair the same
	// tag across the two pages and let the swipe progress move the flight.
	if rt, route, asFrom, _ := swipeHeroRole(n); rt != nil {
		var src, dst *Route
		if asFrom {
			src, dst = route, rt.swipe.to
		} else {
			src, dst = rt.swipe.from, route
		}
		other := findHeroByTag(dst, tag)
		if other == nil {
			if t.heroNow != nil {
				t.heroNow[tag] = heroSnapshot{n, r}
			}
			return nil, HeroNormal, Rect{}
		}
		if asFrom {
			return nil, HeroHide, Rect{}
		}
		fromNode := findHeroByTag(src, tag)
		if fromNode == nil {
			return nil, HeroNormal, Rect{}
		}
		if t.heroFlights != nil {
			delete(t.heroFlights, tag)
		}
		f := &HeroFlight{
			Tag: tag, From: fromNode, To: n,
			FromRect: absoluteLayoutRect(fromNode), ToRect: absoluteLayoutRect(n),
		}
		cur := heroRect(f, rt.swipe.progress)
		return f, HeroFly, cur
	}
	if t.heroNow == nil {
		return nil, HeroNormal, Rect{}
	}
	if t.heroFlights == nil {
		t.heroFlights = map[string]*HeroFlight{}
	}
	if f := t.heroFlights[tag]; f != nil {
		switch {
		case f.To == n:
			if p := heroProgress(f, clock); p >= 1 {
				delete(t.heroFlights, tag)
				break
			} else {
				t.heroNow[tag] = heroSnapshot{n, r}
				return f, HeroFly, heroRect(f, p)
			}
		case f.From == n:
			return f, HeroHide, Rect{}
		default:
			// A third Hero took the tag; the old flight cannot land.
			delete(t.heroFlights, tag)
		}
	}
	if prev, ok := t.heroPrev[tag]; ok && prev.node != n {
		d := h.Duration.Get()
		if d <= 0 {
			d = defaultHeroDuration
		}
		f := &HeroFlight{Tag: tag, From: prev.node, To: n, FromRect: prev.rect, ToRect: r, Start: clock, Duration: d}
		t.heroFlights[tag] = f
		t.heroNow[tag] = heroSnapshot{n, r}
		return f, HeroFly, prev.rect
	}
	t.heroNow[tag] = heroSnapshot{n, r}
	return nil, HeroNormal, Rect{}
}

// swipeHeroRole reports the Router whose swipe currently owns the page holding
// n, and whether n is in the leaving (from) or arriving (to) page.
func swipeHeroRole(n *NodeBase) (rt *Router, route *Route, asFrom, asTo bool) {
	var cur *Route
	for a := n; a != nil; a = a.parent {
		if r, ok := a.Node().(*Route); ok {
			cur = r
			continue
		}
		if r, ok := a.Node().(*Router); ok {
			if cur != nil && r.swipe.active {
				if cur == r.swipe.from {
					return r, cur, true, false
				}
				if cur == r.swipe.to {
					return r, cur, false, true
				}
			}
			cur = nil
		}
	}
	return nil, nil, false, false
}

// findHeroByTag returns the first Hero under route whose tag matches.
func findHeroByTag(route *Route, tag string) *NodeBase {
	if route == nil {
		return nil
	}
	var found *NodeBase
	var walk func(k *NodeBase)
	walk = func(k *NodeBase) {
		if found != nil || k == nil {
			return
		}
		if h, ok := k.Node().(*Hero); ok && h.Tag.Get() == tag {
			found = k
			return
		}
		for _, c := range k.Kids() {
			walk(c)
		}
	}
	walk(route.Base())
	return found
}

// absoluteLayoutRect sums the layout boxes from n up to the root.
func absoluteLayoutRect(n *NodeBase) Rect {
	r := n.Bounds()
	for p := n.parent; p != nil; p = p.parent {
		pb := p.Bounds()
		r.X += pb.X
		r.Y += pb.Y
	}
	return r
}

// heroProgress is the eased fraction of a flight at clock.
func heroProgress(f *HeroFlight, clock time.Duration) float64 {
	if f.Duration <= 0 {
		return 1
	}
	p := float64(clock-f.Start) / float64(f.Duration)
	if p <= 0 {
		return 0
	}
	if p >= 1 {
		return 1
	}
	// Material's fast-out-slow-in curve: the flight leaves gently, covers most
	// of the distance in the middle, and settles instead of stopping abruptly.
	return cubicBezier(0.4, 0, 0.2, 1, p)
}

// heroRect moves the centre along a slight arc and the size linearly. Flutter's
// Material rect tween does the same: an element that changes both axes sweeps
// around the page instead of cutting a straight diagonal. Aligned flights stay
// straight, where an arc would only look like a wobble.
func heroRect(f *HeroFlight, p float64) Rect {
	w := f.FromRect.W + (f.ToRect.W-f.FromRect.W)*p
	h := f.FromRect.H + (f.ToRect.H-f.FromRect.H)*p
	fx, fy := f.FromRect.X+f.FromRect.W/2, f.FromRect.Y+f.FromRect.H/2
	tx, ty := f.ToRect.X+f.ToRect.W/2, f.ToRect.Y+f.ToRect.H/2
	cx, cy := (fx+tx)/2, (fy+ty)/2
	if dx, dy := tx-fx, ty-fy; math.Abs(dx) > 1 && math.Abs(dy) > 1 {
		d := math.Hypot(dx, dy)
		// A shallow bend, so the path reads as an arc and not a loop.
		bend := d * 0.12
		cx -= dy / d * bend
		cy += dx / d * bend
	}
	x := (1-p)*(1-p)*fx + 2*(1-p)*p*cx + p*p*tx
	y := (1-p)*(1-p)*fy + 2*(1-p)*p*cy + p*p*ty
	return Rect{X: x - w/2, Y: y - h/2, W: w, H: h}
}
