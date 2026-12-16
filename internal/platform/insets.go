package platform

import (
	"math"
	"sync/atomic"
)

// What the system bars take at the edges of the window and what the keyboard
// takes at the bottom, in device pixels, as the activity last measured them. A
// design reads the bars through `app.statusBarHeight`, `app.navigationBarHeight`
// and `app.safeAreaLeft`/`app.safeAreaRight` in logical pixels; the keyboard
// height is what the frame loop makes room for. A backend without system bars
// leaves them at zero.
var (
	systemInsetLeft   atomic.Uint64
	systemInsetTop    atomic.Uint64
	systemInsetRight  atomic.Uint64
	systemInsetBottom atomic.Uint64
	imeInset          atomic.Uint64
	textScale         atomic.Uint64
	barIconBits       atomic.Int32
)

const barIconsUnknown = int32(-1)

func init() { barIconBits.Store(barIconsUnknown) }

// SetSystemInsets records the system bars and the keyboard the window sits
// under. The app entry hands them over from Java; the frame wakes so the design
// hears it.
func SetSystemInsets(left, top, right, bottom, ime float64) {
	systemInsetLeft.Store(math.Float64bits(left))
	systemInsetTop.Store(math.Float64bits(top))
	systemInsetRight.Store(math.Float64bits(right))
	systemInsetBottom.Store(math.Float64bits(bottom))
	imeInset.Store(math.Float64bits(ime))
	PostEmptyEvent()
}

// SystemInsets returns the system bar heights in device pixels.
func SystemInsets() (left, top, right, bottom float64) {
	left = math.Float64frombits(systemInsetLeft.Load())
	top = math.Float64frombits(systemInsetTop.Load())
	right = math.Float64frombits(systemInsetRight.Load())
	bottom = math.Float64frombits(systemInsetBottom.Load())
	return left, top, right, bottom
}

// ImeInset returns what the keyboard takes at the bottom of the window, in
// device pixels. The surface keeps the whole window; the design is what makes
// room for the keyboard.
func ImeInset() float64 { return math.Float64frombits(imeInset.Load()) }

// SetTextScale records the phone's font-size setting: 1 is the design's own
// sizes, 1.3 a third larger. A design reads it as app.textScale; the framework
// draws its own text as designed.
func SetTextScale(scale float64) {
	if scale <= 0 {
		scale = 1
	}
	textScale.Store(math.Float64bits(scale))
	PostEmptyEvent()
}

// TextScale returns the system font-size setting, 1 when the platform has none.
func TextScale() float64 {
	if v := math.Float64frombits(textScale.Load()); v > 0 {
		return v
	}
	return 1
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
	applyBarIconStyle(lightStatus, lightNav)
}

// applyBarIconStyle is the platform's hook for the status bar. Platforms with
// no settable bar icons leave it as a no-op.
var applyBarIconStyle = func(lightStatus, lightNav bool) {}

// imeHiddenHooks let the frame layer hear that the system took the keyboard
// away on its own, which on a phone is a back gesture or a keyboard dismissal.
var imeHiddenHooks []func()

// SetImeHiddenHook installs the callback the event pump calls when the
// platform reports the keyboard was dismissed by the system.
func SetImeHiddenHook(fn func()) { imeHiddenHooks = append(imeHiddenHooks, fn) }

//lint:ignore U1000 called by ios_state.go's native inset sync
func notifyImeHidden() {
	for _, fn := range imeHiddenHooks {
		fn()
	}
}

// BarIconBits reports the icon style an app entry hands to Java: -1 until the
// framework has picked one, else bit 0 for light status icons and bit 1 for
// light navigation icons.
func BarIconBits() int { return int(barIconBits.Load()) }
