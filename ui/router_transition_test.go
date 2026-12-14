package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
)

const routerTransitionUI = `Window {
	Router {
		id:            pages
		path:          "/"
		pageTransition: fade
		duration:      200ms

		Route { id: a path: "/" Text { text: "A" } }
		Route { id: b path: "/b" Text { text: "B" } }
	}
}`

// frameOne runs the pieces the driver runs around a navigation: the router
// pass, the visibility pass, layout and the first effect step.
func frameOne(t *testing.T, win *Window) {
	t.Helper()
	win.tree.SyncRouters()
	win.tree.SyncEnterExit()
	layout.New(textMeasurer{}).Layout(win.tree.Root, 320, 200)
	win.tree.AdvanceEnterExit(0)
}

// TestRouterFade: a push fades the old page out and the new one in, both keep
// their box while the effect runs, and the leaving page ends out of the layout.
func TestRouterFade(t *testing.T) {
	_, win, _ := inputFixture(t, routerTransitionUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	a := MustByID[*Route](win, "a")
	b := MustByID[*Route](win, "b")

	win.tree.SyncEnterExit() // settle the first frame
	pages.Push("/b")
	frameOne(t, win)
	if !a.TakesSpace() || !b.Visible() {
		t.Fatalf("start: a takes space=%v b visible=%v", a.TakesSpace(), b.Visible())
	}
	if op := b.Base().EffectOpacity(); op != 0 {
		t.Fatalf("incoming start opacity = %v", op)
	}
	if op := a.Base().EffectOpacity(); op != 1 {
		t.Fatalf("outgoing start opacity = %v", op)
	}

	win.tree.AdvanceEnterExit(0.1)
	mid := b.Base().EffectOpacity()
	if mid <= 0 || mid >= 1 {
		t.Fatalf("mid fade opacity = %v", mid)
	}
	win.tree.AdvanceEnterExit(0.2)
	win.tree.AdvanceEnterExit(0.1)
	if b.Base().EffectOpacity() != 1 || a.Base().EffectOpacity() != 1 {
		t.Fatalf("end opacity b=%v a=%v", b.Base().EffectOpacity(), a.Base().EffectOpacity())
	}
	if a.TakesSpace() {
		t.Fatal("the leaving page still takes space after the fade")
	}
}

const routerSlideUI = `Window {
	Router {
		id:             pages
		path:           "/"
		pageTransition: slide
		duration:       200ms

		Route { id: a path: "/" Text { text: "A" } }
		Route { id: b path: "/b" Text { text: "B" } }
	}
}`

// TestRouterSlideDirection: the new page comes from the right on a push, and a
// Back mirrors it: the old page leaves to the right and the new one arrives
// from the left.
func TestRouterSlideDirection(t *testing.T) {
	_, win, _ := inputFixture(t, routerSlideUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	a := MustByID[*Route](win, "a")
	b := MustByID[*Route](win, "b")

	win.tree.SyncEnterExit()
	pages.Push("/b")
	frameOne(t, win)
	if dx, _ := b.Base().EffectOffset(); dx != 320 {
		t.Fatalf("push incoming dx = %v, want the page width", dx)
	}

	win.tree.AdvanceEnterExit(0.2)
	pages.Back()
	frameOne(t, win)
	// b is leaving to the right and a comes from the left.
	if dx, _ := b.Base().EffectOffset(); dx != 0 {
		t.Fatalf("back outgoing start dx = %v", dx)
	}
	win.tree.AdvanceEnterExit(0.05)
	if dx, _ := b.Base().EffectOffset(); dx <= 0 {
		t.Fatalf("back outgoing dx = %v, want rightwards", dx)
	}
	if dx, _ := a.Base().EffectOffset(); dx >= 0 {
		t.Fatalf("back incoming dx = %v, want from the left", dx)
	}
}

// TestRouterSlideUpHoldsThePageBeneath: the old page stays painted at full
// opacity while the new one rises over it, and leaves when the move ends.
func TestRouterSlideUpHoldsThePageBeneath(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Router {
		id:             pages
		path:           "/"
		pageTransition: slideUp
		duration:       200ms

		Route { id: a path: "/" Text { text: "A" } }
		Route { id: b path: "/b" Text { text: "B" } }
	}
}`, 320, 200)
	pages := MustByID[*Router](win, "pages")
	a := MustByID[*Route](win, "a")
	b := MustByID[*Route](win, "b")

	win.tree.SyncEnterExit()
	pages.Push("/b")
	frameOne(t, win)
	if !a.TakesSpace() || a.Base().EffectOpacity() != 1 {
		t.Fatalf("held page: takesSpace=%v opacity=%v", a.TakesSpace(), a.Base().EffectOpacity())
	}
	if _, dy := b.Base().EffectOffset(); dy != 200 {
		t.Fatalf("incoming dy = %v, want the page height", dy)
	}
	win.tree.AdvanceEnterExit(0.2)
	win.tree.AdvanceEnterExit(0.1)
	if a.TakesSpace() {
		t.Fatal("the held page stayed after the move")
	}
}

// TestRouterTransitionNone: turning the transition off flips pages in one
// frame.
func TestRouterTransitionNone(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Router {
		id:             pages
		pageTransition: none

		Route { id: a path: "/" Text { text: "A" } }
		Route { id: b path: "/b" Text { text: "B" } }
	}
}`, 320, 200)
	pages := MustByID[*Router](win, "pages")
	a := MustByID[*Route](win, "a")
	b := MustByID[*Route](win, "b")

	win.tree.SyncEnterExit()
	pages.Push("/b")
	if b.TakesSpace() == false || a.TakesSpace() {
		t.Fatalf("instant: a takes space=%v b takes space=%v", a.TakesSpace(), b.TakesSpace())
	}
	if b.Base().EffectOpacity() != 1 {
		t.Fatalf("instant opacity = %v", b.Base().EffectOpacity())
	}
}

// TestRouterRouteTransitionOverride: a Route can pick its own animation.
func TestRouterRouteTransitionOverride(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Router {
		id:             pages
		path:           "/"
		pageTransition: slide
		duration:       200ms

		Route { id: a path: "/" Text { text: "A" } }
		Route { id: b path: "/b" pageTransition: none Text { text: "B" } }
	}
}`, 320, 200)
	pages := MustByID[*Router](win, "pages")
	a := MustByID[*Route](win, "a")
	b := MustByID[*Route](win, "b")

	win.tree.SyncEnterExit()
	pages.Push("/b")
	if a.TakesSpace() {
		t.Fatal("a route with pageTransition none still animated")
	}
	if dx, _ := b.Base().EffectOffset(); dx != 0 {
		t.Fatalf("instant page offset = %v", dx)
	}
}
