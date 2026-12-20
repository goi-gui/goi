//go:build android

package accent

func read() (Color, error) {
	v := platformColor.Load()
	if v&(1<<24) == 0 {
		return Color{}, ErrUnsupported
	}
	return Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}, nil
}
