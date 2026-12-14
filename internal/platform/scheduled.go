package platform

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
)

type scheduledNotification struct {
	Op    string `json:"op"`
	ID    int    `json:"id"`
	At    int64  `json:"at,omitempty"`
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
}

var (
	scheduledMu    sync.Mutex
	scheduledQueue []string
)

// QueueScheduledNotification stores a request for the Android activity to arm
// an AlarmManager alarm. The ID is the caller's stable handle used by cancel.
func QueueScheduledNotification(id int, title, body string, at time.Time) {
	title = strings.ReplaceAll(title, "\n", " ")
	body = strings.ReplaceAll(body, "\n", " ")
	data, _ := json.Marshal(scheduledNotification{
		Op: "schedule", ID: id, At: at.UnixMilli(), Title: title, Body: body,
	})
	scheduledMu.Lock()
	scheduledQueue = append(scheduledQueue, string(data))
	scheduledMu.Unlock()
}

// QueueCancelNotification stores a request to cancel a scheduled notification
// by the ID QueueScheduledNotification returned.
func QueueCancelNotification(id int) {
	data, _ := json.Marshal(scheduledNotification{Op: "cancel", ID: id})
	scheduledMu.Lock()
	scheduledQueue = append(scheduledQueue, string(data))
	scheduledMu.Unlock()
}

// TakeScheduledNotification returns the next queued request once, or "".
func TakeScheduledNotification() string {
	scheduledMu.Lock()
	defer scheduledMu.Unlock()
	if len(scheduledQueue) == 0 {
		return ""
	}
	req := scheduledQueue[0]
	scheduledQueue = scheduledQueue[1:]
	return req
}
