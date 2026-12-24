package tree

import (
	"testing"
	"time"
)

func routerTree(t *testing.T) (*Tree, *Router) {
	t.Helper()
	tr, diag := BuildSource([]byte(`Window {
		Router {
			path: "/"
			pageTransition: none
			Route { path: "/" Text { text: "Home" } }
			Route { path: "/users/:id" Text { text: "User" } }
			Route { path: "/settings/:tab" Text { text: "Settings" } }
			Route { path: "/files/*" Text { text: "Files" } }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r := tr.Router()
	if r == nil {
		t.Fatal("no Router in the tree")
	}
	r.Sync()
	return tr, r
}

func routeOf(t *testing.T, r *Router, pattern string) *Route {
	t.Helper()
	for _, child := range r.Kids() {
		if route, ok := child.Node().(*Route); ok && route.Path.Get() == pattern {
			return route
		}
	}
	t.Fatalf("no route %q", pattern)
	return nil
}

func TestRouterPushShowsTheMatchingRoute(t *testing.T) {
	_, r := routerTree(t)
	home := routeOf(t, r, "/")
	if !home.Base().Visible() {
		t.Fatal("the initial route is hidden")
	}
	r.Push("/users/42")
	if got := r.Path.Get(); got != "/users/42" {
		t.Fatalf("path = %q", got)
	}
	if home.Base().Visible() {
		t.Fatal("the old route is still visible")
	}
	if !routeOf(t, r, "/users/:id").Base().Visible() {
		t.Fatal("the pushed route is hidden")
	}
	if got := r.Param("id"); got != "42" {
		t.Fatalf("id = %q, want 42", got)
	}
	if !r.CanBack() || r.CanForward() {
		t.Fatalf("canBack = %v, canForward = %v after one push", r.CanBack(), r.CanForward())
	}
}

func TestRouterBackAndForwardKeepHistory(t *testing.T) {
	_, r := routerTree(t)
	r.Push("/users/1")
	r.Push("/users/2")
	if !r.Back() {
		t.Fatal("back did not move")
	}
	if got := r.Path.Get(); got != "/users/1" {
		t.Fatalf("path = %q after back", got)
	}
	if !r.CanForward() || !r.Forward() {
		t.Fatal("forward did not move after a back")
	}
	if got := r.Path.Get(); got != "/users/2" {
		t.Fatalf("path = %q after forward", got)
	}
	if r.CanForward() || r.Forward() {
		t.Fatal("forward moved past the last entry")
	}
	if !r.Back() {
		t.Fatal("back to the first entry did not move")
	}
	if !r.Back() {
		t.Fatal("back to the root did not move")
	}
	if r.CanBack() || r.Back() {
		t.Fatal("back moved past the first entry")
	}
	if got := r.Path.Get(); got != "/" {
		t.Fatalf("path = %q, want the root", got)
	}
	r.Forward()
	r.Push("/settings/a")
	if r.CanForward() {
		t.Fatal("push kept a forward entry")
	}
}

func TestRouterReplaceAndReset(t *testing.T) {
	_, r := routerTree(t)
	r.Push("/users/1")
	r.Replace("/users/2")
	if got := r.Path.Get(); got != "/users/2" {
		t.Fatalf("path = %q after replace", got)
	}
	if !r.CanBack() {
		t.Fatal("replace dropped the history")
	}
	r.Reset("/files/a/b")
	if r.CanBack() || r.CanForward() {
		t.Fatal("reset kept the history")
	}
	if !routeOf(t, r, "/files/*").Base().Visible() {
		t.Fatal("the wildcard route is hidden")
	}
}

// TestRouterParamQueryExpressions: router.param and router.query work as
// property values and follow navigation, including a direct Path write.
func TestRouterParamQueryExpressions(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Router {
		path: "/users/42?tab=posts"
		pageTransition: none
		Route {
			path: "/users/:id"
			Text { id: label text: router.param("id") + ":" + router.query("tab") }
		}
		Route { path: "/settings/:tab" Text { text: "Settings" } }
	}
	Text { id: summary text: formatf("%s/%s", router.param("id"), router.query("tab")) }
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SyncRouters()
	tr.ApplyExpressions()
	label, _ := tr.ByID("label")
	if got := label.(*Text).Text.Get(); got != "42:posts" {
		t.Fatalf("label = %q, want 42:posts", got)
	}
	summary, _ := tr.ByID("summary")
	if got := summary.(*Text).Text.Get(); got != "42/posts" {
		t.Fatalf("summary = %q, want 42/posts", got)
	}
	tr.Router().Push("/users/7?tab=comments")
	tr.ApplyExpressions()
	if got := label.(*Text).Text.Get(); got != "7:comments" {
		t.Fatalf("label after push = %q", got)
	}
	// A direct Path write reaches expressions before the Router's frame sync.
	tr.Router().Path.Set("/users/9?tab=likes")
	tr.ApplyExpressions()
	if got := label.(*Text).Text.Get(); got != "9:likes" {
		t.Fatalf("label after path write = %q", got)
	}
}

func TestRouterQueryAndChanged(t *testing.T) {
	_, r := routerTree(t)
	var seen []string
	off := r.Changed.On(func(loc string) { seen = append(seen, loc) })
	defer off()
	r.Push("/users/7?tab=info&x=a%20b")
	if got := r.Param("id"); got != "7" {
		t.Fatalf("id = %q", got)
	}
	if got := r.Query("tab"); got != "info" {
		t.Fatalf("tab = %q", got)
	}
	if got := r.Query("x"); got != "a b" {
		t.Fatalf("x = %q, want the decoded value", got)
	}
	if len(seen) != 1 || seen[0] != "/users/7?tab=info&x=a%20b" {
		t.Fatalf("changed = %v", seen)
	}
}

func TestRouterOpenURL(t *testing.T) {
	_, r := routerTree(t)
	if !r.OpenURL("https://app.example/users/42?tab=profile") {
		t.Fatal("https url did not parse")
	}
	if got := r.Path.Get(); got != "/users/42?tab=profile" {
		t.Fatalf("path = %q", got)
	}
	if !r.OpenURL("myapp://settings/keys") {
		t.Fatal("custom scheme did not parse")
	}
	if got := r.Path.Get(); got != "/settings/keys" {
		t.Fatalf("path = %q, want the host as a segment", got)
	}
	if got := r.Param("tab"); got != "keys" {
		t.Fatalf("tab = %q", got)
	}
}

func TestMatchRoute(t *testing.T) {
	cases := []struct {
		pattern, path string
		ok            bool
		params        map[string]string
	}{
		{"/", "/", true, nil},
		{"/", "/users", false, nil},
		{"/users/:id", "/users/42", true, map[string]string{"id": "42"}},
		{"/users/:id", "/users", false, nil},
		{"/users/:id", "/users/1/extra", false, nil},
		{"/a/:x/b/:y", "/a/1/b/2", true, map[string]string{"x": "1", "y": "2"}},
		{"/a/:x/b/:y", "/a/1/c/2", false, nil},
		{"/files/*", "/files/a/b.txt", true, nil},
		{"/users/:id/", "/users/7", true, map[string]string{"id": "7"}},
	}
	for _, tc := range cases {
		got, ok := matchRoute(tc.pattern, tc.path)
		if ok != tc.ok {
			t.Errorf("matchRoute(%q, %q) ok = %v, want %v", tc.pattern, tc.path, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if len(got) != len(tc.params) {
			t.Errorf("matchRoute(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.params)
			continue
		}
		for k, v := range tc.params {
			if got[k] != v {
				t.Errorf("matchRoute(%q, %q)[%q] = %q, want %q", tc.pattern, tc.path, k, got[k], v)
			}
		}
	}
}

func TestParseQuery(t *testing.T) {
	cases := []struct {
		raw  string
		want map[string]string
	}{
		{"", nil},
		{"a=1&b=2", map[string]string{"a": "1", "b": "2"}},
		{"a=1&a=2", map[string]string{"a": "1"}},
		{"flag&b=2", map[string]string{"b": "2"}},
		{"x=a%20b", map[string]string{"x": "a b"}},
		{"x=a+b", map[string]string{"x": "a b"}},
		{"x=%zz", nil},
	}
	for _, tc := range cases {
		got := parseQuery(tc.raw)
		if len(got) != len(tc.want) {
			t.Errorf("parseQuery(%q) = %v, want %v", tc.raw, got, tc.want)
			continue
		}
		for k, v := range tc.want {
			if got[k] != v {
				t.Errorf("parseQuery(%q)[%q] = %q, want %q", tc.raw, k, got[k], v)
			}
		}
	}
}

func TestCleanLocation(t *testing.T) {
	cases := map[string]string{
		"":         "/",
		"   ":      "/",
		"users":    "/users",
		"/users/":  "/users",
		"/":        "/",
		"a/b/?x=1": "/a/b?x=1",
		"/?q=2":    "/?q=2",
		"/a//":     "/a",
	}
	for in, want := range cases {
		if got := cleanLocation(in); got != want {
			t.Errorf("cleanLocation(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseRouteURL(t *testing.T) {
	cases := []struct {
		raw, path, query string
		ok               bool
	}{
		{"https://app.example/users/42?tab=p", "/users/42", "tab=p", true},
		{"myapp://settings/keys", "/settings/keys", "", true},
		{"myapp://settings/keys?x=1", "/settings/keys", "x=1", true},
		{"https://app.example", "", "", true},
		{"", "", "", false},
		{"no-scheme/path", "", "", false},
		{"https://app.example/a%20b", "", "", false},
		{"https://user@app.example/", "", "", false},
		{"https://app.example/a#frag", "/a", "", true},
	}
	for _, tc := range cases {
		path, query, ok := parseRouteURL(tc.raw)
		if ok != tc.ok || path != tc.path || query != tc.query {
			t.Errorf("parseRouteURL(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.raw, path, query, ok, tc.path, tc.query, tc.ok)
		}
	}
}

func TestPageEffectsMirrorOnBack(t *testing.T) {
	dur := 300 * time.Millisecond
	in, out := pageEffects("slide", 1, dur, false)
	if in.Kind != "slide" || out.Kind != "slide" || in.Sign == out.Sign {
		t.Fatalf("forward effects = %+v / %+v, want opposite signs", in, out)
	}
	backIn, backOut := pageEffects("slide", -1, dur, false)
	if backIn.Sign != out.Sign || backOut.Sign != in.Sign {
		t.Fatalf("back effects = %+v / %+v, want the forward pair swapped", backIn, backOut)
	}
	rtlIn, _ := pageEffects("slide", 1, dur, true)
	if rtlIn.Sign != -in.Sign {
		t.Fatalf("rtl slide sign = %v, want %v", rtlIn.Sign, -in.Sign)
	}
	if n, _ := pageEffects("none", 1, time.Second, false); n.Kind != "" {
		t.Fatalf("none gave effect %q", n.Kind)
	}
	fadeIn, fadeOut := pageEffects("fade", 1, dur, false)
	if fadeIn.Kind != "fade" || fadeOut.Kind != "fade" || !fadeIn.HasOpacity || fadeIn.Opacity != 0 {
		t.Fatalf("fade effects = %+v / %+v", fadeIn, fadeOut)
	}
	up, under := pageEffects("slideUp", 1, dur, false)
	if up.Kind != "slide" || up.Axis != "y" || under.Kind != "scale" {
		t.Fatalf("slideUp effects = %+v / %+v", up, under)
	}
}
