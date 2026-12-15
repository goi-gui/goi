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
	// Changed fires after Push, Replace, Back, Forward or Reset with the new
	// path.
	Changed Event[string]

	history []string
	index   int
	params  map[string]string
	query   map[string]string
	// active is the Route the last sync showed; started keeps the first sync
	// from animating.
	active  *Route
	started bool
	// seenIndex and lastIndex give the direction of a move: a history index
	// that went down is a Back, and the page transition mirrors.
	seenIndex bool
	lastIndex int
}

// Kind implements Node.
func (*Router) Kind() string { return "Router" }

func (r *Router) namedProps() []NamedProp {
	return append(r.Container.namedProps(),
		LayoutStringProp(&r.NodeBase, "path", &r.Path),
		EnumProp(&r.NodeBase, "pageTransition", DirtyPaint, &r.Transition, PageTransitions),
		DurationProp(&r.NodeBase, "duration", DirtyPaint, &r.Duration),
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
	var match *Route
	var params map[string]string
	for _, child := range r.Kids() {
		route, ok := child.Node().(*Route)
		if !ok {
			continue
		}
		p, ok := matchRoute(route.Path.Get(), path)
		if !ok {
			continue
		}
		match, params = route, p
		break
	}
	r.params = params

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
	in, out := pageEffects(kind, dir, dur)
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

// Back returns to the previous location and reports whether it moved.
func (r *Router) Back() bool {
	if r == nil || r.index <= 0 || r.index >= len(r.history) {
		return false
	}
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
	r.index++
	loc := r.history[r.index]
	r.Path.Set(loc)
	r.syncAll()
	r.Changed.Emit(loc)
	return true
}

// Reset starts a new history at loc.
func (r *Router) Reset(loc string) {
	if r == nil {
		return
	}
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

// Param returns a :name captured by the active route, or "".
func (r *Router) Param(name string) string {
	if r == nil {
		return ""
	}
	return r.params[name]
}

// Query returns a query parameter of the current location, or "".
func (r *Router) Query(name string) string {
	if r == nil {
		return ""
	}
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
func pageEffects(kind string, dir int, dur time.Duration) (in, out Effect) {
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
		in.Sign, out.Sign = float64(dir), float64(-dir)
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
