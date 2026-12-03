//go:build !js

package ui

import "time"

// paceFrame holds the loop to App.MaxFPS. The platform's own frame pacing (a
// vsync acquire) already blocks on the desktop.
func paceFrame(d *gpuDriver, start time.Time) {
	d.pace(start)
}
