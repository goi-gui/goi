//go:build !windows && !darwin && !linux && !android && !ios

package accent

func read() (Color, error) { return Color{}, ErrUnsupported }
