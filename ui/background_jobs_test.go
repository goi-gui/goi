package ui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

func TestBackgroundTaskStateProgressActions(t *testing.T) {
	ClearBackgroundTasks()
	defer ClearBackgroundTasks()
	task := StartBackgroundWithOptions("Syncing", "files", BackgroundOptions{Silent: true})
	task.SetProgress(42, false)
	var state map[string]any
	if err := json.Unmarshal([]byte(TakeTaskState()), &state); err != nil {
		t.Fatal(err)
	}
	if state["count"].(float64) != 1 || state["progress"].(float64) != 42 || !state["silent"].(bool) {
		t.Errorf("state = %v", state)
	}
	tasks := state["tasks"].([]any)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %v", tasks)
	}
	var cancelled, paused atomic.Bool
	task.OnCancel(func() { cancelled.Store(true) })
	task.OnPause(func() { paused.Store(true) })
	ExecuteBackgroundTaskAction(task.id, "cancel")
	pumpBackgroundTaskActions()
	if !cancelled.Load() || paused.Load() {
		t.Errorf("callbacks cancel=%v pause=%v", cancelled.Load(), paused.Load())
	}
	ExecuteBackgroundTaskAction(task.id, "pause")
	pumpBackgroundTaskActions()
	if !paused.Load() {
		t.Error("pause callback not called")
	}
	task.SetProgress(-1, true)
	if !strings.Contains(TakeTaskState(), `"indeterminate":true`) {
		t.Error("indeterminate progress not in state")
	}
	task.Stop()
	if TakeTaskState() != "" {
		t.Error("task stopped but state remains")
	}
	if BackgroundSupported() {
		t.Error("desktop reports background service supported")
	}
}

func TestBackgroundJobPersistenceResumeAndCancel(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "jobs.json")
	SetBackgroundJobStorePath(store)
	defer SetBackgroundJobStorePath("")
	var calls atomic.Int32
	results := make(chan BackgroundJob, 8)
	RegisterBackgroundJob("work-test", func(ctx context.Context, job BackgroundJob) (string, error) {
		calls.Add(1)
		return "ok:" + job.Payload, nil
	})
	RegisterBackgroundJob("fail-test", func(ctx context.Context, job BackgroundJob) (string, error) {
		return "", errors.New("boom")
	})
	OnBackgroundJobResult(func(j BackgroundJob) {
		select {
		case results <- j:
		default:
		}
	})
	defer OnBackgroundJobResult(nil)
	job, err := ScheduleBackgroundJob(BackgroundJob{Name: "work-test", Payload: "x", MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case done := <-results:
		if done.ID != job.ID || done.Status != "done" || done.Result != "ok:x" {
			t.Errorf("job = %+v", done)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("job did not finish")
	}
	if got, ok := BackgroundJobByID(job.ID); !ok || got.Status != "done" || got.Result != "ok:x" {
		t.Errorf("persisted job = %+v ok=%v", got, ok)
	}
	fail, err := ScheduleBackgroundJob(BackgroundJob{Name: "fail-test", MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := BackgroundJobByID(fail.ID); ok && j.Status == "failed" {
			if !strings.Contains(j.Error, "boom") {
				t.Errorf("failed error = %q", j.Error)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if j, _ := BackgroundJobByID(fail.ID); j.Status != "failed" {
		t.Fatalf("fail job = %+v", j)
	}
	// Cancel removes a delayed job before it runs.
	delayed, err := ScheduleBackgroundJob(BackgroundJob{Name: "work-test", NotBefore: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := CancelBackgroundJob(delayed.ID); err != nil {
		t.Fatal(err)
	}
	if j, _ := BackgroundJobByID(delayed.ID); j.Status != "canceled" {
		t.Errorf("canceled job = %+v", j)
	}
	if err := CancelBackgroundJob("missing"); err == nil {
		t.Error("missing job cancel succeeded")
	}
	// Simulate a process death while a job was running.
	raw := []byte(`{"jobs":[{"id":"dead-1","name":"work-test","payload":"resume","maxAttempts":3,"attempts":1,"status":"running","notBefore":"2020-01-01T00:00:00Z"}]}`)
	if err := os.WriteFile(store, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	SetBackgroundJobStorePath(store)
	recovered := RecoveredBackgroundJobs()
	if len(recovered) != 1 || recovered[0].ID != "dead-1" || recovered[0].Status != "queued" {
		t.Fatalf("recovered = %+v", recovered)
	}
	if len(RecoveredBackgroundJobs()) != 0 {
		t.Error("recovered list not cleared")
	}
	ResumeBackgroundJobs()
	select {
	case done := <-results:
		if done.ID != "dead-1" && done.Status != "done" {
			// may receive earlier fail result; keep waiting for target
		}
	case <-time.After(3 * time.Second):
		t.Fatal("recovered job did not resume")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := BackgroundJobByID("dead-1"); ok && j.Status == "done" && j.Result == "ok:resume" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if j, _ := BackgroundJobByID("dead-1"); j.Status != "done" || j.Result != "ok:resume" {
		t.Errorf("recovered job after resume = %+v", j)
	}
	// Android job requests are queued for the generated poll.
	if got := TakeBackgroundJobRequest(); !strings.Contains(got, "schedule") {
		t.Errorf("job request = %q", got)
	}
	_ = platform.BackgroundSupported
}
