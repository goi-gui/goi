package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

// TestSnackbarActionRunsTheHandler: onAction carries the action label, which is
// what an Undo in a snackbar needs.
func TestSnackbarActionRunsTheHandler(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`store S { onUndo func(value string) }
Window {
	Snackbar {
		id:       s
		label:    "Deleted"
		action:   "Undo"
		onAction: store.S.onUndo
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr, err := tree.Build(f, &tree.Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	if err := tr.SetStoreHandler("S.onUndo", func(v string) { got = v }); err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("s")
	if !ok {
		t.Fatal("no snackbar")
	}
	n.(*tree.Snackbar).ActionClick.Emit("Undo")
	if got != "Undo" {
		t.Fatalf("the action handler got %q, want the label", got)
	}
}

// TestBannerActionRunsTheHandler: a banner's action reports itself the way a
// snackbar's does, with the label as the payload.
func TestBannerActionRunsTheHandler(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`store S { onRestart func(value string) }
Window {
	Banner {
		id:       b
		label:    "Update ready"
		action:   "Restart"
		onAction: store.S.onRestart
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr, err := tree.Build(f, &tree.Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	if err := tr.SetStoreHandler("S.onRestart", func(v string) { got = v }); err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no banner")
	}
	n.(*tree.Banner).ActionClick.Emit("Restart")
	if got != "Restart" {
		t.Fatalf("the banner handler got %q, want the label", got)
	}
}
