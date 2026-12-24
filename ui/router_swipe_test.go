package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/platform"
)

const routerSwipeUI = `Window {
	Router {
		id:             pages
		path:           "/"
		pageTransition: slide
		duration:       200ms

		Route { id: a path: "/" Rectangle { width: 100% height: 100% } }
		Route { id: b path: "/b" Rectangle { width: 100% height: 100% } }
		Route { id: c path: "/c" Rectangle { width: 100% height: 100% } }
	}
}`

func settleRouter(t *testing.T, win *Window) {
	t.Helper()
	win.tree.SyncRouters()
	win.tree.SyncEnterExit()
	frameOne(t, win)
	win.tree.AdvanceEnterExit(0.3)
	win.tree.SyncEnterExit()
}

func TestRouterSwipeBackFollowsFingerAndCommits(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	a := MustByID[*Route](win, "a")
	b := MustByID[*Route](win, "b")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)

	changed := 0
	pages.Changed.On(func(string) { changed++ })
	in.MouseDown(80, 100, 0, false)
	in.MouseMove(100, 100)
	in.MouseMove(240, 100)
	if p := pages.SwipeProgress(); p < 0.45 || p > 0.55 {
		t.Fatalf("progress = %v, want 0.5", p)
	}
	if dx, _ := b.Base().EffectOffset(); dx <= 0 {
		t.Fatalf("leaving page dx = %v, want rightwards", dx)
	}
	if dx, _ := a.Base().EffectOffset(); dx >= 0 {
		t.Fatalf("incoming page dx = %v, want from the left", dx)
	}
	in.MouseUp(240, 100, 0)
	if pages.SwipeDragging() {
		// dragging ends on release; it is animating now
		t.Fatal("swipe still dragging after release")
	}
	if pages.SwipeProgress() >= 1 {
		t.Fatalf("progress jumped to %v on release", pages.SwipeProgress())
	}
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/" {
		t.Fatalf("path = %q, want /", got)
	}
	if changed != 1 {
		t.Fatalf("changed = %d, want 1", changed)
	}
	if !pages.CanForward() {
		t.Fatal("swipe back dropped the page it left")
	}
	if !pages.Forward() || pages.Path.Get() != "/b" {
		t.Fatalf("forward after swipe back did not return to /b: %q", pages.Path.Get())
	}
	settleRouter(t, win)
	if pages.Path.Get() != "/b" || a.Visible() || !b.Visible() {
		t.Fatalf("after forward: path=%q a=%v b=%v", pages.Path.Get(), a.Visible(), b.Visible())
	}
}

func TestRouterSwipeReverseFlingCancels(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)

	in.MouseDown(80, 100, 0, false)
	in.MouseMove(100, 100)
	in.MouseMove(250, 100)
	if p := pages.SwipeProgress(); p <= 0.5 {
		t.Fatalf("setup progress = %v, want past half", p)
	}
	// A quick flick back cancels even though the share is past half.
	in.MouseMove(230, 100)
	in.MouseUp(230, 100, 0)
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/b" {
		t.Fatalf("reverse flick still committed: path = %q", got)
	}
}

func TestRouterSwipeBelowThresholdWithPauseCancels(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)

	in.MouseDown(80, 100, 0, false)
	in.MouseMove(100, 100)
	in.MouseMove(140, 100)
	sleepMS(130)
	in.MouseUp(140, 100, 0)
	if pages.SwipeProgress() <= 0 || pages.SwipeProgress() >= 0.5 {
		t.Fatalf("progress = %v", pages.SwipeProgress())
	}
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/b" {
		t.Fatalf("path = %q, want /b", got)
	}
	if !MustByID[*Route](win, "b").Visible() {
		t.Fatal("cancelled swipe hid the current page")
	}
}

func TestRouterBackKeepsForwardHistory(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)
	pages.Push("/c")
	settleRouter(t, win)

	in.back()
	if got := pages.Path.Get(); got != "/b" {
		t.Fatalf("back path = %q, want /b", got)
	}
	if !pages.CanForward() {
		t.Fatal("back dropped the forward history")
	}
	if !pages.Forward() || pages.Path.Get() != "/c" {
		t.Fatalf("forward path = %q, want /c", pages.Path.Get())
	}
	in.back()
	in.back()
	if got := pages.Path.Get(); got != "/" {
		t.Fatalf("second back path = %q, want /", got)
	}
	if pages.CanBack() {
		t.Fatal("history was not walked back to the first entry")
	}
}

func TestRouterMouseSideButtons(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	pages.Push("/c")
	settleRouter(t, win)

	in.MouseDown(100, 100, 3, false)
	in.MouseUp(100, 100, 3)
	if got := pages.Path.Get(); got != "/b" {
		t.Fatalf("mouse back path = %q, want /b", got)
	}
	if !pages.CanForward() {
		t.Fatal("mouse back dropped the forward history")
	}
	in.MouseDown(100, 100, 4, false)
	in.MouseUp(100, 100, 4)
	if got := pages.Path.Get(); got != "/c" {
		t.Fatalf("mouse forward path = %q, want /c", got)
	}
}

func TestRouterReplaceAllClearsHistory(t *testing.T) {
	_, win, _ := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)
	pages.ReplaceAll("/")
	if pages.CanBack() || pages.CanForward() {
		t.Fatal("replaceAll left an old history entry")
	}
	if got := pages.Path.Get(); got != "/" {
		t.Fatalf("path = %q, want /", got)
	}
}

func TestRouterSwipeFlingCommitsShortFlick(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)

	in.MouseDown(80, 100, 0, false)
	in.MouseMove(100, 100)
	in.MouseMove(130, 100)
	if p := pages.SwipeProgress(); p >= 0.5 {
		t.Fatalf("setup progress = %v, want below half", p)
	}
	in.MouseUp(130, 100, 0)
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/" {
		t.Fatalf("fast short flick did not commit: path = %q", got)
	}
}

func TestRouterSwipeDisabled(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)
	pages.SwipeDisabled.Set(true)

	in.MouseDown(80, 100, 0, false)
	in.MouseMove(100, 100)
	in.MouseMove(240, 100)
	if pages.SwipeProgress() != 0 {
		t.Fatalf("disabled router still swiped to %v", pages.SwipeProgress())
	}
	in.MouseUp(240, 100, 0)
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/b" {
		t.Fatalf("disabled router navigated to %q", got)
	}
}

func TestRouterSystemBackGesture(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)

	in.systemBack(systemBackEvent{kind: platform.SystemBackStart, edge: 0})
	in.systemBack(systemBackEvent{kind: platform.SystemBackProgress, progress: 0.5})
	if p := pages.SwipeProgress(); p < 0.45 || p > 0.55 {
		t.Fatalf("system progress = %v, want 0.5", p)
	}
	in.systemBack(systemBackEvent{kind: platform.SystemBackCancel})
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/b" {
		t.Fatalf("cancelled system back path = %q", got)
	}

	in.systemBack(systemBackEvent{kind: platform.SystemBackStart, edge: 0})
	in.systemBack(systemBackEvent{kind: platform.SystemBackProgress, progress: 0.7})
	in.systemBack(systemBackEvent{kind: platform.SystemBackInvoke})
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/" {
		t.Fatalf("invoked system back path = %q", got)
	}
}

const routerDrawerSwipeUI = `Window {
	Router {
		id:             pages
		path:           "/"
		pageTransition: slide
		duration:       200ms

		Route { id: a path: "/" Rectangle { width: 100% height: 100% } }
		Route {
			id: b
			path: "/a"
			DrawerWrapper {
				id: d
				$leading { Column { width: 200 height: 100% } }
				Column { id: content width: 100% height: 100% Rectangle { width: 100% height: 100% } }
			}
		}
	}
}`

func TestRouterSwipeBeatsDrawerWrapper(t *testing.T) {
	_, win, in := inputFixture(t, routerDrawerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	d := MustByID[*DrawerWrapper](win, "d")
	settleRouter(t, win)
	pages.Push("/a")
	settleRouter(t, win)

	in.MouseDown(80, 100, 0, false)
	in.MouseMove(100, 100)
	in.MouseMove(240, 100)
	if d.Progress != 0 {
		t.Fatalf("drawer moved while router back was available: %v", d.Progress)
	}
	if p := pages.SwipeProgress(); p < 0.45 || p > 0.55 {
		t.Fatalf("router progress = %v, want 0.5", p)
	}
	in.MouseUp(240, 100, 0)
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/" {
		t.Fatalf("router path = %q, want /", got)
	}
}

func TestRouterSwipeFallsBackToDrawer(t *testing.T) {
	_, win, in := inputFixture(t, routerDrawerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	d := MustByID[*DrawerWrapper](win, "d")
	settleRouter(t, win)
	pages.Reset("/a")
	settleRouter(t, win)

	in.MouseDown(80, 100, 0, false)
	in.MouseMove(100, 100)
	in.MouseMove(240, 100)
	if d.Progress <= 0 {
		t.Fatal("drawer did not take the swipe when the router could not go back")
	}
	in.MouseUp(240, 100, 0)
	if !d.IsOpen() {
		t.Fatal("drawer did not open after the fallback swipe")
	}
}

func TestRouterSwipeRTLDirection(t *testing.T) {
	_, win, in := inputFixture(t, routerSwipeUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	settleRouter(t, win)
	pages.Push("/b")
	settleRouter(t, win)
	win.tree.Root.Direction.Set("rtl")

	in.MouseDown(240, 100, 0, false)
	in.MouseMove(220, 100)
	in.MouseMove(80, 100)
	if p := pages.SwipeProgress(); p < 0.45 || p > 0.55 {
		t.Fatalf("rtl back progress = %v, want 0.5", p)
	}
	if dx, _ := MustByID[*Route](win, "b").Base().EffectOffset(); dx >= 0 {
		t.Fatalf("rtl leaving page dx = %v, want leftwards", dx)
	}
	in.MouseUp(80, 100, 0)
	win.tree.AdvanceRouterSwipes(0.5)
	if got := pages.Path.Get(); got != "/" {
		t.Fatalf("rtl path = %q, want /", got)
	}
}
