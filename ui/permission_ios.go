package ui

import (
	"strings"

	"github.com/goi-gui/goi/internal/platform"
)

// RequestPermission asks iOS for one runtime permission and waits for the
// answer. name is a short name from goi.yaml (camera, microphone, photos,
// location, notifications, contacts, calendar, reminders, motion, bluetooth,
// faceid) or an Info.plist usage key.
func RequestPermission(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	return platform.RequestPermissionIOS(strings.ToLower(name))
}
