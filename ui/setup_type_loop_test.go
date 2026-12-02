package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

func TestInlineCapturesSetupTypeLoop(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`store App { pick func(code string) }
setup {
	type Lang struct { Code string }
	var languages = []Lang{{Code: "en"}}
}
Window {
	Column {
		for _, lang := range languages {
			Button { onClick: func() { store.App.pick(lang.Code) } }
		}
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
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
