package platform

import (
	"encoding/json"
	"testing"
	"time"
)

func TestScheduledNotificationQueue(t *testing.T) {
	at := time.UnixMilli(1700000000123)
	QueueScheduledNotification(42, "Title\nline", "Body\ntext", at)
	QueueCancelNotification(42)

	first := TakeScheduledNotification()
	var req struct {
		Op    string `json:"op"`
		ID    int    `json:"id"`
		At    int64  `json:"at"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := json.Unmarshal([]byte(first), &req); err != nil {
		t.Fatal(err)
	}
	if req.Op != "schedule" || req.ID != 42 || req.At != at.UnixMilli() ||
		req.Title != "Title line" || req.Body != "Body text" {
		t.Fatalf("schedule request = %+v", req)
	}
	second := TakeScheduledNotification()
	if err := json.Unmarshal([]byte(second), &req); err != nil {
		t.Fatal(err)
	}
	if req.Op != "cancel" || req.ID != 42 {
		t.Fatalf("cancel request = %+v", req)
	}
	if TakeScheduledNotification() != "" {
		t.Fatal("queue not empty after draining")
	}
}
