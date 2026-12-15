package ui

import (
	"math"
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/scene3d"
)

func TestResolveModelRefAndLoadSrc(t *testing.T) {
	if got := resolveModelRef("goi://models/cube.obj", "cube.mtl"); got != "goi://models/cube.mtl" {
		t.Errorf("goi ref = %q", got)
	}
	if got := resolveModelRef("goi://models/cube.obj", "textures/skin.png"); got != "goi://models/textures/skin.png" {
		t.Errorf("nested ref = %q", got)
	}
	if got := resolveModelRef("/tmp/dir/cube.obj", "cube.mtl"); got != "/tmp/dir/cube.mtl" {
		t.Errorf("disk ref = %q", got)
	}
	if got := resolveModelRef("goi://m/cube.gltf", "data:application/octet-stream;base64,AA=="); got != "data:application/octet-stream;base64,AA==" {
		t.Errorf("data ref = %q", got)
	}
	obj := "mtllib cube.mtl\nv 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"
	mtl := "newmtl mat\nKd 1 0 0\n"
	fsys := fstest.MapFS{
		"models/cube.obj": &fstest.MapFile{Data: []byte(obj)},
		"models/cube.mtl": &fstest.MapFile{Data: []byte(mtl)},
	}
	a := &App{assets: fsys}
	model, err := a.loadModel3DSrc("goi://models/cube.obj")
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Parts) != 1 || model.TriangleCount() != 1 {
		t.Errorf("model parts=%d tris=%d", len(model.Parts), model.TriangleCount())
	}
	// Cache returns the same pointer.
	again, err := a.loadModel3DSrc("goi://models/cube.obj")
	if err != nil || again != model {
		t.Errorf("cache = %p/%p err=%v", again, model, err)
	}
	if _, err := a.loadModel3DSrc("goi://models/cube.stl"); err == nil {
		t.Error("unsupported extension was accepted")
	}
	if _, err := a.loadModel3DSrc("goi://models/none.obj"); err == nil {
		t.Error("missing file was accepted")
	}
}

func TestModel3DInputOrbitZoomAndPick(t *testing.T) {
	const design = `Window {
		Model3D { id: model width: 200 height: 200 }
	}`
	_, win, in := inputFixture(t, design, 300, 300)
	m := MustByID[*Model3D](win, "model")
	m.SetModel(scene3d.ModelFromMesh(scene3d.Cube(1)))
	m.CameraYaw.Set(0)
	m.CameraPitch.Set(0)
	rect := absoluteRect(m)
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	in.MouseDown(cx, cy, 0, false)
	in.MouseMove(cx+30, cy+10)
	in.MouseUp(cx+30, cy+10, 0)
	if m.CameraYaw.Get() >= 0 {
		t.Errorf("drag did not rotate yaw: %v", m.CameraYaw.Get())
	}
	d0 := m.Camera(1).Distance
	in.Scroll(0, 2, false)
	if m.CameraDistance.Get() <= 0 || m.Camera(1).Distance >= d0 {
		t.Errorf("wheel did not zoom in: prop=%v distance=%v fit=%v", m.CameraDistance.Get(), m.Camera(1).Distance, d0)
	}
	// Reset, click without moving: pick callback should hit the cube.
	m.ResetCamera()
	var picked bool
	m.OnPick(func(h scene3d.Hit) { picked = h.Mesh != nil })
	in.MouseDown(cx, cy, 0, false)
	in.MouseUp(cx, cy, 0)
	if !picked {
		t.Error("center click did not pick cube")
	}
	// Pan drag with shift changes target.
	in.MouseDown(cx, cy, 0, true)
	in.MouseMove(cx+20, cy)
	in.MouseUp(cx+20, cy, 0)
	if m.Camera(1).Target == (scene3d.Vec3{}) {
		t.Error("shift drag did not pan target")
	}
	_ = math.Abs
}
