package platform

// Haptic is a no-op in a browser: the page has its own vibration API, and goi
// does not reach into it.
func Haptic(strength float32, length uint32) {}
