//go:build !js

package platform

import (
	"errors"
	"runtime"
	"sync"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

// ErrTrayUnsupported is returned where the operating system has no system tray.
var ErrTrayUnsupported = errors.New("goi: system tray is not supported on this platform")

// TrayIcon is one RGBA icon bitmap for the system tray. Pix holds width*height
// pixels in R,G,B,A byte order.
type TrayIcon struct {
	Pix  []byte
	W, H int
}

// TrayItem is one row of a tray menu. A non-empty Submenu makes the row a
// submenu trigger; Checked draws a check box on a button; Disabled dims it.
type TrayItem struct {
	ID       string
	Label    string
	Disabled bool
	Checked  bool
	Submenu  []TrayItem
}

// SDL_TrayEntryFlags values from SDL_tray.h. The go-sdl3 bindings expose the
// type but not these constants yet.
const (
	trayEntryButton      = sdl.TrayEntryFlags(0x00000001)
	trayEntryCheckButton = sdl.TrayEntryFlags(0x00000002)
	trayEntrySubmenu     = sdl.TrayEntryFlags(0x00000004)
	trayEntryDisabled    = sdl.TrayEntryFlags(0x00000008)
	trayEntryChecked     = sdl.TrayEntryFlags(0x00000010)
)

type trayState struct {
	tray      *sdl.Tray
	surface   *sdl.Surface
	pixels    []byte
	callbacks []sdl.TrayCallback
}

var (
	trayMu      sync.Mutex
	currentTray *trayState
)

// SetTray installs or replaces the process's system tray icon and menu. SDL
// requires the video subsystem, which exists once a window has been created.
func SetTray(win *Window, icon TrayIcon, tooltip string, items []TrayItem, onSelect func(string)) error {
	if runtime.GOOS == "android" {
		return ErrTrayUnsupported
	}
	if icon.W <= 0 || icon.H <= 0 || len(icon.Pix) < icon.W*icon.H*4 {
		return errors.New("goi: tray icon needs a non-empty RGBA bitmap")
	}
	if err := loadSDL(); err != nil {
		return err
	}
	if !videoStarted {
		if err := sdlStartVideo(); err != nil {
			return err
		}
	}
	// SDL_CreateSurfaceFrom keeps a pointer to the pixel slice; retain it in
	// the tray state until the tray and surface are destroyed.
	pixels := make([]byte, len(icon.Pix))
	copy(pixels, icon.Pix)
	surface, err := sdl.CreateSurfaceFrom(icon.W, icon.H, sdl.PIXELFORMAT_ABGR8888, pixels, icon.W*4)
	if err != nil {
		return err
	}
	tray := sdl.CreateTray(surface, tooltip)
	if tray == nil {
		surface.Destroy()
		return errors.New("goi: could not create system tray")
	}
	st := &trayState{tray: tray, surface: surface, pixels: pixels}
	if len(items) > 0 {
		menu := tray.CreateMenu()
		if menu == nil {
			tray.Destroy()
			surface.Destroy()
			return errors.New("goi: could not create system tray menu")
		}
		addTrayItems(menu, items, onSelect, st)
	}
	sdl.UpdateTrays()

	trayMu.Lock()
	old := currentTray
	currentTray = st
	trayMu.Unlock()
	if old != nil {
		destroyTrayState(old)
		sdl.UpdateTrays()
	}
	return nil
}

func addTrayItems(menu *sdl.TrayMenu, items []TrayItem, onSelect func(string), st *trayState) {
	for _, item := range items {
		flags := trayEntryButton
		if len(item.Submenu) > 0 {
			flags = trayEntrySubmenu
		} else {
			if item.Checked {
				flags |= trayEntryCheckButton | trayEntryChecked
			}
		}
		if item.Disabled {
			flags |= trayEntryDisabled
		}
		entry := menu.InsertEntryAt(-1, item.Label, flags)
		if entry == nil {
			continue
		}
		if len(item.Submenu) > 0 {
			if sub := sdl.CreateTraySubmenu(entry); sub != nil {
				addTrayItems(sub, item.Submenu, onSelect, st)
			}
			continue
		}
		if item.ID != "" && onSelect != nil {
			id := item.ID
			cb := sdl.NewTrayCallback(func(*sdl.TrayEntry) { onSelect(id) })
			st.callbacks = append(st.callbacks, cb)
			entry.SetCallback(cb)
		}
	}
}

// ClearTray removes the system tray icon and menu, if one is installed.
func ClearTray() {
	trayMu.Lock()
	old := currentTray
	currentTray = nil
	trayMu.Unlock()
	if old != nil {
		destroyTrayState(old)
		sdl.UpdateTrays()
	}
}

func destroyTrayState(st *trayState) {
	if st == nil {
		return
	}
	if st.tray != nil {
		st.tray.Destroy()
		st.tray = nil
	}
	if st.surface != nil {
		st.surface.Destroy()
		st.surface = nil
	}
}

func destroyAllTrays() { ClearTray() }
