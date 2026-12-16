//go:build !js && !android && !ios

package platform

import "github.com/Zyko0/go-sdl3/sdl"

// applyAwake turns SDL's screen saver off, which is what keeps the desktop's
// display awake while a video or a recipe is on screen.
func applyAwake(on bool) {
	if loadSDL() != nil {
		return
	}
	if on {
		_ = sdl.DisableScreenSaver()
		return
	}
	_ = sdl.EnableScreenSaver()
}
