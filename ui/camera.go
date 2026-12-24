package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"path/filepath"
	"strings"
	"sync"

	"github.com/goi-gui/goi/internal/platform"
)

// Camera errors returned by Cameras, OpenCamera and Read.
var (
	ErrCameraUnsupported  = platform.ErrCameraUnsupported
	ErrCameraNoFrame      = platform.ErrCameraNoFrame
	ErrCameraDenied       = platform.ErrCameraDenied
	ErrCameraPending      = platform.ErrCameraPending
	ErrCameraBusy         = platform.ErrCameraBusy
	ErrCameraDisconnected = platform.ErrCameraDisconnected
)

// CameraInfo identifies one device camera. Index is what OpenCamera takes;
// Name is the device name; Facing is "back", "front" or "unknown"; Formats
// lists advertised modes.
type CameraInfo = platform.CameraInfo

// CameraFormat is one advertised resolution/frame-rate combination.
type CameraFormat = platform.CameraFormat

// CameraOptions requests a resolution and frame rate when opening a camera.
// Zero fields use 640x480 at 30 fps.
type CameraOptions = platform.CameraOptions

// Cameras lists the cameras SDL can see, in device order, with formats.
func Cameras() ([]CameraInfo, error) { return platform.ListCameras() }

// SetCameraOrientation records a camera's sensor rotation. The generated
// Android activity reports each camera's CameraCharacteristics values at
// startup; other platforms leave the default zero rotation.
func SetCameraOrientation(facing, rotation int) {
	platform.SetCameraOrientation(facing, rotation)
}

// SetCameraDetails records one Android camera's sensor geometry by Camera2 id
// so camera lists can expose field of view and macro focus for lens modes.
func SetCameraDetails(id string, facing, rotation int, focal, physW, physH, minFocus float64) {
	platform.SetCameraDetails(id, facing, rotation, focal, physW, physH, minFocus)
}

// SetCameraFormat records one Android camera's supported YUV preview size.
func SetCameraFormat(id string, width, height, fps int) {
	platform.SetCameraFormat(id, width, height, fps)
}

// CameraFormats lists the modes one camera advertises.
func CameraFormats(index int) ([]CameraFormat, error) {
	return platform.CameraFormats(index)
}

// Camera is an open camera stream. Call OpenCamera from Bind or App.Post, read
// frames at the display rate, and Close it when the preview goes away. Read and
// Close are safe from a goroutine.
//
// A phone needs android.permission.CAMERA declared in goi.yaml; SDL asks the
// user when the stream opens, and while that dialog is up Read returns
// ErrCameraPending. If the user refuses, Read returns ErrCameraDenied. A
// desktop webcam needs no permission. Read returns ErrCameraNoFrame while the
// camera warms up before its first frame, ErrCameraBusy when another app owns
// it, and ErrCameraDisconnected after Close/device removal.
type Camera struct {
	p *platform.Camera

	mu     sync.Mutex
	last   *image.RGBA
	zoom   float64
	mirror bool
	closed bool
}

// OpenCamera opens camera index requesting 640x480 at 30 fps.
func OpenCamera(index int) (*Camera, error) {
	return OpenCameraWithOptions(index, CameraOptions{})
}

// OpenCameraWithOptions opens camera index with a requested resolution/rate.
func OpenCameraWithOptions(index int, opt CameraOptions) (*Camera, error) {
	p, err := platform.OpenCameraWithOptions(index, opt)
	if err != nil {
		return nil, err
	}
	return &Camera{p: p, zoom: 1}, nil
}

// postProcess applies digital zoom and horizontal mirroring to a frame.
func (c *Camera) postProcess(src *image.RGBA) *image.RGBA {
	return transformCameraFrame(src, c.zoom, c.mirror)
}

func transformCameraFrame(src *image.RGBA, zoom float64, mirror bool) *image.RGBA {
	if zoom < 0.5 || zoom == 0 {
		zoom = 1
	}
	if zoom == 1 && !mirror {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if zoom == 1 && mirror {
		for y := 0; y < h; y++ {
			row := src.Pix[y*src.Stride : y*src.Stride+w*4]
			dst := out.Pix[y*out.Stride:]
			for x := 0; x < w; x++ {
				copy(dst[x*4:x*4+4], row[(w-1-x)*4:(w-x)*4])
			}
		}
		return out
	}
	// Visible source size after zoom, centered.
	vw, vh := float64(w)/zoom, float64(h)/zoom
	x0, y0 := (float64(w)-vw)/2, (float64(h)-vh)/2
	for y := 0; y < h; y++ {
		sy := y0 + (float64(y)+0.5)*vh/float64(h) - 0.5
		for x := 0; x < w; x++ {
			sx := x0 + (float64(x)+0.5)*vw/float64(w) - 0.5
			if mirror {
				sx = float64(w) - 1 - sx
			}
			c0 := clampInt(int(math.Floor(sx)), 0, w-1)
			r0 := clampInt(int(math.Floor(sy)), 0, h-1)
			c1 := clampInt(c0+1, 0, w-1)
			r1 := clampInt(r0+1, 0, h-1)
			fx := sx - math.Floor(sx)
			fy := sy - math.Floor(sy)
			if fx < 0 {
				fx = 0
			}
			if fy < 0 {
				fy = 0
			}
			dst := out.Pix[y*out.Stride+x*4:]
			p00 := src.Pix[r0*src.Stride+c0*4:]
			p10 := src.Pix[r0*src.Stride+c1*4:]
			p01 := src.Pix[r1*src.Stride+c0*4:]
			p11 := src.Pix[r1*src.Stride+c1*4:]
			for k := 0; k < 4; k++ {
				a := float64(p00[k])*(1-fx) + float64(p10[k])*fx
				bl := float64(p01[k])*(1-fx) + float64(p11[k])*fx
				dst[k] = uint8(math.Round(a*(1-fy) + bl*fy))
			}
		}
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Read returns the next camera frame as an independent RGBA image, with
// SetZoom/SetMirror applied when set. ErrCameraNoFrame means the camera is still
// warming up or has no new frame yet; call again on the next tick.
func (c *Camera) Read() (*image.RGBA, error) {
	frame, err := c.readFrame()
	if err != nil {
		return nil, err
	}
	// Return a copy so callers mutating the result do not change LastFrame.
	out := image.NewRGBA(frame.Rect)
	copy(out.Pix, frame.Pix)
	return out, nil
}

// readFrame is Read without the defensive copy. CameraView consumes the frame
// immediately into its own bitmap, so the extra multi-megabyte copy per frame
// would only add latency.
func (c *Camera) readFrame() (*image.RGBA, error) {
	if c == nil || c.p == nil {
		return nil, ErrCameraNoFrame
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrCameraDisconnected
	}
	c.mu.Unlock()
	frame, err := c.p.Read()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	frame = c.postProcessLocked(frame)
	c.last = frame
	c.mu.Unlock()
	return frame, nil
}

func (c *Camera) postProcessLocked(frame *image.RGBA) *image.RGBA {
	return c.postProcess(frame)
}

// LastFrame returns a copy of the most recent frame, or ErrCameraNoFrame before
// the first frame arrives.
func (c *Camera) LastFrame() (*image.RGBA, error) {
	if c == nil {
		return nil, ErrCameraNoFrame
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil {
		return nil, ErrCameraNoFrame
	}
	out := image.NewRGBA(c.last.Rect)
	copy(out.Pix, c.last.Pix)
	return out, nil
}

// TakePhoto returns the latest frame, reading one if none has been captured
// yet. It does not wait for a warm-up frame.
func (c *Camera) TakePhoto() (*image.RGBA, error) {
	if img, err := c.LastFrame(); err == nil {
		return img, nil
	}
	return c.Read()
}

// TakePhotoPNG encodes the latest frame as PNG.
func (c *Camera) TakePhotoPNG(w interface{ Write([]byte) (int, error) }) error {
	img, err := c.TakePhoto()
	if err != nil {
		return err
	}
	return png.Encode(w, img)
}

// TakePhotoJPEG encodes the latest frame as JPEG (quality 1..100, 85 default).
func (c *Camera) TakePhotoJPEG(w interface{ Write([]byte) (int, error) }, quality int) error {
	img, err := c.TakePhoto()
	if err != nil {
		return err
	}
	if quality <= 0 {
		quality = 85
	}
	return jpeg.Encode(w, img, &jpeg.Options{Quality: quality})
}

// SavePhoto writes the latest frame to path; .jpg/.jpeg selects JPEG (quality
// 90) and anything else PNG. A browser build downloads the picture named after
// the path's base name.
func (c *Camera) SavePhoto(path string) error {
	img, err := c.TakePhoto()
	if err != nil {
		return err
	}
	ext := strings.ToLower(filepath.Ext(path))
	var buf bytes.Buffer
	switch ext {
	case ".jpg", ".jpeg":
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			return err
		}
	case ".png", "":
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
	default:
		return fmt.Errorf("ui: unsupported photo extension %q (use .png or .jpg)", ext)
	}
	return saveFileBytes(path, buf.Bytes())
}

// SetZoom sets digital zoom 0.5..10 applied to Read and TakePhoto; 1 is the
// full frame.
func (c *Camera) SetZoom(zoom float64) {
	if c == nil {
		return
	}
	if zoom <= 0 {
		zoom = 1
	}
	if zoom < 0.5 {
		zoom = 0.5
	}
	if zoom > 10 {
		zoom = 10
	}
	c.mu.Lock()
	c.zoom = zoom
	c.mu.Unlock()
}

// Zoom returns the current digital zoom factor.
func (c *Camera) Zoom() float64 {
	if c == nil {
		return 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.zoom == 0 {
		return 1
	}
	return c.zoom
}

// SetMirror flips frames horizontally for front-camera previews.
func (c *Camera) SetMirror(on bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.mirror = on
	c.mu.Unlock()
}

// Mirror reports whether frames are flipped horizontally.
func (c *Camera) Mirror() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mirror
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

// FPS returns the requested frame rate.
func (c *Camera) FPS() int {
	if c == nil || c.p == nil {
		return 0
	}
	return c.p.FPS()
}

// Connected reports whether the camera handle still sees a device.
func (c *Camera) Connected() bool {
	if c == nil || c.p == nil {
		return false
	}
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return false
	}
	return c.p.Connected()
}

// Close releases the camera. Calling Close more than once is safe.
func (c *Camera) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	if c.p != nil {
		c.p.Close()
	}
}
