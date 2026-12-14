package platform

import (
	"os"
	"strings"
	"sync/atomic"
)

// reducedMotion follows the system's remove-animations preference. Android
// sets it from the animator scales; the desktop reads GOI_REDUCED_MOTION, and
// an app can override it with ui.App.SetReducedMotion.
var reducedMotion atomic.Bool

func init() {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GOI_REDUCED_MOTION"))) {
	case "1", "true", "yes", "on":
		reducedMotion.Store(true)
	}
}

// SetReducedMotion records whether the platform asked for reduced motion and
// wakes the loop, so a setting changed at run time lands on the next frame.
func SetReducedMotion(on bool) {
	reducedMotion.Store(on)
	PostEmptyEvent()
}

// ReducedMotion reports the platform preference.
func ReducedMotion() bool { return reducedMotion.Load() }
