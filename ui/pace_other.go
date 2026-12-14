//go:build !js

package ui

// yieldFrame is a no-op on native platforms; pacing is handled by paceWait and
// the display's own vsync.
func yieldFrame(d *gpuDriver) {}
