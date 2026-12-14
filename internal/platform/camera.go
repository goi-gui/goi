package platform

import (
	"errors"
	"image"
)

// Camera errors shared by every platform build.
var (
	ErrCameraUnsupported = errors.New("platform: camera is not available on this platform")
	ErrCameraNoFrame     = errors.New("platform: no camera frame is available yet")
	ErrCameraDenied      = errors.New("platform: camera permission is not granted")
)

// CameraInfo describes one camera device. Index is what OpenCamera takes;
// Facing is "back", "front" or "unknown".
type CameraInfo struct {
	Index  int
	Facing string
}

// copyRGBAFrame copies RGBA32 rows from a surface with row padding into dst.
func copyRGBAFrame(dst *image.RGBA, src []byte, w, h, pitch int) bool {
	if dst == nil || w <= 0 || h <= 0 || pitch < w*4 || len(src) < pitch*h {
		return false
	}
	if dst.Rect.Dx() < w || dst.Rect.Dy() < h {
		return false
	}
	for y := 0; y < h; y++ {
		copy(dst.Pix[y*dst.Stride:y*dst.Stride+w*4], src[y*pitch:y*pitch+w*4])
	}
	return true
}
