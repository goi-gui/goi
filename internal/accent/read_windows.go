//go:build windows

package accent

import "golang.org/x/sys/windows/registry"

func read() (Color, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\DWM`, registry.QUERY_VALUE)
	if err != nil {
		return Color{}, err
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AccentColor")
	if err != nil || v == 0 {
		return Color{}, ErrUnsupported
	}
	// DWM stores the colour as 0xAABBGGRR.
	return Color{R: uint8(v), G: uint8(v >> 8), B: uint8(v >> 16)}, nil
}
