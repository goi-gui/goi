//go:build !js

package platform

import (
	"sync"

	"github.com/Zyko0/go-sdl3/sdl"
)

// The one haptic device a phone has, opened the first time a design asks for
// feedback. A desktop with no controller has none, and the calls are no-ops.
var (
	hapticMu     sync.Mutex
	hapticReady  bool
	hapticDevice *sdl.Haptic
)

// Haptic plays a short rumble: strength is 0..1 and length in milliseconds.
// SDL drives the phone's vibrator, so this is the same call a game controller
// gets on a desktop. It does nothing when the platform has no haptic device, and
// it must run on the UI goroutine, which is where an event handler runs.
// platformHaptic presents a phone's own vibration. Android uses SDL's haptic
// device; iOS uses UIKit feedback and sets this hook.
var platformHaptic func(strength float32, length uint32) bool

func Haptic(strength float32, length uint32) {
	if platformHaptic != nil && platformHaptic(strength, length) {
		return
	}
	hapticMu.Lock()
	defer hapticMu.Unlock()
	if !hapticReady {
		hapticReady = true
		if err := sdl.InitSubSystem(sdl.INIT_HAPTIC); err != nil {
			return
		}
		for _, id := range sdl.GetHaptics() {
			h, err := id.OpenHaptic()
			if err != nil {
				continue
			}
			if !h.RumbleSupported() || h.InitRumble() != nil {
				h.Close()
				continue
			}
			hapticDevice = h
			break
		}
	}
	if hapticDevice == nil {
		return
	}
	_ = hapticDevice.PlayRumble(strength, length)
}
