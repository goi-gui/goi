package platform

import (
	"errors"
	"image"
	"sync"
)

// Camera errors shared by every platform build.
var (
	ErrCameraUnsupported  = errors.New("platform: camera is not available on this platform")
	ErrCameraNoFrame      = errors.New("platform: no camera frame is available yet")
	ErrCameraDenied       = errors.New("platform: camera permission is not granted")
	ErrCameraPending      = errors.New("platform: camera permission is still pending")
	ErrCameraBusy         = errors.New("platform: camera is busy or already in use")
	ErrCameraDisconnected = errors.New("platform: camera disconnected")
)

// CameraInfo describes one camera device. Index is what OpenCamera takes;
// Facing is "back", "front" or "unknown".
type CameraInfo struct {
	Index int
	// Name is the human-readable device name reported by the platform, or a
	// short fallback such as "Camera 0" when the platform has none.
	Name    string
	Facing  string
	Formats []CameraFormat
	// FOV is the horizontal field of view in degrees when the platform reports
	// the sensor geometry; 0 means unknown.
	FOV float64
	// MinFocusMeters is the closest focus distance in metres when reported; a
	// very short distance identifies a macro lens. 0 means unknown.
	MinFocusMeters float64
}

// CameraFormat is one resolution/rate combination a camera advertises.
type CameraFormat struct {
	Width  int
	Height int
	FPS    int
}

// CameraOptions requests a resolution and frame rate when opening a camera.
// Zero fields use the defaults: 640x480 at 30 fps.
type CameraOptions struct {
	Width  int
	Height int
	FPS    int
}

var (
	cameraOrientationMu sync.Mutex
	// cameraOrientations holds the sensor rotation reported by the Android
	// activity, keyed by facing ("front" or "back").
	cameraOrientations = map[string]int{}
	// androidCamerasByID keeps the CameraCharacteristics the generated
	// Android activity reports for each camera id. Android lists cameras from
	// this metadata in the same id order it opens them, instead of using SDL's
	// per-call hash ordering.
	androidCamerasByID = map[string]*androidCameraMeta{}
)

type androidCameraMeta struct {
	facing     string
	rotation   int
	focal      float64
	physW      float64
	minFocus   float64
	formats    []CameraFormat
	formatSeen map[CameraFormat]bool
}

// SetCameraOrientation records a camera's sensor rotation. facing is 0 for
// front, 1 for back and 2 for other, matching Android's CameraCharacteristics;
// rotation is clockwise degrees needed to turn the sensor frame upright in the
// device's natural orientation. Other platforms keep the default of zero.
func SetCameraOrientation(facing, rotation int) {
	key := ""
	switch facing {
	case 0:
		key = "front"
	case 1:
		key = "back"
	default:
		return
	}
	rotation %= 360
	if rotation < 0 {
		rotation += 360
	}
	cameraOrientationMu.Lock()
	cameraOrientations[key] = rotation
	cameraOrientationMu.Unlock()
}

// SetCameraDetails records one Android camera's sensor rotation and lens
// geometry keyed by its Camera2 id.
func SetCameraDetails(id string, facing, rotation int, focal, physW, physH, minFocus float64) {
	SetCameraOrientation(facing, rotation)
	if id == "" {
		return
	}
	cameraOrientationMu.Lock()
	defer cameraOrientationMu.Unlock()
	m := androidCamerasByID[id]
	if m == nil {
		m = &androidCameraMeta{formatSeen: map[CameraFormat]bool{}}
		androidCamerasByID[id] = m
	}
	switch facing {
	case 0:
		m.facing = "front"
	case 1:
		m.facing = "back"
	case 2:
		m.facing = "unknown"
	}
	m.rotation = rotation
	m.focal = focal
	m.physW = physW
	m.minFocus = minFocus
}

// SetCameraFormat records one YUV preview size reported by the Android
// activity for a camera id.
func SetCameraFormat(id string, width, height, fps int) {
	if id == "" || width <= 0 || height <= 0 {
		return
	}
	cameraOrientationMu.Lock()
	m := androidCamerasByID[id]
	if m == nil {
		m = &androidCameraMeta{formatSeen: map[CameraFormat]bool{}}
		androidCamerasByID[id] = m
	}
	f := CameraFormat{Width: width, Height: height, FPS: fps}
	if !m.formatSeen[f] {
		m.formatSeen[f] = true
		m.formats = append(m.formats, f)
	}
	cameraOrientationMu.Unlock()
}

func cameraRotation(facing string) int {
	cameraOrientationMu.Lock()
	defer cameraOrientationMu.Unlock()
	return cameraOrientations[facing]
}

// copyRGBAFrameOriented copies RGBA32 rows into a fresh image, applying a
// clockwise rotation in the same pass so the frame is allocated once.
func copyRGBAFrameOriented(src []byte, pitch, w, h, rotation int) (*image.RGBA, bool) {
	if w <= 0 || h <= 0 || pitch < w*4 || len(src) < pitch*h {
		return nil, false
	}
	rotation = ((rotation % 360) + 360) % 360
	dw, dh := w, h
	if rotation == 90 || rotation == 270 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if rotation == 0 {
		if !copyRGBAFrame(dst, src, w, h, pitch) {
			return nil, false
		}
		return dst, true
	}
	for y := 0; y < h; y++ {
		srow := src[y*pitch : y*pitch+w*4]
		for x := 0; x < w; x++ {
			var dx, dy int
			switch rotation {
			case 90:
				dx, dy = h-1-y, x
			case 180:
				dx, dy = w-1-x, h-1-y
			case 270:
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			at := dy*dst.Stride + dx*4
			copy(dst.Pix[at:at+4], srow[x*4:x*4+4])
		}
	}
	return dst, true
}

// rotateRGBA turns src by rotation degrees clockwise (0, 90, 180, 270) and
// returns a new image. Zero returns src unchanged.
func rotateRGBA(src *image.RGBA, rotation int) *image.RGBA {
	if src == nil || rotation%360 == 0 {
		return src
	}
	b := src.Bounds()
	dst, ok := copyRGBAFrameOriented(src.Pix, src.Stride, b.Dx(), b.Dy(), rotation)
	if !ok {
		return src
	}
	return dst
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
