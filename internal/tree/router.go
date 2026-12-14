package tree

import (
	"net/url"
	"strings"
)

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
type Router struct {
	Container
	// Path is the current location, query included. Writing it shows the route
	// it matches; Push is the one that records history.
	Path Prop[string]
	// Changed fires after Push, Replace or Back with the new path.
	Changed Event[string]

	history []string
	index   int
	params  map[string]string
	query   map[string]string
}

// Kind implements Node.
func (*Router) Kind() string { return "Router" }

func (r *Router) namedProps() []NamedProp {
	return append(r.Container.namedProps(),
		LayoutStringProp(&r.NodeBase, "path", &r.Path))
}

// Route is one page of a Router. Its path is a pattern: a literal segment, a
// :name capture, or * for the rest of the location.
type Route struct {
	Container
	Path Prop[string]
}

// Kind implements Node.
func (*Route) Kind() string { return "Route" }

func (r *Route) namedProps() []NamedProp {
	return append(r.Container.namedProps(),
		LayoutStringProp(&r.NodeBase, "path", &r.Path))
}

// Sync matches the current path against the routes and shows only the winner.
// Layout calls it before measuring and placing; a Go navigation calls it so
// Param answers at once.
func (r *Router) Sync() {
	if r == nil {
		return
	}
	loc := r.Path.Get()
	if loc == "" {
		loc = "/"
	}
	path, query := splitLocation(loc)
	r.query = parseQuery(query)
	r.params = nil
	matched := false
	for _, child := range r.Kids() {
		route, ok := child.Node().(*Route)
		if !ok {
			continue
		}
		params, ok := matchRoute(route.Path.Get(), path)
		show := ok && !matched
		if show {
			matched = true
			r.params = params
		}
		if child.Visible() != show {
			child.SetVisible(show)
		}
	}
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
	r.Sync()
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
	r.Sync()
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
	r.Sync()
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
	r.Sync()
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
	r.Sync()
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
// captures when the whole path fits; * takes the remaining segments.
func matchRoute(pattern, path string) (map[string]string, bool) {
	pattern = strings.Trim(pattern, "/")
	path = strings.Trim(path, "/")
	if pattern == "" {
		return nil, path == ""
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
			return params, true
		}
		if i >= len(xs) {
			return nil, false
		}
		if strings.HasPrefix(seg, ":") && len(seg) > 1 {
			params[seg[1:]] = xs[i]
			continue
		}
		if seg != xs[i] {
			return nil, false
		}
	}
	if i != len(xs) {
		return nil, false
	}
	return params, true
}
