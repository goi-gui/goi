package ui

import (
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

// Location errors returned by Locate.
var (
	ErrLocationUnsupported = platform.ErrLocationUnsupported
	ErrLocationDenied      = platform.ErrLocationDenied
	ErrLocationUnavailable = platform.ErrLocationUnavailable
	ErrLocationTimeout     = platform.ErrLocationTimeout
)

// Location is one position fix: latitude and longitude in degrees, accuracy in
// metres, and the time the fix was taken.
type Location struct {
	Latitude  float64
	Longitude float64
	Accuracy  float64
	Time      time.Time
}

// Locate asks the phone for one fresh location fix and blocks until it arrives
// or 30 seconds pass. It returns ErrLocationUnsupported on desktop and browser
// builds, ErrLocationDenied when the permission was not granted, and
// ErrLocationTimeout or ErrLocationUnavailable when no provider answers.
//
// On Android the manifest must declare ACCESS_FINE_LOCATION or
// ACCESS_COARSE_LOCATION and the app must ask for it first with
// RequestPermission. Locate can wait for a GPS or network fix, so run it from a
// goroutine and deliver the result with App.Post when the UI must keep painting.
func Locate() (Location, error) {
	l, err := platform.Locate()
	if err != nil {
		return Location{}, err
	}
	return Location{Latitude: l.Latitude, Longitude: l.Longitude, Accuracy: l.Accuracy, Time: l.Time}, nil
}

// TakeLocationRequest returns the location request id the generated Android
// entry hands to Java, or 0 when there is none. An app has no reason to call it.
func TakeLocationRequest() int { return platform.TakeLocationRequest() }

// CompleteLocationRequest delivers the activity's location answer. The
// generated Android entry calls it from Java; an app has no reason to.
func CompleteLocationRequest(id int, latitude, longitude, accuracy float64, timestampMs int64, reason string) {
	platform.CompleteLocationRequest(id, latitude, longitude, accuracy, timestampMs, reason)
}
