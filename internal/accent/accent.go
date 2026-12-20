// Package accent reads the desktop's accent colour when the platform exposes
// one. A failure means "not available", never an error the UI should show.
package accent

import (
	"errors"
	"math"
	"sync/atomic"
)

// ErrUnsupported means the platform has no readable accent colour.
var ErrUnsupported = errors.New("accent color unavailable")

// Color is an sRGB colour with 8 bits per channel.
type Color struct {
	R, G, B uint8
}

// Seed is the 0xRRGGBBFF form the Material theme builder takes.
func (c Color) Seed() uint32 {
	return uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | 0xFF
}

// Read returns the platform accent colour. It never panics; any unavailable,
// malformed or timed-out source reports ErrUnsupported.
func Read() (Color, error) {
	c, err := read()
	if err != nil {
		return Color{}, ErrUnsupported
	}
	return c, nil
}

// platformColor is written by a native Android bridge and polled by Read.
var platformColor atomic.Uint32

// platformChanged wakes the UI's watcher when a native bridge delivers a new
// colour, so Android does not wait for the next poll.
var platformChanged = make(chan struct{}, 1)

// SetPlatform records a colour read by a native platform bridge.
func SetPlatform(r, g, b int) {
	if r < 0 || r > 255 || g < 0 || g > 255 || b < 0 || b > 255 {
		return
	}
	platformColor.Store(uint32(r)<<16 | uint32(g)<<8 | uint32(b) | 1<<24)
	select {
	case platformChanged <- struct{}{}:
	default:
	}
}

// PlatformChanged reports that a native bridge stored a new colour.
func PlatformChanged() <-chan struct{} { return platformChanged }

func unit(v float64) uint8 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 255
	}
	return uint8(v*255 + 0.5)
}
