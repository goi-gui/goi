//go:build android

package platform

import (
	"sync"
	"unsafe"

	sdl "github.com/Zyko0/go-sdl3/sdl"
	"github.com/ebitengine/purego"
)

var (
	androidSizeOnce sync.Once
	nativeWidth     func(uintptr) int32
	nativeHeight    func(uintptr) int32
)

// surfaceSize reads the size of the ANativeWindow the drawable lives in. SDL
// reports the activity's window, which keeps its size when the keyboard shrinks
// the view, so the size of the thing that is actually being drawn into has to
// come from the surface itself.
func surfaceSize(p unsafe.Pointer) (int, int) {
	ptr := sdlAndroidWindow(p)
	if ptr == nil {
		return 0, 0
	}
	androidSizeOnce.Do(func() {
		lib, err := purego.Dlopen("libandroid.so", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&nativeWidth, lib, "ANativeWindow_getWidth")
		purego.RegisterLibFunc(&nativeHeight, lib, "ANativeWindow_getHeight")
	})
	if nativeWidth == nil || nativeHeight == nil {
		return 0, 0
	}
	return int(nativeWidth(uintptr(ptr))), int(nativeHeight(uintptr(ptr)))
}

// Keep the import of sdl used by the properties helper above.
var _ = sdl.PROP_WINDOW_ANDROID_WINDOW_POINTER
