package tree

import (
	"reflect"
	"testing"
)

func TestTransferListMovesAndNormalizes(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		TransferList {
			id:              t
			options:         ["Inbox", "Drafts", "Sent", "Archive"]
			selectedIndices: [1, 3, 9, 1]
			sourceLabel:     "From"
			targetLabel:     "To"
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("t")
	tl := n.(*TransferList)
	if tl.SourceLabel.Get() != "From" || tl.TargetLabel.Get() != "To" {
		t.Fatalf("labels = %q/%q", tl.SourceLabel.Get(), tl.TargetLabel.Get())
	}
	if got := tl.SelectedIndices(); !reflect.DeepEqual(got, []int{1, 3}) {
		t.Fatalf("selected = %v, want [1 3]", got)
	}
	if got := tl.SourceIndices(); !reflect.DeepEqual(got, []int{0, 2}) {
		t.Fatalf("source = %v, want [0 2]", got)
	}
	if got := tl.SelectedValues(); !reflect.DeepEqual(got, []string{"Drafts", "Archive"}) {
		t.Fatalf("values = %v", got)
	}
	sem, ok := tl.Base().Semantic()
	if !ok || sem.Role != "listbox" || sem.Value != "Drafts, Archive" {
		t.Fatalf("semantic = %+v ok=%v", sem, ok)
	}
	var picked []int
	tl.OnSelect(func(i int) { picked = append(picked, i) })
	if !tl.MoveToTarget(0) {
		t.Fatal("MoveToTarget(0) refused")
	}
	if tl.MoveToTarget(0) {
		t.Fatal("moving an already selected option was accepted")
	}
	if tl.MoveToSource(1) == false {
		t.Fatal("MoveToSource(1) refused")
	}
	if got := tl.SelectedIndices(); !reflect.DeepEqual(got, []int{0, 3}) {
		t.Fatalf("selected after moves = %v, want [0 3]", got)
	}
	if !reflect.DeepEqual(picked, []int{0, 1}) {
		t.Fatalf("picked = %v, want [0 1]", picked)
	}
	tl.SourceCursor = 2
	if !tl.CanMoveToTarget() {
		t.Fatal("source cursor 2 should be movable")
	}
	tl.TargetCursor = 2
	if tl.CanMoveToSource() {
		t.Fatal("target cursor 2 is not selected")
	}
}

func TestTransferListGeometryRTL(t *testing.T) {
	r := Rect{W: 400, H: 236}
	ltr := TransferLayoutOf(r, false)
	if ltr.SourcePane.X != 0 || ltr.SourcePane.W != 168 || ltr.TargetPane.X != 232 {
		t.Fatalf("ltr panes = %+v / %+v", ltr.SourcePane, ltr.TargetPane)
	}
	if ltr.Rows != 5 {
		t.Fatalf("rows = %d, want 5", ltr.Rows)
	}
	if ltr.MoveToTarget.X != 180 || ltr.MoveToTarget.Y != 92 ||
		ltr.MoveToSource.Y != 140 {
		t.Fatalf("buttons = %+v / %+v", ltr.MoveToTarget, ltr.MoveToSource)
	}
	rtl := TransferLayoutOf(r, true)
	if rtl.SourcePane.X != 232 || rtl.TargetPane.X != 0 {
		t.Fatalf("rtl panes = %+v / %+v", rtl.SourcePane, rtl.TargetPane)
	}
}
