//go:build !nogpu && !js

package render

import (
	"testing"

	_ "github.com/ebitengine/purego"
)

func TestShaderParamsUniformReachWGSL(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	const src = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let ok = (goiParams[0].x == 1.2345) && (goiParams[0].y == -2.5) &&
			(goiParams[0].z == 0.25) && (goiParams[0].w == 1024.0) &&
			(goiParams[1].x == 0.0) && (goiParams[63].w == 63.75);
		return select(vec4f(0.0, 0.0, 0.0, 1.0), vec4f(1.0, 1.0, 1.0, 1.0), ok);
	}`
	var opts ShaderRenderOptions
	opts.Params[0] = 1.2345
	opts.Params[1] = -2.5
	opts.Params[2] = 0.25
	opts.Params[3] = 1024
	opts.Params[255] = 63.75
	out, err := g.RenderShaderEx(src, 2, 2, 2, 2, 1, 0, 0, 0, opts)
	if err != nil {
		t.Fatal(err)
	}
	if px := out.RGBAAt(0, 0); px.R != 255 || px.G != 255 || px.B != 255 {
		t.Errorf("params did not reach WGSL exactly: %+v", px)
	}

	// Defaults and short parameter lists zero-fill the rest of the buffer.
	const defaults = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let ok = (goiParams[0].x == 0.0) && (goiParams[63].w == 0.0);
		return select(vec4f(0.0), vec4f(2.0, 2.0, 2.0, 1.0), ok);
	}`
	plain, err := g.RenderShader(defaults, 2, 2, 2, 2, 1, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if px := plain.RGBAAt(0, 0); px.R != 255 || px.A != 255 {
		t.Errorf("default params were not zero: %+v", px)
	}
	var short ShaderRenderOptions
	copy(short.Params[:], []float32{0.5, 1.5})
	shortSrc := `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let ok = (goiParams[0].x == 0.5) && (goiParams[0].y == 1.5) &&
			(goiParams[0].z == 0.0) && (goiParams[1].x == 0.0) && (goiParams[63].w == 0.0);
		return select(vec4f(0.0), vec4f(1.0, 1.0, 1.0, 1.0), ok);
	}`
	out2, err := g.RenderShaderEx(shortSrc, 2, 2, 2, 2, 1, 0, 0, 0, short)
	if err != nil {
		t.Fatal(err)
	}
	if px := out2.RGBAAt(0, 0); px.R != 255 {
		t.Errorf("short params were not zero-filled: %+v", px)
	}
}

func TestShaderParamsUpdateKeepsProgramAndBindGroup(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	const src = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(goiParams[0].x, 0.0, 0.0, 1.0);
	}`
	var opts ShaderRenderOptions
	opts.Params[0] = 0.25
	if _, err := g.RenderShaderEx(src, 2, 2, 2, 2, 1, 0, 0, 0, opts); err != nil {
		t.Fatal(err)
	}
	prog := g.customShaders[src]
	if prog == nil {
		t.Fatal("compiled shader not cached under source key")
	}
	module, pipeline, layout, bind := prog.module, prog.pipeline, prog.layout, prog.bindGroup
	opts.Params[0] = 0.75
	if _, err := g.RenderShaderEx(src, 2, 2, 2, 2, 1, 0, 0, 0, opts); err != nil {
		t.Fatal(err)
	}
	if prog.module != module || prog.pipeline != pipeline || prog.layout != layout || prog.bindGroup != bind {
		t.Error("param update recreated shader/bind resources")
	}
}

func TestShaderLinearChainKeepsHDRValues(t *testing.T) {
	g, err := NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	defer g.Release()
	p1 := g.NewShaderOutput()
	defer p1.Release()
	p2 := g.NewShaderOutput()
	defer p2.Release()
	const first = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(4.0, -2.0, 0.25, 1.0);
	}`
	if err := g.RenderShaderLinear(p1, first, 4, 4, 4, 4, 1, 0, 0, 0, ShaderRenderOptions{}); err != nil {
		t.Fatal(err)
	}
	const second = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return textureSample(goiTex0, goiSamp, uv);
	}`
	if err := g.RenderShaderLinear(p2, second, 4, 4, 4, 4, 1, 0, 0, 0, ShaderRenderOptions{
		Inputs: []ShaderInput{{Output: p1}},
	}); err != nil {
		t.Fatal(err)
	}
	const finish = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let t = textureSample(goiTex0, goiSamp, uv);
		return vec4f(t.r / 8.0, (t.g + 4.0) / 8.0, t.b, 1.0);
	}`
	out, err := g.RenderShaderEx(finish, 4, 4, 4, 4, 1, 0, 0, 0, ShaderRenderOptions{
		Inputs: []ShaderInput{{Output: p2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	px := out.RGBAAt(2, 2)
	if px.R != 128 || px.G != 64 || px.B != 64 || px.A != 255 {
		t.Errorf("linear chain pixel = %+v, want 128/64/64/255", px)
	}
}
