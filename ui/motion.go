package ui

import "github.com/goi-gui/goi/internal/platform"

// SetPlatformReducedMotion records the system's remove-animations setting. The
// frame loop follows it until the app calls App.SetReducedMotion, which wins.
// The Android activity calls it from onResume; a desktop app sets the
// GOI_REDUCED_MOTION environment variable or uses the app method.
func SetPlatformReducedMotion(on bool) {
	platform.SetReducedMotion(on)
}
