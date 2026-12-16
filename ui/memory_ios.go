package ui

import (
	"runtime/debug"

	"github.com/goi-gui/goi/internal/platform"
)

func init() {
	platform.SetMemoryWarningHook(func() {
		// UIKit warns before the OS kills the app. Returning freed Go heap is
		// the framework's share; image and glyph caches hold their memory
		// until their own frame decides they are unused.
		debug.FreeOSMemory()
	})
}
