package platform

import (
	"encoding/json"
	"sync"
)

type backgroundTask struct {
	title string
	body  string
}

type backgroundState struct {
	Enabled bool   `json:"enabled"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Count   int    `json:"count"`
}

var (
	backgroundMu    sync.Mutex
	backgroundOrder []int
	backgroundTasks = map[int]backgroundTask{}
)

// StartBackgroundTask registers a task that needs the app kept alive. The
// generated Android activity uses the state to run a foreground service; other
// platforms keep the state only so the API is uniform.
func StartBackgroundTask(id int, title, body string) {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	if _, ok := backgroundTasks[id]; !ok {
		backgroundOrder = append(backgroundOrder, id)
	}
	backgroundTasks[id] = backgroundTask{title: title, body: body}
	moveTaskToEndLocked(id)
}

// UpdateBackgroundTask replaces the notification text of an active task. An
// update for an unknown or stopped task is ignored.
func UpdateBackgroundTask(id int, title, body string) {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	if _, ok := backgroundTasks[id]; !ok {
		return
	}
	backgroundTasks[id] = backgroundTask{title: title, body: body}
	moveTaskToEndLocked(id)
}

// StopBackgroundTask removes a task. Stopping an unknown or already stopped
// task is a no-op.
func StopBackgroundTask(id int) {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	if _, ok := backgroundTasks[id]; !ok {
		return
	}
	delete(backgroundTasks, id)
	for i, queued := range backgroundOrder {
		if queued == id {
			backgroundOrder = append(backgroundOrder[:i], backgroundOrder[i+1:]...)
			break
		}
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
// foreground service, or "" when no task is active. With several tasks the
// most recently started or updated one supplies the notification text and
// count reports how many are running.
func BackgroundTaskState() string {
	backgroundMu.Lock()
	defer backgroundMu.Unlock()
	if len(backgroundOrder) == 0 {
		return ""
	}
	task := backgroundTasks[backgroundOrder[len(backgroundOrder)-1]]
	b, err := json.Marshal(backgroundState{
		Enabled: true,
		Title:   task.title,
		Body:    task.body,
		Count:   len(backgroundOrder),
	})
	if err != nil {
		return ""
	}
	return string(b)
}
