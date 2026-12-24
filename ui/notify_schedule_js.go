//go:build js

package ui

import (
	"sync"
	"time"
)

var browserSchedules = struct {
	sync.Mutex
	timers map[int]*time.Timer
}{}

// deliverScheduledBrowser is Notify; tests replace it to avoid the DOM.
var deliverScheduledBrowser = Notify

// NotifyAt shows a browser notification at a future time while the page is
// open. It returns an ID that CancelNotification can stop before it fires.
func NotifyAt(title, body string, at time.Time) (int, error) {
	id := nextNotifyID()
	d := time.Until(at)
	if d < 0 {
		d = 0
	}
	browserSchedules.Lock()
	if browserSchedules.timers == nil {
		browserSchedules.timers = make(map[int]*time.Timer)
	}
	browserSchedules.timers[id] = time.AfterFunc(d, func() {
		browserSchedules.Lock()
		_, active := browserSchedules.timers[id]
		if active {
			delete(browserSchedules.timers, id)
		}
		browserSchedules.Unlock()
		if active {
			_ = deliverScheduledBrowser(title, body)
		}
	})
	browserSchedules.Unlock()
	return id, nil
}

// CancelNotification stops a pending scheduled notification. Cancelling an
// unknown or already delivered ID is a no-op.
func CancelNotification(id int) error {
	browserSchedules.Lock()
	timer := browserSchedules.timers[id]
	delete(browserSchedules.timers, id)
	browserSchedules.Unlock()
	if timer != nil {
		timer.Stop()
	}
	return nil
}
