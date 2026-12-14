//go:build js

package platform

import "image"

// Camera is a placeholder in a browser build; camera access is not wired yet.
type Camera struct{}

func ListCameras() ([]CameraInfo, error)     { return nil, ErrCameraUnsupported }
func OpenCamera(index int) (*Camera, error)  { return nil, ErrCameraUnsupported }
func (c *Camera) Read() (*image.RGBA, error) { return nil, ErrCameraUnsupported }
func (c *Camera) Index() int                 { return 0 }
func (c *Camera) Facing() string             { return "unknown" }
func (c *Camera) Width() int                 { return 0 }
func (c *Camera) Height() int                { return 0 }
func (c *Camera) Close()                     {}
