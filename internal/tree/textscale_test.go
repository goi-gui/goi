package tree

import "testing"

// TestAppTextScale: the phone's font-size setting reads as a number a design can
// size its type from, and 1 is the default.
func TestAppTextScale(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Text { id: label text: formatf("%v", app.textScale) fontSize: 16 * app.textScale }
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetViewport(400, 800)
	if tr.TextScale() != 1 {
		t.Fatalf("default text scale = %v, want 1", tr.TextScale())
	}
	tr.SetTextScale(1.3)
	tr.ApplyExpressions()
	var got string
	for _, n := range tr.All() {
		if tx, ok := n.(*Text); ok {
			got = tx.Text.Get()
			if tx.FontSize.Get() != 20.8 {
				t.Fatalf("fontSize = %v, want 20.8", tx.FontSize.Get())
			}
		}
	}
	if got != "1.3" {
		t.Fatalf("app.textScale = %q", got)
	}
}
