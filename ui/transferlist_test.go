package ui

import (
	"reflect"
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

func transferFixture(t *testing.T, extra string) (*interactor, *tree.TransferList) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		padding: 10
		TransferList {
			id:              t
			width:           360
			options:         ["Alpha", "Beta", "Gamma", "Delta"]
			selectedIndices: [3]
			`+extra+`
		}
	}
}`, 420, 400)
	n, ok := win.tree.ByID("t")
	if !ok {
		t.Fatal("no transfer list")
	}
	return in, n.(*tree.TransferList)
}

func TestTransferListClickMovesRows(t *testing.T) {
	in, tl := transferFixture(t, "")
	var picked []int
	tl.OnSelect(func(i int) { picked = append(picked, i) })
	box := absoluteRect(tl.Node())
	lay := tree.TransferLayoutOf(box, false)

	// Source rows at this point are Alpha(0), Beta(1), Gamma(2).
	clickAt(in, lay.SourceBody.X+40, lay.SourceBody.Y+tree.TransferRow*1.5)
	if tl.ActivePane != 0 || tl.SourceCursor != 1 {
		t.Fatalf("after source click: pane=%d cursor=%d, want 0/1", tl.ActivePane, tl.SourceCursor)
	}
	clickAt(in, lay.MoveToTarget.X+lay.MoveToTarget.W/2, lay.MoveToTarget.Y+lay.MoveToTarget.H/2)
	if got := tl.SelectedIndices(); !reflect.DeepEqual(got, []int{1, 3}) {
		t.Fatalf("selected = %v, want [1 3]", got)
	}
	if !reflect.DeepEqual(picked, []int{1}) {
		t.Fatalf("picked = %v, want [1]", picked)
	}
	if tl.SourceCursor != 2 || tl.TargetCursor != 1 {
		t.Fatalf("cursors = %d/%d, want 2/1", tl.SourceCursor, tl.TargetCursor)
	}

	// Target rows are now Beta(1), Delta(3); pick Beta and move it back.
	clickAt(in, lay.TargetBody.X+40, lay.TargetBody.Y+tree.TransferRow*0.5)
	if tl.ActivePane != 1 || tl.TargetCursor != 1 {
		t.Fatalf("after target click: pane=%d cursor=%d", tl.ActivePane, tl.TargetCursor)
	}
	clickAt(in, lay.MoveToSource.X+lay.MoveToSource.W/2, lay.MoveToSource.Y+lay.MoveToSource.H/2)
	if got := tl.SelectedIndices(); !reflect.DeepEqual(got, []int{3}) {
		t.Fatalf("selected after move back = %v, want [3]", got)
	}
	if !reflect.DeepEqual(picked, []int{1, 1}) {
		t.Fatalf("picked = %v, want [1 1]", picked)
	}
	if tl.SourceCursor != 1 || tl.TargetCursor != 3 {
		t.Fatalf("cursors after back = %d/%d, want 1/3", tl.SourceCursor, tl.TargetCursor)
	}
}

func TestTransferListKeyboardAndReadOnly(t *testing.T) {
	in, tl := transferFixture(t, "height: 200")
	var picked []int
	tl.OnSelect(func(i int) { picked = append(picked, i) })
	box := absoluteRect(tl.Node())
	lay := tree.TransferLayoutOf(box, false)
	// Click Alpha to focus the list and highlight the first source row.
	clickAt(in, lay.SourceBody.X+40, lay.SourceBody.Y+tree.TransferRow*0.5)
	if tl.SourceCursor != 0 {
		t.Fatalf("cursor = %d, want 0", tl.SourceCursor)
	}
	in.key(tree.KeyDown, tree.Mods{})
	if tl.SourceCursor != 1 {
		t.Fatalf("down cursor = %d, want 1", tl.SourceCursor)
	}
	in.key(tree.KeyUp, tree.Mods{})
	in.key(tree.KeyEnter, tree.Mods{})
	if got := tl.SelectedIndices(); !reflect.DeepEqual(got, []int{0, 3}) {
		t.Fatalf("selected after Enter = %v, want [0 3]", got)
	}
	if !reflect.DeepEqual(picked, []int{0}) {
		t.Fatalf("picked = %v, want [0]", picked)
	}
	// Right switches to the target pane; Down reaches Delta and Space moves it back.
	in.key(tree.KeyRight, tree.Mods{})
	if tl.ActivePane != 1 {
		t.Fatalf("pane = %d, want 1", tl.ActivePane)
	}
	in.key(tree.KeyEnd, tree.Mods{})
	if tl.TargetCursor != 3 {
		t.Fatalf("target cursor = %d, want 3", tl.TargetCursor)
	}
	in.key(tree.KeySpace, tree.Mods{})
	if got := tl.SelectedIndices(); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("selected after Space = %v, want [0]", got)
	}
	// Read-only freezes both pointer and keyboard transfers.
	tl.ReadOnly.Set(true)
	clickAt(in, lay.SourceBody.X+40, lay.SourceBody.Y+tree.TransferRow*0.5)
	clickAt(in, lay.MoveToTarget.X+lay.MoveToTarget.W/2, lay.MoveToTarget.Y+lay.MoveToTarget.H/2)
	in.key(tree.KeyEnter, tree.Mods{})
	if got := tl.SelectedIndices(); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("read-only changed selection to %v", got)
	}
}

func TestTransferListWheelScrollsPane(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		TransferList {
			id:      t
			width:   360
			options: ["A", "B", "C", "D", "E", "F", "G", "H", "I", "J"]
		}
	}
}`, 420, 400)
	n, _ := win.tree.ByID("t")
	tl := n.(*tree.TransferList)
	box := absoluteRect(tl)
	lay := tree.TransferLayoutOf(box, false)
	in.MouseMove(lay.SourceBody.X+40, lay.SourceBody.Y+40)
	in.Scroll(0, -1, false)
	if tl.SourceScroll != 1 {
		t.Fatalf("source scroll = %d, want 1", tl.SourceScroll)
	}
	in.Scroll(0, 1, false)
	if tl.SourceScroll != 0 {
		t.Fatalf("source scroll back = %d, want 0", tl.SourceScroll)
	}
}
