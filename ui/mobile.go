package ui

import "github.com/goi-gui/goi/internal/platform"

// ErrNoShare reports a platform without a share sheet, which is every desktop.
var ErrNoShare = platform.ErrNoShare

// Haptic is a short vibration for touch feedback. kind is `light`, `medium` or
// `heavy`; anything else is medium. A desktop with no controller does nothing,
// and the call belongs in an event handler, which runs on the UI goroutine.
//
// Haptic is a phone's half of a tap: the ripple says where, the vibration says
// it happened. Use it sparingly; a buzz on every scroll is noise.
func Haptic(kind string) {
	strength, length := float32(0.6), uint32(30)
	switch kind {
	case "light":
		strength, length = 0.3, 20
	case "heavy":
		strength, length = 1, 50
	}
	platform.Haptic(strength, length)
}

// SetOrientation pins the phone's rotation before the window exists, from the
// value in goi.yaml's android.orientation. The generated Android entry calls it;
// an app that wants another orientation can call it before ui.NewApp.
//
// It sets SDL's orientation hint, which SDL reads when it creates the window:
// the manifest's screenOrientation keeps the splash upright, and this keeps SDL
// from asking for every orientation afterwards.
func SetOrientation(value string) { platform.SetOrientationHint(value) }

// SetTextScale records the phone's font-size setting, which a design reads as
// `app.textScale`. The generated Android entry calls it when the setting
// changes; an app has no reason to.
func SetTextScale(scale float64) { platform.SetTextScale(scale) }

// TakeShare returns the queued share text once. The generated Android entry
// hands it to Java, which starts the chooser; an app has no reason to call it.
func TakeShare() string { return platform.TakeShare() }

// Share opens the system share sheet with a piece of text. A phone shows its
// applications; a desktop has no sheet, so it reports ErrNoShare and the caller
// can fall back to the clipboard.
func Share(text string) error {
	if !platform.ShareSupported() {
		return platform.ErrNoShare
	}
	platform.QueueShare(text)
	return nil
}
