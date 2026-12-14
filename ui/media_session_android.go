//go:build android

package ui

import "github.com/goi-gui/goi/internal/platform"

// TakeMediaState returns the JSON the Android media service shows, or "".
func TakeMediaState() string { return platform.TakeMediaState() }

// SetMediaCommand queues a transport command from the Android service.
func SetMediaCommand(action string, position int64) {
	platform.SetMediaCommand(action, position)
}
