package ui

import "github.com/goi-gui/goi/internal/platform"

func init() {
	platform.SetImeHiddenHook(NotifyImeHidden)
}

// SetSystemInsets hands the system bar and keyboard heights the activity
// measured, in device pixels, to the framework. A design reads the bars in
// logical pixels as `app.statusBarHeight`, `app.navigationBarHeight`,
// `app.safeAreaLeft` and `app.safeAreaRight`, and pads with them when it does
// not want to draw under the bars; the keyboard height is where the design's own
// layout ends and is what `app.keyboardHeight` reports. The generated Android
// entry calls it from Java; an app has no reason to.
func SetSystemInsets(left, top, right, bottom, ime float64) {
	platform.SetSystemInsets(left, top, right, bottom, ime)
}

// BarIconBits reports the system bar icon style to a platform that asks: -1 when
// the design leaves it to the system, else bit 0 for light status bar icons and
// bit 1 for light navigation bar icons. The generated Android entry calls it.
func BarIconBits() int { return platform.BarIconBits() }
