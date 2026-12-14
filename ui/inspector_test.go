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
