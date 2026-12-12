//go:build !js

package platform

import "github.com/Zyko0/go-sdl3/sdl"

// orientationValue is what the app asked for before SDL was loaded. The hint
// cannot be set earlier: SDL's functions come from a library that only exists
// after loadSDL, and a call before it is a nil pointer.
var orientationValue string

// SetOrientationHint records the phone's rotation before SDL is initialized.
// SDL reads SDL_ORIENTATIONS when it creates a window, which is why the
// manifest's screenOrientation alone is not enough: SDL asks Android for an
// orientation of its own. An empty value leaves every orientation open.
func SetOrientationHint(value string) { orientationValue = value }

// applyOrientationHint passes the recorded value to SDL, after the library is
// loaded and before anything creates a window.
func applyOrientationHint() {
	if hint := orientationHint(orientationValue); hint != "" {
		_ = sdl.SetHint(sdl.HINT_ORIENTATIONS, hint)
	}
}

// orientationHint maps goi.yaml's android:screenOrientation name to SDL's list of
// allowed orientations.
func orientationHint(value string) string {
	switch value {
	case "portrait":
		return "Portrait"
	case "reversePortrait":
		return "PortraitUpsideDown"
	case "landscape":
		return "LandscapeLeft LandscapeRight"
	case "reverseLandscape":
		return "LandscapeRight"
	case "sensorPortrait":
		return "Portrait PortraitUpsideDown"
	case "sensorLandscape":
		return "LandscapeLeft LandscapeRight"
	}
	return ""
}
