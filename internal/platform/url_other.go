//go:build !ios

package platform

import "errors"

// handlePlatformOpenURL is only special on iOS, where SDL reports an app URL
// as a dropped file. Desktops keep their drop handling.
func handlePlatformOpenURL(string) bool { return false }

// IOSOpenURL is only meaningful on iOS; the shared ui code guards the call,
// and this stub keeps desktop builds compiling.
func IOSOpenURL(string) error {
	return errors.New("platform: iOS URL opening is unavailable on this platform")
}
