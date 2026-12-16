//go:build !android && !js && !ios

package platform

// LocateWithOptions reports ErrLocationUnsupported on desktop platforms without
// a location provider. Apps can show status text or point users at settings.
func Locate() (Location, error) { return Location{}, ErrLocationUnsupported }
func LocateWithOptions(opt LocationOptions) (Location, error) {
	return Location{}, ErrLocationUnsupported
}

// TakeLocationRequest is a no-op outside Android.
func TakeLocationRequest() int { return 0 }

// TakeLocationRequestCoarse is a no-op outside Android.
func TakeLocationRequestCoarse() bool { return false }

// CompleteLocationRequest is a no-op outside Android.
func CompleteLocationRequest(id int, latitude, longitude, accuracy float64, timestampMs int64, reason string) {
}

// OpenLocationSettings is not available outside Android.
func OpenLocationSettings() error { return ErrLocationUnsupported }

// TakeOpenLocationSettingsRequest is a no-op outside Android.
func TakeOpenLocationSettingsRequest() bool { return false }

// SetLocationEnabled is a no-op outside Android.
func SetLocationEnabled(on bool) {}

// LocationEnabled is false outside Android.
func LocationEnabled() bool { return false }
