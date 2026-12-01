package tree

import "testing"

// TestStoreArgsConvertComposite checks the conversions a handler parameter
// uses: a slice, a string-keyed map and a design row that becomes a Go struct.
func TestStoreArgsConvertComposite(t *testing.T) {
	type row struct {
		Name string `goi:"Name"`
	}
	b := &Handlers{}
	var names []string
	if err := b.Set("slice", func(v []string) { names = v }); err != nil {
		t.Fatal(err)
	}
	if err := b.Call("slice", []any{[]any{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[1] != "b" {
		t.Fatalf("slice = %v", names)
	}

	counts := map[string]int{}
	if err := b.Set("map", func(v map[string]int) { counts = v }); err != nil {
		t.Fatal(err)
	}
	if err := b.Call("map", []any{map[string]any{"a": float64(3)}}); err != nil {
		t.Fatal(err)
	}
	if counts["a"] != 3 {
		t.Fatalf("map = %v", counts)
	}

	var got row
	if err := b.Set("row", func(v row) { got = v }); err != nil {
		t.Fatal(err)
	}
	if err := b.Call("row", []any{map[string]any{"Name": "Kaan"}}); err != nil {
		t.Fatal(err)
	}
	if got.Name != "Kaan" {
		t.Fatalf("row = %+v", got)
	}
}

// TestHandlerCallsAsValues: a store handler call feeds a property, a
// condition and a conditional, not only an event.
func TestHandlerCallsAsValues(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test { name() string open() bool }
Window { Column {
	Text { id: label text: store.Test.name() }
	if store.Test.open() {
		Text { id: shown text: "x" }
	}
	Text { id: sized height: conditional { store.Test.open(): 20 default: 10 } }
} }`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if err := tr.SetStoreHandler("Test.name", func() string { return "Kaan" }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.open", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	tr.ApplyExpressions()
	label, _ := tr.ByID("label")
	if v, _ := label.Base().PropValue("text"); v != "Kaan" {
		t.Fatalf("text = %#v", v)
	}
	shown, _ := tr.ByID("shown")
	if !shown.Base().Visible() {
		t.Fatal("a true handler call did not show the if arm")
	}
	sized, _ := tr.ByID("sized")
	if v, _ := sized.Base().PropValue("height"); v != float64(20) {
		t.Fatalf("height = %#v", v)
	}
}

// TestHandlerRangeFillsAfterBind: a range over a handler call is built after
// Bind registers the handler, because the tree is built before Bind runs.
func TestHandlerRangeFillsAfterBind(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test { rows() []string }
Window { Column { for _, v := range store.Test.rows() { Text { text: v } } } }`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if err := tr.SetStoreHandler("Test.rows", func() []string { return []string{"a", "b"} }); err != nil {
		t.Fatal(err)
	}
	tr.RefreshLoops()
	tr.ApplyExpressions()
	var texts []string
	for _, n := range tr.All() {
		if tx, ok := n.(*Text); ok && tx.Visible() {
			texts = append(texts, tx.Text.Get())
		}
	}
	if len(texts) != 2 || texts[0] != "a" || texts[1] != "b" {
		t.Fatalf("texts = %v", texts)
	}
}
