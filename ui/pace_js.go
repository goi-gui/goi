//go:build js

package ui

import "time"

// paceFrame yields to the browser between frames. The Go program runs on the
// page's main thread, so a loop that never blocks starves requestAnimationFrame
// and the compositor: the canvas is drawn but the page only shows the last
// frame once the loop goes idle, which is what made an animation look like it
// jumped from start to end. Waiting for the next display refresh lets the
// browser present each frame; a real animation frame wakes the wait earlier.
func paceFrame(d *gpuDriver, start time.Time) {
	d.pace(start)
	if d.app.maxFPS > 0 {
		// pace already slept on a timer, which hands the thread back too.
		return
	}
	d.win.WaitEventsTimeout(16 * time.Millisecond)
}
