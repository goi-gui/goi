package ui

import (
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

// Notify posts a local notification to the iOS notification centre. The system
// asks for permission the first time; the call returns at once.
func Notify(title, body string) error {
	return platform.IOSNotify(title, body)
}

// NotifyAt schedules a local notification at a future time, even when the app
// is closed. It returns an ID CancelNotification can use before or after it
// fires.
func NotifyAt(title, body string, at time.Time) (int, error) {
	id := nextNotifyID()
	platform.IOSNotifyAt(id, title, body, at)
	return id, nil
}

// CancelNotification removes a scheduled or already delivered notification.
func CancelNotification(id int) error {
	platform.IOSCancelNotification(id)
	return nil
}
