//go:build windows

package platform

import (
	"syscall"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
)

var sdlGetCameraName = syscall.NewLazyDLL("SDL3.dll").NewProc("SDL_GetCameraName")

func sdlCameraName(id sdl.CameraID) string {
	p, _, _ := sdlGetCameraName.Call(uintptr(id))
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
