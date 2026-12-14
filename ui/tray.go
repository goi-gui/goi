package ui

import (
	"fmt"
	"image"
	"image/draw"

	"github.com/goi-gui/goi/internal/platform"
)

// TrayItem is one row of a system tray menu. ID is delivered to the handler
// registered with Window.OnTray; Submenu nests more items; Checked draws a
// check mark; Disabled dims the row.
type TrayItem = platform.TrayItem

// ErrTrayUnsupported is returned by Window.SetTray where the platform has no
// system tray (Android, the browser, or a desktop without a tray host).
var ErrTrayUnsupported = platform.ErrTrayUnsupported

// SetTray installs or replaces the application's system tray icon and menu.
// The icon is a square bitmap, usually 22-64dp; the tooltip is shown on hover.
// Menu item clicks run handlers registered with OnTray on the UI goroutine.
// Calling SetTray again replaces the tray, which is how checked, disabled or
// label changes are refreshed. Passing a nil icon removes the tray.
//
// Tray support follows SDL3's tray implementation: macOS, Windows and Linux
// desktops with a StatusNotifier/tray host; Android and the browser return
// ErrTrayUnsupported. Call it from Bind or another UI-goroutine place.
func (w *Window) SetTray(icon image.Image, tooltip string, items []TrayItem) error {
	if w == nil || w.tree == nil {
		return fmt.Errorf("%w: no window", ErrTrayUnsupported)
	}
	if icon == nil {
		platform.ClearTray()
		return nil
	}
	pw := w.native()
	if pw == nil {
		return fmt.Errorf("%w: no native window", ErrTrayUnsupported)
	}
	bounds := icon.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return fmt.Errorf("%w: empty icon", ErrTrayUnsupported)
	}
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), icon, bounds.Min, draw.Src)
	return platform.SetTray(pw, platform.TrayIcon{
		Pix: rgba.Pix, W: rgba.Bounds().Dx(), H: rgba.Bounds().Dy(),
	}, tooltip, items, w.traySelected)
}

// ClearTray removes the system tray icon and menu, if one is installed.
func (w *Window) ClearTray() {
	if w == nil {
		return
	}
	platform.ClearTray()
}

// OnTray registers fn for the tray menu item with the given ID and returns an
// unsubscribe function. Bind clears registrations, so register handlers inside
// Bind together with SetTray.
func (w *Window) OnTray(id string, fn func()) (off func()) {
	if w == nil || id == "" || fn == nil {
		return func() {}
	}
	w.trayMu.Lock()
	if w.trayHandlers == nil {
		w.trayHandlers = map[string]func(){}
	}
	w.trayHandlers[id] = fn
	w.trayMu.Unlock()
	return func() {
		w.trayMu.Lock()
		if w.trayHandlers != nil {
			delete(w.trayHandlers, id)
		}
		w.trayMu.Unlock()
	}
}

// traySelected is the platform callback for a tray item click; like native
// menu clicks it queues the handler on the UI goroutine.
func (w *Window) traySelected(id string) {
	invoke := func() {
		w.trayMu.Lock()
		fn := w.trayHandlers[id]
		w.trayMu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if w != nil && w.app != nil {
		w.app.Post(invoke)
		return
	}
	invoke()
}
