//go:build !ios

package platform

// syncPlatformState lets platforms whose insets or bar state change outside
// SDL's event queue update them on every pump. Desktops have nothing to sync.
func syncPlatformState() {}
