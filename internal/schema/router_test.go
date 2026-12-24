package schema

import "testing"

// TestOneRouter: a window has one Router. A second one, nested or beside the
// first, would make the router handle ambiguous.
func TestOneRouter(t *testing.T) {
	two := `Window {
	Column {
		Router { Route { path: "/" } }
		Router { Route { path: "/b" } }
	}
}`
	if _, diag := validate(t, two); diag.Empty() {
		t.Fatal("two routers were accepted")
	}

	nested := `Window {
	Router {
		Route {
			path: "/*"
			Router { Route { path: "/" } }
		}
	}
}`
	if _, diag := validate(t, nested); diag.Empty() {
		t.Fatal("a nested router was accepted")
	}

	one := `Window {
	Router {
		Route { path: "/" }
	}
}`
	if _, diag := validate(t, one); !diag.Empty() {
		t.Fatalf("one router was rejected: %v", diag)
	}
}

// TestRouterSwipeDisabled: swipeDisabled belongs to the Router, not Hero.
func TestRouterSwipeDisabled(t *testing.T) {
	src := `Window {
	Router {
		swipeDisabled: true
		Route { path: "/" }
	}
}`
	if _, diag := validate(t, src); !diag.Empty() {
		t.Fatalf("Router.swipeDisabled was rejected: %v", diag)
	}
	hero := "Window { Hero { swipeDisabled: true } }"
	if _, diag := validate(t, hero); diag.Empty() {
		t.Fatal("Hero.swipeDisabled was accepted")
	}
}

// TestRouterEventHandler: router.back is a no-argument handler, like a window
// control; router.push needs an inline call.
func TestRouterEventHandler(t *testing.T) {
	src := `Window {
	Router { Route { path: "/" } }
	Button { onClick: router.back }
}`
	if _, diag := validate(t, src); !diag.Empty() {
		t.Fatalf("router.back was rejected: %v", diag)
	}
	call := `Window {
	Router { Route { path: "/" } }
	Button { onClick: router.push("/x") }
}`
	if _, diag := validate(t, call); diag.Empty() {
		t.Fatal("a bare router.push call was accepted as a handler")
	}
}

// TestRouterParamQuerySetup: setup code can read the active route's param and
// query through the router handle.
func TestRouterParamQuerySetup(t *testing.T) {
	src := `setup {
	func userId() string { return router.param("id") }
	func tab() string { return router.query("tab") }
}

Window {
	Router { Route { path: "/users/:id" } }
}`
	if _, diag := validate(t, src); !diag.Empty() {
		t.Fatalf("router.param/router.query were rejected: %v", diag)
	}
}
