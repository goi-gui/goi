package platform

import "sync/atomic"

// networkOnline is the activity's last answer: a phone's connectivity changes
// while the app is open, and a design shows its offline banner from this
// instead of from a failed request. A platform that never reports is assumed
// online.
var networkOnline atomic.Bool

func init() { networkOnline.Store(true) }

// SetNetworkOnline records whether the active network has internet access.
// The generated Android entry calls it when Java's poll sees a change.
func SetNetworkOnline(online bool) { networkOnline.Store(online) }

// NetworkOnline reports the last known state.
func NetworkOnline() bool { return networkOnline.Load() }
