//go:build !js

package platform

// event kinds are the framework's own; the SDL translation maps onto them.
const (
	_ = iota // evNone: an event the framework does not use
	evQuit
	evClose
	evResize
	evGeometry
	evExpose
	evFocusIn
	evFocusOut
	evMouseLeave
	evMotion
	evButton
	evWheel
	evKey
	evText
	evEditing
	evUser
	evTheme
	evLocale
	evPinch
	evLifecycle
	evDropBegin
	evDropPosition
	evDropFile
	evDropText
	evDropComplete
)

// rawEvent is one translated SDL event.
type rawEvent struct {
	kind int
	// window is the SDL window id for window-scoped events; 0 means broadcast
	// (quit, theme/locale, lifecycle, user wake).
	window   uint32
	width    int
	height   int
	x, y     float64
	button   int
	down     bool
	wheelX   float64
	wheelY   float64
	touch    bool
	scancode int
	mod      int
	text     string
	caret    int
	scale    float64
	paused   bool
}

// wantWaylandDriver reports whether a Wayland session should get SDL's native
// driver. An explicit SDL_VIDEODRIVER wins, as it does inside SDL.
func wantWaylandDriver(getenv func(string) string) bool {
	return getenv("SDL_VIDEODRIVER") == "" && getenv("WAYLAND_DISPLAY") != ""
}
