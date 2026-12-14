//go:build !android

package platform

// Locate reports ErrLocationUnsupported where the platform has no bridge yet.
func Locate() (Location, error) { return Location{}, ErrLocationUnsupported }

// TakeLocationRequest is a no-op outside Android.
func TakeLocationRequest() int { return 0 }

// CompleteLocationRequest is a no-op outside Android.
func CompleteLocationRequest(id int, latitude, longitude, accuracy float64, timestampMs int64, reason string) {
}
