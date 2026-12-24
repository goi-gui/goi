//go:build js

package platform

import (
	"errors"
	"fmt"
	"image"
	"syscall/js"
)

// Camera in a browser build wraps getUserMedia plus a hidden video element and
// a canvas for frame readback. OpenCamera returns immediately; frames arrive
// asynchronously (Read reports ErrCameraNoFrame/ErrCameraPending until then and
// ErrCameraDenied when the user refuses permission).
type Camera struct {
	index  int
	facing string
	width  int
	height int
	fps    int

	video    js.Value
	canvas   js.Value
	stream   js.Value
	openErr  error
	closed   bool
	readyCh  chan error
	resolved bool
}

func jsErrorToCamera(err js.Value) error {
	name := ""
	if err.Type() == js.TypeObject {
		name = err.Get("name").String()
	}
	switch name {
	case "NotAllowedError", "SecurityError", "PermissionDeniedError":
		return ErrCameraDenied
	case "NotReadableError", "TrackStartError", "AbortError":
		return ErrCameraBusy
	case "NotFoundError", "DevicesNotFoundError", "OverconstrainedError":
		return ErrCameraUnsupported
	}
	return ErrCameraUnsupported
}

func mediaDevices() (js.Value, bool) {
	n := js.Global().Get("navigator")
	if n.Type() != js.TypeObject {
		return js.Undefined(), false
	}
	md := n.Get("mediaDevices")
	if md.Type() != js.TypeObject {
		return js.Undefined(), false
	}
	return md, true
}

// awaitJS waits for a JS promise, returning its resolved value or rejection.
func awaitJS(p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	var okFn, errFn js.Func
	okFn = js.FuncOf(func(this js.Value, args []js.Value) any {
		v := js.Undefined()
		if len(args) > 0 {
			v = args[0]
		}
		ch <- result{v: v}
		return nil
	})
	errFn = js.FuncOf(func(this js.Value, args []js.Value) any {
		e := js.Global().Get("Error").New("camera promise rejected")
		if len(args) > 0 && args[0].Type() == js.TypeObject {
			e = args[0]
		}
		ch <- result{err: jsErrorToCamera(e)}
		return nil
	})
	defer okFn.Release()
	defer errFn.Release()
	p.Call("then", okFn, errFn)
	r := <-ch
	return r.v, r.err
}

func jsEnumerateVideoInputs() ([]js.Value, error) {
	md, ok := mediaDevices()
	if !ok {
		return nil, ErrCameraUnsupported
	}
	devs, err := awaitJS(md.Call("enumerateDevices"))
	if err != nil {
		return nil, err
	}
	n := devs.Length()
	out := make([]js.Value, 0, n)
	for i := 0; i < n; i++ {
		d := devs.Index(i)
		if d.Get("kind").String() == "videoinput" {
			out = append(out, d)
		}
	}
	return out, nil
}

func ListCameras() ([]CameraInfo, error) {
	md, ok := mediaDevices()
	if !ok {
		return nil, ErrCameraUnsupported
	}
	_ = md
	devs, err := jsEnumerateVideoInputs()
	if err != nil {
		return nil, err
	}
	out := make([]CameraInfo, 0, len(devs))
	standard := []CameraFormat{{640, 480, 30}, {1280, 720, 30}, {1920, 1080, 30}}
	for i, d := range devs {
		label := d.Get("label").String()
		name := label
		if name == "" {
			name = fmt.Sprintf("Camera %d", i)
		}
		out = append(out, CameraInfo{
			Index: i, Name: name, Facing: cameraFacingLabel(label),
			Formats: append([]CameraFormat(nil), standard...),
		})
	}
	return out, nil
}

func cameraFacingLabel(label string) string {
	if containsFold(label, "front") || containsFold(label, "user") || containsFold(label, "facetime") {
		return "front"
	}
	if containsFold(label, "back") || containsFold(label, "rear") || containsFold(label, "environment") {
		return "back"
	}
	return "unknown"
}

func containsFold(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		m := true
		for j := 0; j < len(sub); j++ {
			a, b := s[i+j], sub[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				m = false
				break
			}
		}
		if m {
			return true
		}
	}
	return false
}

func CameraFormats(index int) ([]CameraFormat, error) {
	cams, err := ListCameras()
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(cams) {
		return nil, ErrCameraUnsupported
	}
	return cams[index].Formats, nil
}

func OpenCamera(index int) (*Camera, error) {
	return OpenCameraWithOptions(index, CameraOptions{})
}

func OpenCameraWithOptions(index int, opt CameraOptions) (*Camera, error) {
	md, ok := mediaDevices()
	if !ok {
		return nil, ErrCameraUnsupported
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
	devs, _ := jsEnumerateVideoInputs()
	if index < 0 || index >= len(devs) {
		if len(devs) == 0 {
			return nil, ErrCameraUnsupported
		}
		index = 0
	}
	deviceID := devs[index].Get("deviceId").String()
	facing := cameraFacingLabel(devs[index].Get("label").String())
	constraints := js.Global().Get("Object").New()
	budget := map[string]any{}
	videoConstraints := map[string]any{"width": map[string]any{"ideal": w}, "height": map[string]any{"ideal": h}, "frameRate": map[string]any{"ideal": fps}}
	if deviceID != "" {
		videoConstraints["deviceId"] = map[string]any{"exact": deviceID}
	}
	constraints.Set("video", toJS(videoConstraints))
	constraints.Set("audio", false)
	_ = budget
	c := &Camera{index: index, width: w, height: h, fps: fps, facing: facing, readyCh: make(chan error, 1)}
	document := js.Global().Get("document")
	if document.Type() != js.TypeObject {
		return nil, ErrCameraUnsupported
	}
	video := document.Call("createElement", "video")
	video.Set("autoplay", true)
	video.Set("playsInline", true)
	video.Set("muted", true)
	video.Set("style", "display:none")
	canvas := document.Call("createElement", "canvas")
	c.video = video
	c.canvas = canvas
	// The promise resolves asynchronously; Read polls the channel/state.
	go func() {
		streamVal, err := awaitJS(md.Call("getUserMedia", constraints))
		if err != nil {
			c.openErr = err
			c.readyCh <- err
			return
		}
		c.stream = streamVal
		video.Set("srcObject", streamVal)
		video.Call("play")
		// Read actual track dimensions if available.
		tracks := streamVal.Call("getVideoTracks")
		if tracks.Length() > 0 {
			settings := tracks.Index(0).Call("getSettings")
			if v := settings.Get("width"); v.Type() == js.TypeNumber && v.Int() > 0 {
				c.width = v.Int()
			}
			if v := settings.Get("height"); v.Type() == js.TypeNumber && v.Int() > 0 {
				c.height = v.Int()
			}
		}
		c.readyCh <- nil
	}()
	return c, nil
}

// toJS converts maps/slices/scalars into JS values via JSON round-trip.
func toJS(v any) js.Value {
	b, _ := jsonMarshal(v)
	return js.Global().Get("JSON").Call("parse", string(b))
}

func jsonMarshal(v any) ([]byte, error) {
	// tiny wrapper avoids importing encoding/json in the hot path? keep simple.
	return jsonMarshalImpl(v)
}

func (c *Camera) checkReady() error {
	if c == nil || c.closed {
		return ErrCameraDisconnected
	}
	if c.openErr != nil {
		return c.openErr
	}
	if !c.resolved {
		select {
		case err := <-c.readyCh:
			c.resolved = true
			if err != nil {
				c.openErr = err
				return err
			}
		default:
			return ErrCameraPending
		}
	}
	return nil
}

func (c *Camera) Read() (*image.RGBA, error) {
	if err := c.checkReady(); err != nil {
		return nil, err
	}
	if c.video.Type() == js.TypeUndefined || c.video.Get("readyState").Int() < 2 {
		return nil, ErrCameraNoFrame
	}
	w, h := c.width, c.height
	if w <= 0 || h <= 0 {
		return nil, ErrCameraNoFrame
	}
	if c.canvas.Get("width").Int() != w || c.canvas.Get("height").Int() != h {
		c.canvas.Set("width", w)
		c.canvas.Set("height", h)
	}
	ctx := c.canvas.Call("getContext", "2d")
	if ctx.Type() != js.TypeObject {
		return nil, ErrCameraUnsupported
	}
	ctx.Call("drawImage", c.video, 0, 0, w, h)
	data := ctx.Call("getImageData", 0, 0, w, h).Get("data")
	if data.Type() != js.TypeObject {
		return nil, ErrCameraNoFrame
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	js.CopyBytesToGo(out.Pix, data)
	return out, nil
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
func (c *Camera) Connected() bool {
	if c == nil || c.closed {
		return false
	}
	if c.video.Type() == js.TypeUndefined {
		return false
	}
	if !c.video.Get("srcObject").Truthy() {
		return false
	}
	if c.stream.IsUndefined() || c.stream.IsNull() {
		return false
	}
	tracks := c.stream.Call("getVideoTracks")
	if tracks.Length() == 0 {
		return false
	}
	for i := 0; i < tracks.Length(); i++ {
		t := tracks.Index(i)
		if t.Get("readyState").String() == "live" && !t.Get("ended").Bool() {
			return true
		}
	}
	return false
}
func (c *Camera) Close() {
	if c == nil || c.closed {
		return
	}
	c.closed = true
	if c.stream.Type() == js.TypeObject {
		tracks := c.stream.Call("getTracks")
		for i := 0; i < tracks.Length(); i++ {
			tracks.Index(i).Call("stop")
		}
		c.stream = js.Undefined()
	}
	if c.video.Type() == js.TypeObject {
		c.video.Set("srcObject", js.Null())
	}
}

var _ = errors.Is
