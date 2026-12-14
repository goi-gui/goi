package ui

import (
	"fmt"

	"github.com/goi-gui/goi/internal/platform"
)

// AppMenu is one top-level native application menu: a title and its items.
type AppMenu = platform.Menu

// AppMenuItem is one row of a native application menu. ID is delivered to the
// Window.OnMenu handler; Shortcut uses BindShortcut syntax such as "Mod+N" or
// "Ctrl+Shift+S"; Separator draws a rule; Submenu nests more items.
type AppMenuItem = platform.MenuItem

// ErrMenuUnsupported is returned by Window.SetAppMenu where no native
// application menu bar exists (Linux, Windows, Android, the browser). Use an
// in-app Menubar there, or check for this error and fall back.
var ErrMenuUnsupported = platform.ErrMenuUnsupported

// SetAppMenu installs the native application menu bar for this window. On
// macOS it builds NSMenu items through the Objective-C runtime (the first menu
// is the application menu with Quit; menu labels may contain "&" mnemonics on
// other systems when implemented). Handlers registered with OnMenu receive
// clicks by item ID. Calling it again replaces the menu, which is how checked
// and disabled items are refreshed.
//
// Call it from Bind (or any UI-goroutine code). The item callback runs on the
// UI goroutine. Where native menus are unavailable it returns
// ErrMenuUnsupported; the design can keep an in-app Menubar as a fallback.
func (w *Window) SetAppMenu(menus []AppMenu) error {
	if w == nil || w.tree == nil {
		return fmt.Errorf("%w: no window", ErrMenuUnsupported)
	}
	pw := w.native()
	if pw == nil {
		return fmt.Errorf("%w: no native window", ErrMenuUnsupported)
	}
	return platform.SetAppMenu(pw, menus, w.menuSelected)
}

// OnMenu registers fn for the native menu item with the given ID and returns
// an unsubscribe function. Bind clears registrations, so register handlers
// inside Bind together with SetAppMenu; the handler runs on the UI goroutine.
func (w *Window) OnMenu(id string, fn func()) (off func()) {
	if w == nil || id == "" || fn == nil {
		return func() {}
	}
	w.menuMu.Lock()
	if w.menuHandlers == nil {
		w.menuHandlers = map[string]func(){}
	}
	w.menuHandlers[id] = fn
	w.menuMu.Unlock()
	return func() {
		w.menuMu.Lock()
		if w.menuHandlers != nil {
			delete(w.menuHandlers, id)
		}
		w.menuMu.Unlock()
	}
}

// menuSelected is the platform callback for a native menu click. It queues the
// handler on the UI goroutine, so a menu action behaves like any other event
// and can change tree properties safely.
func (w *Window) menuSelected(id string) {
	invoke := func() {
		w.menuMu.Lock()
		fn := w.menuHandlers[id]
		w.menuMu.Unlock()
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
