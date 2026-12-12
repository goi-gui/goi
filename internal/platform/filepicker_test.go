package platform

import (
	"testing"
	"time"
)

// TestFilePickerRoundTrip: a blocked PickFiles gets the activity's paths, the
// request asks for one file or several, and an answer nobody waits for is
// dropped.
func TestFilePickerRoundTrip(t *testing.T) {
	go func() {
		for i := 0; i < 2000; i++ {
			req := TakeFileRequest()
			if req != "" {
				if req != "image/png\n0" {
					t.Errorf("request = %q", req)
				}
				CompleteFiles([]string{"/cache/a.png", "/cache/b.png"})
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	paths, canceled := PickFiles("image/png", false)
	if canceled || len(paths) != 2 || paths[0] != "/cache/a.png" {
		t.Fatalf("PickFiles = %v %v", paths, canceled)
	}
	CompleteFiles(nil) // nothing is waiting; it must not block

	// A canceled picker reports no paths.
	go func() {
		for i := 0; i < 2000; i++ {
			if TakeFileRequest() != "" {
				CompleteFiles(nil)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if paths, canceled := PickFiles("image/png", true); !canceled || paths != nil {
		t.Fatalf("a canceled pick = %v %v", paths, canceled)
	}
}
