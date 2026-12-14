package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestOTPFieldPaintsCells: the digits sit in the cells and the supporting line
// is drawn under the row.
func TestOTPFieldPaintsCells(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		OTPField {
			id:         code
			length:     4
			value:      "12"
			supporting: "Six digits"
			width:      240
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 200)
	l := &List{}
	l.Build(tr, 320, 200)
	if labelOp(l, "1") == nil || labelOp(l, "2") == nil {
		t.Fatal("the code digits are missing")
	}
	if labelOp(l, "Six digits") == nil {
		t.Fatal("the supporting line is missing")
	}
	n, _ := tr.ByID("code")
	of := n.(*tree.OTPField)
	cells := of.Cells(TextFieldBox(tree.Rect{X: of.Bounds().X, Y: of.Bounds().Y, W: of.Bounds().W, H: of.Bounds().H}, true))
	if len(cells) != 4 {
		t.Fatalf("cells = %d, want 4", len(cells))
	}
	op := labelOp(l, "1")
	if float64(op.Rect[0]) < cells[0].X || float64(op.Rect[0]+op.Rect[2]) > cells[0].Right() {
		t.Fatalf("digit 1 at %v is outside its cell %v", op.Rect, cells[0])
	}
}
