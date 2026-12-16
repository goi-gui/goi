//go:build !js

package platform

import (
	"sync"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
)

var (
	evMu      sync.Mutex
	evWindows = map[uint32]*Window{}
	evQueues  = map[uint32][]rawEvent{}

	activeMu     sync.Mutex
	activeWindow *Window
)

// noteFocusedWindow remembers the window that last had keyboard focus, so a
// portal dialog can name it as its parent. Registering the first window gives
// it a fallback parent before any focus event arrives.
func noteFocusedWindow(p *Window) {
	if p == nil {
		return
	}
	activeMu.Lock()
	activeWindow = p
	activeMu.Unlock()
}

//lint:ignore U1000 used by Linux portal parent and iOS inset sync
func activeWindowRef() *Window {
	activeMu.Lock()
	defer activeMu.Unlock()
	return activeWindow
}

func registerWindow(p *Window) {
	if p == nil || p.id == 0 {
		return
	}
	evMu.Lock()
	evWindows[p.id] = p
	evMu.Unlock()
	activeMu.Lock()
	if activeWindow == nil {
		activeWindow = p
	}
	activeMu.Unlock()
}

func unregisterWindow(p *Window) {
	if p == nil || p.id == 0 {
		return
	}
	evMu.Lock()
	delete(evWindows, p.id)
	delete(evQueues, p.id)
	evMu.Unlock()
	activeMu.Lock()
	if activeWindow == p {
		activeWindow = nil
	}
	activeMu.Unlock()
}

// enqueueEvent delivers a window-scoped event to its window and a global event
// (window 0) to every open window, so theme, locale, quit and wake events reach
// each one.
func enqueueEvent(ev rawEvent) {
	evMu.Lock()
	defer evMu.Unlock()
	if ev.window != 0 {
		if _, ok := evWindows[ev.window]; ok {
			evQueues[ev.window] = append(evQueues[ev.window], ev)
		}
		return
	}
	for id := range evWindows {
		evQueues[id] = append(evQueues[id], ev)
	}
}

// pumpSDLEvents drains SDL's queue into per-window queues, including any pending
// lifecycle change.
func pumpSDLEvents() {
	var e sdl.Event
	for sdl.PollEvent(&e) {
		if ev, ok := translateSDLEvent(&e); ok {
			enqueueEvent(ev)
		}
	}
	if ev, ok := takeLifecycle(); ok {
		enqueueEvent(ev)
	}
	updateSensors()
	syncPlatformState()
}

// WaitAny blocks up to timeout for one SDL event (forever when timeout <= 0)
// and queues it for the window that polls next. It is the shared wait for a
// multi-window loop.
func WaitAny(timeout time.Duration) {
	if ev, ok := takeLifecycle(); ok {
		enqueueEvent(ev)
		return
	}
	var e sdl.Event
	var got bool
	if timeout <= 0 {
		got = sdl.WaitEvent(&e) == nil
	} else {
		ms := int(timeout / time.Millisecond)
		if ms < 1 {
			ms = 1
		}
		got = sdl.WaitEventTimeout(&e, int32(ms))
	}
	if got {
		if ev, ok := translateSDLEvent(&e); ok {
			enqueueEvent(ev)
		}
	}
	pumpSDLEvents()
}
