//go:build !linux || android

package accent

func readPalette() (Palette, bool) { return Palette{}, false }
