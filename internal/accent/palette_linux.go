//go:build linux && !android

package accent

import "os"

func readPalette() (Palette, bool) {
	if !dmsRunning() {
		return Palette{}, false
	}
	p := dmsColorsPath()
	if p == "" {
		return Palette{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Palette{}, false
	}
	return parseDMSPalette(b)
}
