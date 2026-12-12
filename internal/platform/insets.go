package platform

import (
	"math"
	"sync/atomic"
)

// What the system bars take at the top and the bottom of the window, in device
// pixels, as the activity last measured them. A design reads them through
// `app.statusBarHeight` and `app.navigationBarHeight` in logical pixels. A
// backend without system bars leaves them at zero.
var (
	systemInsetTop    atomic.Uint64
	systemInsetBottom atomic.Uint64
	barIconBits       atomic.Int32
)

const barIconsUnknown = int32(-1)

func init() { barIconBits.Store(barIconsUnknown) }

// SetSystemInsets records the system bar heights the window sits under. The app
// entry hands them over from Java; the frame wakes so the layout hears it.
func SetSystemInsets(top, bottom float64) {
	systemInsetTop.Store(math.Float64bits(top))
	systemInsetBottom.Store(math.Float64bits(bottom))
	PostEmptyEvent()
}

// SystemInsets returns the system bar heights in device pixels.
func SystemInsets() (top, bottom float64) {
	top = math.Float64frombits(systemInsetTop.Load())
	bottom = math.Float64frombits(systemInsetBottom.Load())
	return top, bottom
}

// SetBarIconStyle records whether the status and navigation bar icons should be
// light, for a window whose design draws a dark colour behind them.
func SetBarIconStyle(lightStatus, lightNav bool) {
	var bits int32
	if lightStatus {
		bits |= 1
	}
	if lightNav {
		bits |= 2
	}
	barIconBits.Store(bits)
}

// BarIconBits reports the icon style an app entry hands to Java: -1 until the
// framework has picked one, else bit 0 for light status icons and bit 1 for
// light navigation icons.
func BarIconBits() int { return int(barIconBits.Load()) }
