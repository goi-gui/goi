package platform

// applyAwake does nothing in a browser: a page cannot keep the display on, and
// the Screen Wake Lock API needs the page to ask for it itself.
func applyAwake(bool) {}
