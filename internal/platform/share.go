package platform

import (
	"errors"
	"sync"
)

// ErrNoShare is what ui.Share returns where the platform has no share sheet.
var ErrNoShare = errors.New("this platform has no share sheet")

// shareMu guards pendingShare, the text Java takes on its next poll.
var (
	shareMu      sync.Mutex
	pendingShare string
)

// QueueShare hands a text to the platform's share sheet. The Android entry
// exposes it to Java, which starts the chooser; the poll is what carries it,
// since a Go callback into Java would need the whole JNI lifetime dance.
func QueueShare(text string) {
	shareMu.Lock()
	pendingShare = text
	shareMu.Unlock()
	if deliverShare != nil {
		deliverShare(text)
	}
}

// deliverShare is what presents the share sheet when a platform does not need
// to wait for a poll. Android leaves it nil and reads the queue from Java.
var deliverShare func(string)

// TakeShare returns the queued share text once, so a poll that finds the same
// text again does not open the sheet twice.
func TakeShare() string {
	shareMu.Lock()
	defer shareMu.Unlock()
	text := pendingShare
	pendingShare = ""
	return text
}
