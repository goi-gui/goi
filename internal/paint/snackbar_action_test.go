package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestSnackbarActionPaints: the action label sits at the end in the inverse
// primary role, the message gets the width left over, and the rect input uses
// to hit the action covers the label.
func TestSnackbarActionPaints(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`
Window {
	Column {
		Snackbar {
			id:     s
			label:  "Message deleted"
			action: "Undo"
			width:  320
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("s")
	sn := n.(*tree.Snackbar)
	l := &List{}
	l.Build(tr, 400, 300)

	var action, message *Op
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Kind != Text || op.Icon {
			continue
		}
		switch op.Text {
		case "Undo":
			action = op
		case "Message deleted":
			message = op
		}
	}
	if action == nil {
		t.Fatal("the action label was not painted")
	}
	if action.Color != l.Theme.Colors.InversePrimary {
		t.Errorf("action colour = %#x, want inverse primary %#x", action.Color, l.Theme.Colors.InversePrimary)
	}
	if message == nil {
		t.Fatal("the message was not painted")
	}
	// The two boxes must not overlap: the message stops before the action.
	messageRight := float64(message.Rect[0] + message.Rect[2])
	if messageRight > float64(sn.ActionRect.X)+0.5 {
		t.Errorf("the message runs into the action: %v vs %v", messageRight, sn.ActionRect.X)
	}
	if sn.ActionRect.W <= 0 || !sn.ActionRect.Contains(sn.ActionRect.X+2, sn.ActionRect.Y+2) {
		t.Errorf("action rect is not pressable: %+v", sn.ActionRect)
	}
}

// TestSnackbarWithoutActionHasNoHitArea: a message with no action is not a
// button, so the input layer leaves it alone.
func TestSnackbarWithoutAction(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`
Window {
	Column {
		Snackbar { id: s label: "Saved" width: 320 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("s")
	sn := n.(*tree.Snackbar)
	l := &List{}
	l.Build(tr, 400, 300)
	if sn.ActionRect.W != 0 {
		t.Errorf("a snackbar with no action has a hit rect: %+v", sn.ActionRect)
	}
}
