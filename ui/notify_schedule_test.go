//go:build !js && !android

package ui

import (
	"sync"
	"testing"
	"time"
)

func TestNotifyAtDeliversAndCancels(t *testing.T) {
	var mu sync.Mutex
	var got []string
	old := deliverScheduled
	deliverScheduled = func(title, body string) error {
		mu.Lock()
		got = append(got, title+"/"+body)
		mu.Unlock()
		return nil
	}
	defer func() { deliverScheduled = old }()

	id, err := NotifyAt("ready", "now", time.Now().Add(20*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatal("id is zero")
	}
	deadline := time.Now().Add(time.Second)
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
	if got[0] != "ready/now" {
		t.Fatalf("delivered %q", got[0])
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
