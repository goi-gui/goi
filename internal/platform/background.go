package platform

import (
	"encoding/json"
	"sync"
)

type backgroundTask struct {
	title         string
	body          string
	progress      float64 // -1 = no progress bar
	indeterminate bool
	silent        bool
}

type backgroundTaskState struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	Body          string  `json:"body"`
	Progress      float64 `json:"progress"`
	Indeterminate bool    `json:"indeterminate"`
	Silent        bool    `json:"silent"`
}

type backgroundState struct {
	Enabled       bool                  `json:"enabled"`
	Title         string                `json:"title"`
	Body          string                `json:"body"`
	Count         int                   `json:"count"`
	Progress      float64               `json:"progress"`
	Indeterminate bool                  `json:"indeterminate"`
	Silent        bool                  `json:"silent"`
	Tasks         []backgroundTaskState `json:"tasks"`
}

type backgroundAction struct {
	id     int
	action string
}

var (
	backgroundMu          sync.Mutex
	backgroundOrder       []int
	backgroundTasks       = map[int]backgroundTask{}
	backgroundActionQueue []backgroundAction
)

// StartBackgroundTask registers a task that needs the app kept alive. The
// generated Android activity uses the state to run a foreground service; other
// platforms keep the state only so the API is uniform.
func StartBackgroundTask(id int, title, body string) {
	backgroundMu.Lock()
	if _, ok := backgroundTasks[id]; !ok {
		backgroundOrder = append(backgroundOrder, id)
	}
	backgroundTasks[id] = backgroundTask{title: title, body: body, progress: -1}
	moveTaskToEndLocked(id)
	backgroundMu.Unlock()
	applyBackgroundTasks()
}

// applyBackgroundTasks notifies the platform that the active task set changed.
var applyBackgroundTasks = func() {}

// UpdateBackgroundTask replaces the notification text of an active task. An
// update for an unknown or stopped task is ignored.
func UpdateBackgroundTask(id int, title, body string) {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	if _, ok := backgroundTasks[id]; !ok {
		return
	}
	t := backgroundTasks[id]
	t.title, t.body = title, body
	backgroundTasks[id] = t
	moveTaskToEndLocked(id)
}

// SetBackgroundTaskProgress updates a task's progress bar. pct 0..100 shows a
// determinate bar; negative values hide it (indeterminate=true shows an
// indeterminate bar).
func SetBackgroundTaskProgress(id int, pct float64, indeterminate bool) {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	t, ok := backgroundTasks[id]
	if !ok {
		return
	}
	if indeterminate || pct < 0 || pct > 100 {
		if indeterminate {
			t.progress = -1
			t.indeterminate = true
		} else {
			t.progress = -1
			t.indeterminate = false
		}
	} else {
		t.progress = pct
		t.indeterminate = false
	}
	backgroundTasks[id] = t
}

// SetBackgroundTaskSilent chooses the silent notification channel for a task.
func SetBackgroundTaskSilent(id int, silent bool) {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	t, ok := backgroundTasks[id]
	if !ok {
		return
	}
	t.silent = silent
	backgroundTasks[id] = t
}

// StopBackgroundTask removes a task. Stopping an unknown or already stopped
// task is a no-op.
func StopBackgroundTask(id int) {
	backgroundMu.Lock()
	if _, ok := backgroundTasks[id]; !ok {
		backgroundMu.Unlock()
		return
	}
	delete(backgroundTasks, id)
	for i, queued := range backgroundOrder {
		if queued == id {
			backgroundOrder = append(backgroundOrder[:i], backgroundOrder[i+1:]...)
			break
		}
	}
	backgroundMu.Unlock()
	applyBackgroundTasks()
}

// StopAllBackgroundTasks removes every active task, used when the app closes.
func StopAllBackgroundTasks() {
	backgroundMu.Lock()
	had := len(backgroundTasks) > 0
	clear(backgroundTasks)
	backgroundOrder = nil
	backgroundMu.Unlock()
	if had {
		applyBackgroundTasks()
	}
}

func moveTaskToEndLocked(id int) {
	for i, queued := range backgroundOrder {
		if queued == id {
			backgroundOrder = append(append(backgroundOrder[:i], backgroundOrder[i+1:]...), id)
			return
		}
	}
}

// BackgroundTaskState returns the active task summary as JSON for the Android
// foreground service, or "" when no task is active. Tasks lists each active
// task for per-task notifications; title/body/count describe the most recent.
func BackgroundTaskState() string {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	if len(backgroundOrder) == 0 {
		return ""
	}
	tasks := make([]backgroundTaskState, 0, len(backgroundOrder))
	for _, id := range backgroundOrder {
		t := backgroundTasks[id]
		tasks = append(tasks, backgroundTaskState{
			ID: id, Title: t.title, Body: t.body, Progress: t.progress,
			Indeterminate: t.indeterminate, Silent: t.silent,
		})
	}
	last := tasks[len(tasks)-1]
	b, err := json.Marshal(backgroundState{
		Enabled: true, Title: last.Title, Body: last.Body, Count: len(tasks),
		Progress: last.Progress, Indeterminate: last.Indeterminate, Silent: last.Silent,
		Tasks: tasks,
	})
	if err != nil {
		return ""
	}
	return string(b)
}

// QueueBackgroundTaskAction stores a notification action tapped by the user
// (for example "cancel" or "pause") for the UI loop to consume.
func QueueBackgroundTaskAction(id int, action string) {
	backgroundMu.Lock()
	backgroundActionQueue = append(backgroundActionQueue, backgroundAction{id: id, action: action})
	backgroundMu.Unlock()
}

// TakeBackgroundTaskAction returns the oldest queued action once, or ok=false.
func TakeBackgroundTaskAction() (id int, action string, ok bool) {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	if len(backgroundActionQueue) == 0 {
		return 0, "", false
	}
	a := backgroundActionQueue[0]
	backgroundActionQueue = backgroundActionQueue[1:]
	return a.id, a.action, true
}

// BackgroundSupported reports whether the platform runs real foreground
// services; false means BackgroundTask only tracks state while the goroutine
// keeps running.
var BackgroundSupported = false
