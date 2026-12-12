package platform

// SetOrientationHint does nothing in a browser: a page cannot ask for a
// rotation, and the manifest of a web app has no orientation to pin.
func SetOrientationHint(value string) {}
