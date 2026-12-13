package platform

import (
	"testing"
	"time"
)

// TestSaveRoundTrip: a blocked SaveTempFile leaves the name, type and path for
// the activity, and the answer that comes back is the one it returns.
func TestSaveRoundTrip(t *testing.T) {
	go func() {
		for i := 0; i < 2000; i++ {
			request := TakeSaveRequest()
			if request != "" {
				if request != "note.txt\ntext/plain\n/cache/goi-save-1.txt" {
					t.Errorf("request = %q", request)
				}
				CompleteSave(true)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if !SaveTempFile("note.txt", "text/plain", "/cache/goi-save-1.txt") {
		t.Fatal("SaveTempFile reported no save")
	}
	CompleteSave(false) // nothing is waiting; it must not block

	go func() {
		for i := 0; i < 2000; i++ {
			if TakeSaveRequest() != "" {
				CompleteSave(false)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if SaveTempFile("note.txt", "text/plain", "/cache/x") {
		t.Fatal("a dismissed save reported a save")
	}
}
