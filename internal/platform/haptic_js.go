package platform

import "syscall/js"

// Haptic asks the browser for a short vibration; browsers with no Vibration
// API ignore it, like a desktop with no haptic device.
func Haptic(strength float32, length uint32) {
	if length == 0 {
		return
	}
	_ = strength
	nav := js.Global().Get("navigator")
	if nav.Type() != js.TypeObject {
		return
	}
	if nav.Get("vibrate").Type() != js.TypeFunction {
		return
	}
	nav.Call("vibrate", int(length))
}
