//go:build js

package ui

import (
	"sync"
	"testing"
	"time"
)

func TestBrowserNotifyAtDeliversAndCancels(t *testing.T) {
	var mu sync.Mutex
	var got []string
	old := deliverScheduledBrowser
	deliverScheduledBrowser = func(title, body string) error {
		mu.Lock()
		got = append(got, title+"/"+body)
		mu.Unlock()
		return nil
	}
	defer func() { deliverScheduledBrowser = old }()

	id, err := NotifyAt("ready", "now", time.Now().Add(20*time.Millisecond))
	if err != nil || id == 0 {
		t.Fatalf("NotifyAt = %d, %v", id, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled notification did not arrive")
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancelID, err := NotifyAt("later", "canceled", time.Now().Add(60*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if err := CancelNotification(cancelID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(90 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("canceled notification delivered: %v", got)
	}
}
