//go:build android

package platform

import (
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Android's SDL camera backend can deadlock inside SDL_CloseCamera when an
// image callback is in flight while the device is closing, freezing the UI
// thread. This backend talks to Camera2's NDK API directly and polls the image
// reader instead of using a callback thread, so switching lenses is safe.
// Camera metadata (facing, rotation, lens geometry) and the advertised format
// list still come from SDL's enumeration and the activity's metadata report.

const (
	androidPermissionCamera = "android.permission.CAMERA"

	aImageFormatYUV420 = 0x23
	aMediaOK           = 0
	aMediaNoBuffer     = -30001

	aCameraOK           = 0
	aCameraDisconnected = -10002
	aCameraCameraInUse  = -10010
	aCameraMaxInUse     = -10011
	aCameraDisabled     = -10012
	aCameraDenied       = -10013
)

type androidCameraDeviceCallbacks struct {
	context        uintptr
	onDisconnected uintptr
	onError        uintptr
}

type androidCaptureSessionCallbacks struct {
	context  uintptr
	onClosed uintptr
	onReady  uintptr
	onActive uintptr
}

type androidCamera struct {
	device       uintptr
	session      uintptr
	request      uintptr
	target       uintptr
	container    uintptr
	output       uintptr
	reader       uintptr
	id           uintptr
	disconnected atomic.Bool
	devCB        androidCameraDeviceCallbacks
	sessCB       androidCaptureSessionCallbacks
}

var (
	androidOnce      sync.Once
	androidInitErr   error
	androidCameraMu  sync.Mutex
	androidCameras   = map[uintptr]*androidCamera{}
	androidNextID    uintptr
	androidPermitted atomic.Bool

	androidOnDeviceDisconnectedCB uintptr
	androidOnDeviceErrorCB        uintptr
	androidOnSessionCB            uintptr

	acmCreate               uintptr
	acmDelete               uintptr
	acmGetCameraIDList      uintptr
	acmDeleteCameraIDList   uintptr
	acmOpenCamera           uintptr
	acdCreateCaptureRequest uintptr
	acdCreateCaptureSession uintptr
	acdClose                uintptr
	acsClose                uintptr
	acsSetRepeatingRequest  uintptr
	acrAddTarget            uintptr
	acrFree                 uintptr
	acotCreate              uintptr
	acotFree                uintptr
	acsoCreate              uintptr
	acsoFree                uintptr
	acsocCreate             uintptr
	acsocAdd                uintptr
	acsocFree               uintptr

	airNew            uintptr
	airDelete         uintptr
	airGetWindow      uintptr
	airAcquireLatest  uintptr
	aimDelete         uintptr
	aimGetWidth       uintptr
	aimGetHeight      uintptr
	aimGetNumPlanes   uintptr
	aimGetRowStride   uintptr
	aimGetPixelStride uintptr
	aimGetPlaneData   uintptr
)

// sortCameraIDs keeps Android camera ids (numeric strings for built-in
// cameras) in a stable order across enumerations.
func sortCameraIDs(ids []string) {
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := ids[i], ids[j]
		ai, aok := atoiNonNeg(a)
		bi, bok := atoiNonNeg(b)
		if aok && bok {
			return ai < bi
		}
		return a < b
	})
}

func atoiNonNeg(s string) (int, bool) {
	v := 0
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		v = v*10 + int(s[i]-'0')
	}
	return v, true
}

func androidCall(fn uintptr, args ...uintptr) int32 {
	r, _, _ := purego.SyscallN(fn, args...)
	return int32(r)
}

func androidSym(lib uintptr, name string) (uintptr, error) {
	p, err := purego.Dlsym(lib, name)
	if err != nil {
		return 0, fmt.Errorf("platform: camera symbol %s: %w", name, err)
	}
	if p == 0 {
		return 0, fmt.Errorf("platform: camera symbol %s missing", name)
	}
	return p, nil
}

func initAndroidCamera() error {
	androidOnce.Do(func() {
		disconnected := func(ctx uintptr, device uintptr) {
			androidCameraMu.Lock()
			if c := androidCameras[ctx]; c != nil {
				c.disconnected.Store(true)
			}
			androidCameraMu.Unlock()
		}
		onError := func(ctx uintptr, device uintptr, code int32) {
			androidCameraMu.Lock()
			if c := androidCameras[ctx]; c != nil {
				c.disconnected.Store(true)
			}
			androidCameraMu.Unlock()
		}
		sessionState := func(ctx uintptr, session uintptr) {}

		androidOnDeviceDisconnectedCB = purego.NewCallback(disconnected)
		androidOnDeviceErrorCB = purego.NewCallback(onError)
		androidOnSessionCB = purego.NewCallback(sessionState)

		camLib, err := purego.Dlopen("libcamera2ndk.so", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			androidInitErr = fmt.Errorf("%w: %v", ErrCameraUnsupported, err)
			return
		}
		mediaLib, err := purego.Dlopen("libmediandk.so", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			androidInitErr = fmt.Errorf("%w: %v", ErrCameraUnsupported, err)
			return
		}
		syms := []struct {
			lib  uintptr
			name string
			dst  *uintptr
		}{
			{camLib, "ACameraManager_create", &acmCreate},
			{camLib, "ACameraManager_delete", &acmDelete},
			{camLib, "ACameraManager_getCameraIdList", &acmGetCameraIDList},
			{camLib, "ACameraManager_deleteCameraIdList", &acmDeleteCameraIDList},
			{camLib, "ACameraManager_openCamera", &acmOpenCamera},
			{camLib, "ACameraDevice_createCaptureRequest", &acdCreateCaptureRequest},
			{camLib, "ACameraDevice_createCaptureSession", &acdCreateCaptureSession},
			{camLib, "ACameraDevice_close", &acdClose},
			{camLib, "ACameraCaptureSession_close", &acsClose},
			{camLib, "ACameraCaptureSession_setRepeatingRequest", &acsSetRepeatingRequest},
			{camLib, "ACaptureRequest_addTarget", &acrAddTarget},
			{camLib, "ACaptureRequest_free", &acrFree},
			{camLib, "ACameraOutputTarget_create", &acotCreate},
			{camLib, "ACameraOutputTarget_free", &acotFree},
			{camLib, "ACaptureSessionOutput_create", &acsoCreate},
			{camLib, "ACaptureSessionOutput_free", &acsoFree},
			{camLib, "ACaptureSessionOutputContainer_create", &acsocCreate},
			{camLib, "ACaptureSessionOutputContainer_add", &acsocAdd},
			{camLib, "ACaptureSessionOutputContainer_free", &acsocFree},
			{mediaLib, "AImageReader_new", &airNew},
			{mediaLib, "AImageReader_delete", &airDelete},
			{mediaLib, "AImageReader_getWindow", &airGetWindow},
			{mediaLib, "AImageReader_acquireLatestImage", &airAcquireLatest},
			{mediaLib, "AImage_delete", &aimDelete},
			{mediaLib, "AImage_getWidth", &aimGetWidth},
			{mediaLib, "AImage_getHeight", &aimGetHeight},
			{mediaLib, "AImage_getNumberOfPlanes", &aimGetNumPlanes},
			{mediaLib, "AImage_getPlaneRowStride", &aimGetRowStride},
			{mediaLib, "AImage_getPlanePixelStride", &aimGetPixelStride},
			{mediaLib, "AImage_getPlaneData", &aimGetPlaneData},
		}
		for _, s := range syms {
			p, err := androidSym(s.lib, s.name)
			if err != nil {
				androidInitErr = err
				return
			}
			*s.dst = p
		}
	})
	return androidInitErr
}

var (
	androidManagerOnce sync.Once
	androidManagerPtr  uintptr
	androidManagerErr  error
)

func androidManager() (uintptr, error) {
	androidManagerOnce.Do(func() {
		if err := initAndroidCamera(); err != nil {
			androidManagerErr = err
			return
		}
		r, _, _ := purego.SyscallN(acmCreate)
		androidManagerPtr = r
		if androidManagerPtr == 0 {
			androidManagerErr = fmt.Errorf("%w: ACameraManager_create failed", ErrCameraUnsupported)
		}
	})
	return androidManagerPtr, androidManagerErr
}

func androidCameraError(op string, code int32) error {
	switch code {
	case aCameraDenied, aCameraDisabled:
		return fmt.Errorf("%w: %s: %d", ErrCameraDenied, op, code)
	case aCameraCameraInUse, aCameraMaxInUse:
		return fmt.Errorf("%w: %s: %d", ErrCameraBusy, op, code)
	case aCameraDisconnected:
		return fmt.Errorf("%w: %s: %d", ErrCameraDisconnected, op, code)
	}
	return fmt.Errorf("platform: %s failed (%d)", op, code)
}

func androidCameraIDs() ([]string, error) {
	manager, err := androidManager()
	if err != nil {
		return nil, err
	}
	var list uintptr
	code := androidCall(acmGetCameraIDList, manager, uintptr(unsafe.Pointer(&list)))
	if code != aCameraOK || list == 0 {
		return nil, androidCameraError("getCameraIdList", code)
	}
	defer androidCall(acmDeleteCameraIDList, list)
	// ACameraIdList { int numCameras; const char** cameraIds; } with 4 bytes
	// padding before the pointer on 64-bit ABIs.
	raw := (*[2]uintptr)(unsafe.Pointer(list))
	num := int(int32(raw[0]))
	idsPtr := raw[1]
	if num <= 0 || idsPtr == 0 {
		return nil, nil
	}
	ptrSize := unsafe.Sizeof(uintptr(0))
	ids := make([]string, 0, num)
	for i := 0; i < num; i++ {
		p := *(*uintptr)(unsafe.Pointer(idsPtr + uintptr(i)*ptrSize))
		if p == 0 {
			continue
		}
		var b []byte
		for j := uintptr(0); j < 64; j++ {
			c := *(*byte)(unsafe.Pointer(p + j))
			if c == 0 {
				break
			}
			b = append(b, c)
		}
		ids = append(ids, string(b))
	}
	sortCameraIDs(ids)
	return ids, nil
}

func androidListCameras() ([]CameraInfo, error) {
	ids, err := androidCameraIDs()
	if err != nil {
		return nil, err
	}
	out := make([]CameraInfo, 0, len(ids))
	cameraOrientationMu.Lock()
	for i, id := range ids {
		info := CameraInfo{Index: i, Name: "Camera " + id}
		m := androidCamerasByID[id]
		if m != nil {
			info.Facing = m.facing
			info.Formats = append([]CameraFormat(nil), m.formats...)
			if m.focal > 0 && m.physW > 0 {
				info.FOV = 2 * math.Atan((m.physW/2)/m.focal) * 180 / math.Pi
			}
			if m.minFocus > 0 {
				info.MinFocusMeters = 1 / m.minFocus
			}
		}
		out = append(out, info)
	}
	cameraOrientationMu.Unlock()
	return out, nil
}

func androidCameraRotation(id string) int {
	cameraOrientationMu.Lock()
	defer cameraOrientationMu.Unlock()
	if m := androidCamerasByID[id]; m != nil {
		return m.rotation
	}
	return 0
}

func androidOpenCamera(index, w, h, fps int) (*Camera, error) {
	if err := initAndroidCamera(); err != nil {
		return nil, err
	}
	if !androidPermitted.Load() {
		if !RequestPermission(androidPermissionCamera) {
			return nil, ErrCameraDenied
		}
		androidPermitted.Store(true)
	}
	ids, err := androidCameraIDs()
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(ids) {
		return nil, fmt.Errorf("platform: camera %d not found (have %d)", index, len(ids))
	}
	cams, err := listCamerasLocked()
	if err != nil {
		return nil, err
	}
	if index >= len(cams) {
		return nil, fmt.Errorf("platform: camera %d not found (have %d)", index, len(cams))
	}
	info := cams[index]
	reqW, reqH := chooseAndroidSize(info.Formats, w, h)
	facing := info.Facing
	rotation := androidCameraRotation(ids[index])
	manager, err := androidManager()
	if err != nil {
		return nil, err
	}
	idStr := append([]byte(ids[index]), 0)
	ac := &androidCamera{
		devCB: androidCameraDeviceCallbacks{
			onDisconnected: androidOnDeviceDisconnectedCB,
			onError:        androidOnDeviceErrorCB,
		},
		sessCB: androidCaptureSessionCallbacks{
			onClosed: androidOnSessionCB,
			onReady:  androidOnSessionCB,
			onActive: androidOnSessionCB,
		},
	}
	androidCameraMu.Lock()
	androidNextID++
	ac.id = androidNextID
	androidCameras[ac.id] = ac
	androidCameraMu.Unlock()
	ac.devCB.context = ac.id
	ac.sessCB.context = ac.id
	cleanup := func() {
		androidCameraMu.Lock()
		delete(androidCameras, ac.id)
		androidCameraMu.Unlock()
	}

	code := androidCall(acmOpenCamera, manager,
		uintptr(unsafe.Pointer(&idStr[0])),
		uintptr(unsafe.Pointer(&ac.devCB)),
		uintptr(unsafe.Pointer(&ac.device)))
	runtime.KeepAlive(idStr)
	if code != aCameraOK || ac.device == 0 {
		cleanup()
		err := androidCameraError("openCamera", code)
		if errors.Is(err, ErrCameraDenied) {
			androidPermitted.Store(false)
		}
		return nil, err
	}
	// openCamera reports permission loss asynchronously; clear the cached
	// grant if the device is already gone after opening.
	if ac.disconnected.Load() {
		androidCloseAndroid(ac)
		cleanup()
		androidPermitted.Store(false)
		return nil, ErrCameraDenied
	}

	var window uintptr
	code = androidCall(airNew, uintptr(reqW), uintptr(reqH), aImageFormatYUV420, 4,
		uintptr(unsafe.Pointer(&ac.reader)))
	if code != aMediaOK || ac.reader == 0 {
		androidCloseAndroid(ac)
		cleanup()
		return nil, fmt.Errorf("platform: AImageReader_new failed (%d)", code)
	}
	code = androidCall(airGetWindow, ac.reader, uintptr(unsafe.Pointer(&window)))
	if code != aMediaOK || window == 0 {
		androidCloseAndroid(ac)
		cleanup()
		return nil, fmt.Errorf("platform: AImageReader_getWindow failed (%d)", code)
	}
	code = androidCall(acsoCreate, window, uintptr(unsafe.Pointer(&ac.output)))
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("ACaptureSessionOutput_create", code)
	}
	code = androidCall(acsocCreate, uintptr(unsafe.Pointer(&ac.container)))
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("ACaptureSessionOutputContainer_create", code)
	}
	code = androidCall(acsocAdd, ac.container, ac.output)
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("ACaptureSessionOutputContainer_add", code)
	}
	code = androidCall(acotCreate, window, uintptr(unsafe.Pointer(&ac.target)))
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("ACameraOutputTarget_create", code)
	}
	code = androidCall(acdCreateCaptureRequest, ac.device, 1, uintptr(unsafe.Pointer(&ac.request)))
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("createCaptureRequest", code)
	}
	code = androidCall(acrAddTarget, ac.request, ac.target)
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("ACaptureRequest_addTarget", code)
	}
	code = androidCall(acdCreateCaptureSession, ac.device, ac.container,
		uintptr(unsafe.Pointer(&ac.sessCB)), uintptr(unsafe.Pointer(&ac.session)))
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("createCaptureSession", code)
	}
	req := ac.request
	code = androidCall(acsSetRepeatingRequest, ac.session, 0, 1, uintptr(unsafe.Pointer(&req)), 0)
	if code != aCameraOK {
		androidCloseAndroid(ac)
		cleanup()
		return nil, androidCameraError("setRepeatingRequest", code)
	}

	width, height := reqW, reqH
	if rotation == 90 || rotation == 270 {
		width, height = height, width
	}
	c := &Camera{
		android:  ac,
		index:    index,
		facing:   facing,
		width:    width,
		height:   height,
		fps:      fps,
		rotation: rotation,
	}
	cameraOpened[c] = true
	return c, nil
}

func chooseAndroidSize(formats []CameraFormat, w, h int) (int, int) {
	bestW, bestH := w, h
	var bestDiff int64 = 1<<62 - 1
	want := int64(w) * int64(h)
	for _, f := range formats {
		if f.Width <= 0 || f.Height <= 0 {
			continue
		}
		if f.Width == w && f.Height == h {
			return w, h
		}
		diff := int64(f.Width)*int64(f.Height) - want
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			bestDiff = diff
			bestW, bestH = f.Width, f.Height
		}
	}
	return bestW, bestH
}

func androidReadCamera(c *Camera) (*image.RGBA, error) {
	ac, _ := c.android.(*androidCamera)
	if ac == nil || ac.reader == 0 || ac.disconnected.Load() {
		return nil, ErrCameraDisconnected
	}
	var img uintptr
	code := androidCall(airAcquireLatest, ac.reader, uintptr(unsafe.Pointer(&img)))
	if code != aMediaOK || img == 0 {
		if code == aMediaNoBuffer || img == 0 {
			return nil, ErrCameraNoFrame
		}
		return nil, fmt.Errorf("platform: acquire camera frame failed (%d)", code)
	}
	defer androidCall(aimDelete, img)

	var w32, h32, planes32 int32
	androidCall(aimGetWidth, img, uintptr(unsafe.Pointer(&w32)))
	androidCall(aimGetHeight, img, uintptr(unsafe.Pointer(&h32)))
	androidCall(aimGetNumPlanes, img, uintptr(unsafe.Pointer(&planes32)))
	w, h := int(w32), int(h32)
	if w <= 0 || h <= 0 || planes32 < 3 {
		return nil, errors.New("platform: camera frame is malformed")
	}
	type plane struct {
		data        unsafe.Pointer
		rowStride   int
		pixelStride int
		length      int
	}
	var p [3]plane
	for i := 0; i < 3; i++ {
		var row, pix, length int32
		var data unsafe.Pointer
		androidCall(aimGetRowStride, img, uintptr(i), uintptr(unsafe.Pointer(&row)))
		androidCall(aimGetPixelStride, img, uintptr(i), uintptr(unsafe.Pointer(&pix)))
		androidCall(aimGetPlaneData, img, uintptr(i), uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&length)))
		if data == nil || row <= 0 || pix <= 0 || length <= 0 {
			return nil, fmt.Errorf("platform: camera plane %d is malformed", i)
		}
		p[i] = plane{data: data, rowStride: int(row), pixelStride: int(pix), length: int(length)}
	}
	yMax := (h-1)*p[0].rowStride + (w-1)*p[0].pixelStride + 1
	cw, ch := (w+1)/2, (h+1)/2
	uvMax := (ch-1)*p[1].rowStride + (cw-1)*p[1].pixelStride + 1
	if yMax > p[0].length || uvMax > p[1].length || uvMax > p[2].length {
		return nil, errors.New("platform: camera plane is too short")
	}

	rotation := ((c.rotation % 360) + 360) % 360
	dw, dh := w, h
	if rotation == 90 || rotation == 270 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	yp, up, vp := p[0].data, p[1].data, p[2].data
	yRow, yPix := p[0].rowStride, p[0].pixelStride
	uvRow, uvPix := p[1].rowStride, p[1].pixelStride
	stride := dst.Stride
	pixels := dst.Pix
	for sy := 0; sy < h; sy++ {
		yBase := sy * yRow
		uvBase := (sy >> 1) * uvRow
		for sx := 0; sx < w; sx++ {
			yv := int(*(*byte)(unsafe.Add(yp, yBase+sx*yPix)))
			uvOff := uvBase + (sx>>1)*uvPix
			uv := int(*(*byte)(unsafe.Add(up, uvOff)))
			vv := int(*(*byte)(unsafe.Add(vp, uvOff)))
			yy := yv - 16
			du := uv - 128
			dv := vv - 128
			r := (298*yy + 409*dv + 128) >> 8
			g := (298*yy - 100*du - 208*dv + 128) >> 8
			b := (298*yy + 516*du + 128) >> 8
			var dx, dy int
			switch rotation {
			case 90:
				dx, dy = h-1-sy, sx
			case 180:
				dx, dy = w-1-sx, h-1-sy
			case 270:
				dx, dy = sy, w-1-sx
			default:
				dx, dy = sx, sy
			}
			at := dy*stride + dx*4
			pixels[at] = clampByte(r)
			pixels[at+1] = clampByte(g)
			pixels[at+2] = clampByte(b)
			pixels[at+3] = 255
		}
	}
	return dst, nil
}

func clampByte(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

func androidCameraConnected(c *Camera) bool {
	ac, _ := c.android.(*androidCamera)
	return ac != nil && ac.device != 0 && !ac.disconnected.Load()
}

func androidCloseAndroid(ac *androidCamera) {
	if ac == nil {
		return
	}
	if ac.session != 0 {
		androidCall(acsClose, ac.session)
		ac.session = 0
	}
	if ac.request != 0 {
		androidCall(acrFree, ac.request)
		ac.request = 0
	}
	if ac.target != 0 {
		androidCall(acotFree, ac.target)
		ac.target = 0
	}
	if ac.container != 0 {
		androidCall(acsocFree, ac.container)
		ac.container = 0
	}
	if ac.output != 0 {
		androidCall(acsoFree, ac.output)
		ac.output = 0
	}
	if ac.reader != 0 {
		androidCall(airDelete, ac.reader)
		ac.reader = 0
	}
	if ac.device != 0 {
		androidCall(acdClose, ac.device)
		ac.device = 0
	}
}

func androidCloseCamera(c *Camera) {
	ac, _ := c.android.(*androidCamera)
	if ac == nil {
		return
	}
	androidCloseAndroid(ac)
	androidCameraMu.Lock()
	delete(androidCameras, ac.id)
	androidCameraMu.Unlock()
}

func init() {
	androidListCamerasHook = androidListCameras
	androidOpenCameraHook = androidOpenCamera
	androidReadCameraHook = androidReadCamera
	androidCloseCameraHook = androidCloseCamera
	androidCameraConnectedHook = androidCameraConnected
}
