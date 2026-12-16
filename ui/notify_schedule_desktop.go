//go:build !js && !android && !ios

package ui

import (
	"sync"
	"time"
)

var desktopSchedules = struct {
	sync.Mutex
	timers map[int]*time.Timer
}{}

// deliverScheduled is Notify in production; a test replaces it to avoid waking
// the desktop notification service.
var deliverScheduled = Notify

// NotifyAt shows a desktop notification at a future time while the app is
// running. It returns an ID that CancelNotification can use before it fires.
func NotifyAt(title, body string, at time.Time) (int, error) {
	id := nextNotifyID()
	d := time.Until(at)
	if d < 0 {
		d = 0
	}
	desktopSchedules.Lock()
	if desktopSchedules.timers == nil {
		desktopSchedules.timers = make(map[int]*time.Timer)
	}
	desktopSchedules.timers[id] = time.AfterFunc(d, func() {
		desktopSchedules.Lock()
		_, active := desktopSchedules.timers[id]
		if active {
			delete(desktopSchedules.timers, id)
		}
		desktopSchedules.Unlock()
		if active {
			_ = deliverScheduled(title, body)
		}
	})
	desktopSchedules.Unlock()
	return id, nil
}

// CancelNotification cancels a pending scheduled notification. Cancelling an
// unknown or already delivered ID is a no-op.
func CancelNotification(id int) error {
	desktopSchedules.Lock()
	timer := desktopSchedules.timers[id]
	delete(desktopSchedules.timers, id)
	desktopSchedules.Unlock()
	if timer != nil {
		timer.Stop()
	}
	return nil
}
