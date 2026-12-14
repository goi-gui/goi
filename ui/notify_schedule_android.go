package ui

import (
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

// NotifyAt schedules an Android alarm that posts a notification at the given
// time, even when the app is in the background. It returns an ID for
// CancelNotification.
func NotifyAt(title, body string, at time.Time) (int, error) {
	id := nextNotifyID()
	platform.QueueScheduledNotification(id, title, body, at)
	return id, nil
}

// CancelNotification removes the alarm and dismisses any notification with the
// ID returned by NotifyAt. Cancelling an unknown ID is a no-op.
func CancelNotification(id int) error {
	platform.QueueCancelNotification(id)
	return nil
}

// TakeScheduledNotification returns the next queued schedule or cancel request
// once, as JSON. The generated Android entry hands it to Java; an app has no
// reason to call it.
func TakeScheduledNotification() string { return platform.TakeScheduledNotification() }
