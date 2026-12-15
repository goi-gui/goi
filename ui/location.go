package ui

import (
	"math"
	"sync"
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

// Location errors returned by Locate and WatchLocation.
var (
	ErrLocationUnsupported = platform.ErrLocationUnsupported
	ErrLocationDenied      = platform.ErrLocationDenied
	ErrLocationUnavailable = platform.ErrLocationUnavailable
	ErrLocationDisabled    = platform.ErrLocationDisabled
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

// LocationOptions selects coarse-only or high-accuracy fixes.
type LocationOptions struct {
	CoarseOnly bool
}

// Locate asks the device for one fresh location fix and blocks until it arrives
// or 30 seconds pass. Run it from a goroutine and deliver the result with
// App.Post when the UI must keep painting. Browser builds use
// navigator.geolocation; desktop builds return ErrLocationUnsupported unless a
// provider is available.
func Locate() (Location, error) { return LocateWithOptions(LocationOptions{}) }

// LocateWithOptions is Locate with coarse-only/high-accuracy selection.
func LocateWithOptions(opt LocationOptions) (Location, error) {
	l, err := platform.LocateWithOptions(platform.LocationOptions{CoarseOnly: opt.CoarseOnly})
	if err != nil {
		return Location{}, err
	}
	return Location{Latitude: l.Latitude, Longitude: l.Longitude, Accuracy: l.Accuracy, Time: l.Time}, nil
}

// TakeLocationRequest returns the location request id the generated Android
// entry hands to Java, or 0 when there is none. An app has no reason to call it.
func TakeLocationRequest() int { return platform.TakeLocationRequest() }

// TakeLocationRequestCoarse reports whether the pending Android request is
// coarse-only. An app has no reason to call it.
func TakeLocationRequestCoarse() bool { return platform.TakeLocationRequestCoarse() }

// CompleteLocationRequest delivers the activity's location answer. The
// generated Android entry calls it from Java; an app has no reason to.
func CompleteLocationRequest(id int, latitude, longitude, accuracy float64, timestampMs int64, reason string) {
	platform.CompleteLocationRequest(id, latitude, longitude, accuracy, timestampMs, reason)
}

// OpenLocationSettings asks the system to open its location settings screen (on
// Android), so a user can turn GPS on when location is disabled. It returns an
// error on desktop/browser.
func OpenLocationSettings() error { return platform.OpenLocationSettings() }

// LocationEnabled reports whether system location services are currently on.
// The Android activity updates it from its poll; other platforms report false.
func LocationEnabled() bool { return platform.LocationEnabled() }

// SetLocationEnabled is called by the generated Android poll. Apps have no
// reason to call it.
func SetLocationEnabled(on bool) { platform.SetLocationEnabled(on) }

// TakeOpenLocationSettingsRequest returns whether the generated Android poll
// should open the system location settings screen. Apps have no reason to call
// it.
func TakeOpenLocationSettingsRequest() bool { return platform.TakeOpenLocationSettingsRequest() }

// Geofence is a circular area monitored by WatchLocation.
type Geofence struct {
	ID        string
	Latitude  float64
	Longitude float64
	Radius    float64 // metres
}

// GeofenceEvent reports a fence boundary crossing.
type GeofenceEvent struct {
	Geofence Geofence
	Entering bool
	Location Location
}

// LocationWatchOptions configures WatchLocation. Interval defaults to 5s and is
// clamped to at least 500ms; DistanceFilter (metres) drops fixes closer than
// that to the previous delivered fix (0 delivers every fix). OnLocation,
// OnGeofence and OnError are called from the watcher goroutine; post to the UI
// with App.Post if needed.
type LocationWatchOptions struct {
	CoarseOnly     bool
	Interval       time.Duration
	DistanceFilter float64
	Geofences      []Geofence
	OnLocation     func(Location)
	OnGeofence     func(GeofenceEvent)
	OnError        func(error)
}

// LocationWatcher is a running continuous location feed. Stop it when the
// feature or screen goes away; Stop is safe to call more than once.
type LocationWatcher struct {
	mu     sync.Mutex
	latest Location
	has    bool
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
}

// Latest returns the most recent delivered fix and whether one arrived.
func (w *LocationWatcher) Latest() (Location, bool) {
	if w == nil {
		return Location{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.latest, w.has
}

// Stop ends the watcher and waits for its goroutine to finish.
func (w *LocationWatcher) Stop() {
	if w == nil {
		return
	}
	w.once.Do(func() {
		close(w.stop)
		<-w.done
	})
}

// WatchLocation starts a continuous location feed with distance filtering and
// geofence enter/exit callbacks. The first fix is always delivered; then the
// watcher polls every Interval and drops fixes within DistanceFilter of the
// last delivered one. Geofence state is tracked independently from the distance
// filter so crossing a fence is reported on the next fix that moves boundary
// state. Stop the watcher to release resources.
func WatchLocation(opt LocationWatchOptions) *LocationWatcher {
	interval := opt.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if interval < 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}
	w := &LocationWatcher{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		var lastDelivered Location
		haveDelivered := false
		inside := map[string]bool{}
		for {
			loc, err := LocateWithOptions(LocationOptions{CoarseOnly: opt.CoarseOnly})
			if err != nil {
				if opt.OnError != nil {
					opt.OnError(err)
				}
			} else {
				deliver := !haveDelivered || opt.DistanceFilter <= 0 || DistanceMeters(lastDelivered, loc) >= opt.DistanceFilter
				for _, g := range opt.Geofences {
					if g.ID == "" || g.Radius <= 0 {
						continue
					}
					dist := DistanceMeters(Location{Latitude: g.Latitude, Longitude: g.Longitude}, loc)
					was := inside[g.ID]
					now := dist <= g.Radius
					if now != was {
						inside[g.ID] = now
						if opt.OnGeofence != nil {
							opt.OnGeofence(GeofenceEvent{Geofence: g, Entering: now, Location: loc})
						}
					}
				}
				if deliver {
					lastDelivered = loc
					haveDelivered = true
					w.mu.Lock()
					w.latest, w.has = loc, true
					w.mu.Unlock()
					if opt.OnLocation != nil {
						opt.OnLocation(loc)
					}
				}
			}
			timer := time.NewTimer(interval)
			select {
			case <-w.stop:
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
	return w
}

// DistanceMeters returns the great-circle distance between two fixes in metres
// using the haversine formula.
func DistanceMeters(a, b Location) float64 {
	const earthRadius = 6371000.0
	lat1 := a.Latitude * math.Pi / 180
	lat2 := b.Latitude * math.Pi / 180
	dLat := (b.Latitude - a.Latitude) * math.Pi / 180
	dLon := (b.Longitude - a.Longitude) * math.Pi / 180
	sinLat := math.Sin(dLat / 2)
	sinLon := math.Sin(dLon / 2)
	h := sinLat*sinLat + math.Cos(lat1)*math.Cos(lat2)*sinLon*sinLon
	if h > 1 {
		h = 1
	}
	return 2 * earthRadius * math.Asin(math.Sqrt(h))
}
