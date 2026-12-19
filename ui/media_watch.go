//go:build !js && !ios

package ui

import "io"

// closeDecOnStop closes a decoder as soon as any stop channel fires, so a read
// blocked on the network does not hold up closing the player and switching
// channels on the UI goroutine. The returned function ends the watch before the
// caller closes the decoder itself.
func closeDecOnStop(dec io.Closer, stops ...<-chan struct{}) (stopWatch func()) {
	done := make(chan struct{})
	go func() {
		switch len(stops) {
		case 0:
			<-done
			return
		case 1:
			select {
			case <-stops[0]:
				_ = dec.Close()
			case <-done:
			}
		default:
			select {
			case <-stops[0]:
				_ = dec.Close()
			case <-stops[1]:
				_ = dec.Close()
			case <-done:
			}
		}
	}()
	return func() { close(done) }
}
