//go:build js

package ui

import "time"

// yieldFrame gives the browser main thread back between uncapped frames so
// requestAnimationFrame and the compositor can present them.
func yieldFrame(d *gpuDriver) {
	if d.app.maxFPS <= 0 {
		d.win.WaitEventsTimeout(16 * time.Millisecond)
	}
}
