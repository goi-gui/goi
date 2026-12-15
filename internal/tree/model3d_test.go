package tree

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/scene3d"
)

func TestModel3DCameraControlsAndPick(t *testing.T) {
	n := newNode("Model3D")
	m, ok := n.(*Model3D)
	if !ok || m.Kind() != "Model3D" {
		t.Fatalf("newNode(Model3D) = %T", n)
	}
	if m.CameraPitch.Get() != 20 || m.LightAzimuth.Get() != 35 || m.Ambient.Get() != 0.25 || m.LightColor.Get() != 0xFFFFFFFF {
		t.Fatalf("defaults unsupported: %+v", m)
	}
	m.SetModel(scene3d.ModelFromMesh(scene3d.Cube(2)))
	if m.Model == nil || m.Revision() == 0 {
		t.Fatal("SetModel did not install model")
	}
	cam := m.Camera(1)
	if cam.Distance < 1 || cam.Target != (scene3d.Vec3{}) {
		t.Fatalf("fitted camera = %+v", cam)
	}
	m.OrbitPixels(100, 10000)
	if m.CameraPitch.Get() > 89.0001 {
		t.Errorf("pitch = %v, want clamped to 89", m.CameraPitch.Get())
	}
	yaw := m.CameraYaw.Get()
	m.OrbitPixels(10, 0)
	if m.CameraYaw.Get() >= yaw {
		t.Errorf("drag right did not change yaw: %v -> %v", yaw, m.CameraYaw.Get())
	}
	d0 := m.CameraDistance.Get()
	m.ZoomBy(1)
	if m.CameraDistance.Get() == 0 || m.CameraDistance.Get() == d0 {
		t.Errorf("ZoomBy did not set a closer distance: %v -> %v", d0, m.CameraDistance.Get())
	}
	m.PanPixels(20, 10, 300, 300)
	cam = m.Camera(1)
	if cam.Target == (scene3d.Vec3{}) {
		t.Error("PanPixels did not move target")
	}
	m.ResetCamera()
	if m.CameraYaw.Get() != 0 || m.CameraPitch.Get() != 20 || m.CameraDistance.Get() != 0 {
		t.Errorf("ResetCamera = %v/%v/%v", m.CameraYaw.Get(), m.CameraPitch.Get(), m.CameraDistance.Get())
	}
	var picked *scene3d.Hit
	m.OnPick(func(h scene3d.Hit) { picked = &h })
	// Facing +Z the cube occupies the center of a square viewport.
	m.CameraYaw.Set(0)
	m.CameraPitch.Set(0)
	m.CameraDistance.Set(0)
	m.Pick(150, 150, 300, 300)
	if picked == nil || picked.Mesh == nil {
		t.Fatal("center pick missed cube")
	}
}

func TestModel3DFrameReuse(t *testing.T) {
	m := newNode("Model3D").(*Model3D)
	f := image.NewRGBA(image.Rect(0, 0, 2, 2))
	f.SetRGBA(0, 0, color.RGBA{R: 1, G: 2, B: 3, A: 4})
	m.SetFrame(f)
	first := m.Data
	if first == nil || first.W != 2 || first.Pix[0] != 1 {
		t.Fatalf("frame = %+v", first)
	}
	gen := first.Gen
	f.SetRGBA(0, 0, color.RGBA{R: 9, G: 8, B: 7, A: 6})
	m.SetFrame(f)
	if m.Data != first || m.Data.Gen != gen+1 || m.Data.Pix[0] != 9 {
		t.Fatalf("frame reuse failed: %+v", m.Data)
	}
	m.SetFrame(nil)
	if m.Data != nil {
		t.Fatal("nil frame did not clear")
	}
	_ = math.Pi
}
