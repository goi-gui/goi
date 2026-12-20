//go:build ios

package accent

// iOS has no user-selectable accent colour. Reporting a fixed blue would look
// like a real system preference and override every app's default.
func read() (Color, error) { return Color{}, ErrUnsupported }
