//go:build !nogpu && !js

package render

import (
	"testing"

	_ "github.com/ebitengine/purego"

	"github.com/gogpu/gputypes"
)

func TestHDRCapabilityDetection(t *testing.T) {
	caps := DetectHDRCapabilities([]gputypes.TextureFormat{
		gputypes.TextureFormatBGRA8Unorm,
		gputypes.TextureFormatRGBA16Float,
	}, "wayland")
	if caps.Supported {
		t.Fatal("surface HDR reported supported without color-space metadata")
	}
	if caps.CandidateFormat != "RGBA16Float" || caps.Backend != "wayland" || caps.Reason == "" {
		t.Errorf("caps = %+v", caps)
	}
	srgbCaps := DetectHDRCapabilities([]gputypes.TextureFormat{gputypes.TextureFormatBGRA8UnormSrgb}, "x11")
	if !srgbCaps.WideGamut {
		t.Errorf("sRGB surface not marked wide-gamut candidate: %+v", srgbCaps)
	}
	none := DetectHDRCapabilities([]gputypes.TextureFormat{gputypes.TextureFormatBGRA8Unorm}, "windows")
	if none.CandidateFormat != "" || none.Reason == "" {
		t.Errorf("no-candidate caps = %+v", none)
	}
}

func TestRenderShaderHDROrSDR(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	if g.HDRSupported() || g.HDRCapabilities().Reason == "" {
		t.Errorf("headless HDR caps = %+v", g.HDRCapabilities())
	}
	const src = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(4.0, 0.25, 0.0, 1.0);
	}`
	out, err := g.RenderShaderHDR(src, 8, 8, 8, 8, 1, 0, 0, 0, 0.6, "aces")
	if err != nil {
		t.Fatal(err)
	}
	px := out.RGBAAt(4, 4)
	if px.A != 255 || px.R < 200 || px.G < 80 || px.B != 0 {
		t.Errorf("HDR tonemapped pixel = %+v", px)
	}
	// Different curves/exposure must change the result.
	linear, err := g.RenderShaderHDR(src, 8, 8, 8, 8, 1, 0, 0, 0, 0.2, "linear")
	if err != nil {
		t.Fatal(err)
	}
	if linear.RGBAAt(4, 4).R == px.R {
		t.Error("exposure/curve did not change output")
	}
	if _, err := g.RenderShaderHDR(src, 8, 8, 8, 8, 1, 0, 0, 0, 0.6, "bogus"); err == nil {
		t.Error("unknown tone map accepted")
	}
	// SDR path stays exact 8-bit.
	const sdr = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(0.2, 0.4, 0.6, 1.0);
	}`
	plain, err := g.RenderShader(sdr, 4, 4, 4, 4, 1, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := plain.RGBAAt(1, 1)
	if p.R != 51 || p.G != 102 || p.B != 153 || p.A != 255 {
		t.Errorf("SDR shader pixel = %+v, want 51/102/153/255", p)
	}
}
