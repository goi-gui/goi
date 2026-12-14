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
// When the active Route changes, the Router plays its transition: both pages
// are laid out in the same box, the old one leaves and the new one arrives.
// The direction follows the history, so Back mirrors a Push.
//
// A Router inside the active Route of another Router matches the rest of the
// location: the outer route's `*` capture goes to the inner one. A push on the
// inner router composes with the outer prefix and lands on the root's history.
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
	// path. A nested router does not fire it; the root's event is the app's
	// navigation event.
	Changed Event[string]

	history []string
	index   int
	params  map[string]string
	query   map[string]string
	// rest is the * capture of the active match, and active the Route it
	// showed. Both are what a nested Router reads.
	rest   string
	active *Route
	// base is the absolute prefix this router's own locations append to; it is
	// empty for the outermost router. matchPrefix is the absolute prefix its
	// nested routers append to, i.e. the match without its * capture.
	base        string
	matchPrefix string
	nested      bool
	started     bool
	// seenIndex and lastIndex give the direction of a move: a root history
	// index that went down is a Back, and the page transition mirrors.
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
	loc, query, base, ok := r.location()
	if !ok {
		return
	}
	r.query, r.base = query, base
	path, _ := splitLocation(loc)
	if path == "" {
		path = "/"
	}
	var match *Route
	var params map[string]string
	rest := ""
	for _, child := range r.Kids() {
		route, ok := child.Node().(*Route)
		if !ok {
			continue
		}
		p, rr, ok := matchRoute(route.Path.Get(), path)
		if !ok {
			continue
		}
		match, params, rest = route, p, rr
		break
	}
	r.params, r.rest = params, rest
	abs := path
	if r.nested {
		abs = joinPath(r.base, path)
	}
	r.matchPrefix = trimRest(abs, rest)

	// The direction comes from the root's history, so an inner router mirrors a
	// Back even though the history itself is only on the root.
	dir := 1
	root := r.root()
	if r.seenIndex && root.index < r.lastIndex {
		dir = -1
	}
	r.seenIndex, r.lastIndex = true, root.index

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

// shown reports whether the router and its ancestors are visible. A leaving
// page keeps its last route instead of matching again.
func (r *Router) shown() bool {
	for n := Node(r); n != nil; n = n.Base().Parent() {
		if !n.Base().Visible() {
			return false
		}
	}
	return true
}

// location returns the location this router matches. A router inside the
// active Route of another router inherits the remainder of the outer match;
// one that was inherited and is now in a leaving page keeps its state.
func (r *Router) location() (loc string, query map[string]string, base string, ok bool) {
	parent := r.parentRouter()
	if parent == nil {
		loc = cleanLocation(r.Path.Get())
		_, raw := splitLocation(loc)
		return loc, parseQuery(raw), "", true
	}
	if parent.active != nil && isAncestor(parent.active, r) {
		r.nested = true
		loc = "/" + strings.Trim(parent.rest, "/")
		if loc == "" {
			loc = "/"
		}
		return loc, parent.query, parent.matchPrefix, true
	}
	if r.nested {
		// The outer page is leaving. The inner router keeps what it showed.
		return "", nil, "", false
	}
	loc = cleanLocation(r.Path.Get())
	_, raw := splitLocation(loc)
	return loc, parseQuery(raw), "", true
}

// Push records a new location and shows its route.
func (r *Router) Push(loc string) {
	if r == nil {
		return
	}
	root, full := r.target(loc)
	if root != r {
		root.Push(full)
		return
	}
	loc = full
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
	root, full := r.target(loc)
	if root != r {
		root.Replace(full)
		return
	}
	loc = full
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
	if r == nil {
		return false
	}
	if root := r.root(); root != r {
		return root.Back()
	}
	if r.index <= 0 || r.index >= len(r.history) {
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
	if r == nil {
		return false
	}
	if root := r.root(); root != r {
		return root.Forward()
	}
	if r.index+1 >= len(r.history) {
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
	root, full := r.target(loc)
	if root != r {
		root.Reset(full)
		return
	}
	loc = full
	r.history = []string{loc}
	r.index = 0
	r.Path.Set(loc)
	r.syncAll()
	r.Changed.Emit(loc)
}

// CanBack reports whether Back has somewhere to go.
func (r *Router) CanBack() bool {
	if r == nil {
		return false
	}
	if root := r.root(); root != r {
		return root.CanBack()
	}
	return r.index > 0 && r.index < len(r.history)
}

// CanForward reports whether Forward has somewhere to go.
func (r *Router) CanForward() bool {
	if r == nil {
		return false
	}
	if root := r.root(); root != r {
		return root.CanForward()
	}
	return r.index+1 < len(r.history)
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
	if root := r.root(); root != r {
		return root.OpenURL(raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	path := u.Path
	if u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" && u.Host != "" {
		path = "/" + u.Host + path
	}
	loc := cleanLocation(path)
	if u.RawQuery != "" {
		loc += "?" + u.RawQuery
	}
	r.Push(loc)
	return true
}

// target composes a location with this router's outer prefix and returns the
// router that owns the history. The outermost router takes the location as it
// is; a nested one appends to its parent's matched prefix.
func (r *Router) target(loc string) (*Router, string) {
	root := r.root()
	if root == r {
		return root, cleanLocation(loc)
	}
	base := r.base
	if base == "" {
		if parent := r.parentRouter(); parent != nil {
			// A source that navigates before the frame's router pass still
			// composes with the outer match, not the raw inner path.
			parent.Sync()
			base = parent.matchPrefix
		}
	}
	path, query := splitLocation(cleanLocation(loc))
	full := joinPath(base, path)
	if query != "" {
		full += "?" + query
	}
	return root, full
}

// syncAll syncs every visible router, so a nested router has its new params
// before the Changed handlers run.
func (r *Router) syncAll() {
	if t := r.TreeRef(); t != nil {
		t.SyncRouters()
		return
	}
	r.Sync()
}

// parentRouter is the nearest router above this one, if any.
func (r *Router) parentRouter() *Router {
	for n := r.Base().Parent(); n != nil; n = n.Base().Parent() {
		if parent, ok := n.(*Router); ok {
			return parent
		}
	}
	return nil
}

// root is the outermost router: the one that owns the history.
func (r *Router) root() *Router {
	root := r
	for {
		parent := root.parentRouter()
		if parent == nil {
			return root
		}
		root = parent
	}
}

// isAncestor reports whether route is above r in the tree.
func isAncestor(route *Route, r *Router) bool {
	for n := Node(r); n != nil; n = n.Base().Parent() {
		if n.Base() == route.Base() {
			return true
		}
	}
	return false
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
			// so it is held at the identity until the move ends. A scale to the
			// same size keeps it painted without a visible change.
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

// joinPath appends a nested location to its outer prefix. A root location
// leaves the prefix alone, so a section index is /settings rather than
// /settings/.
func joinPath(base, path string) string {
	if base == "" {
		return path
	}
	if path == "" || path == "/" {
		return base
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}

// trimRest removes the * capture from an absolute path, leaving the prefix its
// nested routers append to.
func trimRest(path, rest string) string {
	if rest == "" {
		return path
	}
	suffix := "/" + strings.Trim(rest, "/")
	if strings.HasSuffix(path, suffix) {
		return strings.TrimSuffix(path, suffix)
	}
	return path
}

// parseQuery turns a raw query into the map Param's sibling reads.
func parseQuery(raw string) map[string]string {
	if raw == "" {
		return nil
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

// matchRoute matches a route pattern against a path. It returns the :name
// captures and the rest a trailing * takes when the whole path fits.
func matchRoute(pattern, path string) (map[string]string, string, bool) {
	pattern = strings.Trim(pattern, "/")
	path = strings.Trim(path, "/")
	if pattern == "" {
		return nil, "", path == ""
	}
	ps := strings.Split(pattern, "/")
	xs := []string{}
	if path != "" {
		xs = strings.Split(path, "/")
	}
	params := map[string]string{}
	i := 0
	for ; i < len(ps); i++ {
		seg := ps[i]
		if seg == "*" {
			if i >= len(xs) {
				return params, "", true
			}
			return params, strings.Join(xs[i:], "/"), true
		}
		if i >= len(xs) {
			return nil, "", false
		}
		if strings.HasPrefix(seg, ":") && len(seg) > 1 {
			params[seg[1:]] = xs[i]
			continue
		}
		if seg != xs[i] {
			return nil, "", false
		}
	}
	if i != len(xs) {
		return nil, "", false
	}
	return params, "", true
}
