//go:build windows

package platform

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

// Windows native menu bar through user32 and a comctl32 window subclass. cgo
// is not needed: the DLL procs are called through syscall.

var (
	user32              = syscall.NewLazyDLL("user32.dll")
	comctl32            = syscall.NewLazyDLL("comctl32.dll")
	procCreateMenu      = user32.NewProc("CreateMenu")
	procCreatePopupMenu = user32.NewProc("CreatePopupMenu")
	procAppendMenuW     = user32.NewProc("AppendMenuW")
	procSetMenu         = user32.NewProc("SetMenu")
	procDrawMenuBar     = user32.NewProc("DrawMenuBar")
	procDestroyMenu     = user32.NewProc("DestroyMenu")
	procGetKeyState     = user32.NewProc("GetKeyState")
	procSetSubclass     = comctl32.NewProc("SetWindowSubclass")
	procDefSubclassProc = comctl32.NewProc("DefSubclassProc")
	procRemoveSubclass  = comctl32.NewProc("RemoveWindowSubclass")
)

const (
	wmCommand    = 0x0111
	wmKeyDown    = 0x0100
	wmSysKeyDown = 0x0104
	wmNcDestroy  = 0x0082

	mfPopup     = 0x00000010
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001
	mfChecked   = 0x00000008

	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12
	vkLWin    = 0x5B
	vkRWin    = 0x5C
)

type windowsShortcut struct {
	key  string
	mods uint8
	id   string
}

type windowsMenuState struct {
	mu        sync.Mutex
	hwnd      uintptr
	menus     map[uintptr]uintptr
	callback  func(string)
	commands  map[uint32]string
	shortcuts []windowsShortcut
	nextCmd   uint32
	proc      uintptr
}

var winMenu windowsMenuState

func init() {
	winMenu.proc = syscall.NewCallback(windowsMenuSubclassProc)
	winMenu.menus = map[uintptr]uintptr{}
	winMenu.commands = map[uint32]string{}
}

func windowsHWND(win *Window) uintptr {
	if win == nil || win.win == nil {
		return 0
	}
	props, err := (*sdl.Window)(win.win).Properties()
	if err != nil {
		return 0
	}
	return uintptr(props.PointerProperty(sdl.PROP_WINDOW_WIN32_HWND_POINTER))
}

func windowsMenuFlags(it MenuItem) uintptr {
	if it.Separator {
		return mfSeparator
	}
	var flags uintptr
	if it.Disabled {
		flags |= mfGrayed
	}
	if it.Checked {
		flags |= mfChecked
	}
	return flags
}

func windowsAppendMenu(menu uintptr, flags, id uintptr, label string) error {
	var text uintptr
	var p *uint16
	if label != "" {
		var err error
		p, err = syscall.UTF16PtrFromString(label)
		if err != nil {
			return err
		}
		text = uintptr(unsafe.Pointer(p))
	}
	r, _, err := procAppendMenuW.Call(menu, flags, id, text)
	runtime.KeepAlive(p)
	if r == 0 {
		return fmt.Errorf("AppendMenuW: %w", err)
	}
	return nil
}

func windowsMenuItemText(it MenuItem) string {
	if it.Shortcut == "" {
		return it.Label
	}
	return it.Label + "\t" + it.Shortcut
}

func windowsBuildBar(menus []Menu, st *windowsMenuState) (uintptr, error) {
	bar, _, _ := procCreateMenu.Call()
	if bar == 0 {
		return 0, errors.New("CreateMenu failed")
	}
	for _, m := range menus {
		sub, err := windowsBuildMenu(m.Items, st)
		if err != nil {
			procDestroyMenu.Call(bar)
			return 0, err
		}
		if err := windowsAppendMenu(bar, mfPopup, sub, m.Label); err != nil {
			procDestroyMenu.Call(sub)
			procDestroyMenu.Call(bar)
			return 0, err
		}
	}
	return bar, nil
}

func windowsBuildMenu(items []MenuItem, st *windowsMenuState) (uintptr, error) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return 0, errors.New("CreateMenu failed")
	}
	for _, it := range items {
		if it.Separator || (it.Label == "" && len(it.Submenu) == 0) {
			if err := windowsAppendMenu(menu, mfSeparator, 0, ""); err != nil {
				procDestroyMenu.Call(menu)
				return 0, err
			}
			continue
		}
		if len(it.Submenu) > 0 {
			sub, err := windowsBuildMenu(it.Submenu, st)
			if err != nil {
				procDestroyMenu.Call(menu)
				return 0, err
			}
			if err := windowsAppendMenu(menu, mfPopup|windowsMenuFlags(it), sub, it.Label); err != nil {
				procDestroyMenu.Call(sub)
				procDestroyMenu.Call(menu)
				return 0, err
			}
			continue
		}
		var cmd uintptr
		if it.ID != "" {
			st.nextCmd++
			cmd = uintptr(st.nextCmd)
			st.commands[st.nextCmd] = it.ID
			if k, mods, ok := ParseMenuShortcut(it.Shortcut); ok {
				st.shortcuts = append(st.shortcuts, windowsShortcut{key: k, mods: mods, id: it.ID})
			}
		}
		if err := windowsAppendMenu(menu, windowsMenuFlags(it), cmd, windowsMenuItemText(it)); err != nil {
			procDestroyMenu.Call(menu)
			return 0, err
		}
	}
	return menu, nil
}

// SetAppMenu builds a Win32 menu bar and installs it on the SDL window's HWND.
// A subclass intercepts WM_COMMAND and the menu shortcuts; menu handlers run on
// the UI thread through the Window callback.
func SetAppMenu(win *Window, menus []Menu, onSelect func(string)) error {
	hwnd := windowsHWND(win)
	if hwnd == 0 {
		return fmt.Errorf("%w: no Win32 window handle", ErrMenuUnsupported)
	}
	winMenu.mu.Lock()
	winMenu.hwnd = hwnd
	winMenu.callback = onSelect
	winMenu.commands = map[uint32]string{}
	winMenu.shortcuts = nil
	winMenu.nextCmd = 0
	bar, err := windowsBuildBar(menus, &winMenu)
	winMenu.mu.Unlock()
	if err != nil {
		return err
	}
	if winMenu.proc != 0 && winMenu.hwnd != 0 {
		// SetWindowSubclass fails if it is already installed; that is fine.
		procSetSubclass.Call(hwnd, winMenu.proc, 1, 0)
	}
	if len(menus) == 0 {
		procSetMenu.Call(hwnd, 0)
		procDestroyMenu.Call(bar)
		procDrawMenuBar.Call(hwnd)
		return nil
	}
	r, _, err2 := procSetMenu.Call(hwnd, bar)
	if r == 0 {
		procDestroyMenu.Call(bar)
		return fmt.Errorf("SetMenu: %w", err2)
	}
	winMenu.mu.Lock()
	if old := winMenu.menus[hwnd]; old != 0 {
		procDestroyMenu.Call(old)
	}
	winMenu.menus[hwnd] = bar
	winMenu.mu.Unlock()
	procDrawMenuBar.Call(hwnd)
	return nil
}

func windowsKeyDown(vk uintptr) bool {
	r, _, _ := procGetKeyState.Call(vk)
	return r&0x8000 != 0
}

func windowsVKFor(key string) uintptr {
	if len(key) == 1 {
		c := key[0]
		if c >= 'A' && c <= 'Z' {
			return uintptr(c)
		}
		if c >= '0' && c <= '9' {
			return uintptr(c)
		}
	}
	switch key {
	case "Enter":
		return 0x0D
	case "Escape":
		return 0x1B
	case "Tab":
		return 0x09
	case "Space":
		return 0x20
	case "Backspace":
		return 0x08
	case "Delete":
		return 0x2E
	case "Left":
		return 0x25
	case "Up":
		return 0x26
	case "Right":
		return 0x27
	case "Down":
		return 0x28
	}
	if strings.HasPrefix(key, "F") && len(key) >= 2 {
		n := 0
		for _, r := range key[1:] {
			if r < '0' || r > '9' {
				return 0
			}
			n = n*10 + int(r-'0')
		}
		if n >= 1 && n <= 12 {
			return uintptr(0x70 + n - 1)
		}
	}
	return 0
}

func windowsMenuShortcutFor(vk uintptr) string {
	ctrl := windowsKeyDown(vkControl)
	alt := windowsKeyDown(vkMenu)
	shift := windowsKeyDown(vkShift)
	super := windowsKeyDown(vkLWin) || windowsKeyDown(vkRWin)
	winMenu.mu.Lock()
	defer winMenu.mu.Unlock()
	for _, sc := range winMenu.shortcuts {
		if windowsVKFor(sc.key) != vk {
			continue
		}
		wantCtrl := sc.mods&(MenuModMod|MenuModCtrl) != 0
		wantAlt := sc.mods&MenuModAlt != 0
		wantShift := sc.mods&MenuModShift != 0
		wantSuper := sc.mods&MenuModSuper != 0
		if ctrl == wantCtrl && alt == wantAlt && shift == wantShift && super == wantSuper {
			return sc.id
		}
	}
	return ""
}

func windowsMenuCommand(id string) {
	winMenu.mu.Lock()
	cb := winMenu.callback
	winMenu.mu.Unlock()
	if cb != nil && id != "" {
		cb(id)
	}
}

func windowsMenuSubclassProc(hwnd, msg, wparam, lparam, id, ref uintptr) uintptr {
	switch msg {
	case wmCommand:
		if (wparam >> 16) == 0 {
			cmd := uint32(wparam & 0xFFFF)
			winMenu.mu.Lock()
			item := winMenu.commands[cmd]
			winMenu.mu.Unlock()
			if item != "" {
				windowsMenuCommand(item)
				return 0
			}
		}
	case wmKeyDown, wmSysKeyDown:
		if id := windowsMenuShortcutFor(wparam); id != "" {
			// Ignore auto-repeat for command shortcuts.
			if lparam&(1<<30) == 0 {
				windowsMenuCommand(id)
			}
			return 0
		}
	case wmNcDestroy:
		procRemoveSubclass.Call(hwnd, winMenu.proc, 1)
	}
	r, _, _ := procDefSubclassProc.Call(hwnd, msg, wparam, lparam)
	return r
}
