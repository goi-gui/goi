package schema

import "testing"

// TestOneRootRouter: a window has one root Router; a nested one is part of the
// outer page, not a second root.
func TestOneRootRouter(t *testing.T) {
	two := `Window {
	Column {
		Router { Route { path: "/" } }
		Router { Route { path: "/" } }
	}
}`
	if _, diag := validate(t, two); diag.Empty() {
		t.Fatal("two root routers were accepted")
	}

	nested := `Window {
	Router {
		Route {
			path: "/*"
			Router { Route { path: "/" } }
		}
	}
}`
	if _, diag := validate(t, nested); !diag.Empty() {
		t.Fatalf("a nested router was rejected: %v", diag)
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
