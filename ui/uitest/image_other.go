//go:build js || wasip1 || nogpu

package uitest

import (
	"errors"
	"image"
)

// Image is unavailable in this build (browser/WASI or the nogpu tag).
func (s *Scene) Image() (*image.RGBA, error) { return s.ImageAt(1) }

// ImageAt is unavailable in this build (browser/WASI or the nogpu tag).
func (s *Scene) ImageAt(scale float64) (*image.RGBA, error) {
	return nil, errors.New("uitest: screenshots need a native GPU build")
}
