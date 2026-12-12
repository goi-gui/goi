package ui

import "github.com/goi-gui/goi/internal/platform"

// RequestPermission asks the phone for one runtime permission and reports the
// user's answer. name is what goi.yaml writes: a short name such as "camera" or
// the full "android.permission.CAMERA". The call blocks while the system dialog
// is up, so an event handler waits and the frame after it does not run until the
// user answers; a platform without runtime permissions answers true at once.
//
// The permission still has to be declared: `android.permissions` in goi.yaml.
// Asking for one nobody declared returns false without a dialog.
func RequestPermission(name string) bool {
	if !platform.PermissionSupported() {
		return true
	}
	return platform.RequestPermission(normalisePermission(name))
}

// TakePermissionRequest returns the permission the activity should ask for, or
// "". The generated Android entry hands it to Java.
func TakePermissionRequest() string { return platform.TakePermissionRequest() }

// CompletePermission delivers the activity's answer to a blocked
// RequestPermission. The generated Android entry calls it from Java.
func CompletePermission(granted bool) { platform.CompletePermission(granted) }
