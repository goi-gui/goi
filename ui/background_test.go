package ui

import (
	"strings"
	"testing"
)

func TestBackgroundTaskState(t *testing.T) {
	var nilTask *BackgroundTask
	nilTask.Update("x", "y")
	nilTask.Stop()

	task := StartBackground("  Sync  ", "1/2")
	if state := TakeTaskState(); !strings.Contains(state, `"title":"Sync"`) || !strings.Contains(state, `"count":1`) {
		t.Fatalf("state after start = %q", state)
	}
	task.Update("", "2/2")
	if state := TakeTaskState(); !strings.Contains(state, `"title":"Working"`) || !strings.Contains(state, `"body":"2/2"`) {
		t.Fatalf("state after update = %q", state)
	}
	task.Stop()
	task.Stop()
	if state := TakeTaskState(); state != "" {
		t.Fatalf("state after stop = %q, want empty", state)
	}
}
