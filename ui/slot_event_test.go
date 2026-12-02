package ui

import (
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/tree"
)

func TestSlotLoopCapturesStoreRow(t *testing.T) {
	fsys := fstest.MapFS{
		"Main.goi": {Data: []byte(`import Part "./Part.goi"
Window { Column { Part {} } }`)},
		"Part.goi": {Data: []byte(`store App {
	rows []row
	pick func(code string)
}
type row struct { code string }
Popover {
	$popover {
		Column {
			for _, row := range store.App.rows {
				Button {
					label: "row"
					onClick: func() { store.App.pick(row.code) }
				}
			}
		}
	}
	Button { label: "Open" }
}`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	tr.SetStoreData("App", "rows", []any{map[string]any{"code": "en"}})
	var got []string
	if err := tr.SetStoreHandler("App.pick", func(code string) { got = append(got, code) }); err != nil {
		t.Fatal(err)
	}
	for _, n := range tr.All() {
		if n.Kind() == "Button" {
			n.Base().Click.Emit(tree.ClickEvent{})
		}
	}
	if err := tr.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "en" {
		t.Fatalf("picked = %v", got)
	}
}
