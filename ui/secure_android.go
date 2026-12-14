//go:build android

package ui

import "github.com/goi-gui/goi/internal/platform"

// TakeSecureRequest returns the next secure storage request for the Android
// activity, or "" when there is none. The generated entry hands it to Java.
func TakeSecureRequest() string { return platform.TakeSecureRequest() }

// CompleteSecureRequest delivers the activity's answer to the waiting Go call.
func CompleteSecureRequest(id int, value, reason string) {
	platform.CompleteSecureRequest(id, value, reason)
}
