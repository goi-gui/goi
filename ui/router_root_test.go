package ui

import "testing"

// TestWindowRouter: the window finds its one root Router without an id.
func TestWindowRouter(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Router {
		path: "/a"

		Route { path: "/a" Text { text: "A" } }
		Route { path: "/b" Text { text: "B" } }
	}
}`, 320, 200)
	r := win.Router()
	if r == nil {
		t.Fatal("no root router")
	}
	if got := r.Path.Get(); got != "/a" {
		t.Fatalf("path = %q", got)
	}
	if roots := win.tree.Routers(); len(roots) != 1 {
		t.Fatalf("root routers = %d", len(roots))
	}
	r.Push("/b")
	if got := r.Path.Get(); got != "/b" {
		t.Fatalf("after push = %q", got)
	}
}
