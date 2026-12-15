//go:build !nogpu && !js

package render

import (
	"testing"

	_ "github.com/ebitengine/purego"
)

func TestRenderCustomShader(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	const src = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(uv.x, 0.5, goi.size.w, 1.0);
	}`
	img, err := g.RenderShader(src, 4, 2, 2, 1, 2, 0.25, -1, -1)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 4 || img.Bounds().Dy() != 2 {
		t.Fatalf("size = %v", img.Bounds())
	}
	// Pixel centres sample uv.x at 0.125 and 0.875, and time 0.25 -> blue 64.
	left := img.RGBAAt(0, 0)
	right := img.RGBAAt(3, 0)
	if left.R != 32 || left.G != 128 || left.B != 64 || left.A != 255 {
		t.Errorf("left pixel = %+v", left)
	}
	if right.R != 223 || right.G != 128 || right.B != 64 || right.A != 255 {
		t.Errorf("right pixel = %+v", right)
	}
	if _, err := g.RenderShader("this is not wgsl", 4, 2, 2, 1, 1, 0, -1, -1); err == nil {
		t.Error("invalid shader compiled")
	}
	if _, err := g.RenderShader("", 4, 2, 2, 1, 1, 0, -1, -1); err == nil {
		t.Error("empty shader compiled")
	}
}
