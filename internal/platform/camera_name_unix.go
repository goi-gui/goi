//go:build !windows && !js

package platform

import (
	"sync"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/ebitengine/purego"
)

var (
	sdlCameraNameOnce sync.Once
	sdlGetCameraName  uintptr
)

// sdlCameraName reads SDL_GetCameraName directly because go-sdl3's CameraID
// method is a panic stub in the pinned binding version.
func sdlCameraName(id sdl.CameraID) string {
	sdlCameraNameOnce.Do(func() {
		lib, err := purego.Dlopen(sdlLibraryPath(), purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if addr, err := purego.Dlsym(lib, "SDL_GetCameraName"); err == nil {
			sdlGetCameraName = addr
		}
	})
	if sdlGetCameraName == 0 {
		return ""
	}
	p, _, _ := purego.SyscallN(sdlGetCameraName, uintptr(id))
	if p == 0 {
		return ""
	}
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	var b []byte
	for i := uintptr(0); i < 4096; i++ {
		c := *(*byte)(unsafe.Add(ptr, i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return string(b)
}
