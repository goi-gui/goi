//go:build !js && darwin

package platform

import (
	"sync"
	"unsafe"

	sdl "github.com/Zyko0/go-sdl3/sdl"
	"github.com/ebitengine/purego"
)

var (
	metalOnce  sync.Once
	metalViews = map[unsafe.Pointer]unsafe.Pointer{}
	metalNew   func(*sdl.Window) unsafe.Pointer
	metalGet   func(unsafe.Pointer) unsafe.Pointer
	metalFree  func(unsafe.Pointer)
)

func loadMetal() {
	lib, err := purego.Dlopen(sdlLibraryPath(), purego.RTLD_NOW)
	if err != nil {
		return
	}
	purego.RegisterLibFunc(&metalNew, lib, "SDL_Metal_CreateView")
	purego.RegisterLibFunc(&metalGet, lib, "SDL_Metal_GetLayer")
	purego.RegisterLibFunc(&metalFree, lib, "SDL_Metal_DestroyView")
}

func sdlMetalLayer(p unsafe.Pointer) unsafe.Pointer {
	metalOnce.Do(loadMetal)
	if metalNew == nil {
		return nil
	}
	view := metalViews[p]
	if view == nil {
		view = metalNew((*sdl.Window)(p))
		metalViews[p] = view
	}
	if view == nil || metalGet == nil {
		return nil
	}
	return metalGet(view)
}

func sdlFreeMetalView(p unsafe.Pointer) {
	if view := metalViews[p]; view != nil && metalFree != nil {
		metalFree(view)
	}
	delete(metalViews, p)
}

func sdlExtraWindowFlags() uint64 { return uint64(sdl.WINDOW_METAL) }
