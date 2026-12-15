package ui

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/goi-gui/goi/internal/platform"
)

var backgroundSeq atomic.Int64

type backgroundCallbacks struct {
	onCancel func()
	onPause  func()
}

var (
	backgroundCallbacksMu   sync.Mutex
	backgroundCallbacksByID = map[int]backgroundCallbacks{}
)

// BackgroundTask is one piece of long-running work that keeps a phone from
// suspending or killing the app while it runs. On Android the active task is a
// foreground service notification; on desktop or browser the goroutine already
// keeps running, so the handle records state for a consistent API.
//
// Start a task from Bind, an event handler or App.Post while the app is in
// front, update its text/progress, and call Stop when the work ends. A task is
// not persisted across process death; use ScheduleBackgroundJob for work that
// must survive a restart.
type BackgroundTask struct {
	id int
}

// BackgroundOptions configures a background task's notification.
type BackgroundOptions struct {
	Silent bool // use the silent/min-importance notification channel
}

// StartBackground begins a background task with the given notification title
// and body. Empty titles become "Working". On Android the first active task
// starts GoiTaskService as a DATA_SYNC foreground service; Android 14+
// requires FOREGROUND_SERVICE_DATA_SYNC, which the generated manifest declares
// automatically.
func StartBackground(title, body string) *BackgroundTask {
	return StartBackgroundWithOptions(title, body, BackgroundOptions{})
}

// StartBackgroundWithOptions is StartBackground with notification channel
// options.
func StartBackgroundWithOptions(title, body string, opt BackgroundOptions) *BackgroundTask {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Working"
	}
	id := int(backgroundSeq.Add(1))
	platform.StartBackgroundTask(id, title, body)
	if opt.Silent {
		platform.SetBackgroundTaskSilent(id, true)
	}
	return &BackgroundTask{id: id}
}

// Update changes the notification title and body of an active task.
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

// SetProgress shows a progress bar. pct 0..100 is determinate; pass -1 with
// indeterminate true for a spinning bar, or -1/false to hide it.
func (t *BackgroundTask) SetProgress(pct float64, indeterminate bool) {
	if t == nil {
		return
	}
	platform.SetBackgroundTaskProgress(t.id, pct, indeterminate)
}

// SetSilent switches the task between the normal and silent notification
// channel.
func (t *BackgroundTask) SetSilent(silent bool) {
	if t == nil {
		return
	}
	platform.SetBackgroundTaskSilent(t.id, silent)
}

// OnCancel registers a callback invoked on the UI goroutine when the user taps
// Cancel on the notification. A nil callback clears it. The callback should
// call Stop on the task when it has cleaned up.
func (t *BackgroundTask) OnCancel(fn func()) {
	if t == nil {
		return
	}
	backgroundCallbacksMu.Lock()
	cb := backgroundCallbacksByID[t.id]
	cb.onCancel = fn
	backgroundCallbacksByID[t.id] = cb
	backgroundCallbacksMu.Unlock()
}

// OnPause registers a callback invoked when the user taps Pause on the
// notification.
func (t *BackgroundTask) OnPause(fn func()) {
	if t == nil {
		return
	}
	backgroundCallbacksMu.Lock()
	cb := backgroundCallbacksByID[t.id]
	cb.onPause = fn
	backgroundCallbacksByID[t.id] = cb
	backgroundCallbacksMu.Unlock()
}

// Stop ends the task and, when it was the last active one, stops the Android
// foreground service and removes its notification. Calling Stop twice is safe.
func (t *BackgroundTask) Stop() {
	if t == nil {
		return
	}
	platform.StopBackgroundTask(t.id)
	backgroundCallbacksMu.Lock()
	delete(backgroundCallbacksByID, t.id)
	backgroundCallbacksMu.Unlock()
}

// BackgroundSupported reports whether this platform runs a real foreground
// service for tasks (true on Android; false on desktop/browser where the
// goroutine already stays alive).
func BackgroundSupported() bool { return platform.BackgroundSupported }

// ClearBackgroundTasks stops every active background task and removes its
// callbacks; called automatically when the app closes.
func ClearBackgroundTasks() {
	platform.StopAllBackgroundTasks()
	backgroundCallbacksMu.Lock()
	backgroundCallbacksByID = map[int]backgroundCallbacks{}
	backgroundCallbacksMu.Unlock()
}

// TakeTaskState returns the active background task summary as JSON for the
// generated Android service, or "". An app has no reason to call it.
func TakeTaskState() string { return platform.BackgroundTaskState() }

// TakeBackgroundTaskAction returns the next notification action ("cancel" or
// "pause") and task id for the generated Android entry. Apps have no reason to
// call it.
func TakeBackgroundTaskAction() (int, string) {
	id, action, _ := platform.TakeBackgroundTaskAction()
	return id, action
}

// ExecuteBackgroundTaskAction dispatches a notification action; the frame loop
// calls it automatically. Apps have no reason to call it.
func ExecuteBackgroundTaskAction(id int, action string) {
	platform.QueueBackgroundTaskAction(id, action)
}

// TakeBackgroundJobRequest returns the next Android JobScheduler request as
// JSON, or "". An app has no reason to call it.
func TakeBackgroundJobRequest() string { return platform.TakeBackgroundJobRequest() }

func pumpBackgroundTaskActions() {
	for {
		id, action, ok := platform.TakeBackgroundTaskAction()
		if !ok {
			return
		}
		backgroundCallbacksMu.Lock()
		cb := backgroundCallbacksByID[id]
		backgroundCallbacksMu.Unlock()
		switch action {
		case "cancel":
			if cb.onCancel != nil {
				cb.onCancel()
			}
		case "pause":
			if cb.onPause != nil {
				cb.onPause()
			}
		}
	}
}
