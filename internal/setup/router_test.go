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
	if got := tr.RootRouter().Path.Get(); got != "/b" {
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
	if got := tr.RootRouter().Path.Get(); got != "/b" {
		t.Fatalf("path = %q, want /b", got)
	}
}

// TestNestedRouterByID: a nested router still answers through its own id, and
// its push composes the outer prefix.
func TestNestedRouterByID(t *testing.T) {
	f := parse(t, `Window {
	Router {
		id:   pages
		path: "/settings/a"

		Route {
			path: "/settings/*"

			Router {
				id:   tabs
				path: "/"

				Route { path: "/a" Text { text: "A" } }
				Route { path: "/b" Text { text: "B" } }
			}
		}

		Button { id: go label: "b" onClick: func() { tabs.push("/b") } }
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
	if got := tr.RootRouter().Path.Get(); got != "/settings/b" {
		t.Fatalf("path = %q, want /settings/b", got)
	}
}
