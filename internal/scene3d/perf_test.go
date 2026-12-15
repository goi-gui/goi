package scene3d

import (
	"testing"
)

func BenchmarkFeature_Scene3D(b *testing.B) {
	mesh := Sphere(1, 24, 16)
	model := ModelFromMesh(mesh)
	cam := NewOrbitCamera()
	cam.Fit(model.Bounds)
	obj := []byte("v -1 -1 -1\nv 1 -1 -1\nv 0 1 0\nvt 0 0\nvt 1 0\nvt 0.5 1\nvn 0 0 1\nf 1/1/1 2/2/1 3/3/1\n")
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for i := 0; i < b.N; i++ {
		cam.Orbit(0.01, -0.004)
		cam.Pan(1, 0.5, 800, 600)
		vp := cam.ViewProjection(16.0 / 9.0)
		sink += len(VisibleParts(model, vp))
		if h, ok := cam.Pick(model, 400, 300, 800, 600); ok {
			sink += h.Part
		}
		if m, err := LoadOBJ(obj, nil, nil); err == nil {
			sink += len(m.Parts)
		}
	}
	_ = sink
}

func BenchmarkFeature_Scene3DRenderPrep(b *testing.B) {
	mesh := Sphere(1, 24, 16)
	model := ModelFromMesh(mesh)
	cam := NewOrbitCamera()
	cam.Fit(model.Bounds)
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for i := 0; i < b.N; i++ {
		cam.Orbit(0.01, -0.004)
		cam.Pan(1, 0.5, 800, 600)
		vp := cam.ViewProjection(16.0 / 9.0)
		sink += len(VisibleParts(model, vp))
		if h, ok := cam.Pick(model, 400, 300, 800, 600); ok {
			sink += h.Part
		}
	}
	_ = sink
}
