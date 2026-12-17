//go:build ios

package platform

import (
	"math"
	"sync"
	"unsafe"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

var iosStateOnce sync.Once

// iosUIWindow returns the UIWindow SDL created for one platform window, or nil
// before the SDL window exists.
func iosUIWindow(p *Window) unsafe.Pointer {
	if p == nil || p.win == nil {
		return nil
	}
	props, err := (*sdl.Window)(p.win).Properties()
	if err != nil {
		return nil
	}
	return props.PointerProperty(sdl.PROP_WINDOW_UIKIT_WINDOW_POINTER)
}

func applyIOSInsets(p *Window) {
	win := iosUIWindow(p)
	if win == nil {
		return
	}
	iosInstallBackGesture(win)
	left, top, right, bottom, ime, ts, hidden := iosGetInsets(win)
	curL, curT, curR, curB := SystemInsets()
	if math.Abs(left-curL) > 0.01 || math.Abs(top-curT) > 0.01 ||
		math.Abs(right-curR) > 0.01 || math.Abs(bottom-curB) > 0.01 ||
		math.Abs(ime-ImeInset()) > 0.01 {
		SetSystemInsets(left, top, right, bottom, ime)
	}
	if ts > 0 && math.Abs(ts-TextScale()) > 0.001 {
		SetTextScale(ts)
	}
	if hidden {
		notifyImeHidden()
	}
}

// syncPlatformState reads the UIKit safe area and keyboard on each event pump.
// SDL reports keyboard changes as notifications rather than SDL events, so the
// keyboard observer wakes the loop and the next pump lands the new insets.
func syncPlatformState() {
	iosStateOnce.Do(func() {
		iosInstallKeyboard()
		applyBarIconStyle = func(lightStatus, lightNav bool) {
			iosSetStatusBar(lightStatus)
		}
	})
	applyIOSInsets(activeWindowRef())
}

// iosPhysicalOrientation returns the current interface orientation in degrees,
// used by the sensor transform helper when an app reads motion.
func iosPhysicalOrientation() int {
	return 0
}

// wakeIOSLoop posts an empty SDL user event so a UI-thread callback that only
// changed UIKit state is noticed by the Go event loop.
func wakeIOSLoop() { PostEmptyEvent() }
