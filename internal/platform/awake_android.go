package platform

// applyAwake does nothing here: the activity owns the window flag, and its poll
// reads AwakeBits. A native call from Java would race the window it applies to.
func applyAwake(bool) {}
