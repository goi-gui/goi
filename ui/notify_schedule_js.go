//go:build js

package ui

import (
	"errors"
	"time"
)

// NotifyAt has no browser implementation; a page uses its own notifications.
func NotifyAt(title, body string, at time.Time) (int, error) {
	return 0, errors.New("ui: a browser cannot schedule notifications")
}

// CancelNotification has no browser implementation.
func CancelNotification(id int) error { return nil }
