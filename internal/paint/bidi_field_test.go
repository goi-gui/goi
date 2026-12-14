package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func TestMixedBidiSelectionSpans(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		TextField { id: field width: 320 height: 56 }
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 200)
	n, _ := tr.ByID("field")
	c := n.(*tree.TextField).M3()
	c.Text.Set("abc مرحبا")
	c.Focused = true
	c.SelAnchor, c.Caret = 2, 6

	l := &List{}
	l.Build(tr, 400, 200)
	want := withAlpha(m3.Light().Colors.Primary, m3.SelectionOpacity)
	bands := 0
	for _, op := range l.Ops {
		if op.Kind == Fill && op.Color == want && op.Radius == [4]float32{2, 2, 2, 2} {
			bands++
		}
	}
	if bands != 2 {
		t.Fatalf("mixed selection bands = %d, want 2 (one per bidi run)\n%s", bands, l.Dump())
	}
}
