//go:build !android && !ios

package ui

// RequestPermission answers true where the platform has no runtime permissions:
// a desktop app can do what it was launched with.
func RequestPermission(name string) bool { return true }
