package platform

import (
	"errors"
	"runtime"
	"testing"
)

func TestLocationErrorCodes(t *testing.T) {
	for code, want := range map[string]error{
		"denied":      ErrLocationDenied,
		"timeout":     ErrLocationTimeout,
		"unavailable": ErrLocationUnavailable,
		"disabled":    ErrLocationUnavailable,
		"superseded":  ErrLocationUnavailable,
	} {
		if err := locationError(code); !errors.Is(err, want) {
			t.Errorf("locationError(%q) = %v, want %v", code, err, want)
		}
	}
	err := locationError("provider exploded")
	if !errors.Is(err, ErrLocationUnavailable) {
		t.Errorf("unknown code = %v, want wrapped unavailable", err)
	}
}

func TestLocateUnsupportedOffAndroid(t *testing.T) {
	if runtime.GOOS == "android" {
		t.Skip("desktop fallback check")
	}
	if _, err := Locate(); !errors.Is(err, ErrLocationUnsupported) {
		t.Fatalf("Locate = %v, want ErrLocationUnsupported", err)
	}
	if id := TakeLocationRequest(); id != 0 {
		t.Fatalf("TakeLocationRequest = %d, want 0", id)
	}
	CompleteLocationRequest(1, 1, 2, 3, 4, "")
}
