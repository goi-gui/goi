package ui

import (
	"errors"
	"image"
	"image/color"
	"testing"
)

func TestTrayUnsupportedWithoutNativeWindow(t *testing.T) {
	icon := image.NewRGBA(image.Rect(0, 0, 24, 24))
	icon.SetRGBA(1, 1, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var nilWin *Window
	if err := nilWin.SetTray(icon, "tip", nil); !errors.Is(err, ErrTrayUnsupported) {
		t.Fatalf("nil window SetTray = %v, want ErrTrayUnsupported", err)
	}
	_, win := reloadApp(t, `Window { }`)
	err := win.SetTray(icon, "tip", []TrayItem{{ID: "show", Label: "Show"}})
	if !errors.Is(err, ErrTrayUnsupported) {
		t.Fatalf("headless SetTray = %v, want ErrTrayUnsupported", err)
	}
	if err := win.SetTray(nil, "", nil); err != nil {
		t.Fatalf("nil icon should clear the tray: %v", err)
	}
	if off := nilWin.OnTray("x", func() {}); off == nil {
		t.Fatal("nil window OnTray returned a nil unsubscribe")
	} else {
		off()
	}
}

func TestTrayHandlersQueueAndClearOnBind(t *testing.T) {
	_, win := reloadApp(t, `Window { }`)
	var got []string
	off := win.OnTray("show", func() { got = append(got, "show") })
	win.traySelected("show")
	win.app.drainPosted()
	if len(got) != 1 || got[0] != "show" {
		t.Fatalf("tray handler calls = %v, want [show]", got)
	}
	off()
	win.traySelected("show")
	win.app.drainPosted()
	if len(got) != 1 {
		t.Fatalf("unsubscribed tray handler ran: %v", got)
	}
	win.OnTray("prefs", func() { got = append(got, "prefs") })
	if err := win.Bind(nil); err != nil {
		t.Fatal(err)
	}
	win.traySelected("prefs")
	win.app.drainPosted()
	if len(got) != 1 {
		t.Fatalf("Bind did not clear tray handlers: %v", got)
	}
}
