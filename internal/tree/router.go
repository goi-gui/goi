package tree

import (
	"net/url"
	"strings"
	"time"
)

// PageTransitions lists the animations a Router can play when its active Route
// changes: none, fade, slide, slideUp, zoom or fadeThrough.
var PageTransitions = []string{"none", "fade", "slide", "slideUp", "zoom", "fadeThrough"}

// RouteTransitions is PageTransitions plus inherit, for a Route that follows
// its Router.
var RouteTransitions = append([]string{"inherit"}, PageTransitions...)

// DefaultPageTransitionDuration is how long a page transition runs when the
// Router does not name a duration.
const DefaultPageTransitionDuration = 300 * time.Millisecond

// RouterSwipeThreshold is the share a released swipe must pass to navigate.
const RouterSwipeThreshold = 0.5

// RouterFlingMinSpeed is the release speed in logical pixels per second that
// overrides the share threshold.
const RouterFlingMinSpeed = 400.0

// Router shows the Route whose pattern matches its path. The path is a
// property, so a design can bind it to a store; Go moves it with Push, Replace
// and Back, which also keep a history for the phone's back button.
//
//	Router {
//		id:    pages
//		path:  "/"
//		Route { path: "/" Home {} }
//		Route { path: "/settings" Settings {} }
//	}
//
// A window has one Router. It needs no id: Go finds it with Window.Router, and
// a design's setup and inline handlers call it as `router.push("/users")`.
//
// When the active Route changes, the Router plays its transition: both pages
// are laid out in the same box, the old one leaves and the new one arrives.
// The direction follows the history, so Back mirrors a Push.
type Router struct {
	Container
	// Path is the current location, query included. Writing it shows the route
	// it matches; Push is the one that records history.
	Path Prop[string]
	// Transition names the page animation: none, fade (default), slide,
	// slideUp, zoom or fadeThrough.
	Transition Prop[string]
	// Duration is how long a page transition runs.
	Duration Prop[time.Duration]
	// SwipeDisabled is the `swipeDisabled` property: it blocks the swipe
	// gestures that preview Back and Forward; the back button still works.
	SwipeDisabled Prop[bool]
	// Changed fires after Push, Replace, Back, Forward or Reset with the new
	// path.
	Changed Event[string]

	history []string
	index   int
	params  map[string]string
	query   map[string]string
	// loc is the location params and query were parsed from, so Param and Query
	// can refresh them when Go wrote Path before the Router's frame sync.
	loc string
	// active is the Route the last sync showed; started keeps the first sync
	// from animating.
	active  *Route
	started bool
	// seenIndex and lastIndex give the direction of a move: a history index
	// that went down is a Back, and the page transition mirrors.
	seenIndex bool
	lastIndex int
	swipe     routerSwipe
}

// routerSwipe is a finger-driven page move or its snap after release.
// progress 0 shows from, 1 shows to.
type routerSwipe struct {
	active      bool
	dragging    bool
	animating   bool
	dir         int
	progress    float64
	animFrom    float64
	animTarget  float64
	animElapsed time.Duration
	animDur     time.Duration
	from, to    *Route
	toLoc       string
}

// Kind implements Node.
func (*Router) Kind() string { return "Router" }

func (r *Router) namedProps() []NamedProp {
	return append(r.Container.namedProps(),
		LayoutStringProp(&r.NodeBase, "path", &r.Path),
		EnumProp(&r.NodeBase, "pageTransition", DirtyPaint, &r.Transition, PageTransitions),
		DurationProp(&r.NodeBase, "duration", DirtyPaint, &r.Duration),
		BoolProp(&r.NodeBase, "swipeDisabled", DirtyPaint, &r.SwipeDisabled),
	)
}

// Route is one page of a Router. Its path is a pattern: a literal segment, a
// :name capture, or * for the rest of the location.
type Route struct {
	Container
	Path Prop[string]
	// Transition overrides the Router's animation for this page, or is inherit.
	Transition Prop[string]

	// pageEnter and pageExit are the effects the owning Router set for the move
	// that is running. hasPageFx marks a route the Router owns, so the design's
	// own in/out does not fight a page transition.
	pageEnter Effect
	pageExit  Effect
	hasPageFx bool
}

// Kind implements Node.
func (*Route) Kind() string { return "Route" }

func (r *Route) namedProps() []NamedProp {
	return append(r.Container.namedProps(),
		LayoutStringProp(&r.NodeBase, "path", &r.Path),
		EnumProp(&r.NodeBase, "pageTransition", DirtyPaint, &r.Transition, RouteTransitions),
	)
}

// setPageFx gives the Route the effects of the current page move. The Router
// owns a Route's in/out, so the design's own effect cells never play here.
func (r *Route) setPageFx(in, out Effect) {
	r.pageEnter, r.pageExit, r.hasPageFx = in, out, true
	r.Base().listEnterExit()
}

// Sync matches the current path against the routes and shows only the winner.
// It runs before the frame's enter/exit pass, on the UI goroutine, so a path
// change can start its page transition in the same frame.
func (r *Router) Sync() {
	if r == nil || !r.shown() {
		return
	}
	loc := cleanLocation(r.Path.Get())
	path, raw := splitLocation(loc)
	if path == "" {
		path = "/"
	}
	r.query = parseQuery(raw)
	match, params := r.matchPath(path)
	r.params = params
	r.loc = loc

	// The direction comes from the history, so Back mirrors a Push.
	dir := 1
	if r.seenIndex && r.index < r.lastIndex {
		dir = -1
	}
	r.seenIndex, r.lastIndex = true, r.index

	// The first sync only picks the page: the routes all start visible and
	// nothing should animate on the frame the window opens.
	if !r.started {
		r.started = true
		r.active = match
		r.instant()
		return
	}
	if match == r.active {
		return
	}
	old := r.active
	r.active = match
	if old == nil || match == nil {
		r.instant()
		return
	}
	kind := r.transitionFor(match)
	dur := r.Duration.Get()
	if kind == "" || kind == "none" || dur <= 0 || (r.TreeRef() != nil && r.TreeRef().ReducedMotion()) {
		r.instant()
		return
	}
	in, out := pageEffects(kind, dir, dur, r.Base().RTL())
	// The incoming page sits above on a forward move; on a Back the leaving
	// page stays on top so the page beneath is revealed as it moves away.
	if dir < 0 {
		old.Base().zIndex.Set(2)
		match.Base().zIndex.Set(1)
	} else {
		old.Base().zIndex.Set(1)
		match.Base().zIndex.Set(2)
	}
	old.setPageFx(in, out)
	match.setPageFx(in, out)
	old.Base().SetVisible(false)
	match.Base().SetVisible(true)
	for _, child := range r.Kids() {
		route, ok := child.Node().(*Route)
		if !ok || route == old || route == match {
			continue
		}
		if child.Visible() {
			child.SetVisible(false)
		}
		route.setPageFx(Effect{}, Effect{})
	}
}

// instant shows the active route without animating. It is the first sync and
// the path of a transition that is off, zero-length or has no other page.
func (r *Router) instant() {
	for _, child := range r.Kids() {
		route, ok := child.Node().(*Route)
		if !ok {
			continue
		}
		show := route == r.active
		if child.Visible() != show {
			child.SetVisible(show)
		}
		route.setPageFx(Effect{}, Effect{})
		if show {
			child.zIndex.Set(1)
		} else {
			child.zIndex.Set(0)
		}
	}
}

// matchPath returns the route whose pattern matches path and its captures.
func (r *Router) matchPath(path string) (*Route, map[string]string) {
	for _, child := range r.Kids() {
		route, ok := child.Node().(*Route)
		if !ok {
			continue
		}
		if p, ok := matchRoute(route.Path.Get(), path); ok {
			return route, p
		}
	}
	return nil, nil
}

// routerSwipeRoute resolves the page a swipe in dir (-1 Back, +1 Forward)
// would reveal, or reports false when the gesture has no preview.
func (r *Router) routerSwipeRoute(dir int) (*Route, string, bool) {
	if r == nil || !r.shown() || r.SwipeDisabled.Get() || r.swipe.active {
		return nil, "", false
	}
	if dir < 0 {
		if !r.CanBack() {
			return nil, "", false
		}
	} else if !r.CanForward() {
		return nil, "", false
	}
	loc := r.history[r.index+dir]
	path, _ := splitLocation(cleanLocation(loc))
	if path == "" {
		path = "/"
	}
	route, _ := r.matchPath(path)
	if route == nil || route == r.active {
		return nil, "", false
	}
	kind := r.transitionFor(route)
	if kind == "" || kind == "none" || r.Duration.Get() <= 0 {
		return nil, "", false
	}
	if tr := r.TreeRef(); tr != nil && tr.ReducedMotion() {
		return nil, "", false
	}
	if r.transitioning() {
		return nil, "", false
	}
	return route, loc, true
}

// transitioning reports whether a timed page move or scrub still owns pages.
func (r *Router) transitioning() bool {
	if r.swipe.active {
		return true
	}
	for _, child := range r.Kids() {
		route, ok := child.Node().(*Route)
		if !ok {
			continue
		}
		ee := &route.Base().ee
		if ee.active || ee.leaving || ee.pendingIn {
			return true
		}
		if route != r.active && route.Visible() {
			return true
		}
	}
	return false
}

// StartSwipe begins previewing the page a swipe in dir (-1 Back, +1 Forward)
// would reach. It reports false when the direction cannot navigate.
func (r *Router) StartSwipe(dir int) bool {
	route, loc, ok := r.routerSwipeRoute(dir)
	if !ok {
		return false
	}
	from := r.active
	r.swipe = routerSwipe{
		active: true, dragging: true, dir: dir,
		progress: 0, from: from, to: route, toLoc: loc,
	}
	// A Back slides the leaving page above the one revealed; a Forward puts
	// the incoming page on top, like Push.
	if dir < 0 {
		from.Base().SetZIndex(2)
		route.Base().SetZIndex(1)
	} else {
		from.Base().SetZIndex(1)
		route.Base().SetZIndex(2)
	}
	from.Base().SetVisible(true)
	route.Base().SetVisible(true)
	for _, child := range r.Kids() {
		other, ok := child.Node().(*Route)
		if !ok || other == from || other == route {
			continue
		}
		if child.Visible() {
			child.SetVisible(false)
		}
		other.Base().endScrub(false)
	}
	r.paintSwipe(0)
	r.Base().MarkDirty(DirtyLayout)
	return true
}

// DragSwipe sets the share the pointer moved to, 0 at the current page and 1
// at the target page.
func (r *Router) DragSwipe(p float64) {
	if r == nil || !r.swipe.active || !r.swipe.dragging {
		return
	}
	r.swipe.progress = clamp01(p)
	r.paintSwipe(r.swipe.progress)
	r.Base().MarkDirty(DirtyPaint)
}

// SwipeProgress returns the current share a swipe has moved, 0 to 1.
func (r *Router) SwipeProgress() float64 {
	if r == nil || !r.swipe.active {
		return 0
	}
	return clamp01(r.swipe.progress)
}

// SwipeDragging reports whether the pointer still owns the swipe.
func (r *Router) SwipeDragging() bool {
	return r != nil && r.swipe.active && r.swipe.dragging
}

// FinishSwipe releases a drag: commit navigates to the target page, otherwise
// the pages return to where they came from.
func (r *Router) FinishSwipe(commit bool) {
	if r == nil || !r.swipe.active || !r.swipe.dragging {
		return
	}
	r.swipe.dragging = false
	target := 0.0
	if commit {
		target = 1
	}
	if r.swipe.progress == target {
		if commit {
			r.finishSwipeCommit()
		} else {
			r.finishSwipeCancel()
		}
		return
	}
	dur := r.Duration.Get()
	if dur <= 0 || (r.TreeRef() != nil && r.TreeRef().ReducedMotion()) {
		if commit {
			r.finishSwipeCommit()
		} else {
			r.finishSwipeCancel()
		}
		return
	}
	remaining := target - r.swipe.progress
	if remaining < 0 {
		remaining = -remaining
	}
	r.swipe.animating = true
	r.swipe.animFrom = r.swipe.progress
	r.swipe.animTarget = target
	r.swipe.animDur = time.Duration(float64(dur) * remaining)
	r.swipe.animElapsed = 0
	if r.swipe.animDur <= 0 {
		if commit {
			r.finishSwipeCommit()
		} else {
			r.finishSwipeCancel()
		}
		return
	}
	r.Base().MarkDirty(DirtyPaint)
}

// paintSwipe writes the page effects for progress p onto both pages.
func (r *Router) paintSwipe(p float64) {
	s := &r.swipe
	if !s.active || s.from == nil || s.to == nil {
		return
	}
	kind := r.transitionFor(s.to)
	dur := r.Duration.Get()
	in, out := pageEffects(kind, s.dir, dur, r.Base().RTL())
	w, h := s.from.Base().Bounds().W, s.from.Base().Bounds().H
	if w <= 0 || h <= 0 {
		b := r.Base().Bounds()
		w, h = b.W, b.H
	}
	p = clamp01(p)
	fdx, fdy, fsc, fop := out.off(w, h)
	s.from.Base().scrubEffect(fdx*p, fdy*p, 1+(fsc-1)*p, 1+(fop-1)*p)
	tdx, tdy, tsc, top := in.off(w, h)
	q := 1 - p
	s.to.Base().scrubEffect(tdx*q, tdy*q, tsc+(1-tsc)*p, top+(1-top)*p)
}

// finishSwipeCancel returns both pages to the current one.
func (r *Router) finishSwipeCancel() {
	s := r.swipe
	if s.from != nil {
		s.from.Base().endScrub(true)
		s.from.Base().SetZIndex(1)
		s.from.Base().SetVisible(true)
	}
	if s.to != nil {
		s.to.Base().endScrub(false)
		s.to.Base().SetZIndex(0)
		s.to.Base().SetVisible(false)
	}
	r.swipe = routerSwipe{}
	r.Base().MarkDirty(DirtyLayout)
}

// finishSwipeCommit completes the navigation the swipe previewed.
func (r *Router) finishSwipeCommit() {
	s := r.swipe
	if s.from == nil || s.to == nil {
		r.swipe = routerSwipe{}
		return
	}
	r.index += s.dir
	r.active = s.to
	s.from.Base().endScrub(false)
	s.from.Base().SetZIndex(0)
	s.from.Base().SetVisible(false)
	s.to.Base().endScrub(true)
	s.to.Base().SetZIndex(1)
	s.to.Base().SetVisible(true)
	r.seenIndex, r.lastIndex = true, r.index
	r.swipe = routerSwipe{}
	r.Path.Set(s.toLoc)
	r.syncAll()
	r.Changed.Emit(s.toLoc)
	r.Base().MarkDirty(DirtyLayout)
}

// stopSwipeForNavigation ends any swipe before a programmatic move.
func (r *Router) stopSwipeForNavigation() {
	if r == nil || !r.swipe.active {
		return
	}
	if r.swipe.animating && r.swipe.animTarget >= 1 {
		r.finishSwipeCommit()
	} else {
		r.finishSwipeCancel()
	}
}

// AdvanceRouterSwipes steps every swipe snap and reports whether one still
// needs frames.
func (t *Tree) AdvanceRouterSwipes(dt float64) bool {
	if t == nil || len(t.routers) == 0 {
		return false
	}
	running := false
	elapsed := time.Duration(dt * float64(time.Second))
	live := t.routers[:0]
	for _, r := range t.routers {
		if r.Base().Parent() == nil {
			continue
		}
		live = append(live, r)
		s := &r.swipe
		if !s.active || !s.animating {
			continue
		}
		running = true
		s.animElapsed += elapsed
		p := 1.0
		if s.animDur > 0 {
			p = float64(s.animElapsed) / float64(s.animDur)
		}
		if p > 1 {
			p = 1
		}
		easing := "ease-out"
		if s.animTarget < s.animFrom {
			easing = "ease-in"
		}
		cur := s.animFrom + (s.animTarget-s.animFrom)*timingCurve(easing, p)
		s.progress = cur
		r.paintSwipe(cur)
		r.Base().MarkDirty(DirtyPaint)
		if p >= 1 {
			s.progress = s.animTarget
			s.animating = false
			if s.animTarget >= 1 {
				r.finishSwipeCommit()
			} else {
				r.finishSwipeCancel()
			}
		}
	}
	t.routers = live
	return running
}

// transitionFor resolves the animation: the Route's own choice, or the
// Router's when the Route says inherit.
func (r *Router) transitionFor(route *Route) string {
	if route != nil {
		if t := route.Transition.Get(); t != "" && t != "inherit" {
			return t
		}
	}
	return r.Transition.Get()
}

// shown reports whether the router and its ancestors are visible. A router in
// a hidden page keeps its state instead of matching again.
func (r *Router) shown() bool {
	for n := Node(r); n != nil; n = n.Base().Parent() {
		if !n.Base().Visible() {
			return false
		}
	}
	return true
}

// Push records a new location and shows its route.
func (r *Router) Push(loc string) {
	if r == nil {
		return
	}
	r.stopSwipeForNavigation()
	loc = cleanLocation(loc)
	if loc == r.Path.Get() {
		return
	}
	if len(r.history) == 0 {
		r.history = []string{r.Path.Get()}
		r.index = 0
	} else {
		r.history = r.history[:r.index+1]
	}
	r.history = append(r.history, loc)
	r.index = len(r.history) - 1
	r.Path.Set(loc)
	r.syncAll()
	r.Changed.Emit(loc)
}

// Replace swaps the current history entry instead of adding one.
func (r *Router) Replace(loc string) {
	if r == nil {
		return
	}
	r.stopSwipeForNavigation()
	loc = cleanLocation(loc)
	if len(r.history) == 0 {
		r.history = []string{r.Path.Get()}
		r.index = 0
	}
	r.history[r.index] = loc
	r.Path.Set(loc)
	r.syncAll()
	r.Changed.Emit(loc)
}

// Back steps to the previous location, keeping the current one ahead for
// Forward, and reports whether it moved.
func (r *Router) Back() bool {
	if r == nil || r.index <= 0 || r.index >= len(r.history) {
		return false
	}
	r.stopSwipeForNavigation()
	r.index--
	loc := r.history[r.index]
	r.Path.Set(loc)
	r.syncAll()
	r.Changed.Emit(loc)
	return true
}

// Forward returns to the location Back left, and reports whether it moved.
func (r *Router) Forward() bool {
	if r == nil || r.index+1 >= len(r.history) {
		return false
	}
	r.stopSwipeForNavigation()
	r.index++
	loc := r.history[r.index]
	r.Path.Set(loc)
	r.syncAll()
	r.Changed.Emit(loc)
	return true
}

// Reset starts a new history at loc.
func (r *Router) Reset(loc string) { r.ReplaceAll(loc) }

// ReplaceAll clears the whole navigation stack and starts it at loc.
func (r *Router) ReplaceAll(loc string) {
	if r == nil {
		return
	}
	r.stopSwipeForNavigation()
	loc = cleanLocation(loc)
	r.history = []string{loc}
	r.index = 0
	r.Path.Set(loc)
	r.syncAll()
	r.Changed.Emit(loc)
}

// CanBack reports whether Back has somewhere to go.
func (r *Router) CanBack() bool {
	return r != nil && r.index > 0 && r.index < len(r.history)
}

// CanForward reports whether Forward has somewhere to go.
func (r *Router) CanForward() bool {
	return r != nil && r.index+1 < len(r.history)
}

// refreshLocation reads params and query from Path when Go changed it before
// the Router's frame sync ran. Param and Query call it so a design expression
// and a Go reader see the new location at once.
func (r *Router) refreshLocation() {
	if r == nil {
		return
	}
	loc := cleanLocation(r.Path.Get())
	if loc == r.loc {
		return
	}
	path, raw := splitLocation(loc)
	if path == "" {
		path = "/"
	}
	r.query = parseQuery(raw)
	_, r.params = r.matchPath(path)
	r.loc = loc
}

// Param returns a :name captured by the active route, or "".
func (r *Router) Param(name string) string {
	if r == nil {
		return ""
	}
	r.refreshLocation()
	return r.params[name]
}

// Query returns a query parameter of the current location, or "".
func (r *Router) Query(name string) string {
	if r == nil {
		return ""
	}
	r.refreshLocation()
	return r.query[name]
}

// OpenURL routes a link the app received: an https URL contributes its path,
// and a custom scheme such as myapp://users/42 contributes its host and path.
// It reports whether the URL parsed.
func (r *Router) OpenURL(raw string) bool {
	if r == nil {
		return false
	}
	path, query, ok := parseRouteURL(raw)
	if !ok {
		u, err := url.Parse(raw)
		if err != nil {
			return false
		}
		path = u.Path
		if u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" && u.Host != "" {
			path = "/" + u.Host + path
		}
		query = u.RawQuery
	}
	loc := cleanLocation(path)
	if query != "" {
		loc += "?" + query
	}
	r.Push(loc)
	return true
}

// parseRouteURL is the allocation-free path for plain http(s) and custom-scheme
// links: no percent escapes, userinfo, spaces or control characters. Anything
// else reports false so OpenURL falls back to net/url for full RFC behaviour.
func parseRouteURL(raw string) (path, query string, ok bool) {
	if raw == "" || strings.IndexByte(raw, '%') >= 0 || strings.IndexByte(raw, '@') >= 0 {
		return "", "", false
	}
	schemeEnd := strings.Index(raw, "://")
	if schemeEnd <= 0 {
		return "", "", false
	}
	scheme := raw[:schemeEnd]
	for i := 0; i < len(scheme); i++ {
		c := scheme[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.')) {
			return "", "", false
		}
	}
	rest := raw[schemeEnd+3:]
	for i := 0; i < len(rest); i++ {
		if rest[i] < 0x21 || rest[i] > 0x7e {
			return "", "", false
		}
	}
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		query = rest[i+1:]
		rest = rest[:i]
	}
	host := rest
	pathStart := len(rest)
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		host, pathStart = rest[:i], i
	}
	if host == "" && strings.EqualFold(scheme, "http") || host == "" && strings.EqualFold(scheme, "https") {
		return "", "", false
	}
	path = rest[pathStart:]
	if !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") && host != "" {
		path = "/" + host + path
	}
	return path, query, true
}

// syncAll syncs the window's Router, so its new params are ready before the
// Changed handlers run.
func (r *Router) syncAll() {
	if t := r.TreeRef(); t != nil {
		t.SyncRouters()
		return
	}
	r.Sync()
}

// pageEffects turns a transition name and a direction into the effects the
// incoming and outgoing pages play. A zero kind means the page does not move.
func pageEffects(kind string, dir int, dur time.Duration, rtl bool) (in, out Effect) {
	if dir == 0 {
		dir = 1
	}
	full := Effect{Duration: dur, Opacity: 1, Start: 1}
	switch kind {
	case "fade":
		in, out = full, full
		in.Kind, out.Kind = "fade", "fade"
		in.Opacity, in.HasOpacity = 0, true
		out.Opacity, out.HasOpacity = 0, true
	case "slide":
		in, out = full, full
		in.Kind, out.Kind = "slide", "slide"
		in.Axis, out.Axis = "x", "x"
		sgn := float64(dir)
		if rtl {
			sgn = -sgn
		}
		in.Sign, out.Sign = sgn, -sgn
	case "slideUp":
		if dir >= 0 {
			in = full
			in.Kind, in.Axis, in.Sign = "slide", "y", 1
			// The page underneath stays put while the new one rises over it,
			// so it is held at the identity until the move ends.
			out = Effect{Kind: "scale", Duration: dur, Start: 1, Opacity: 1}
		} else {
			out = full
			out.Kind, out.Axis, out.Sign = "slide", "y", 1
		}
	case "zoom":
		in, out = full, full
		in.Kind, out.Kind = "scale", "scale"
		in.Start, out.Start = 0.92, 1.04
		in.Opacity, in.HasOpacity = 0, true
		out.Opacity, out.HasOpacity = 0, true
	case "fadeThrough":
		in, out = full, full
		in.Kind, out.Kind = "scale", "scale"
		in.Start, out.Start = 0.92, 0.92
		in.Opacity, in.HasOpacity = 0, true
		out.Opacity, out.HasOpacity = 0, true
		// The old page is gone before the new one arrives.
		out.Duration = dur * 35 / 100
		in.Delay = out.Duration
		in.Duration = dur - in.Delay
	default:
		return Effect{}, Effect{}
	}
	return in, out
}

// splitLocation separates a location from its query.
func splitLocation(loc string) (path, query string) {
	if i := strings.IndexByte(loc, '?'); i >= 0 {
		return loc[:i], loc[i+1:]
	}
	return loc, ""
}

// cleanLocation normalizes an empty or relative location into a leading-slash
// path, keeping its query.
func cleanLocation(loc string) string {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return "/"
	}
	path, query := splitLocation(loc)
	if path == "" {
		path = "/"
	}
	if path[0] != '/' {
		path = "/" + path
	}
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	if query != "" {
		return path + "?" + query
	}
	return path
}

// parseQuery turns a raw query into the map Query reads.
func parseQuery(raw string) map[string]string {
	if raw == "" {
		return nil
	}
	// The common query has no escapes or semicolons; splitting it directly
	// avoids net/url's map and slice allocations, while anything unusual still
	// takes the standard parser so escaping and duplicates match it exactly.
	if !strings.ContainsAny(raw, "%+;") {
		var out map[string]string
		for rest := raw; rest != ""; {
			pair := rest
			if i := strings.IndexByte(rest, '&'); i >= 0 {
				pair, rest = rest[:i], rest[i+1:]
			} else {
				rest = ""
			}
			if pair == "" {
				continue
			}
			k, v, _ := strings.Cut(pair, "=")
			if v != "" {
				if out == nil {
					out = make(map[string]string, 4)
				}
				if _, exists := out[k]; !exists {
					out[k] = v
				}
			}
		}
		return out
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	return out
}

// matchRoute matches a route pattern against a path and returns the :name
// captures when the whole path fits. A trailing * takes the remaining
// segments.
func matchRoute(pattern, path string) (map[string]string, bool) {
	pattern = strings.Trim(pattern, "/")
	path = strings.Trim(path, "/")
	if pattern == "" {
		return nil, path == ""
	}
	var params map[string]string
	pi, xi := 0, 0
	for {
		seg := pattern[pi:]
		lastPattern := true
		if j := strings.IndexByte(seg, '/'); j >= 0 {
			seg, pi, lastPattern = seg[:j], pi+j+1, false
		}
		if seg == "*" {
			return params, true
		}
		if path == "" || xi > len(path) {
			return nil, false
		}
		xseg := path[xi:]
		lastPath := true
		if j := strings.IndexByte(xseg, '/'); j >= 0 {
			xseg, xi, lastPath = xseg[:j], xi+j+1, false
		} else {
			xi = len(path) + 1
		}
		if len(seg) > 1 && seg[0] == ':' {
			if params == nil {
				params = make(map[string]string, 2)
			}
			params[seg[1:]] = xseg
		} else if seg != xseg {
			return nil, false
		}
		if lastPattern {
			return params, lastPath
		}
	}
}
