//go:build !js

package ui

import (
	"sync"
	"time"
)

var (
	notifyIDMu sync.Mutex
	notifyLast int
)

// nextNotifyID gives each scheduled notification a process-unique handle that
// stays out of the small IDs immediate Android notifications use.
func nextNotifyID() int {
	notifyIDMu.Lock()
	defer notifyIDMu.Unlock()
	id := int(time.Now().UnixMilli() & 0x3FFFFFFF)
	if id <= notifyLast {
		id = notifyLast + 1
	}
	notifyLast = id
	return id
}
