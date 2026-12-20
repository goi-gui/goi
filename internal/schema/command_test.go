package schema

import (
	"strings"
	"testing"
)

// TestCommandChildRules covers the palette authoring element: Command belongs
// only inside a CommandPalette, ids are optional, props accept expressions and
// run takes a function value.
func TestCommandChildRules(t *testing.T) {
	src := `store App {
	title  string
	onPick func()
}
Window {
	CommandPalette {
		Command {
			id:       settings
			label:    store.App.title
			detail:   "Change preferences"
			icon:     settings
			shortcut: "Ctrl+,"
			keywords: "prefs"
			run:      store.App.onPick
		}
		Command {
			label: t("home")
			run:   func() { router.reset("/") }
		}
	}
}`
	if _, diag := validate(t, src); !diag.Empty() {
		t.Fatalf("valid Command children rejected: %v", diag)
	}

	bad := []struct {
		src  string
		want string
	}{
		{`Window { Command { label: "x" } }`, "direct child of a CommandPalette"},
		{`Window { CommandPalette { Text { text: "x" } } }`, "each one is a Command"},
		{`Window { CommandPalette { Column { } } }`, "each one is a Command"},
		{`Window { CommandPalette { Command { label: "x" run: "not a handler" } } }`, "expects a function value"},
		{`Window { CommandPalette { Command { label: "x" run: store.App.onPick() } } }`, "takes a function value"},
	}
	for _, tc := range bad {
		_, diag := validate(t, tc.src)
		if diag.Empty() || !strings.Contains(diag.Error(), tc.want) {
			t.Errorf("got %v, want %q", diag, tc.want)
		}
	}
}
