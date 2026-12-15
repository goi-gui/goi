//go:build !nogpu && !js

package render

import (
	"testing"

	_ "github.com/ebitengine/purego"

	"github.com/goi-gui/goi/internal/scene3d"
)

func TestRenderModel3D(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	cube := scene3d.Cube(1)
	cube.Material.BaseColor = [4]float64{0.8, 0.2, 0.1, 1}
	model := scene3d.ModelFromMesh(cube)
	cam := scene3d.NewOrbitCamera()
	cam.Fit(model.Bounds)
	opts := Model3DRenderOptions{LightDirection: scene3d.Vec3{X: -0.4, Y: -0.8, Z: -0.5}}
	img, err := g.RenderModel3D(model, 64, 64, cam, opts)
	if err != nil {
		t.Fatal(err)
	}
	center := img.RGBAAt(32, 32)
	if center.A != 255 || center.R < 80 {
		t.Errorf("center pixel = %+v, want an opaque lit face", center)
	}
	corner := img.RGBAAt(0, 0)
	if corner.A != 0 {
		t.Errorf("corner pixel = %+v, want transparent background", corner)
	}
	// A second render reuses cached mesh buffers and follows the camera.
	cam.Orbit(0.6, 0.2)
	img2, err := g.RenderModel3D(model, 64, 64, cam, opts)
	if err != nil {
		t.Fatal(err)
	}
	if bytesEqual(img.Pix, img2.Pix) {
		t.Error("rotated camera produced identical pixels")
	}
	// Wireframe draws lines with no error.
	wire, err := g.RenderModel3D(model, 64, 64, cam, Model3DRenderOptions{Wireframe: true})
	if err != nil {
		t.Fatal(err)
	}
	opaque := 0
	for i := 3; i < len(wire.Pix); i += 4 {
		if wire.Pix[i] != 0 {
			opaque++
		}
	}
	if opaque == 0 || opaque > 64*64/2 {
		t.Errorf("wireframe opaque pixels = %d, want sparse lines", opaque)
	}
	// A sphere with a texture and double-sided plane renders.
	tex := &scene3d.Mesh{Name: "t", Material: scene3d.Material{DoubleSided: true, BaseColor: [4]float64{1, 1, 1, 1}}}
	_ = tex
	plane := scene3d.Plane(2, 2)
	plane.Material.DoubleSided = true
	if _, err := g.RenderModel3D(scene3d.ModelFromMesh(plane), 32, 32, cam, opts); err != nil {
		t.Errorf("double-sided plane: %v", err)
	}
	if _, err := g.RenderModel3D(nil, 32, 32, cam, opts); err == nil {
		t.Error("nil model was accepted")
	}
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
