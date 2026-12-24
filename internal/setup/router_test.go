package setup

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// TestRouterPushFromSetup: a named setup function reaches the window's one
// Router through the router handle.
func TestRouterPushFromSetup(t *testing.T) {
	f := parse(t, `setup {
	func goB() { router.push("/b") }
}

Window {
	Column {
		Router {
			id:   pages
			path: "/"

			Route { path: "/" Text { text: "A" } }
			Route { path: "/b" Text { text: "B" } }
		}

		Button { id: go label: "b" onClick: goB }
	}
}`)
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	btn, ok := tr.ByID("go")
	if !ok {
		t.Fatal("no button")
	}
	btn.Base().Click.Emit(tree.ClickEvent{})
	if got := tr.Router().Path.Get(); got != "/b" {
		t.Fatalf("path = %q, want /b", got)
	}
}

// TestRouterPushFromInline: an inline handler has the same handle.
func TestRouterPushFromInline(t *testing.T) {
	f := parse(t, `Window {
	Column {
		Router {
			path: "/"

			Route { path: "/" Text { text: "A" } }
			Route { path: "/b" Text { text: "B" } }
		}

		Button { id: go label: "b" onClick: func() { router.push("/b") } }
	}
}`)
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	btn, _ := tr.ByID("go")
	btn.Base().Click.Emit(tree.ClickEvent{})
	if err := tr.Err(); err != nil {
		t.Fatal(err)
	}
	if got := tr.Router().Path.Get(); got != "/b" {
		t.Fatalf("path = %q, want /b", got)
	}
}

// TestRouterParamAndQueryFromSetup: setup functions and inline handlers read
// the active route's captured params and query values from the router handle.
func TestRouterParamAndQueryFromSetup(t *testing.T) {
	f := parse(t, `setup {
	var got string

	func userId() string { return router.param("id") }
	func tab() string { return router.query("tab") }
	func result() string { return got }
}

Window {
	Column {
		Router {
			path: "/users/42?tab=posts"

			Route { path: "/users/:id" Text { text: "User" } }
		}

		Button { id: go label: "go" onClick: func() {
			got = router.param("id") + ":" + router.query("tab")
		} }
	}
}`)
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	tr.SyncRouters()
	sc := r.For(f.Src, "")
	if v, found, err := sc.Call("userId", nil); err != nil || !found || v != "42" {
		t.Fatalf("userId = %v, found=%v, err=%v", v, found, err)
	}
	if v, found, err := sc.Call("tab", nil); err != nil || !found || v != "posts" {
		t.Fatalf("tab = %v, found=%v, err=%v", v, found, err)
	}
	btn, _ := tr.ByID("go")
	btn.Base().Click.Emit(tree.ClickEvent{})
	if err := tr.Err(); err != nil {
		t.Fatal(err)
	}
	if v, found, err := sc.Call("result", nil); err != nil || !found || v != "42:posts" {
		t.Fatalf("inline router reads = %v, found=%v, err=%v", v, found, err)
	}
}
