package platform

import (
	"testing"
	"time"
)

// TestNotificationQueue: a note keeps its title and body apart, one newline, and
// is taken once.
func TestNotificationQueue(t *testing.T) {
	QueueNotification("Build\nfinished", "3 files written")
	note := TakeNotification()
	if note != "Build finished\n3 files written" {
		t.Fatalf("note = %q", note)
	}
	if again := TakeNotification(); again != "" {
		t.Fatalf("a second take = %q", again)
	}
}

// TestPermissionRoundTrip: a blocked RequestPermission gets the activity's
// answer, and an answer nobody waits for is dropped.
func TestPermissionRoundTrip(t *testing.T) {
	go func() {
		for i := 0; i < 2000; i++ {
			if name := TakePermissionRequest(); name != "" {
				if name != "android.permission.CAMERA" {
					t.Errorf("requested %q", name)
				}
				CompletePermission(true)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if !RequestPermission("android.permission.CAMERA") {
		t.Fatal("the granted answer did not arrive")
	}
	CompletePermission(false) // nothing is waiting; it must not block or panic
}

// TestAnnouncementQueue: a queued line is read once, and a newline becomes a
// space so a JNI string stays one line.
func TestAnnouncementQueue(t *testing.T) {
	QueueAnnouncement("Saved\nfile")
	if got := TakeAnnouncement(); got != "Saved file" {
		t.Fatalf("announcement = %q", got)
	}
	if got := TakeAnnouncement(); got != "" {
		t.Fatalf("the announcement was read twice: %q", got)
	}
}
