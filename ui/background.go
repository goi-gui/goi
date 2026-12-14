package ui

import (
	"strings"
	"sync/atomic"

	"github.com/goi-gui/goi/internal/platform"
)

var backgroundSeq atomic.Int64

// BackgroundTask is one piece of long-running work that keeps a phone from
// suspending or killing the app while it runs. On Android the active task is a
// foreground service with an ongoing notification; on a desktop or browser the
// goroutine already keeps running, so the handle only records state.
//
// Start a task from Bind, an event handler or App.Post while the app is in
// front, update its text as progress changes, and call Stop when the work ends.
// A task is not persisted: if Android kills the process, the handle is gone and
// the foreground service stops. Use NotifyAt for work that must survive a
// process restart. It is safe to call Update and Stop on a nil handle.
type BackgroundTask struct {
	id int
}

// StartBackground begins a background task with the given notification title
// and body. Empty titles become "Working". On Android the first active task
// starts GoiTaskService and asks the system for a DATA_SYNC foreground service;
// declare no extra permission beyond the ones the generated manifest adds.
// Starting from the background is restricted by Android 12 and newer, so call
// this while the app is visible.
func StartBackground(title, body string) *BackgroundTask {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Working"
	}
	id := int(backgroundSeq.Add(1))
	platform.StartBackgroundTask(id, title, body)
	return &BackgroundTask{id: id}
}

// Update changes the notification title and body of an active task. On Android
// it is picked up by the foreground service within about half a second.
func (t *BackgroundTask) Update(title, body string) {
	if t == nil {
		return
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Working"
	}
	platform.UpdateBackgroundTask(t.id, title, body)
}

// Stop ends the task and, when it was the last active one, stops the Android
// foreground service and removes its notification. Calling Stop twice is safe.
func (t *BackgroundTask) Stop() {
	if t == nil {
		return
	}
	platform.StopBackgroundTask(t.id)
}

// TakeTaskState returns the active background task summary as JSON for the
// generated Android service, or "". An app has no reason to call it.
func TakeTaskState() string { return platform.BackgroundTaskState() }
