//go:build android

package platform

import (
	"sync"
	"time"
)

type locationResult struct {
	latitude, longitude, accuracy float64
	timestampMs                   int64
	reason                        string
}

var (
	// locationCallMu serializes Locate calls: the activity answers one request
	// at a time, and blocking a second goroutine is better than losing it.
	locationCallMu       sync.Mutex
	locationMu           sync.Mutex
	locationNext         int
	locationQueued       int
	locationQueuedCoarse bool
	locationActive       int
	locationCh           chan locationResult

	locationSettingsQueued bool
	locationEnabled        bool
	locationEnabledKnown   bool
)

// Locate asks the activity for one fresh location fix with default options.
func Locate() (Location, error) { return LocateWithOptions(LocationOptions{}) }

// LocateWithOptions asks the activity for one fresh fix, coarse-only or high
// accuracy. It blocks until the activity answers or 30 seconds pass.
func LocateWithOptions(opt LocationOptions) (Location, error) {
	locationCallMu.Lock()
	defer locationCallMu.Unlock()

	ch := make(chan locationResult, 1)
	locationMu.Lock()
	locationNext++
	id := locationNext
	locationQueued = id
	locationQueuedCoarse = opt.CoarseOnly
	locationActive = id
	locationCh = ch
	locationMu.Unlock()

	select {
	case r := <-ch:
		if r.reason != "" {
			return Location{}, locationError(r.reason)
		}
		at := time.Now()
		if r.timestampMs > 0 {
			at = time.UnixMilli(r.timestampMs)
		}
		return Location{
			Latitude:  r.latitude,
			Longitude: r.longitude,
			Accuracy:  r.accuracy,
			Time:      at,
		}, nil
	case <-time.After(30 * time.Second):
		locationMu.Lock()
		if locationActive == id {
			locationActive, locationQueued, locationCh = 0, 0, nil
		}
		locationMu.Unlock()
		return Location{}, ErrLocationTimeout
	}
}

// TakeLocationRequest returns the request id the activity's poll should start,
// or 0 when there is none.
func TakeLocationRequest() int {
	locationMu.Lock()
	defer locationMu.Unlock()
	id := locationQueued
	locationQueued = 0
	return id
}

// TakeLocationRequestCoarse reports whether the pending request is coarse-only.
func TakeLocationRequestCoarse() bool {
	locationMu.Lock()
	defer locationMu.Unlock()
	return locationQueuedCoarse
}

// CompleteLocationRequest delivers the activity's answer to a blocked Locate.
func CompleteLocationRequest(id int, latitude, longitude, accuracy float64, timestampMs int64, reason string) {
	locationMu.Lock()
	if id != locationActive {
		locationMu.Unlock()
		return
	}
	ch := locationCh
	locationActive, locationQueued, locationCh = 0, 0, nil
	locationMu.Unlock()
	if ch == nil {
		return
	}
	ch <- locationResult{latitude: latitude, longitude: longitude, accuracy: accuracy, timestampMs: timestampMs, reason: reason}
}

// OpenLocationSettings queues a system location-settings screen request.
func OpenLocationSettings() error {
	locationMu.Lock()
	locationSettingsQueued = true
	locationMu.Unlock()
	return nil
}

// TakeOpenLocationSettingsRequest returns and clears the settings request flag.
func TakeOpenLocationSettingsRequest() bool {
	locationMu.Lock()
	defer locationMu.Unlock()
	on := locationSettingsQueued
	locationSettingsQueued = false
	return on
}

// SetLocationEnabled records the system provider state reported by Java.
func SetLocationEnabled(on bool) {
	locationMu.Lock()
	locationEnabled, locationEnabledKnown = on, true
	locationMu.Unlock()
}

// LocationEnabled reports the last known system location state.
func LocationEnabled() bool {
	locationMu.Lock()
	defer locationMu.Unlock()
	return locationEnabledKnown && locationEnabled
}
