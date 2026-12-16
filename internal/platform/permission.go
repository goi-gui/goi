package platform

import (
	"strings"
	"sync"
	"time"
)

// The notification and permission queues are what the generated Android entry
// hands to Java: a request is set here and the activity's poll picks it up. The
// other direction uses a native call, like the insets do.

var (
	notifyMu      sync.Mutex
	pendingNote   string
	permissionMu  sync.Mutex
	pendingPerm   string
	permissionAck chan bool
	announceMu    sync.Mutex
	announcement  string
)

// QueueNotification stores a notification for the activity to post. A newline is
// the separator the entry uses to pass the title and the body in one JNI string,
// so it is replaced rather than splitting one notification into two.
func QueueNotification(title, body string) {
	title = strings.ReplaceAll(title, "\n", " ")
	body = strings.ReplaceAll(body, "\n", " ")
	notifyMu.Lock()
	pendingNote = title + "\n" + body
	notifyMu.Unlock()
}

// TakeNotification returns the queued note once, “ when there is none.
func TakeNotification() string {
	notifyMu.Lock()
	defer notifyMu.Unlock()
	note := pendingNote
	pendingNote = ""
	return note
}

// QueueAnnouncement stores a line for a platform screen reader to speak. The
// Android activity's poll picks it up; other platforms have no reader yet.
func QueueAnnouncement(text string) {
	text = strings.ReplaceAll(text, "\n", " ")
	announceMu.Lock()
	announcement = text
	announceMu.Unlock()
	if deliverAnnouncement != nil {
		deliverAnnouncement(text)
	}
}

// deliverAnnouncement lets a platform speak immediately instead of waiting
// for the Android activity poll.
var deliverAnnouncement func(string)

// TakeAnnouncement returns the queued line once, or "".
func TakeAnnouncement() string {
	announceMu.Lock()
	defer announceMu.Unlock()
	text := announcement
	announcement = ""
	return text
}

// RequestPermission asks the system for one runtime permission and reports the
// user's answer. A phone shows its own dialog; the activity's poll carries the
// request and a native call carries the answer back. The call blocks, like the
// desktop file dialogs, because the dialog is modal and the app is paused under
// it. A platform without runtime permissions grants everything.
func RequestPermission(name string) bool {
	ch := make(chan bool, 1)
	permissionMu.Lock()
	pendingPerm = name
	permissionAck = ch
	permissionMu.Unlock()
	// An activity destroyed under the dialog never answers; the caller gets
	// "no" instead of hanging forever.
	select {
	case granted := <-ch:
		return granted
	case <-time.After(5 * time.Minute):
		return false
	}
}

// TakePermissionRequest returns the pending permission once, or "".
func TakePermissionRequest() string {
	permissionMu.Lock()
	defer permissionMu.Unlock()
	name := pendingPerm
	pendingPerm = ""
	return name
}

// CompletePermission delivers the activity's answer to a blocked
// RequestPermission. An answer with nobody waiting is dropped.
func CompletePermission(granted bool) {
	permissionMu.Lock()
	ch := permissionAck
	permissionAck = nil
	permissionMu.Unlock()
	if ch != nil {
		ch <- granted
	}
}

// PermissionSupported reports whether the platform shows runtime permission
// dialogs. A desktop grants what an app can do at launch.
func PermissionSupported() bool { return supportedPermissions }
