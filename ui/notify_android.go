package ui

import "github.com/goi-gui/goi/internal/platform"

// Notify posts to the phone's notification shade. The activity's poll carries
// the note to Java, which asks for POST_NOTIFICATIONS the first time (Android
// 13 and newer) and posts through a channel named after the app. The call
// returns at once; the shade owns the notification from then on.
func Notify(title, body string) error {
	platform.QueueNotification(title, body)
	return nil
}

// TakeNotification returns the queued note once, as "title\nbody". The generated
// Android entry hands it to Java; an app has no reason to call it.
func TakeNotification() string { return platform.TakeNotification() }
