//go:build !android

package platform

import "unsafe"

// surfaceSize is the size of the native surface the drawable lives in. Only
// Android shrinks it behind SDL's back, so elsewhere the window size is it.
func surfaceSize(unsafe.Pointer) (int, int) { return 0, 0 }
