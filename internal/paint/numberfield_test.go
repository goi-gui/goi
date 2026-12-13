package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestNumberFieldPaintsValueAndSteppers: the value is drawn from the model and
// the two stepper chevrons sit in the trailing column.
func TestNumberFieldPaintsValueAndSteppers(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		NumberField {
			id:    n
			label: "Quantity"
			value: 3
			width: 240
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 200)
	l := &List{}
	l.Build(tr, 320, 200)
	if labelOp(l, "3") == nil {
		t.Fatal("the value is not painted")
	}
	if !accordionHasIcon(l, "keyboard_arrow_up") || !accordionHasIcon(l, "keyboard_arrow_down") {
		t.Fatal("the stepper chevrons are missing")
	}

	n, _ := tr.ByID("n")
	nf := n.(*tree.NumberField)
	nf.Value.Set(42)
	layout.New(nil).Layout(tr.Root, 320, 200)
	l = &List{}
	l.Build(tr, 320, 200)
	if labelOp(l, "42") == nil {
		t.Fatal("a Go value change did not reach the field text")
	}
}
