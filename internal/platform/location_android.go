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
	locationCallMu sync.Mutex
	locationMu     sync.Mutex
	locationNext   int
	locationQueued int
	locationActive int
	locationCh     chan locationResult
)

// Locate asks the activity for one fresh location fix. It blocks until the
// activity answers or 30 seconds pass; call it from a goroutine when the UI
// must keep painting. The permission must already be granted and declared in
// goi.yaml; otherwise it returns ErrLocationDenied.
func Locate() (Location, error) {
	locationCallMu.Lock()
	defer locationCallMu.Unlock()

	ch := make(chan locationResult, 1)
	locationMu.Lock()
	locationNext++
	id := locationNext
	locationQueued = id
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

// CompleteLocationRequest delivers the activity's answer to a blocked Locate.
// Success uses an empty reason; other builds pass a short code from Java.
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
