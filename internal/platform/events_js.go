//go:build js

package platform

import "time"

// jsWake is signalled by DOM input and PostEmptyEvent so the shared window
// group loop can block without spinning while the page is idle.
var jsWake = make(chan struct{}, 1)

func signalWait() {
	select {
	case jsWake <- struct{}{}:
	default:
	}
}

// WaitAny blocks until the next DOM event or timeout (forever when <= 0). The
// browser has one window per page; window-scoped events are already queued in
// Window.PollEvents by the signal.
func WaitAny(timeout time.Duration) {
	if timeout <= 0 {
		<-jsWake
		return
	}
	select {
	case <-jsWake:
	case <-time.After(timeout):
	}
}
