package platform

import (
	"errors"
	"fmt"
	"time"
)

// Location errors shared by every platform build.
var (
	ErrLocationUnsupported = errors.New("platform: location is not available on this platform")
	ErrLocationDenied      = errors.New("platform: location permission is not granted")
	ErrLocationUnavailable = errors.New("platform: no location provider is available")
	ErrLocationTimeout     = errors.New("platform: location request timed out")
)

// Location is one position fix.
type Location struct {
	Latitude  float64
	Longitude float64
	Accuracy  float64
	Time      time.Time
}

func locationError(reason string) error {
	switch reason {
	case "denied":
		return ErrLocationDenied
	case "timeout":
		return ErrLocationTimeout
	case "unavailable", "disabled", "superseded":
		return ErrLocationUnavailable
	default:
		return fmt.Errorf("%w: %s", ErrLocationUnavailable, reason)
	}
}
