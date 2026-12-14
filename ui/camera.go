package ui

import (
	"image"

	"github.com/goi-gui/goi/internal/platform"
)

// Camera errors returned by Cameras, OpenCamera and Read.
var (
	ErrCameraUnsupported = platform.ErrCameraUnsupported
	ErrCameraNoFrame     = platform.ErrCameraNoFrame
	ErrCameraDenied      = platform.ErrCameraDenied
)

// CameraInfo identifies one device camera. Index is what OpenCamera takes;
// Facing is "back", "front" or "unknown".
type CameraInfo = platform.CameraInfo

// Cameras lists the cameras SDL can see, in device order. On a desktop this
// lists webcams; on a phone it uses Android's Camera2 NDK. Browser builds return
// ErrCameraUnsupported.
func Cameras() ([]CameraInfo, error) { return platform.ListCameras() }

// Camera is an open camera stream. Call OpenCamera from Bind or App.Post, read
// frames at the display rate, and Close it when the preview goes away. Read and
// Close are safe from a goroutine.
//
// A phone needs android.permission.CAMERA declared in goi.yaml; SDL asks the
// user when the stream opens, and while that dialog is up Read returns
// ErrCameraNoFrame. If the user refuses, Read returns ErrCameraDenied. A
// desktop webcam needs no permission. Read keeps returning ErrCameraNoFrame
// while the camera warms up before its first frame.
type Camera struct {
	p *platform.Camera
}

// OpenCamera opens camera index from Cameras. It requests 640x480 RGBA32 frames
// at 30 fps and lets SDL convert from the device's native format.
func OpenCamera(index int) (*Camera, error) {
	p, err := platform.OpenCamera(index)
	if err != nil {
		return nil, err
	}
	return &Camera{p: p}, nil
}

// Read returns the next camera frame as an independent RGBA image.
// ErrCameraNoFrame means the camera is still warming up or has no new frame
// yet; call again on the next tick. ErrCameraDenied means the user refused the
// CAMERA permission.
func (c *Camera) Read() (*image.RGBA, error) {
	if c == nil || c.p == nil {
		return nil, ErrCameraNoFrame
	}
	return c.p.Read()
}

// Index returns the camera's index from Cameras.
func (c *Camera) Index() int {
	if c == nil || c.p == nil {
		return 0
	}
	return c.p.Index()
}

// Facing returns "back", "front" or "unknown".
func (c *Camera) Facing() string {
	if c == nil || c.p == nil {
		return "unknown"
	}
	return c.p.Facing()
}

// Width and Height return the frame size the camera reports.
func (c *Camera) Width() int {
	if c == nil || c.p == nil {
		return 0
	}
	return c.p.Width()
}

func (c *Camera) Height() int {
	if c == nil || c.p == nil {
		return 0
	}
	return c.p.Height()
}

// Close releases the camera. Calling Close more than once is safe.
func (c *Camera) Close() {
	if c != nil && c.p != nil {
		c.p.Close()
	}
}
