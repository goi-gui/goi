//go:build !js

package platform

import (
	"fmt"
	"image"
	"strings"
	"sync"
	"unsafe"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

var (
	cameraMu     sync.Mutex
	cameraSubsys bool
	cameraOpened = map[*Camera]bool{}
)

// Camera is one opened SDL camera that delivers RGBA frames.
type Camera struct {
	cam    *sdl.Camera
	index  int
	facing string
	width  int
	height int
	fps    int
	closed bool
}

// surfaceLayout mirrors the leading fields of SDL_Surface so the pixel pointer
// can be read without exporting SDL internals.
type surfaceLayout struct {
	Flags    sdl.SurfaceFlags
	Format   sdl.PixelFormat
	W, H     int32
	Pitch    int32
	pixels   unsafe.Pointer
	Refcount int32
	_        [4]byte
	reserved unsafe.Pointer
}

func cameraFacing(pos sdl.CameraPosition) string {
	switch pos {
	case sdl.CAMERA_POSITION_FRONT_FACING:
		return "front"
	case sdl.CAMERA_POSITION_BACK_FACING:
		return "back"
	default:
		return "unknown"
	}
}

// ensureCameraLocked initializes SDL's camera subsystem once. The caller holds
// cameraMu.
func ensureCameraLocked() error {
	if cameraSubsys {
		return nil
	}
	if err := loadSDL(); err != nil {
		return ErrCameraUnsupported
	}
	if err := sdl.InitSubSystem(sdl.INIT_CAMERA); err != nil {
		return fmt.Errorf("%w: %v", ErrCameraUnsupported, err)
	}
	cameraSubsys = true
	return nil
}

// ListCameras returns the cameras SDL can see, in the order OpenCamera uses.
func ListCameras() ([]CameraInfo, error) {
	cameraMu.Lock()
	defer cameraMu.Unlock()
	if err := ensureCameraLocked(); err != nil {
		return nil, err
	}
	ids, err := sdl.GetCameras()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCameraUnsupported, err)
	}
	out := make([]CameraInfo, 0, len(ids))
	for i, id := range ids {
		info := CameraInfo{Index: i, Facing: cameraFacing(id.CameraPosition())}
		if specs, err := id.CameraSupportedFormats(); err == nil {
			info.Formats = cameraFormatsFromSDL(specs)
		}
		out = append(out, info)
	}
	return out, nil
}

// cameraFormatsFromSDL flattens SDL camera specs into unique resolution/rate
// entries, dropping formats SDL reports as zero-sized.
func cameraFormatsFromSDL(specs []*sdl.CameraSpec) []CameraFormat {
	seen := map[CameraFormat]bool{}
	out := make([]CameraFormat, 0, len(specs))
	for _, sp := range specs {
		if sp == nil || sp.Width <= 0 || sp.Height <= 0 {
			continue
		}
		fps := 0
		if sp.FramerateDenominator > 0 {
			fps = int(sp.FramerateNumerator / sp.FramerateDenominator)
		}
		f := CameraFormat{Width: int(sp.Width), Height: int(sp.Height), FPS: fps}
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// CameraFormats lists the formats a camera advertises. An empty list with a
// nil error means the backend could not enumerate formats; OpenCamera still
// accepts a request and may let the driver pick the closest match.
func CameraFormats(index int) ([]CameraFormat, error) {
	cams, err := ListCameras()
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(cams) {
		return nil, fmt.Errorf("platform: camera %d not found (have %d)", index, len(cams))
	}
	return cams[index].Formats, nil
}

func classifyCameraOpenError(err error) error {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "permission"), strings.Contains(s, "denied"), strings.Contains(s, "not authorized"):
		return fmt.Errorf("%w: %v", ErrCameraDenied, err)
	case strings.Contains(s, "busy"), strings.Contains(s, "in use"), strings.Contains(s, "already"), strings.Contains(s, "exclusive"):
		return fmt.Errorf("%w: %v", ErrCameraBusy, err)
	}
	return err
}

// OpenCamera opens camera index with a default RGBA32 640x480 at 30 fps request.
func OpenCamera(index int) (*Camera, error) {
	return OpenCameraWithOptions(index, CameraOptions{})
}

// OpenCameraWithOptions opens camera index requesting opt's resolution/rate
// (zero fields mean 640x480@30). SDL converts the device's native format when
// needed. Open it on the UI goroutine; Read and Close are safe from other
// goroutines.
func OpenCameraWithOptions(index int, opt CameraOptions) (*Camera, error) {
	cameraMu.Lock()
	defer cameraMu.Unlock()
	if err := ensureCameraLocked(); err != nil {
		return nil, err
	}
	ids, err := sdl.GetCameras()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCameraUnsupported, err)
	}
	if index < 0 || index >= len(ids) {
		return nil, fmt.Errorf("platform: camera %d not found (have %d)", index, len(ids))
	}
	w, h, fps := opt.Width, opt.Height, opt.FPS
	if w <= 0 {
		w = 640
	}
	if h <= 0 {
		h = 480
	}
	if fps <= 0 {
		fps = 30
	}
	id := ids[index]
	spec := &sdl.CameraSpec{
		Format:               sdl.PIXELFORMAT_RGBA32,
		Width:                int32(w),
		Height:               int32(h),
		FramerateNumerator:   int32(fps),
		FramerateDenominator: 1,
	}
	cam, err := id.OpenCamera(spec)
	if err != nil {
		// A backend may reject the requested spec; let SDL pick its native
		// format and retry once before reporting an error.
		cam, err = id.OpenCamera(nil)
		if err != nil {
			return nil, fmt.Errorf("platform: open camera %d: %w", index, classifyCameraOpenError(err))
		}
	}
	if cam.PermissionState() == sdl.CAMERA_PERMISSION_STATE_DENIED {
		cam.Close()
		return nil, ErrCameraDenied
	}
	width, height := w, h
	if got, err := cam.Format(); err == nil && got != nil {
		if got.Width > 0 {
			width = int(got.Width)
		}
		if got.Height > 0 {
			height = int(got.Height)
		}
	}
	c := &Camera{
		cam:    cam,
		index:  index,
		facing: cameraFacing(id.CameraPosition()),
		width:  width,
		height: height,
		fps:    fps,
	}
	cameraOpened[c] = true
	return c, nil
}

// Read acquires the next camera frame and copies it into a fresh RGBA image.
// ErrCameraNoFrame means the camera is warming up or no new frame is ready yet;
// call again shortly. Each call returns an independent image.
func (c *Camera) Read() (*image.RGBA, error) {
	cameraMu.Lock()
	defer cameraMu.Unlock()
	if c == nil || c.cam == nil || c.closed {
		return nil, ErrCameraDisconnected
	}
	switch c.cam.PermissionState() {
	case sdl.CAMERA_PERMISSION_STATE_DENIED:
		return nil, ErrCameraDenied
	case sdl.CAMERA_PERMISSION_STATE_PENDING:
		return nil, ErrCameraPending
	}
	surf, _, err := c.cam.AcquireFrame()
	if err != nil || surf == nil {
		return nil, ErrCameraNoFrame
	}
	defer c.cam.ReleaseFrame(surf)
	frame := surf
	if surf.Format != sdl.PIXELFORMAT_RGBA32 {
		conv, err := surf.Convert(sdl.PIXELFORMAT_RGBA32)
		if err != nil || conv == nil {
			if err == nil {
				return nil, fmt.Errorf("platform: convert camera frame failed")
			}
			return nil, fmt.Errorf("platform: convert camera frame: %w", err)
		}
		defer conv.Destroy()
		frame = conv
	}
	m := (*surfaceLayout)(unsafe.Pointer(frame))
	w, h, pitch := int(frame.W), int(frame.H), int(m.Pitch)
	if m.pixels == nil || w <= 0 || h <= 0 || pitch < w*4 {
		return nil, fmt.Errorf("platform: camera frame is malformed")
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	src := unsafe.Slice((*byte)(m.pixels), pitch*h)
	if !copyRGBAFrame(dst, src, w, h, pitch) {
		return nil, fmt.Errorf("platform: camera frame copy failed")
	}
	return dst, nil
}

func (c *Camera) Index() int { return c.index }

func (c *Camera) Facing() string {
	if c == nil {
		return "unknown"
	}
	return c.facing
}

func (c *Camera) Width() int {
	if c == nil {
		return 0
	}
	return c.width
}

func (c *Camera) Height() int {
	if c == nil {
		return 0
	}
	return c.height
}

func (c *Camera) FPS() int {
	if c == nil {
		return 0
	}
	return c.fps
}

// Connected reports whether the device is still present. Hot unplug can make a
// handle stop delivering frames; CameraFormats/ListCameras is the portable way
// to check device presence before reopening.
func (c *Camera) Connected() bool {
	if c == nil || c.closed || c.cam == nil {
		return false
	}
	if c.cam.PermissionState() == sdl.CAMERA_PERMISSION_STATE_DENIED {
		return false
	}
	_, err := c.cam.Format()
	return err == nil
}

// Close closes the camera and releases its device. Calling Close twice is safe.
func (c *Camera) Close() {
	if c == nil {
		return
	}
	cameraMu.Lock()
	defer cameraMu.Unlock()
	if c.closed || c.cam == nil {
		return
	}
	c.closed = true
	c.cam.Close()
	c.cam = nil
	delete(cameraOpened, c)
}

// closeAllCameras releases handles left open when the app shuts down.
func closeAllCameras() {
	cameraMu.Lock()
	defer cameraMu.Unlock()
	for c := range cameraOpened {
		if !c.closed && c.cam != nil {
			c.closed = true
			c.cam.Close()
			c.cam = nil
		}
	}
	clear(cameraOpened)
	if cameraSubsys {
		cameraSubsys = false
		sdl.QuitSubSystem(sdl.INIT_CAMERA)
	}
}
