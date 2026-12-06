package setup

import (
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/tree"
)

func TestInlinePropCaptureThroughFragment(t *testing.T) {
	fsys := fstest.MapFS{
		"stores/S.store.goi": {Data: []byte(`store S {
	rows []item
	OnOpen func(id string, title string)
}
type item struct { id string, title string }
`)},
		"Main.goi": {Data: []byte(`import Child "./Child.goi"
Window {
	Column {
		for _, row := range store.S.rows {
			Child { key: row.id onOpen: func(id string) { store.S.OnOpen(id, row.title) } }
		}
	}
}
`)},
		"Child.goi": {Data: []byte(`props { onOpen func(id string) }
Button { id: b label: "open" onClick: func() { props.onOpen("x") } }
`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("validate: %v", diag)
	}
	r, err := NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	var errs []error
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release, Error: func(e error) { errs = append(errs, e) }})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	var got []string
	if err := tr.SetStoreHandler("S.OnOpen", func(id, title string) { got = append(got, id+":"+title) }); err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("S", "rows", []any{map[string]any{"id": "a", "title": "A"}})
	var btn tree.Node
	tr.Walk(func(n tree.Node) {
		if btn == nil && n.Kind() == "Button" {
			btn = n
		}
	})
	if btn == nil {
		t.Fatal("no button")
	}
	btn.Base().Click.Emit(tree.ClickEvent{})
	tr.SetStoreData("S", "rows", []any{map[string]any{"id": "b", "title": "B"}})
	btn = nil
	tr.Walk(func(n tree.Node) {
		if btn == nil && n.Kind() == "Button" {
			btn = n
		}
	})
	if btn == nil {
		t.Fatal("no button after fill")
	}
	btn.Base().Click.Emit(tree.ClickEvent{})
	if len(got) != 2 || got[0] != "x:A" || got[1] != "x:B" {
		t.Fatalf("got %v", got)
	}
}
