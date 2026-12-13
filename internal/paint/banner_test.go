package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestBannerPaintsSeverityAndAction: the severity picks the icon and tints it,
// the supporting line sits under the label, and the action keeps its own box at
// the end that input can hit.
func TestBannerPaintsSeverityAndAction(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`
Window {
	Column {
		Banner {
			id:         b
			label:      "Update ready"
			supporting: "Restart to install it"
			action:     "Restart"
			variant:    warning
			width:      360
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("b")
	bn := n.(*tree.Banner)
	l := &List{}
	l.Build(tr, 400, 300)
	col := l.Theme.Colors

	if op := labelOp(l, "Update ready"); op == nil {
		t.Fatal("no label")
	}
	if op := labelOp(l, "Restart to install it"); op == nil {
		t.Fatal("no supporting line")
	}
	action := labelOp(l, "Restart")
	if action == nil {
		t.Fatal("no action")
	}
	if action.Color != col.Error {
		t.Errorf("warning action colour = %#x, want error %#x", action.Color, col.Error)
	}
	icon := false
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Kind == Text && op.Icon && op.Text == "warning" && op.Color == col.Error {
			icon = true
		}
	}
	if !icon {
		t.Error("the warning icon is missing or not tinted")
	}
	if bn.ActionRect.W <= 0 || !bn.ActionRect.Contains(bn.ActionRect.X+2, bn.ActionRect.Y+2) {
		t.Errorf("action rect is not pressable: %+v", bn.ActionRect)
	}
}
