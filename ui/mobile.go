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

// SetAwake keeps the screen from turning off while the app is in front, or lets
// it sleep again. A video, a recipe or a boarding pass asks for it when it
// shows and lets go when it leaves; nothing else should.
func SetAwake(on bool) { platform.SetAwake(on) }

// Online reports whether the last check found a network with internet access.
// A desktop is assumed online. A phone updates the answer four times a second,
// so a design shows its offline banner from this, before a request fails.
func Online() bool { return platform.NetworkOnline() }

// TakeOpenURL returns the link the app was opened with, once: the URL of a
// VIEW intent on the app's scheme, from goi.yaml's android.scheme. Read it in
// Bind, or from a tick when the app is already running, since a link can arrive
// while it is open.
func TakeOpenURL() string { return platform.TakeOpenURL() }

// TakeSharedText returns the text another app shared into this one, once. The
// app is a share target for plain text, so a "share to" in any app offers it.
// Read it the same way as TakeOpenURL.
func TakeSharedText() string { return platform.TakeSharedText() }

// AwakeBits reports the screen request to the generated Android entry, 1 or 0.
// An app has no reason to call it.
func AwakeBits() int { return platform.AwakeBits() }

// SetNetworkState records the phone's connectivity. The generated Android entry
// calls it; an app has no reason to.
func SetNetworkState(online bool) { platform.SetNetworkOnline(online) }

// QueueIncoming stores what the activity was opened with. The generated Android
// entry calls it; an app has no reason to.
func QueueIncoming(url, text string) { platform.QueueIncoming(url, text) }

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
