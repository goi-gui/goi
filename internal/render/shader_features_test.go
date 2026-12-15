//go:build !nogpu && !js

package render

import (
	"image"
	"image/color"
	"testing"

	_ "github.com/ebitengine/purego"

	"github.com/goi-gui/goi/internal/img"
)

func TestRunCompute(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	src := `
@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) id: vec3u) {
	let i = id.x;
	if (i < arrayLength(&goiOutput)) {
		let v = select(0.0, goiInput[i], i < arrayLength(&goiInput));
		goiOutput[i] = v * 2.0 + 1.0;
	}
}`
	out, err := g.RunCompute(src, []float32{1, 2, 3, 4}, 4, 0, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []float32{3, 5, 7, 9} {
		if out[i] != want {
			t.Errorf("out[%d] = %v, want %v (all %v)", i, out[i], want, out)
		}
	}
	if _, err := g.RunCompute("", nil, 1, 0, 1, 1); err == nil {
		t.Error("empty compute shader accepted")
	}
}

func TestShaderEXTexturesVertexUniformsAndReuse(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	tex := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			tex.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	// Installing a texture and uniform-driven shader.
	const src = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let t = textureSample(goiTex0, goiSamp, uv);
		return vec4f(t.r * (0.5 + goi.frame.x * 0.1), goi.frame.y, goi.palette[0].x, 1.0);
	}`
	opts := ShaderRenderOptions{
		Frame: 2, Touch: true,
		Palette:  [4][4]float32{{0.8, 0, 0, 1}},
		Textures: []*img.Data{nil},
	}
	opts.Textures[0] = img.FromImage(tex)
	out, err := g.RenderShaderEx(src, 8, 8, 8, 8, 1, 0, 0, 0, opts)
	if err != nil {
		t.Fatal(err)
	}
	p := out.RGBAAt(2, 2)
	if p.R < 170 || p.G != 255 || p.B < 195 {
		t.Errorf("textured shader pixel = %+v, want red*0.7, P=255, B=0.8*255", p)
	}
	// Target and readback buffers are reused for the same program/size.
	var key string
	for k := range g.customShaders {
		if len(k) > 0 && k[len(k)-1] == '}' {
			key = k
		}
	}
	prog := g.customShaders[key]
	if prog == nil {
		t.Fatal("compiled shader not cached")
	}
	first := prog.target
	if _, err := g.RenderShaderEx(src, 8, 8, 8, 8, 1, 0, 0, 0, opts); err != nil {
		t.Fatal(err)
	}
	if prog.target != first {
		t.Error("target was not reused for the same size")
	}
	if _, err := g.RenderShaderEx(src, 4, 4, 4, 4, 1, 0, 0, 0, opts); err != nil {
		t.Fatal(err)
	}
	if prog.target == first || prog.target.w != 4 {
		t.Error("target was not recreated for a new size")
	}
	// A custom vertex shader runs instead of the default; here it swaps uv so
	// sampling a left-half black/right-half white texture flips.
	flip := image.NewRGBA(image.Rect(0, 0, 2, 1))
	flip.SetRGBA(0, 0, color.RGBA{A: 255})
	flip.SetRGBA(1, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	opts.Textures = []*img.Data{img.FromImage(flip)}
	opts.Palette = [4][4]float32{}
	opts.Frame = 0
	vertex := `
@vertex
fn goi_vs(@builtin(vertex_index) vi: u32) -> GoiOut {
	var positions = array<vec2f, 6>(
		vec2f(-1.0, 1.0), vec2f(1.0, 1.0), vec2f(-1.0, -1.0),
		vec2f(-1.0, -1.0), vec2f(1.0, 1.0), vec2f(1.0, -1.0));
	var uvs = array<vec2f, 6>(
		vec2f(1.0, 0.0), vec2f(0.0, 0.0), vec2f(1.0, 1.0),
		vec2f(1.0, 1.0), vec2f(0.0, 0.0), vec2f(0.0, 1.0));
	var out: GoiOut;
	out.pos = vec4f(positions[vi], 0.0, 1.0);
	out.uv = uvs[vi];
	return out;
}`
	opts.Vertex = vertex
	opts.Touch = false
	const show = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return textureSample(goiTex0, goiSamp, uv);
	}`
	out2, err := g.RenderShaderEx(show, 8, 8, 8, 8, 1, 0, 0, 0, opts)
	if err != nil {
		t.Fatal(err)
	}
	left := out2.RGBAAt(1, 4)
	if left.R < 200 {
		t.Errorf("custom vertex did not flip uv: left pixel = %+v", left)
	}
}

func BenchmarkRenderShader(b *testing.B) {
	g, err := NewHeadless()
	if err != nil {
		b.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	const src = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(uv.x, uv.y, 0.5, 1.0);
	}`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := g.RenderShader(src, 256, 256, 256, 256, 1, float64(i)/60, 0.5, 0.5); err != nil {
			b.Fatal(err)
		}
	}
}
