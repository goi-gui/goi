package platform

// System back gesture event kinds shared by the platform bridges and ui.
const (
	SystemBackStart    = 0
	SystemBackProgress = 1
	SystemBackCancel   = 2
	SystemBackInvoke   = 3
)

var systemBackHook func(kind int, progress float64, edge int)

// SetSystemBackHook installs the callback a platform's native back gesture
// uses to report start, progress, cancel and invoke. It runs on the native
// thread; the hook must only enqueue work and wake the event loop.
func SetSystemBackHook(fn func(kind int, progress float64, edge int)) {
	systemBackHook = fn
}

// EmitSystemBack forwards a native back gesture event to the UI and wakes the
// event loop so the next frame applies it.
func EmitSystemBack(kind int, progress float64, edge int) {
	if systemBackHook != nil {
		systemBackHook(kind, progress, edge)
	}
	PostEmptyEvent()
}
