package ui

import (
	"testing"
	"time"
)

// TestReducedMotionPageCut: the page transition is a hard cut when the switch
// is on, even though the Router names a slide.
func TestReducedMotionPageCut(t *testing.T) {
	a, win, _ := inputFixture(t, `Window {
	Router {
		id:             pages
		pageTransition: slide
		duration:       300ms

		Route { id: a path: "/" Text { text: "A" } }
		Route { id: b path: "/b" Text { text: "B" } }
	}
}`, 320, 200)
	pages := MustByID[*Router](win, "pages")
	first := MustByID[*Route](win, "a")
	second := MustByID[*Route](win, "b")

	win.tree.SyncEnterExit()
	a.SetReducedMotion(true)
	pages.Push("/b")
	if first.TakesSpace() {
		t.Fatal("the old page still takes space with reduced motion")
	}
	if dx, _ := second.Base().EffectOffset(); dx != 0 {
		t.Fatalf("the new page moved by %v", dx)
	}
	if op := second.Base().EffectOpacity(); op != 1 {
		t.Fatalf("the new page faded at %v", op)
	}
}

// TestReducedMotionAccordion: an accordion opens in one step.
func TestReducedMotionAccordion(t *testing.T) {
	a, win, _ := inputFixture(t, `Window {
	Column {
		width: 320
		Accordion {
			id:    acc
			label: "More"
			width: 300
			Column { width: 300 height: 80 }
		}
	}
}`, 320, 400)
	acc := MustByID[*Accordion](win, "acc")
	acc.Expanded.Set(true)
	a.SetReducedMotion(true)
	win.tree.AdvanceAccordions(0)
	if acc.Progress != 1 {
		t.Fatalf("accordion progress = %v, want 1", acc.Progress)
	}
}

// TestReducedMotionTween: a tween runs every step at its end.
func TestReducedMotionTween(t *testing.T) {
	a, _, _ := inputFixture(t, `Window {
	Rectangle { id: box width: 10 height: 10 }
}`, 100, 100)
	a.SetReducedMotion(true)
	value := 0.0
	a.Tween(500*time.Millisecond, Linear, func(p float64) { value = p })
	a.tickTweens()
	if value != 1 {
		t.Fatalf("tween value = %v, want 1", value)
	}
}

// TestReducedMotionExpression: the design reads the switch as app.reduceMotion.
func TestReducedMotionExpression(t *testing.T) {
	a, win, _ := inputFixture(t, `Window {
	Column {
		Text { id: label text: "static" }
		Text { id: motion text: app.reduceMotion ? "cut" : "animated" }
	}
}`, 320, 200)
	win.tree.ApplyExpressions()
	motion := MustByID[*Text](win, "motion")
	if got := motion.Text.Get(); got != "animated" {
		t.Fatalf("before = %q", got)
	}
	a.SetReducedMotion(true)
	win.tree.ApplyExpressions()
	if got := motion.Text.Get(); got != "cut" {
		t.Fatalf("after = %q", got)
	}
}
