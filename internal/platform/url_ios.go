//go:build ios

package platform

import "strings"

// handlePlatformOpenURL turns a URL SDL delivers as a drop into the app's
// incoming link queue. SDL's UIKit delegate reports application:openURL: as
// SDL_SendDropFile, so a custom scheme would otherwise look like a dropped
// file; the app's own TakeOpenURL reads it once.
func handlePlatformOpenURL(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "file://") || strings.HasPrefix(text, "/") {
		return false
	}
	if i := strings.Index(text, "://"); i > 0 {
		scheme := strings.ToLower(text[:i])
		if scheme != "file" {
			QueueIncoming(text, "")
			return true
		}
	}
	return false
}
