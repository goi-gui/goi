package tree

import (
	"image"
	"math"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/scene3d"
)

// Model3D is a box that renders a 3D model with a depth buffer. Src names an
// OBJ, glTF or GLB file in the design container/disk; Go can also supply a
// model with SetModel. Camera props are in degrees, cameraDistance 0 fits the
// model, and light angles place a directional light around the scene.
type Model3D struct {
	NodeBase
	Src            Prop[string]
	AutoRotate     Prop[bool]
	Wireframe      Prop[bool]
	CameraYaw      Prop[float64]
	CameraPitch    Prop[float64]
	CameraDistance Prop[float64]
	LightAzimuth   Prop[float64]
	LightElevation Prop[float64]
	Ambient        Prop[float64]
	LightColor     Prop[uint32]

	// Model is the loaded geometry; Model3D.SetModel fills it.
	Model *scene3d.Model
	// Data is the latest rendered frame painted in the box.
	Data *img.Data
	// LoadErr records a model load failure for the app to report or display.
	LoadErr string

	target    scene3d.Vec3
	targetSet bool
	revision  uint64
	pick      func(scene3d.Hit)
}

// Kind implements Node.
func (*Model3D) Kind() string { return "Model3D" }

func (m *Model3D) namedProps() []NamedProp {
	return append(
		commonProps(&m.NodeBase, 10),
		StringProp(&m.NodeBase, "src", &m.Src),
		BoolProp(&m.NodeBase, "autoRotate", DirtyPaint, &m.AutoRotate),
		BoolProp(&m.NodeBase, "wireframe", DirtyPaint, &m.Wireframe),
		NumberProp(&m.NodeBase, "cameraYaw", DirtyPaint, &m.CameraYaw),
		NumberProp(&m.NodeBase, "cameraPitch", DirtyPaint, &m.CameraPitch),
		NumberProp(&m.NodeBase, "cameraDistance", DirtyPaint, &m.CameraDistance),
		NumberProp(&m.NodeBase, "lightAzimuth", DirtyPaint, &m.LightAzimuth),
		NumberProp(&m.NodeBase, "lightElevation", DirtyPaint, &m.LightElevation),
		NumberProp(&m.NodeBase, "ambient", DirtyPaint, &m.Ambient),
		ColorProp(&m.NodeBase, "lightColor", DirtyPaint, &m.LightColor),
	)
}

// SetModel installs a model directly from Go (for example primitives or
// LoadOBJ/LoadGLTF), clears a previous load error and resets framing.
func (m *Model3D) SetModel(model *scene3d.Model) {
	if m == nil {
		return
	}
	m.Model = model
	m.LoadErr = ""
	m.target = scene3d.Vec3{}
	m.targetSet = false
	m.revision++
	m.MarkDirty(DirtyPaint)
}

// OnPick installs the callback for a click/tap on the model. The hit is in
// world space; a click that dragged the camera does not call it.
func (m *Model3D) OnPick(fn func(scene3d.Hit)) {
	if m == nil {
		return
	}
	m.pick = fn
}

// Pick invokes the pick callback with a screen-space local hit, if any.
func (m *Model3D) Pick(x, y, width, height float64) {
	if m == nil || m.Model == nil {
		return
	}
	cam := m.Camera(width / height)
	if hit, ok := scene3d.Raycast(m.Model, cam.Ray(x, y, width, height)); ok {
		if m.pick != nil {
			m.pick(hit)
		}
	}
}

// Invalidate requests one more render, for model or target changes made
// outside the property cells.
func (m *Model3D) Invalidate() {
	if m == nil {
		return
	}
	m.revision++
	m.MarkDirty(DirtyPaint)
}

// Revision changes when SetModel, Invalidate or a camera drag changes state
// that is not carried by a property cell.
func (m *Model3D) Revision() uint64 {
	if m == nil {
		return 0
	}
	return m.revision
}

// Camera builds the orbit camera for the given aspect ratio from the props,
// fitting the loaded model when no distance has been set.
func (m *Model3D) Camera(aspect float64) scene3d.OrbitCamera {
	c := scene3d.NewOrbitCamera()
	if aspect <= 0 {
		aspect = 1
	}
	if m == nil {
		return c
	}
	if m.Model != nil && !m.Model.Bounds.Empty() {
		c.Fit(m.Model.Bounds)
	}
	if m.targetSet {
		c.Target = m.target
	}
	c.Yaw = m.CameraYaw.Get() * math.Pi / 180
	pitch := m.CameraPitch.Get()
	if pitch > 89 {
		pitch = 89
	}
	if pitch < -89 {
		pitch = -89
	}
	c.Pitch = pitch * math.Pi / 180
	if d := m.CameraDistance.Get(); d > 0 {
		c.Distance = d
	}
	c.Ortho = false
	_ = aspect
	return c
}

// OrbitPixels turns the camera by pointer deltas in logical pixels.
func (m *Model3D) OrbitPixels(dx, dy float64) {
	if m == nil {
		return
	}
	yaw := m.CameraYaw.Get() - dx*0.4
	pitch := m.CameraPitch.Get() + dy*0.4
	if pitch > 89 {
		pitch = 89
	}
	if pitch < -89 {
		pitch = -89
	}
	m.CameraYaw.Set(yaw)
	m.CameraPitch.Set(pitch)
	m.revision++
	m.MarkDirty(DirtyPaint)
}

// PanPixels moves the camera target in the view plane.
func (m *Model3D) PanPixels(dx, dy, w, h float64) {
	if m == nil {
		return
	}
	c := m.Camera(w / h)
	c.Pan(dx, dy, w, h)
	m.target = c.Target
	m.targetSet = true
	m.revision++
	m.MarkDirty(DirtyPaint)
}

// ZoomBy changes the camera distance exponentially; positive delta zooms in.
func (m *Model3D) ZoomBy(delta float64) {
	if m == nil {
		return
	}
	c := m.Camera(1)
	c.Zoom(delta)
	m.CameraDistance.Set(c.Distance)
	m.revision++
	m.MarkDirty(DirtyPaint)
}

// ResetCamera restores fit framing and default angles.
func (m *Model3D) ResetCamera() {
	if m == nil {
		return
	}
	m.target, m.targetSet = scene3d.Vec3{}, false
	m.CameraYaw.Set(0)
	m.CameraPitch.Set(20)
	m.CameraDistance.Set(0)
	m.revision++
	m.MarkDirty(DirtyPaint)
}

// SetFrame stores a rendered frame, reusing the bitmap when its size matches.
func (m *Model3D) SetFrame(src *image.RGBA) {
	if m == nil {
		return
	}
	if src == nil {
		if m.Data != nil {
			m.Data = nil
			m.MarkDirty(DirtyPaint)
		}
		return
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if m.Data == nil || m.Data.W != w || m.Data.H != h {
		m.Data = &img.Data{W: w, H: h, Pix: make([]byte, w*h*4)}
	} else {
		m.Data.Gen++
	}
	for y := 0; y < h; y++ {
		copy(m.Data.Pix[y*w*4:(y+1)*w*4], src.Pix[y*src.Stride:y*src.Stride+w*4])
	}
	m.MarkDirty(DirtyPaint)
}
