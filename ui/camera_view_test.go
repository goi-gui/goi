package ui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/goi-gui/goi/internal/paint"
)

func TestCameraHelpersAndFrameTransform(t *testing.T) {
	opt := parseCameraResolution("1280x720", 60)
	if opt.Width != 1280 || opt.Height != 720 || opt.FPS != 60 {
		t.Fatalf("options = %+v", opt)
	}
	opt = parseCameraResolution("bad", 0)
	if opt.Width != 640 || opt.Height != 480 || opt.FPS != 30 {
		t.Fatalf("default options = %+v", opt)
	}
	src := image.NewRGBA(image.Rect(0, 0, 4, 1))
	src.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	src.SetRGBA(1, 0, color.RGBA{G: 255, A: 255})
	src.SetRGBA(2, 0, color.RGBA{B: 255, A: 255})
	src.SetRGBA(3, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	mir := transformCameraFrame(src, 1, true)
	if mir.RGBAAt(0, 0).R != 255 || mir.RGBAAt(1, 0).B != 255 || mir.RGBAAt(3, 0).R != 255 || mir.RGBAAt(3, 0).G != 0 {
		t.Errorf("mirror output = %v %v %v", mir.RGBAAt(0, 0), mir.RGBAAt(1, 0), mir.RGBAAt(3, 0))
	}
	zoom := transformCameraFrame(src, 2, false)
	if p0, p3 := zoom.RGBAAt(0, 0), zoom.RGBAAt(3, 0); p0.G <= p0.R || p0.G <= p0.B || p3.B <= p3.G || p3.B <= p3.R {
		t.Errorf("zoom output = %v ... %v", p0, p3)
	}
	var cam *Camera
	if cam.Zoom() != 1 || cam.Mirror() || cam.Connected() {
		t.Error("nil camera defaults")
	}
	if _, err := cam.TakePhoto(); !errors.Is(err, ErrCameraNoFrame) {
		t.Errorf("nil TakePhoto = %v", err)
	}
	if err := cam.TakePhotoPNG(&bytes.Buffer{}); !errors.Is(err, ErrCameraNoFrame) {
		t.Errorf("nil TakePhotoPNG = %v", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
}

func TestCameraViewTreePropsAndPaint(t *testing.T) {
	_, win, _ := inputFixture(t, `Window { CameraView { id: cam width: 200 height: 100 facing: front mirror: true zoom: 2 } }`, 300, 200)
	cv := MustByID[*CameraView](win, "cam")
	if cv.Facing.Get() != "front" || !cv.Mirror.Get() || cv.Zoom.Get() != 2 || cv.Fit.Get() != "cover" || !cv.Active.Get() {
		t.Fatalf("props = facing %q mirror %v zoom %v fit %q active %v", cv.Facing.Get(), cv.Mirror.Get(), cv.Zoom.Get(), cv.Fit.Get(), cv.Active.Get())
	}
	frame := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for i := range frame.Pix {
		frame.Pix[i] = 255
	}
	cv.SetFrame(frame)
	if cv.Data == nil || cv.Data.W != 4 || cv.Data.H != 2 {
		t.Fatalf("frame = %+v", cv.Data)
	}
	list := &paint.List{Theme: M3LightTheme()}
	list.Build(win.T(), 300, 200)
	found := false
	for _, op := range list.Ops {
		if op.Kind == paint.Bitmap && op.Src == cv.Data {
			found = true
			if op.UV[0] <= op.UV[2] {
				t.Errorf("mirror did not swap u: %v", op.UV)
			}
			if op.UV[2]-op.UV[0] >= 0.5+1e-6 {
				t.Errorf("zoom did not crop UV: %v", op.UV)
			}
		}
	}
	if !found {
		t.Fatal("camera bitmap op not emitted")
	}
}

func TestCameraViewSyncIdle(t *testing.T) {
	a, win := reloadApp(t, `Window { CameraView { id: cam width: 100 height: 100 active: false } }`)
	cv := MustByID[*CameraView](win, "cam")
	if a.syncCameraViews(nil) || (cv.State != "" && cv.State != "idle") {
		t.Errorf("inactive camera opened: state=%q", cv.State)
	}
}

// TestCameraViewSyncKeepsTicking: an active view keeps the frame loop awake
// through open failures, so a permission grant or retry can open it without
// waiting for the user to touch the screen again.
func TestCameraViewSyncKeepsTicking(t *testing.T) {
	a, win := reloadApp(t, `Window { CameraView { id: cam width: 100 height: 100 active: true } }`)
	_ = MustByID[*CameraView](win, "cam")
	if !a.syncCameraViews(nil) {
		t.Fatal("active camera view did not keep the app ticking")
	}
	if a.animWait <= 0 {
		t.Fatal("camera open retry did not schedule an animation wait")
	}
}
