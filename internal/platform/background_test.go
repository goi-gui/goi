package platform

import (
	"encoding/json"
	"testing"
)

func TestBackgroundTaskState(t *testing.T) {
	defer func() {
		StopBackgroundTask(1)
		StopBackgroundTask(2)
	}()
	StopBackgroundTask(1)
	StopBackgroundTask(2)
	if got := BackgroundTaskState(); got != "" {
		t.Fatalf("initial state = %q, want empty", got)
	}
	StartBackgroundTask(1, "Downloading", "10%")
	StartBackgroundTask(2, "Uploading", "20%")
	check := func(wantTitle, wantBody string, wantCount int) {
		t.Helper()
		var st backgroundState
		if err := json.Unmarshal([]byte(BackgroundTaskState()), &st); err != nil {
			t.Fatalf("state JSON: %v", err)
		}
		if !st.Enabled || st.Title != wantTitle || st.Body != wantBody || st.Count != wantCount {
			t.Fatalf("state = %+v, want %q/%q count %d", st, wantTitle, wantBody, wantCount)
		}
	}
	check("Uploading", "20%", 2)
	UpdateBackgroundTask(1, "Downloading", "40%")
	check("Downloading", "40%", 2)
	UpdateBackgroundTask(99, "ghost", "")
	check("Downloading", "40%", 2)
	StopBackgroundTask(1)
	check("Uploading", "20%", 1)
	StopBackgroundTask(1)
	check("Uploading", "20%", 1)
	StopBackgroundTask(2)
	if got := BackgroundTaskState(); got != "" {
		t.Fatalf("final state = %q, want empty", got)
	}
}
