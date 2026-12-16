//go:build darwin && !ios

package platform

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// macOS native menu through the Objective-C runtime. No cgo headers are needed:
// classes and selectors are looked up by name and messages go through
// objc_msgSend with SyscallN on the UI (main) thread.

var (
	darwinMenuOnce sync.Once
	darwinMenuErr  error
	objcGetClass   uintptr
	objcSelReg     uintptr
	objcMsgSend    uintptr
	objcAllocPair  uintptr
	objcAddMethod  uintptr
	objcRegPair    uintptr

	darwinMenuMu       sync.Mutex
	darwinMenuCallback func(string)
	darwinMenuTags     = map[int]string{}
	darwinMenuNextTag  int
	darwinMenuTarget   uintptr
	darwinMenuAction   uintptr
	darwinMenuCB       uintptr
)

func loadDarwinMenu() error {
	darwinMenuOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW)
		if err != nil {
			darwinMenuErr = fmt.Errorf("%w: %v", ErrMenuUnsupported, err)
			return
		}
		symbols := []struct {
			name string
			dst  *uintptr
		}{
			{"objc_getClass", &objcGetClass},
			{"sel_registerName", &objcSelReg},
			{"objc_msgSend", &objcMsgSend},
			{"objc_allocateClassPair", &objcAllocPair},
			{"class_addMethod", &objcAddMethod},
			{"objc_registerClassPair", &objcRegPair},
		}
		for _, sym := range symbols {
			addr, err := purego.Dlsym(lib, sym.name)
			if err != nil || addr == 0 {
				darwinMenuErr = fmt.Errorf("%w: %s: %v", ErrMenuUnsupported, sym.name, err)
				return
			}
			*sym.dst = addr
		}
	})
	return darwinMenuErr
}

func cStringPtr(s string) (*byte, []byte) {
	b := append([]byte(s), 0)
	return &b[0], b
}

func objcCall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}

func objcClassAddr(name string) uintptr {
	p, b := cStringPtr(name)
	r := objcCall(objcGetClass, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(b)
	return r
}

func objcSelector(name string) uintptr {
	p, b := cStringPtr(name)
	r := objcCall(objcSelReg, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(b)
	return r
}

func objcSend(obj, sel uintptr, args ...uintptr) uintptr {
	call := make([]uintptr, 0, 2+len(args))
	call = append(call, obj, sel)
	call = append(call, args...)
	return objcCall(objcMsgSend, call...)
}

func objcString(s string) uintptr {
	obj := objcSend(objcClassAddr("NSString"), objcSelector("alloc"))
	p, b := cStringPtr(s)
	r := objcSend(obj, objcSelector("initWithUTF8String:"), uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(b)
	return r
}

func ensureMenuTarget() {
	if darwinMenuTarget != 0 {
		return
	}
	name, keepName := cStringPtr("GoiMenuTarget")
	cls := objcCall(objcAllocPair, objcClassAddr("NSObject"), uintptr(unsafe.Pointer(name)), 0)
	runtime.KeepAlive(keepName)
	if cls == 0 {
		return
	}

	darwinMenuAction = objcSelector("goiMenuAction:")
	darwinMenuCB = purego.NewCallback(func(self, cmd, sender uintptr) {
		darwinMenuMu.Lock()
		cb := darwinMenuCallback
		darwinMenuMu.Unlock()
		if cb == nil || sender == 0 {
			return
		}
		tag := int(objcSend(sender, objcSelector("tag")))
		darwinMenuMu.Lock()
		id := darwinMenuTags[tag]
		darwinMenuMu.Unlock()
		if id != "" {
			cb(id)
		}
	})
	typesPtr, typesKeep := cStringPtr("v@:@")
	objcCall(objcAddMethod, cls, darwinMenuAction, darwinMenuCB, uintptr(unsafe.Pointer(typesPtr)))
	runtime.KeepAlive(typesKeep)
	objcCall(objcRegPair, cls)
	darwinMenuTarget = objcSend(objcSend(cls, objcSelector("alloc")), objcSelector("init"))
}

func darwinNSMenu(title string) uintptr {
	cls := objcClassAddr("NSMenu")
	obj := objcSend(cls, objcSelector("alloc"))
	t := objcString(title)
	m := objcSend(obj, objcSelector("initWithTitle:"), t)
	runtime.KeepAlive(t)
	// Keep explicit enabled/checked states instead of letting AppKit validate
	// every item back to enabled.
	objcSend(m, objcSelector("setAutoenablesItems:"), 0)
	return m
}

func darwinNSMenuItem(title string, action uintptr, key string, keyMask uintptr) uintptr {
	cls := objcClassAddr("NSMenuItem")
	obj := objcSend(cls, objcSelector("alloc"))
	t := objcString(title)
	k := objcString(key)
	item := objcSend(obj, objcSelector("initWithTitle:action:keyEquivalent:"), t, action, k)
	runtime.KeepAlive(t)
	runtime.KeepAlive(k)
	if key != "" {
		objcSend(item, objcSelector("setKeyEquivalentModifierMask:"), keyMask)
	}
	return item
}

func darwinKeyEquivalent(key string) string {
	switch key {
	case "Enter":
		return "\r"
	case "Escape":
		return "\x1b"
	case "Tab":
		return "\t"
	case "Space":
		return " "
	case "Backspace":
		return "\b"
	case "Delete":
		return "\x7f"
	case "Up":
		return string(rune(0xF700))
	case "Down":
		return string(rune(0xF701))
	case "Left":
		return string(rune(0xF702))
	case "Right":
		return string(rune(0xF703))
	}
	if len(key) >= 2 && key[0] == 'F' {
		n := 0
		for _, r := range key[1:] {
			if r < '0' || r > '9' {
				return ""
			}
			n = n*10 + int(r-'0')
		}
		if n >= 1 && n <= 12 {
			return string(rune(0xF704 + n - 1))
		}
	}
	if len(key) == 1 {
		return strings.ToLower(key)
	}
	return ""
}

func darwinModMask(mods uint8) uintptr {
	var mask uintptr
	if mods&(MenuModMod|MenuModSuper) != 0 {
		mask |= 1 << 20 // NSEventModifierFlagCommand
	}
	if mods&MenuModCtrl != 0 {
		mask |= 1 << 18 // NSEventModifierFlagControl
	}
	if mods&MenuModAlt != 0 {
		mask |= 1 << 19 // NSEventModifierFlagOption
	}
	if mods&MenuModShift != 0 {
		mask |= 1 << 17 // NSEventModifierFlagShift
	}
	return mask
}

func darwinBuildItems(items []MenuItem) uintptr {
	menu := darwinNSMenu("")
	for _, it := range items {
		if it.Separator || (it.Label == "" && len(it.Submenu) == 0) {
			sep := objcSend(objcClassAddr("NSMenuItem"), objcSelector("separatorItem"))
			objcSend(menu, objcSelector("addItem:"), sep)
			continue
		}
		if len(it.Submenu) > 0 {
			parent := darwinNSMenuItem(it.Label, 0, "", 0)
			sub := darwinBuildItems(it.Submenu)
			objcSend(parent, objcSelector("setSubmenu:"), sub)
			objcSend(menu, objcSelector("addItem:"), parent)
			continue
		}
		key, mask := "", uintptr(0)
		if k, mods, ok := ParseMenuShortcut(it.Shortcut); ok {
			key = darwinKeyEquivalent(k)
			mask = darwinModMask(mods)
		}
		item := darwinNSMenuItem(it.Label, darwinMenuAction, key, mask)
		if it.Disabled {
			objcSend(item, objcSelector("setEnabled:"), 0)
		}
		if it.Checked {
			objcSend(item, objcSelector("setState:"), 1)
		}
		if it.ID != "" {
			darwinMenuMu.Lock()
			darwinMenuNextTag++
			tag := darwinMenuNextTag
			darwinMenuTags[tag] = it.ID
			darwinMenuMu.Unlock()
			objcSend(item, objcSelector("setTag:"), uintptr(tag))
			objcSend(item, objcSelector("setTarget:"), darwinMenuTarget)
		}
		objcSend(menu, objcSelector("addItem:"), item)
	}
	return menu
}

// SetAppMenu installs the application's menu bar through NSApplication
// setMainMenu. It must be called on the UI (main) thread; Window.SetAppMenu is.
func SetAppMenu(win *Window, menus []Menu, onSelect func(string)) error {
	if win == nil || win.win == nil {
		return fmt.Errorf("%w: no native window", ErrMenuUnsupported)
	}
	if err := loadDarwinMenu(); err != nil {
		return err
	}
	ensureMenuTarget()
	if darwinMenuTarget == 0 {
		return ErrMenuUnsupported
	}
	darwinMenuMu.Lock()
	darwinMenuCallback = onSelect
	darwinMenuTags = map[int]string{}
	darwinMenuNextTag = 0
	darwinMenuMu.Unlock()

	app := objcSend(objcClassAddr("NSApplication"), objcSelector("sharedApplication"))
	mainMenu := darwinNSMenu("")
	appName := "Application"
	if info := objcClassAddr("NSProcessInfo"); info != 0 {
		pi := objcSend(info, objcSelector("processInfo"))
		nameStr := objcSend(pi, objcSelector("processName"))
		if nameStr != 0 {
			if utf8 := objcSend(nameStr, objcSelector("UTF8String")); utf8 != 0 {
				appName = goStringAt(utf8)
			}
		}
	}
	quitItem := darwinNSMenuItem("Quit "+appName, objcSelector("terminate:"), "q", 1<<20)
	appMenu := darwinNSMenu(appName)
	objcSend(appMenu, objcSelector("addItem:"), quitItem)
	appItem := darwinNSMenuItem(appName, 0, "", 0)
	objcSend(appItem, objcSelector("setSubmenu:"), appMenu)
	objcSend(mainMenu, objcSelector("addItem:"), appItem)

	for _, m := range menus {
		top := darwinNSMenuItem(m.Label, 0, "", 0)
		sub := darwinBuildItems(m.Items)
		objcSend(top, objcSelector("setSubmenu:"), sub)
		objcSend(mainMenu, objcSelector("addItem:"), top)
	}
	objcSend(app, objcSelector("setMainMenu:"), mainMenu)
	return nil
}

func goStringAt(p uintptr) string {
	if p == 0 {
		return ""
	}
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	var out []byte
	for i := uintptr(0); i < 1<<16; i++ {
		b := *(*byte)(unsafe.Add(base, i))
		if b == 0 {
			break
		}
		out = append(out, b)
	}
	return string(out)
}
