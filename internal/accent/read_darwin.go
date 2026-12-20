//go:build darwin && !ios

package accent

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

var (
	darwinOnce sync.Once
	darwinErr  error

	getClassAddr uintptr
	selRegAddr   uintptr
	nsColorClass uintptr
	selAlloc     uintptr
	selInit      uintptr
	selDrain     uintptr
	selAccent    uintptr
	selSRGB      uintptr
	selConvert   uintptr
	selGetRGB    uintptr
	sendClass0   func(uintptr, uintptr) uintptr
	sendObject1  func(uintptr, uintptr, uintptr) uintptr
	sendGetRGBA  func(uintptr, uintptr, *float64, *float64, *float64, *float64) bool
	sendVoid0    func(uintptr, uintptr)
)

func cstr(s string) (*byte, []byte) {
	b := append([]byte(s), 0)
	return &b[0], b
}

func call(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}

func selector(name string) uintptr {
	p, b := cstr(name)
	r := call(selRegAddr, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(b)
	return r
}

func class(name string) uintptr {
	p, b := cstr(name)
	r := call(getClassAddr, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(b)
	return r
}

func loadDarwinAccent() error {
	darwinOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			darwinErr = err
			return
		}
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			darwinErr = err
			return
		}
		getClass, err := purego.Dlsym(lib, "objc_getClass")
		if err != nil {
			darwinErr = err
			return
		}
		selReg, err := purego.Dlsym(lib, "sel_registerName")
		if err != nil {
			darwinErr = err
			return
		}
		msgSend, err := purego.Dlsym(lib, "objc_msgSend")
		if err != nil {
			darwinErr = err
			return
		}
		getClassAddr = getClass
		selRegAddr = selReg
		purego.RegisterFunc(&sendClass0, msgSend)
		purego.RegisterFunc(&sendObject1, msgSend)
		purego.RegisterFunc(&sendGetRGBA, msgSend)
		purego.RegisterFunc(&sendVoid0, msgSend)

		nsColorClass = class("NSColor")
		if nsColorClass == 0 {
			darwinErr = fmt.Errorf("NSColor is missing")
			return
		}
		selAlloc = selector("alloc")
		selInit = selector("init")
		selDrain = selector("drain")
		selAccent = selector("controlAccentColor")
		selSRGB = selector("sRGBColorSpace")
		selConvert = selector("colorUsingColorSpace:")
		selGetRGB = selector("getRed:green:blue:alpha:")
	})
	return darwinErr
}

func read() (c Color, err error) {
	if err := loadDarwinAccent(); err != nil {
		return Color{}, ErrUnsupported
	}
	poolClass := class("NSAutoreleasePool")
	if poolClass == 0 {
		return Color{}, ErrUnsupported
	}
	pool := sendClass0(poolClass, selAlloc)
	if pool == 0 {
		return Color{}, ErrUnsupported
	}
	pool = sendObject1(pool, selInit, 0)
	defer sendVoid0(pool, selDrain)

	accent := sendClass0(nsColorClass, selAccent)
	spaceClass := class("NSColorSpace")
	if accent == 0 || spaceClass == 0 {
		return Color{}, ErrUnsupported
	}
	space := sendClass0(spaceClass, selSRGB)
	if space == 0 {
		return Color{}, ErrUnsupported
	}
	converted := sendObject1(accent, selConvert, space)
	if converted == 0 {
		return Color{}, ErrUnsupported
	}
	var r, g, b, a float64
	if !sendGetRGBA(converted, selGetRGB, &r, &g, &b, &a) {
		return Color{}, ErrUnsupported
	}
	return Color{R: unit(r), G: unit(g), B: unit(b)}, nil
}
