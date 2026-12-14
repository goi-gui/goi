package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestCommandPalettePaintsOverWindow: an open palette paints its field, rows
// and the page behind it, and a closed one paints no command labels.
func TestCommandPalettePaintsOverWindow(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Stack {
		width: 100%
		height: 100%
		Column { Text { text: "Under" } }
		CommandPalette { id: palette }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("palette")
	p := n.(*tree.CommandPalette)
	p.SetCommands(
		tree.Command{Label: "Open settings", Detail: "Preferences", Shortcut: "Ctrl+,"},
		tree.Command{Label: "Quit"},
	)
	layout.New(nil).Layout(tr.Root, 600, 480)
	l := &List{}
	l.Build(tr, 600, 480)
	if labelOp(l, "Open settings") != nil {
		t.Fatal("a closed palette painted its commands")
	}

	p.Open()
	l = &List{}
	l.Build(tr, 600, 480)
	if labelOp(l, "Under") == nil {
		t.Fatal("the palette hid the page behind it")
	}
	if labelOp(l, "Open settings") == nil || labelOp(l, "Quit") == nil {
		t.Fatal("the open palette did not paint its commands")
	}
	if labelOp(l, "Ctrl+,") == nil {
		t.Fatal("the shortcut hint was not painted")
	}
}

// TestCommandLayoutClampsToWindow: a small window still gives the panel one
// row, and RowAt maps the drawn rows back to their indexes.
func TestCommandLayoutClampsToWindow(t *testing.T) {
	lay := CommandLayoutOf(320, 400, 20)
	if lay.Rows < 1 || lay.Rows > CommandMaxRows {
		t.Fatalf("rows = %d", lay.Rows)
	}
	if lay.Panel.Y < 0 || lay.Panel.Y+lay.Panel.H > 400 {
		t.Fatalf("panel %+v escapes the window", lay.Panel)
	}
	if got := lay.RowAt(lay.List.Y + 5); got != 0 {
		t.Fatalf("RowAt top = %d, want 0", got)
	}
	if got := lay.RowAt(lay.List.Y + float64(lay.Rows)*lay.RowH + 1); got != -1 {
		t.Fatalf("RowAt below list = %d, want -1", got)
	}
}
