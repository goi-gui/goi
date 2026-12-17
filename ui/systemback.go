package ui

import (
	"sync"

	"github.com/goi-gui/goi/internal/platform"
)

// systemBackEvent is one native back-gesture report, queued from a platform
// callback and applied on the UI goroutine at the start of a frame.
type systemBackEvent struct {
	kind     int
	progress float64
	edge     int
}

var systemBack struct {
	mu     sync.Mutex
	events []systemBackEvent
}

func init() {
	platform.SetSystemBackHook(func(kind int, progress float64, edge int) {
		pushSystemBack(systemBackEvent{kind: kind, progress: progress, edge: edge})
	})
}

func pushSystemBack(ev systemBackEvent) {
	systemBack.mu.Lock()
	systemBack.events = append(systemBack.events, ev)
	systemBack.mu.Unlock()
}

func takeSystemBackEvents() []systemBackEvent {
	systemBack.mu.Lock()
	if len(systemBack.events) == 0 {
		systemBack.mu.Unlock()
		return nil
	}
	ev := systemBack.events
	systemBack.events = nil
	systemBack.mu.Unlock()
	return ev
}

// SystemBackStart tells the app a native edge/touch back gesture began. edge
// is 0 for the left screen edge and 1 for the right; -1 when unknown.
func SystemBackStart(edge int) {
	pushSystemBack(systemBackEvent{kind: platform.SystemBackStart, edge: edge})
	platform.PostEmptyEvent()
}

// SystemBackProgress carries the native gesture's share, 0 to 1.
func SystemBackProgress(progress float64) {
	pushSystemBack(systemBackEvent{kind: platform.SystemBackProgress, progress: progress})
	platform.PostEmptyEvent()
}

// SystemBackCancel drops a native back gesture and restores the page.
func SystemBackCancel() {
	pushSystemBack(systemBackEvent{kind: platform.SystemBackCancel})
	platform.PostEmptyEvent()
}

// SystemBackInvoke finishes a native back gesture, or runs back when no
// gesture preview was active.
func SystemBackInvoke() {
	pushSystemBack(systemBackEvent{kind: platform.SystemBackInvoke})
	platform.PostEmptyEvent()
}
