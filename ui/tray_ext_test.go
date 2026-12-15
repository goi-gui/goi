package ui

import (
	"image"
	"image/color"
	"testing"
)

func TestTraySeparatorAndIconHelpers(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.SetRGBA(0, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 0, G: 0, B: 0, A: 0})
	up := upscaleTrayIcon(src, 2)
	if up.Bounds().Dx() != 4 || up.Bounds().Dy() != 4 {
		t.Fatalf("upscaled size = %v", up.Bounds())
	}
	if up.RGBAAt(0, 0).R != 255 || up.RGBAAt(3, 3).A != 0 {
		t.Errorf("upscaled pixels = %v %v", up.RGBAAt(0, 0), up.RGBAAt(3, 3))
	}
	applyTemplateTrayIcon(up)
	p := up.RGBAAt(0, 0)
	if p.R != 0 || p.G != 0 || p.B != 0 || p.A != 255 {
		t.Errorf("template pixel = %+v", p)
	}
	cl := cloneRGBA(up)
	up.SetRGBA(1, 1, color.RGBA{A: 1})
	if cl.RGBAAt(1, 1).A == 1 {
		t.Error("clone aliases source")
	}
	if got := upscaleTrayIcon(src, 1); got != src {
		t.Error("factor 1 changed icon")
	}
}

func TestTrayRuntimeUpdateRequiresIcon(t *testing.T) {
	_, win := reloadApp(t, `Window { }`)
	if err := win.UpdateTrayMenu([]TrayItem{{ID: "a", Label: "A"}}); err == nil {
		t.Error("UpdateTrayMenu without icon succeeded")
	}
	if err := win.SetTrayIcon(image.NewRGBA(image.Rect(0, 0, 4, 4))); err == nil {
		t.Error("SetTrayIcon without icon succeeded")
	}
	win.ClearTray()
}
