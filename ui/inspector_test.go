package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestWindowInspectAt(t *testing.T) {
	_, win := reloadApp(t, `Window {
		background: #ffffffff
		Column {
			padding: 10
			Button { id: save label: "Save" width: 120 height: 40 }
			Text { id: hint text: "hello" }
		}
	}`)
	layout.New(textMeasurer{}).Layout(win.tree.Root, 300, 200)
	info, ok := win.InspectAt(30, 30)
	if !ok {
		t.Fatal("no node at button")
	}
	if info.Kind != "Button" || info.ID != "save" {
		t.Fatalf("info = %+v", info)
	}
	if info.Bounds != (tree.Rect{X: 10, Y: 10, W: 120, H: 40}) {
		t.Fatalf("bounds = %+v", info.Bounds)
	}
	if got := inspectLabel(&tree.Canvas{}, tree.Rect{W: 12.4, H: 8.6}); got != "Canvas  12×9" {
		t.Fatalf("label = %q", got)
	}
}

func TestShowInspectorState(t *testing.T) {
	a, w := reloadApp(t, `Window { background: #ffffffff }`)
	layout.New(textMeasurer{}).Layout(w.tree.Root, 100, 80)
	if a.Inspector() {
		t.Fatal("inspector starts on")
	}
	a.ShowInspector(true)
	if !a.Inspector() {
		t.Fatal("inspector did not turn on")
	}
	if a.showInspector != true || !a.needsFrame {
		t.Fatal("turning the inspector on did not request a frame")
	}
	info, ok := w.InspectAt(5, 5)
	if !ok || info.Kind != "Window" {
		t.Fatalf("root inspect = %+v ok=%v", info, ok)
	}
	a.ShowInspector(false)
	if a.Inspector() {
		t.Fatal("inspector did not turn off")
	}
}

// setDevBuild lets a test exercise both the release and development shortcut
// branches without rebuilding the package with different build tags.
func setDevBuild(t *testing.T, on bool) {
	t.Helper()
	old := devBuild
	devBuild = on
	t.Cleanup(func() { devBuild = old })
}

func TestInspectorShortcutToggles(t *testing.T) {
	setDevBuild(t, true)
	for _, tc := range []struct {
		name string
		mods tree.Mods
	}{
		{"ctrl", tree.Mods{Ctrl: true, Shift: true}},
		{"cmd", tree.Mods{Super: true, Shift: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, win, in := inputFixture(t, inputUI, 480, 320)
			field := MustByID[*TextField](win, "field")
			in.focus = field.M3()
			if a.Inspector() {
				t.Fatal("inspector starts on")
			}
			in.key(tree.KeyI, tc.mods)
			if !a.Inspector() {
				t.Fatal("shortcut did not turn the inspector on")
			}
			in.key(tree.KeyI, tc.mods)
			if a.Inspector() {
				t.Fatal("shortcut did not turn the inspector off")
			}
			in.key(tree.KeyI, tree.Mods{Ctrl: true})
			if a.Inspector() {
				t.Fatal("Ctrl+I without Shift toggled the inspector")
			}
			in.key(tree.KeyI, tree.Mods{Ctrl: true, Shift: true, Alt: true})
			if a.Inspector() {
				t.Fatal("a shortcut with Alt toggled the inspector")
			}
		})
	}
}

func TestInspectorShortcutCanBeOverridden(t *testing.T) {
	setDevBuild(t, true)
	a, win, in := inputFixture(t, inputUI, 480, 320)
	called := 0
	if err := win.BindShortcut("Mod+Shift+I", func() { called++ }); err != nil {
		t.Fatal(err)
	}
	in.key(tree.KeyI, tree.Mods{Ctrl: true, Shift: true})
	if a.Inspector() {
		t.Fatal("the inspector shortcut ran despite a matching BindShortcut")
	}
	if called != 1 {
		t.Fatalf("registered shortcut called %d times, want 1", called)
	}
}

func TestInspectorShortcutIsDisabledOutsideDevBuild(t *testing.T) {
	setDevBuild(t, false)
	a, _, in := inputFixture(t, inputUI, 480, 320)
	in.key(tree.KeyI, tree.Mods{Ctrl: true, Shift: true})
	if a.Inspector() {
		t.Fatal("the inspector shortcut ran outside a development build")
	}
}
