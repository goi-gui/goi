package platform

import (
	"errors"
	"runtime"
	"testing"
)

func TestTrayRejectsInvalidIcon(t *testing.T) {
	err := SetTray(nil, TrayIcon{}, "", nil, nil)
	if runtime.GOOS == "android" {
		if !errors.Is(err, ErrTrayUnsupported) {
			t.Fatalf("android SetTray = %v, want ErrTrayUnsupported", err)
		}
		return
	}
	if err == nil {
		t.Fatal("SetTray accepted an empty icon")
	}
	ClearTray()
}
