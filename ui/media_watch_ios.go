//go:build ios

package ui

import "io"

// closeDecOnStop is a no-op on iOS: AVFoundation's reader is not safe to close
// from another goroutine, so the pump closes it when its read returns.
func closeDecOnStop(dec io.Closer, stops ...<-chan struct{}) (stopWatch func()) {
	return func() {}
}
