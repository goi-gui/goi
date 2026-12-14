package ui

import "github.com/goi-gui/goi/internal/platform"

// Announce asks the platform screen reader to read text now: an error, a
// result, a change the reader cannot see. A phone speaks it through TalkBack;
// a platform with no screen reader ignores it. The call returns at once.
func Announce(text string) {
	if text == "" {
		return
	}
	platform.QueueAnnouncement(text)
}

// TakeAnnouncement returns the queued line once, or "". The generated Android
// entry hands it to the activity's poll; an app has no reason to call it.
func TakeAnnouncement() string { return platform.TakeAnnouncement() }
