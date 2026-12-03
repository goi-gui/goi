package tree

import "testing"

// enterExitTree builds a visible box with a fade in and out, then lets the
// visibility pass record its starting state.
func enterExitTree(t *testing.T) (*Tree, *Column) {
	t.Helper()
	tr, diag := BuildSource([]byte(`Window {
	Column {
		id: box

		in: fade {
			duration: 100ms
		}

		out: fade {
			duration: 100ms
		}

		flip: 100ms

		Text { text: "x" }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box, ok := n.(*Column)
	if !ok {
		t.Fatalf("box = %T", n)
	}
	tr.SyncEnterExit()
	return tr, box
}

// TestEnterExitOutKeepsItsSpace checks the contract of an outgoing node: it is
// no longer visible or interactive, but layout and paint keep it until the
// effect ends.
func TestEnterExitOutKeepsItsSpace(t *testing.T) {
	tr, box := enterExitTree(t)
	if !box.TakesSpace() {
		t.Fatal("a visible node does not take space")
	}
	box.SetVisible(false)
	tr.SyncEnterExit()
	if box.Visible() {
		t.Fatal("visible stayed true")
	}
	if !box.TakesSpace() {
		t.Fatal("the out effect should keep the box")
	}
	if op := box.EffectOpacity(); op != 1 {
		t.Fatalf("first frame opacity = %v, want the start state", op)
	}
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.05)
	if op := box.EffectOpacity(); op <= 0 || op >= 1 {
		t.Fatalf("halfway opacity = %v", op)
	}
	tr.AdvanceEnterExit(0.06)
	tr.AdvanceSpace(0)
	tr.AdvanceSpace(0.05)
	if box.LayoutSpace() <= 0 || box.LayoutSpace() >= 1 {
		t.Fatalf("space halfway = %v", box.LayoutSpace())
	}
	tr.AdvanceSpace(0.06)
	if box.TakesSpace() {
		t.Fatal("the box still takes space after the effect")
	}
	if op := box.EffectOpacity(); op != 1 {
		t.Fatalf("after out opacity = %v, want identity", op)
	}
}

// TestEnterExitInStartsHidden checks that a shown node is laid out at once and
// painted from the effect's far state.
func TestEnterExitInStartsHidden(t *testing.T) {
	tr, box := enterExitTree(t)
	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.2) // finish the out

	box.SetVisible(true)
	tr.SyncEnterExit()
	if !box.TakesSpace() {
		t.Fatal("a shown node does not take space")
	}
	tr.AdvanceEnterExit(0)
	if op := box.EffectOpacity(); op != 0 {
		t.Fatalf("first frame opacity = %v, want 0", op)
	}
	tr.AdvanceEnterExit(0.05)
	if op := box.EffectOpacity(); op <= 0 || op >= 1 {
		t.Fatalf("halfway opacity = %v", op)
	}
	tr.AdvanceEnterExit(0.06)
	if op := box.EffectOpacity(); op != 1 {
		t.Fatalf("after in opacity = %v, want 1", op)
	}
}

// TestEnterExitInitialIsStill keeps the first frame quiet: a node that starts
// visible does not play its in effect.
func TestEnterExitInitialIsStill(t *testing.T) {
	tr, box := enterExitTree(t)
	tr.AdvanceEnterExit(0.05)
	if op := box.EffectOpacity(); op != 1 {
		t.Fatalf("opacity = %v, want no effect", op)
	}
}

// TestEnterExitReversesFromTheCurrentFrame checks that showing a node halfway
// through its out continues from what the screen shows instead of jumping.
func TestEnterExitReversesFromTheCurrentFrame(t *testing.T) {
	tr, box := enterExitTree(t)
	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.05)
	mid := box.EffectOpacity()

	box.SetVisible(true)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	if op := box.EffectOpacity(); op != mid {
		t.Fatalf("reversal starts at %v, want the current %v", op, mid)
	}
	tr.AdvanceEnterExit(0.06)
	if op := box.EffectOpacity(); op <= mid || op >= 1 {
		t.Fatalf("reversal opacity = %v, want between %v and 1", op, mid)
	}
	tr.AdvanceEnterExit(0.06)
	if op := box.EffectOpacity(); op != 1 {
		t.Fatalf("after reversal opacity = %v, want 1", op)
	}
}

// TestEnterExitFollowsIfArm covers the common design case: the effect sits on
// the element a condition shows and hides.
func TestEnterExitFollowsIfArm(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Column {
		if window.width > 500 {
			Column {
				id: wide
				in: fade {
					duration: 100ms
				}
			}
		} else {
			Text { text: "narrow" }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("wide")
	wide := n.(*Column)
	tr.SetViewport(400, 800)
	tr.ApplyExpressions()
	tr.SyncEnterExit()
	if wide.Visible() {
		t.Fatal("the wide arm is visible")
	}
	tr.SetViewport(600, 800)
	tr.ApplyExpressions()
	if !wide.Visible() {
		t.Fatal("the arm did not show")
	}
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	if op := wide.EffectOpacity(); op != 0 {
		t.Fatalf("arm opacity = %v, want the in start", op)
	}
}

func TestEnterExitFlyOffset(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Column {
		id: box
		out: fly {
			duration: 100ms
			x: 50
			y: 20
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	tr.SyncEnterExit()
	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.05)
	dx, dy := box.EffectOffset()
	if dx <= 0 || dy <= 0 {
		t.Fatalf("offset = %v,%v", dx, dy)
	}
}

// TestEnterExitSpaceFollowsVisibility: the layout box opens with the in and
// closes only after the out has finished.
func TestEnterExitSpaceFollowsVisibility(t *testing.T) {
	tr, box := enterExitTree(t)
	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.2)
	if got := box.LayoutSpace(); got != 1 {
		t.Fatalf("space before the shrink = %v", got)
	}
	tr.AdvanceSpace(0)
	tr.AdvanceSpace(0.05)
	if got := box.LayoutSpace(); got <= 0 || got >= 1 {
		t.Fatalf("space halfway through the shrink = %v", got)
	}
	tr.AdvanceSpace(0.06)
	if box.ee.space != 0 {
		t.Fatalf("space after the shrink = %v", box.ee.space)
	}
	if box.TakesSpace() {
		t.Fatal("the box still takes space after the shrink")
	}

	box.SetVisible(true)
	tr.SyncEnterExit()
	if got := box.LayoutSpace(); got != 0 {
		t.Fatalf("space at the start of the in = %v", got)
	}
	tr.AdvanceSpace(0)
	tr.AdvanceSpace(0.05)
	if got := box.LayoutSpace(); got <= 0 || got >= 1 {
		t.Fatalf("space halfway through the grow = %v", got)
	}
	tr.AdvanceSpace(0.06)
	if got := box.LayoutSpace(); got != 1 {
		t.Fatalf("space after the grow = %v", got)
	}
}

// TestEnterExitReopensSpaceWithoutIn: a node with only an out loses its room
// while leaving; showing it again before the room is gone must reopen it
// instead of leaving the node collapsed.
func TestEnterExitReopensSpaceWithoutIn(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Column {
		id: box

		out: fade {
			duration: 100ms
		}

		flip: 100ms

		Text { text: "x" }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	tr.SyncEnterExit()

	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.06)
	tr.AdvanceEnterExit(0.06)
	tr.AdvanceSpace(0)
	tr.AdvanceSpace(0.05)
	if s := box.LayoutSpace(); s <= 0 || s >= 1 {
		t.Fatalf("space halfway closed = %v", s)
	}

	box.SetVisible(true)
	tr.SyncEnterExit()
	if s := box.LayoutSpace(); s <= 0 || s >= 1 {
		t.Fatalf("space after showing again = %v, want the open share kept", s)
	}
	for i := 0; i < 3; i++ {
		tr.AdvanceSpace(0.05)
	}
	if s := box.LayoutSpace(); s != 1 {
		t.Fatalf("space after reopening = %v", s)
	}
	if !box.TakesSpace() {
		t.Fatal("the shown node does not take space")
	}
}

// TestEnterExitDelayedInWaits: an in with a delay keeps the row collapsed
// until the effect starts, then opens the room with it.
func TestEnterExitDelayedInWaits(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Column {
		id: box
		in: fade {
			duration: 100ms
			delay: 200ms
		}

		flip: 200ms
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	tr.SyncEnterExit()

	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0.2)
	box.SetVisible(true)
	tr.SyncEnterExit()
	if got := box.LayoutSpace(); got != 0 {
		t.Fatalf("space during the delay = %v, want 0", got)
	}
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.1)
	tr.AdvanceSpace(0)
	if got := box.LayoutSpace(); got != 0 {
		t.Fatalf("space before the delay ended = %v, want 0", got)
	}
	tr.AdvanceEnterExit(0.11)
	tr.AdvanceSpace(0)
	tr.AdvanceSpace(0.05)
	if got := box.LayoutSpace(); got <= 0 || got >= 1 {
		t.Fatalf("space after the delay = %v", got)
	}
	tr.AdvanceSpace(0.11)
	tr.AdvanceSpace(0.11)
	if got := box.LayoutSpace(); got != 1 {
		t.Fatalf("space at the end of the open = %v", got)
	}
}

// TestEnterExitNoFlipKeepsTheRoom: with no flip duration the node's room does
// not animate, whatever the effect's own duration is.
func TestEnterExitNoFlipKeepsTheRoom(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Column {
		id: box
		in: fade { duration: 200ms }
		out: fade { duration: 200ms }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	tr.SyncEnterExit()

	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.1)
	if got := box.LayoutSpace(); got != 1 {
		t.Fatalf("space during the out without a flip = %v, want 1", got)
	}
	tr.AdvanceEnterExit(0.11)
	if box.ee.leaving || box.ee.spaceActive {
		t.Fatal("an out without a flip left an animation running")
	}
	box.SetVisible(true)
	tr.SyncEnterExit()
	if got := box.LayoutSpace(); got != 1 {
		t.Fatalf("space after the in without a flip = %v, want 1", got)
	}
}

// TestEnterExitRoomTakesTheFlipDuration: the room opens and closes over the
// design's flip time, not over the effect's duration or a fixed default.
func TestEnterExitRoomTakesTheFlipDuration(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Column {
		id: box
		in: fade { duration: 50ms }
		out: fade { duration: 50ms }
		flip: 300ms
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	tr.SyncEnterExit()

	box.SetVisible(false)
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.06) // the out is over well before the room
	tr.AdvanceSpace(0)
	tr.AdvanceSpace(0.15)
	if s := box.LayoutSpace(); s <= 0 || s >= 1 {
		t.Fatalf("space halfway through a 300ms flip = %v", s)
	}
	tr.AdvanceSpace(0.16)
	if box.ee.space != 0 || box.TakesSpace() {
		t.Fatalf("space after a 300ms flip = %v, takesSpace = %v", box.ee.space, box.TakesSpace())
	}
}
