//go:build js || wasip1

package platform

import "errors"

// ErrTrayUnsupported is returned where the operating system has no system tray.
var ErrTrayUnsupported = errors.New("goi: system tray is not supported on this platform")

// TrayIcon is one RGBA icon bitmap for the system tray.
type TrayIcon struct {
	Pix  []byte
	W, H int
}

// TrayItem is one row of a tray menu.
type TrayItem struct {
	ID        string
	Label     string
	Disabled  bool
	Checked   bool
	Separator bool
	Submenu   []TrayItem
}

// SetTray is not available in the browser.
func SetTray(win *Window, icon TrayIcon, tooltip string, items []TrayItem, onSelect func(string)) error {
	return ErrTrayUnsupported
}

// ClearTray is a no-op in the browser.
func ClearTray() {}

func destroyAllTrays() {}
