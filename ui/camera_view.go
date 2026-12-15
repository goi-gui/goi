package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/tree"
)

type cameraViewState struct {
	openedKey string
	camera    *Camera
	lastErr   string
	reported  string
	retryAt   time.Time
	frames    int64
}

func parseCameraResolution(res string, fps float64) CameraOptions {
	opt := CameraOptions{Width: 640, Height: 480, FPS: 30}
	res = strings.ToLower(strings.TrimSpace(res))
	if i := strings.IndexByte(res, 'x'); i > 0 {
		if w, err := strconv.Atoi(strings.TrimSpace(res[:i])); err == nil && w > 0 {
			opt.Width = w
		}
		if h, err := strconv.Atoi(strings.TrimSpace(res[i+1:])); err == nil && h > 0 {
			opt.Height = h
		}
	}
	if fps >= 1 && fps <= 240 {
		opt.FPS = int(fps + 0.5)
	}
	return opt
}

func cameraViewOpenKey(m *tree.CameraView) string {
	return fmt.Sprintf("%d|%s|%s|%.0f", m.CameraIndex(), m.Facing.Get(), m.Resolution.Get(), m.FPS.Get())
}

func (a *App) openCameraForView(m *tree.CameraView, st *cameraViewState) {
	cams, err := Cameras()
	if err != nil {
		a.setCameraViewError(m, st, err)
		return
	}
	if len(cams) == 0 {
		a.setCameraViewError(m, st, ErrCameraUnsupported)
		return
	}
	index := m.CameraIndex()
	if index >= 0 && index >= len(cams) {
		a.setCameraViewError(m, st, fmt.Errorf("camera %d not found (have %d)", index, len(cams)))
		return
	}
	if index < 0 {
		want := m.Facing.Get()
		index = -1
		for _, info := range cams {
			if want == "" || want == "any" || info.Facing == want {
				index = info.Index
				break
			}
		}
		if index < 0 {
			// Desktops often report every webcam as unknown: back takes the
			// first and front the last, so the flip button still switches.
			index = cams[0].Index
			if want == "front" && len(cams) > 1 {
				index = cams[len(cams)-1].Index
			}
		}
	}
	opt := parseCameraResolution(m.Resolution.Get(), m.FPS.Get())
	cam, err := OpenCameraWithOptions(index, opt)
	if err != nil {
		a.setCameraViewError(m, st, err)
		return
	}
	st.camera = cam
	st.frames = 0
	st.lastErr = ""
	m.LoadErr = nil
	m.State = "opening"
	m.MarkDirty(tree.DirtyPaint)
}

func (a *App) setCameraViewError(m *tree.CameraView, st *cameraViewState, err error) {
	st.lastErr = err.Error()
	m.LoadErr = err
	state := "error"
	switch {
	case errors.Is(err, ErrCameraPending):
		state = "pending"
	case errors.Is(err, ErrCameraDenied):
		state = "denied"
	case errors.Is(err, ErrCameraBusy):
		state = "busy"
	case errors.Is(err, ErrCameraDisconnected):
		state = "disconnected"
	}
	m.State = state
	m.MarkDirty(tree.DirtyPaint)
	if st.reported != st.lastErr {
		st.reported = st.lastErr
		a.reportError(fmt.Errorf("ui: camera %s: %w", m.Base().ID(), err))
	}
}

func (a *App) releaseCameraView(st *cameraViewState) {
	if st == nil {
		return
	}
	if st.camera != nil {
		st.camera.Close()
		st.camera = nil
	}
	st.openedKey = ""
	st.lastErr = ""
}

// syncCameraViews opens, streams and closes live camera views. It runs before
// display-list building on the UI goroutine and returns true while any view is
// streaming so the frame loop keeps ticking.
func (a *App) syncCameraViews(d *gpuDriver) bool {
	if a.win == nil || a.win.tree == nil {
		return false
	}
	if a.cameraViews == nil {
		a.cameraViews = map[*tree.CameraView]*cameraViewState{}
	}
	seen := map[*tree.CameraView]bool{}
	streaming := false
	now := time.Now()
	a.win.tree.WalkVisible(func(n tree.Node) {
		cv, ok := n.(*tree.CameraView)
		if !ok {
			return
		}
		seen[cv] = true
		st := a.cameraViews[cv]
		if st == nil {
			st = &cameraViewState{}
			a.cameraViews[cv] = st
		}
		if !cv.Active.Get() || a.paused {
			a.releaseCameraView(st)
			if cv.State != "idle" {
				cv.State = "idle"
			}
			return
		}
		// An active view keeps the app ticking, including while the system
		// permission dialog is up or a failed open is waiting to retry.
		streaming = true
		key := cameraViewOpenKey(cv)
		if st.camera != nil && st.openedKey != key {
			a.releaseCameraView(st)
		}
		if st.camera == nil {
			if now.Before(st.retryAt) {
				a.animWait = 50 * time.Millisecond
				return
			}
			a.openCameraForView(cv, st)
			st.openedKey = key
			if st.camera == nil {
				st.retryAt = now.Add(1500 * time.Millisecond)
				a.animWait = 50 * time.Millisecond
				return
			}
		}
		if now.Before(st.retryAt) {
			a.animWait = 50 * time.Millisecond
			return
		}
		if !st.camera.Connected() {
			a.releaseCameraView(st)
			a.setCameraViewError(cv, st, ErrCameraDisconnected)
			st.retryAt = now.Add(2 * time.Second)
			a.animWait = 50 * time.Millisecond
			return
		}
		frame, err := st.camera.readFrame()
		if err == nil {
			st.frames++
			st.lastErr = ""
			cv.SetFrame(frame)
			if cv.State != "streaming" {
				cv.State = "streaming"
				cv.LoadErr = nil
				cv.MarkDirty(tree.DirtyPaint)
			}
			a.animWait = 33 * time.Millisecond
			return
		}
		switch {
		case errors.Is(err, ErrCameraNoFrame):
			// Warm-up or temporarily no new frame: keep the view live and
			// report the opening state, not an error.
			if cv.State != "streaming" && cv.State != "pending" {
				cv.State = "opening"
				cv.MarkDirty(tree.DirtyPaint)
			}
			a.animWait = 33 * time.Millisecond
		case errors.Is(err, ErrCameraPending):
			if cv.State != "pending" {
				cv.State = "pending"
				cv.LoadErr = ErrCameraPending
				cv.MarkDirty(tree.DirtyPaint)
			}
			a.animWait = 100 * time.Millisecond
		case errors.Is(err, ErrCameraDenied), errors.Is(err, ErrCameraBusy), errors.Is(err, ErrCameraDisconnected):
			a.setCameraViewError(cv, st, err)
			if errors.Is(err, ErrCameraDisconnected) {
				st.retryAt = now.Add(2 * time.Second)
				a.releaseCameraView(st)
			} else {
				// Keep the handle for permission retry or explicit recovery;
				// avoid hammering the device every frame.
				st.retryAt = now.Add(1 * time.Second)
				if st.camera != nil {
					cv.SetFrame(nil)
				}
			}
			a.animWait = 50 * time.Millisecond
		default:
			a.setCameraViewError(cv, st, err)
			st.retryAt = now.Add(1 * time.Second)
			a.animWait = 50 * time.Millisecond
		}
	})
	for cv, st := range a.cameraViews {
		if !seen[cv] {
			a.releaseCameraView(st)
			delete(a.cameraViews, cv)
		}
	}
	return streaming
}

// CameraViewCamera returns the open camera behind a CameraView, or nil when it
// is idle or failed. Useful for TakePhoto on the UI goroutine.
func (w *Window) CameraViewCamera(id string) *Camera {
	if w == nil || w.app == nil {
		return nil
	}
	cv, err := ByID[*CameraView](w, id)
	if err != nil {
		return nil
	}
	if st := w.app.cameraViews[cv]; st != nil {
		return st.camera
	}
	return nil
}

// CloseCameraViews releases every open CameraView camera. It runs on app
// shutdown and can be called from tests or Bind before reopening.
func (a *App) CloseCameraViews() {
	if a == nil {
		return
	}
	for cv, st := range a.cameraViews {
		a.releaseCameraView(st)
		if cv != nil {
			cv.State = "idle"
		}
	}
	a.cameraViews = map[*tree.CameraView]*cameraViewState{}
}
