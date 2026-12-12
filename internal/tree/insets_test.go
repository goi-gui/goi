package tree

import "testing"

// TestAppInsetValues: app.statusBarHeight and app.navigationBarHeight read the
// system bars the platform reported, and a change asks for a new layout.
func TestAppInsetValues(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			id: sheet
			paddingTop: app.statusBarHeight
			paddingBottom: app.navigationBarHeight
			paddingLeft: app.safeAreaLeft
			paddingRight: app.safeAreaRight
			Text { text: formatf("%v/%v", app.statusBarHeight, app.navigationBarHeight) }
			Text { id: kb text: formatf("%v", app.keyboardHeight) }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetViewport(400, 800)
	tr.ApplyExpressions()
	sheet, ok := tr.Root.Children()[0].(*Column)
	if !ok {
		t.Fatalf("the root's child is %T", tr.Root.Children()[0])
	}
	if sheet.paddingTop.Get() != 0 || sheet.paddingBottom.Get() != 0 {
		t.Fatalf("before any report: %v/%v", sheet.paddingTop.Get(), sheet.paddingBottom.Get())
	}

	if !tr.Root.SetInsets(6, 24, 7, 48) {
		t.Fatal("the insets did not change")
	}
	if tr.Root.SetInsets(6, 24, 7, 48) {
		t.Fatal("the same insets reported a change")
	}
	tr.ApplyExpressions()
	if sheet.paddingTop.Get() != 24 || sheet.paddingBottom.Get() != 48 {
		t.Fatalf("padding = %v/%v, want 24/48", sheet.paddingTop.Get(), sheet.paddingBottom.Get())
	}
	if sheet.paddingLeft.Get() != 6 || sheet.paddingRight.Get() != 7 {
		t.Fatalf("side padding = %v/%v, want 6/7", sheet.paddingLeft.Get(), sheet.paddingRight.Get())
	}

	// The keyboard height is the eased inset the frame loop writes.
	tr.Root.SetKeyboard(120)
	tr.ApplyExpressions()
	for _, n := range tr.All() {
		if tx, ok := n.(*Text); ok && tx.ID() == "kb" && tx.Text.Get() != "120" {
			t.Fatalf("app.keyboardHeight = %q, want 120", tx.Text.Get())
		}
	}

	// The formatf text follows the same values.
	var got string
	for _, n := range tr.All() {
		if tx, ok := n.(*Text); ok && tx.ID() != "kb" {
			got = tx.Text.Get()
		}
	}
	if got != "24/48" {
		t.Fatalf("text = %q", got)
	}
}

// TestWindowBarIcons: the window property defaults to auto and accepts the two
// forced values.
func TestWindowBarIcons(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		barIcons: dark
		Text { text: "x" }
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if got := tr.Root.BarIcons.Get(); got != "dark" {
		t.Fatalf("barIcons = %q, want dark", got)
	}
	plain, _ := BuildSource([]byte(`Window { Text { text: "x" } }`), nil)
	if got := plain.Root.BarIcons.Get(); got != "auto" {
		t.Fatalf("default barIcons = %q, want auto", got)
	}
}
