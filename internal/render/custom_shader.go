//go:build !nogpu

package render

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/widecolor"
)

const customShaderHeader = `struct GoiUniforms {
	size: vec4f,    // box width and height in logical pixels, device scale, time in seconds
	pointer: vec4f, // pointer x and y in 0..1 across the box, z and w unused
	frame: vec4f,   // frame counter, touch down (1/0), seconds again, resolution scale
	palette: array<vec4f, 4>, // primary, secondary, tertiary, surface (0..1 linear-ish)
};
@group(0) @binding(0) var<uniform> goi: GoiUniforms;
@group(0) @binding(1) var goiTex0: texture_2d<f32>;
@group(0) @binding(2) var goiTex1: texture_2d<f32>;
@group(0) @binding(3) var goiTex2: texture_2d<f32>;
@group(0) @binding(4) var goiTex3: texture_2d<f32>;
@group(0) @binding(5) var goiSamp: sampler;
@group(0) @binding(6) var<uniform> goiParams: array<vec4f, 64>;

struct GoiOut {
	@builtin(position) pos: vec4f,
	@location(0) uv: vec2f,
};
`

const defaultShaderVertex = `
@vertex
fn goi_vs(@builtin(vertex_index) vi: u32) -> GoiOut {
	var positions = array<vec2f, 6>(
		vec2f(-1.0, 1.0), vec2f(1.0, 1.0), vec2f(-1.0, -1.0),
		vec2f(-1.0, -1.0), vec2f(1.0, 1.0), vec2f(1.0, -1.0)
	);
	var uvs = array<vec2f, 6>(
		vec2f(0.0, 0.0), vec2f(1.0, 0.0), vec2f(0.0, 1.0),
		vec2f(0.0, 1.0), vec2f(1.0, 0.0), vec2f(1.0, 1.0)
	);
	var out: GoiOut;
	out.pos = vec4f(positions[vi], 0.0, 1.0);
	out.uv = uvs[vi];
	return out;
}
`

const shaderUniformSize = 112 // 7 vec4 records: size, pointer, frame, 4 palette entries
const shaderParamsSize = 256 * 4
const shaderParamFloats = 256

// ShaderOutput is a persistent GPU-resident target for one linear Shader. Its
// texture is used as the render target and is sampled directly by consumers.
type ShaderOutput struct {
	g        *GPU
	id       uint64
	tex      *wgpu.Texture
	view     *wgpu.TextureView
	w, h     int
	version  uint64
	released bool
}

func (o *ShaderOutput) releaseResources() {
	if o == nil || o.released {
		return
	}
	o.released = true
	if o.view != nil {
		o.view.Release()
	}
	if o.tex != nil {
		o.tex.Release()
	}
	o.view, o.tex = nil, nil
}

// Release frees the stored GPU texture. The output cannot be used after this.
func (o *ShaderOutput) Release() {
	if o == nil || o.g == nil {
		return
	}
	o.releaseResources()
	delete(o.g.shaderOutputs, o)
	o.g = nil
}

// NewShaderOutput creates an empty handle for a linear Shader's stored target.
func (g *GPU) NewShaderOutput() *ShaderOutput {
	if g == nil || g.closed {
		return nil
	}
	if g.shaderOutputs == nil {
		g.shaderOutputs = map[*ShaderOutput]struct{}{}
	}
	g.shaderOutputSeq++
	o := &ShaderOutput{g: g, id: g.shaderOutputSeq}
	g.shaderOutputs[o] = struct{}{}
	return o
}

// ShaderInput is one texture input: either uploaded image data or another
// Shader's stored GPU output view sampled directly.
type ShaderInput struct {
	Data   *img.Data
	Output *ShaderOutput
}

// shaderBindingKey identifies the bound view without relying on pointer reuse
// after a texture was released and recreated.
type shaderBindingKey struct {
	kind      uint8 // 0 white, 1 data, 2 output
	dataSeq   uint64
	outputID  uint64
	outputVer uint64
}

type shaderTarget struct {
	tex         *wgpu.Texture
	view        *wgpu.TextureView
	readback    *wgpu.Buffer
	bytesPerRow int
	size        uint64
	w, h        int
	hdr         bool
}

func (t *shaderTarget) release() {
	if t == nil {
		return
	}
	if t.readback != nil {
		t.readback.Release()
	}
	if t.view != nil {
		t.view.Release()
	}
	if t.tex != nil {
		t.tex.Release()
	}
	t.readback, t.view, t.tex = nil, nil, nil
}

// customShader is one compiled user program, its uniform slot and reusable
// target/readback resources.
type customShader struct {
	module    *wgpu.ShaderModule
	layout    *wgpu.BindGroupLayout
	pl        *wgpu.PipelineLayout
	pipeline  *wgpu.RenderPipeline
	bindGroup *wgpu.BindGroup
	uniform   *wgpu.Buffer
	params    *wgpu.Buffer
	target    *shaderTarget
	bgKeys    [4]shaderBindingKey
}

func (s *customShader) release() {
	if s == nil {
		return
	}
	if s.target != nil {
		s.target.release()
		s.target = nil
	}
	for _, r := range []interface{ Release() }{
		s.bindGroup, s.params, s.uniform, s.pipeline, s.pl, s.layout, s.module,
	} {
		if r != nil {
			r.Release()
		}
	}
	s.bindGroup, s.params, s.uniform, s.pipeline, s.pl, s.layout, s.module = nil, nil, nil, nil, nil, nil, nil
}

// ShaderRenderOptions carries extended Shader inputs: HDR tone mapping, extra
// uniforms, custom vertex shader and up to four texture inputs.
type ShaderRenderOptions struct {
	HDR      bool
	Exposure float64
	ToneMap  string
	Frame    uint64
	Touch    bool
	Palette  [4][4]float32 // primary, secondary, tertiary, surface
	Vertex   string
	Textures []*img.Data
	// Params is the 1 KB goiParams uniform, zero-filled when not set.
	Params [shaderParamFloats]float32
	// Inputs, when non-nil, takes precedence over Textures and can mix image
	// data with another Shader's stored output view.
	Inputs []ShaderInput
}

func (g *GPU) ensureShaderResources() error {
	if g.shaderSampler != nil && g.shaderWhiteView != nil {
		return nil
	}
	if g.shaderSampler == nil {
		samp, err := g.device.CreateSampler(&wgpu.SamplerDescriptor{
			Label:        "custom-shader-sampler",
			AddressModeU: gputypes.AddressModeClampToEdge,
			AddressModeV: gputypes.AddressModeClampToEdge,
			AddressModeW: gputypes.AddressModeClampToEdge,
			MagFilter:    gputypes.FilterModeLinear,
			MinFilter:    gputypes.FilterModeLinear,
		})
		if err != nil {
			return fmt.Errorf("custom shader sampler: %w", err)
		}
		g.shaderSampler = samp
	}
	if g.shaderWhiteView == nil {
		tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
			Label: "custom-shader-white", Size: wgpu.Extent3D{Width: 1, Height: 1, DepthOrArrayLayers: 1},
			MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D,
			Format: gputypes.TextureFormatRGBA8Unorm, Usage: gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
		})
		if err != nil {
			return fmt.Errorf("custom shader white texture: %w", err)
		}
		view, err := g.device.CreateTextureView(tex, nil)
		if err != nil {
			tex.Release()
			return fmt.Errorf("custom shader white view: %w", err)
		}
		if err := g.queue.WriteTexture(&wgpu.ImageCopyTexture{Texture: tex},
			[]byte{255, 255, 255, 255}, &wgpu.ImageDataLayout{BytesPerRow: 4, RowsPerImage: 1},
			&wgpu.Extent3D{Width: 1, Height: 1, DepthOrArrayLayers: 1}); err != nil {
			view.Release()
			tex.Release()
			return fmt.Errorf("custom shader white write: %w", err)
		}
		g.shaderWhiteTex, g.shaderWhiteView = tex, view
	}
	return nil
}

func (g *GPU) shaderTextureView(d *img.Data) (*wgpu.TextureView, uint64, error) {
	if g.shaderTextures == nil {
		g.shaderTextures = map[*img.Data]*modelTexture{}
	}
	if d == nil || d.W <= 0 || d.H <= 0 || len(d.Pix) < d.W*d.H*4 {
		if err := g.ensureShaderResources(); err != nil {
			return nil, 0, err
		}
		return g.shaderWhiteView, 0, nil
	}
	if t := g.shaderTextures[d]; t != nil && t.gen == d.Gen {
		return t.view, t.seq, nil
	} else if t != nil {
		if t.view != nil {
			t.view.Release()
		}
		if t.tex != nil {
			t.tex.Release()
		}
		delete(g.shaderTextures, d)
	}
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label: "custom-shader-texture", Size: wgpu.Extent3D{Width: uint32(d.W), Height: uint32(d.H), DepthOrArrayLayers: 1},
		MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D,
		Format: gputypes.TextureFormatRGBA8Unorm, Usage: gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("custom shader texture: %w", err)
	}
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		tex.Release()
		return nil, 0, fmt.Errorf("custom shader texture view: %w", err)
	}
	if err := g.queue.WriteTexture(
		&wgpu.ImageCopyTexture{Texture: tex}, d.Pix[:d.W*d.H*4],
		&wgpu.ImageDataLayout{BytesPerRow: uint32(d.W * 4), RowsPerImage: uint32(d.H)},
		&wgpu.Extent3D{Width: uint32(d.W), Height: uint32(d.H), DepthOrArrayLayers: 1},
	); err != nil {
		view.Release()
		tex.Release()
		return nil, 0, fmt.Errorf("custom shader texture write: %w", err)
	}
	g.shaderTextureSeq++
	t := &modelTexture{tex: tex, view: view, gen: d.Gen, seq: g.shaderTextureSeq}
	g.shaderTextures[d] = t
	return view, t.seq, nil
}

func (g *GPU) shaderProgram(source string, hdr bool, vertex string) (*customShader, error) {
	format := gputypes.TextureFormatRGBA8Unorm
	key := source
	if hdr {
		key = "\x00hdr\x00" + key
		format = gputypes.TextureFormatRGBA16Float
	}
	if vertex != "" {
		key = "\x00v\x00" + vertex + "\x00" + key
	}
	if g.customShaders != nil {
		if p := g.customShaders[key]; p != nil {
			return p, nil
		}
	}
	if err := g.ensureShaderResources(); err != nil {
		return nil, err
	}
	vertexSrc := defaultShaderVertex
	if vertex != "" {
		vertexSrc = vertex
	}
	module, err := g.device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		Label: "custom-shader",
		WGSL:  customShaderHeader + vertexSrc + "\n" + source,
	})
	if err != nil {
		return nil, fmt.Errorf("custom shader: %w", err)
	}
	entries := []gputypes.BindGroupLayoutEntry{
		{Binding: 0, Visibility: gputypes.ShaderStageFragment, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
	}
	for i := 1; i <= 4; i++ {
		entries = append(entries, gputypes.BindGroupLayoutEntry{
			Binding: uint32(i), Visibility: gputypes.ShaderStageFragment,
			Texture: &gputypes.TextureBindingLayout{
				SampleType: gputypes.TextureSampleTypeFloat, ViewDimension: gputypes.TextureViewDimension2D, Multisampled: false,
			},
		})
	}
	entries = append(entries, gputypes.BindGroupLayoutEntry{
		Binding: 5, Visibility: gputypes.ShaderStageFragment,
		Sampler: &gputypes.SamplerBindingLayout{Type: gputypes.SamplerBindingTypeFiltering},
	})
	entries = append(entries, gputypes.BindGroupLayoutEntry{
		Binding: 6, Visibility: gputypes.ShaderStageFragment,
		Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform},
	})
	layout, err := g.device.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{
		Label: "custom-shader-layout", Entries: entries,
	})
	if err != nil {
		module.Release()
		return nil, fmt.Errorf("custom shader layout: %w", err)
	}
	pl, err := g.device.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{
		Label: "custom-shader-pipeline-layout", BindGroupLayouts: []*wgpu.BindGroupLayout{layout},
	})
	if err != nil {
		layout.Release()
		module.Release()
		return nil, fmt.Errorf("custom shader pipeline layout: %w", err)
	}
	pipeline, err := g.device.CreateRenderPipeline(&wgpu.RenderPipelineDescriptor{
		Label: "custom-shader", Layout: pl,
		Vertex: wgpu.VertexState{Module: module, EntryPoint: "goi_vs"},
		Fragment: &wgpu.FragmentState{
			Module: module, EntryPoint: "fs_main",
			Targets: []gputypes.ColorTargetState{{
				Format: format,
				Blend: &gputypes.BlendState{
					Color: gputypes.BlendComponent{SrcFactor: gputypes.BlendFactorOne, DstFactor: gputypes.BlendFactorOneMinusSrcAlpha, Operation: gputypes.BlendOperationAdd},
					Alpha: gputypes.BlendComponent{SrcFactor: gputypes.BlendFactorOne, DstFactor: gputypes.BlendFactorOneMinusSrcAlpha, Operation: gputypes.BlendOperationAdd},
				},
				WriteMask: gputypes.ColorWriteMaskAll,
			}},
		},
		Primitive:   gputypes.PrimitiveState{Topology: gputypes.PrimitiveTopologyTriangleList, FrontFace: gputypes.FrontFaceCCW, CullMode: gputypes.CullModeNone},
		Multisample: gputypes.MultisampleState{Count: 1, Mask: 0xFFFFFFFF},
	})
	if err != nil {
		pl.Release()
		layout.Release()
		module.Release()
		return nil, fmt.Errorf("custom shader pipeline: %w", err)
	}
	uniform, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "custom-shader-uniform", Usage: gputypes.BufferUsageUniform | gputypes.BufferUsageCopyDst,
		Size: shaderUniformSize,
	})
	if err != nil {
		pipeline.Release()
		pl.Release()
		layout.Release()
		module.Release()
		return nil, fmt.Errorf("custom shader uniform: %w", err)
	}
	params, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "custom-shader-params", Usage: gputypes.BufferUsageUniform | gputypes.BufferUsageCopyDst,
		Size: shaderParamsSize,
	})
	if err != nil {
		uniform.Release()
		pipeline.Release()
		pl.Release()
		layout.Release()
		module.Release()
		return nil, fmt.Errorf("custom shader params: %w", err)
	}
	s := &customShader{module: module, layout: layout, pl: pl, pipeline: pipeline, uniform: uniform, params: params}
	if g.customShaders == nil {
		g.customShaders = map[string]*customShader{}
	}
	g.customShaders[key] = s
	return s, nil
}

// resolveShaderInput returns the view to bind and a key that changes when the
// underlying image generation or stored output target is replaced.
func (g *GPU) resolveShaderInput(in ShaderInput) (*wgpu.TextureView, shaderBindingKey, error) {
	if in.Output != nil {
		o := in.Output
		if o.g == g && !o.released && o.view != nil {
			return o.view, shaderBindingKey{kind: 2, outputID: o.id, outputVer: o.version}, nil
		}
		return g.shaderWhiteView, shaderBindingKey{}, nil
	}
	if in.Data != nil {
		v, seq, err := g.shaderTextureView(in.Data)
		if err != nil {
			return nil, shaderBindingKey{}, err
		}
		if seq == 0 {
			return v, shaderBindingKey{}, nil
		}
		return v, shaderBindingKey{kind: 1, dataSeq: seq}, nil
	}
	return g.shaderWhiteView, shaderBindingKey{}, nil
}

func (g *GPU) ensureShaderBinding(s *customShader, inputs []ShaderInput) error {
	if err := g.ensureShaderResources(); err != nil {
		return err
	}
	var views [4]*wgpu.TextureView
	var keys [4]shaderBindingKey
	for i := 0; i < 4; i++ {
		var in ShaderInput
		if i < len(inputs) {
			in = inputs[i]
		}
		v, k, err := g.resolveShaderInput(in)
		if err != nil {
			return err
		}
		views[i], keys[i] = v, k
	}
	same := s.bindGroup != nil
	for i := 0; i < 4; i++ {
		if s.bgKeys[i] != keys[i] {
			same = false
		}
	}
	if same {
		return nil
	}
	entries := []wgpu.BindGroupEntry{
		{Binding: 0, Buffer: s.uniform, Size: shaderUniformSize},
	}
	for i := 0; i < 4; i++ {
		entries = append(entries, wgpu.BindGroupEntry{Binding: uint32(i + 1), TextureView: views[i]})
	}
	entries = append(entries,
		wgpu.BindGroupEntry{Binding: 5, Sampler: g.shaderSampler},
		wgpu.BindGroupEntry{Binding: 6, Buffer: s.params, Size: shaderParamsSize},
	)
	bg, err := g.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Label: "custom-shader-bind", Layout: s.layout, Entries: entries,
	})
	if err != nil {
		return fmt.Errorf("custom shader bind group: %w", err)
	}
	if s.bindGroup != nil {
		s.bindGroup.Release()
	}
	s.bindGroup = bg
	s.bgKeys = keys
	return nil
}

// RetainShaderTextures releases uploaded texture inputs no longer present in
// keep, so removed upper shaders and replaced images do not leak GPU textures.
func (g *GPU) RetainShaderTextures(keep map[*img.Data]bool) {
	for d, t := range g.shaderTextures {
		if keep[d] {
			continue
		}
		if t.view != nil {
			t.view.Release()
		}
		if t.tex != nil {
			t.tex.Release()
		}
		delete(g.shaderTextures, d)
	}
}

// ensureShaderOutput sizes the persistent linear target, recreating it only
// when its dimensions change. The target stays RGBA16Float without a readback
// staging buffer.
func (g *GPU) ensureShaderOutput(out *ShaderOutput, w, h int) error {
	if out == nil || out.g != g || out.released {
		return errors.New("render: shader output is not usable")
	}
	if out.tex != nil && out.w == w && out.h == h {
		return nil
	}
	if out.view != nil {
		out.view.Release()
		out.view = nil
	}
	if out.tex != nil {
		out.tex.Release()
		out.tex = nil
	}
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label: "custom-shader-linear-target", Size: wgpu.Extent3D{Width: uint32(w), Height: uint32(h), DepthOrArrayLayers: 1},
		MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D,
		Format: gputypes.TextureFormatRGBA16Float,
		Usage:  gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageTextureBinding,
	})
	if err != nil {
		return fmt.Errorf("custom shader linear target: %w", err)
	}
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		tex.Release()
		return fmt.Errorf("custom shader linear target view: %w", err)
	}
	out.tex, out.view, out.w, out.h = tex, view, w, h
	out.version++
	return nil
}

func (g *GPU) ensureShaderTarget(s *customShader, w, h int, hdr bool) (*shaderTarget, error) {
	if t := s.target; t != nil && t.w == w && t.h == h && t.hdr == hdr {
		return t, nil
	}
	if s.target != nil {
		s.target.release()
		s.target = nil
	}
	format := gputypes.TextureFormatRGBA8Unorm
	bpp := 4
	if hdr {
		format = gputypes.TextureFormatRGBA16Float
		bpp = 8
	}
	t := &shaderTarget{w: w, h: h, hdr: hdr}
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label: "custom-shader-target", Size: wgpu.Extent3D{Width: uint32(w), Height: uint32(h), DepthOrArrayLayers: 1},
		MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D, Format: format,
		Usage: gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc,
	})
	if err != nil {
		return nil, fmt.Errorf("custom shader target: %w", err)
	}
	t.tex = tex
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		t.release()
		return nil, fmt.Errorf("custom shader target view: %w", err)
	}
	t.view = view
	const align = 256
	t.bytesPerRow = ((w*bpp + align - 1) / align) * align
	t.size = uint64(t.bytesPerRow * h)
	rb, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "custom-shader-readback", Size: t.size,
		Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead,
	})
	if err != nil {
		t.release()
		return nil, err
	}
	t.readback = rb
	s.target = t
	return t, nil
}

// RenderShader renders a custom WGSL fragment shader into a fresh RGBA image.
// It is the SDR-compatible entry point; see RenderShaderEx for HDR, custom
// vertex shaders, textures and extra uniforms.
func (g *GPU) RenderShader(source string, pixelW, pixelH int, logicalW, logicalH, scale float32, seconds float64, pointerX, pointerY float32) (*image.RGBA, error) {
	return g.RenderShaderEx(source, pixelW, pixelH, logicalW, logicalH, scale, seconds, pointerX, pointerY, ShaderRenderOptions{})
}

// RenderShaderHDR renders into an RGBA16Float target and tone maps to SDR
// RGBA8. exposure <= 0 uses 0.6; mode is aces (default), reinhard, filmic or
// linear.
func (g *GPU) RenderShaderHDR(source string, pixelW, pixelH int, logicalW, logicalH, scale float32, seconds float64, pointerX, pointerY float32, exposure float64, mode string) (*image.RGBA, error) {
	return g.RenderShaderEx(source, pixelW, pixelH, logicalW, logicalH, scale, seconds, pointerX, pointerY, ShaderRenderOptions{
		HDR: true, Exposure: exposure, ToneMap: mode,
	})
}

// RenderShaderEx renders source with optional HDR target, custom vertex
// shader, 4 texture inputs, palette/frame/touch uniforms. Offscreen target and
// readback buffers are cached per program/size and reused across frames.
func (g *GPU) RenderShaderEx(source string, pixelW, pixelH int, logicalW, logicalH, scale float32, seconds float64, pointerX, pointerY float32, opts ShaderRenderOptions) (*image.RGBA, error) {
	return g.renderShader(source, pixelW, pixelH, logicalW, logicalH, scale, seconds, pointerX, pointerY, opts, nil)
}

// RenderShaderLinear renders source into a persistent RGBA16Float target with
// no tone mapping, readback or SDR bitmap. The target can be sampled directly
// by another Shader through ShaderInput.Output.
func (g *GPU) RenderShaderLinear(out *ShaderOutput, source string, pixelW, pixelH int, logicalW, logicalH, scale float32, seconds float64, pointerX, pointerY float32, opts ShaderRenderOptions) error {
	_, err := g.renderShader(source, pixelW, pixelH, logicalW, logicalH, scale, seconds, pointerX, pointerY, opts, out)
	return err
}

func (g *GPU) renderShader(source string, pixelW, pixelH int, logicalW, logicalH, scale float32, seconds float64, pointerX, pointerY float32, opts ShaderRenderOptions, linearOut *ShaderOutput) (*image.RGBA, error) {
	if g == nil || g.closed {
		return nil, errors.New("render: renderer is closed")
	}
	if source == "" {
		return nil, errors.New("render: custom shader source is empty")
	}
	if pixelW <= 0 || pixelH <= 0 {
		return nil, fmt.Errorf("render: custom shader size must be positive, got %dx%d", pixelW, pixelH)
	}
	linear := linearOut != nil
	mode := opts.ToneMap
	if !linear && opts.HDR {
		switch mode {
		case "", "aces", "reinhard", "filmic", "linear":
			if mode == "" {
				mode = "aces"
			}
		default:
			return nil, fmt.Errorf("render: unknown tone map %q", mode)
		}
	}
	if scale <= 0 {
		scale = 1
	}
	hdrTarget := opts.HDR || linear
	prog, err := g.shaderProgram(source, hdrTarget, opts.Vertex)
	if err != nil {
		return nil, err
	}
	uniform := make([]float32, shaderUniformSize/4)
	uniform[0], uniform[1], uniform[2], uniform[3] = logicalW, logicalH, scale, float32(seconds)
	uniform[4], uniform[5] = pointerX, pointerY
	uniform[8] = float32(opts.Frame)
	if opts.Touch {
		uniform[9] = 1
	}
	uniform[10] = float32(seconds)
	uniform[11] = scale
	for i := 0; i < 4; i++ {
		base := 12 + i*4
		uniform[base], uniform[base+1], uniform[base+2], uniform[base+3] =
			opts.Palette[i][0], opts.Palette[i][1], opts.Palette[i][2], opts.Palette[i][3]
	}
	if err := g.queue.WriteBuffer(prog.uniform, 0, floatsToBytes(uniform)); err != nil {
		return nil, fmt.Errorf("custom shader uniform: %w", err)
	}
	params := opts.Params
	if err := g.queue.WriteBuffer(prog.params, 0, floatsToBytes(params[:])); err != nil {
		return nil, fmt.Errorf("custom shader params: %w", err)
	}
	inputs := opts.Inputs
	if inputs == nil && len(opts.Textures) > 0 {
		inputs = make([]ShaderInput, len(opts.Textures))
		for i, d := range opts.Textures {
			inputs[i] = ShaderInput{Data: d}
		}
	}
	if err := g.ensureShaderBinding(prog, inputs); err != nil {
		return nil, err
	}
	var target *shaderTarget
	var targetView *wgpu.TextureView
	if linear {
		if err := g.ensureShaderOutput(linearOut, pixelW, pixelH); err != nil {
			return nil, err
		}
		targetView = linearOut.view
	} else {
		target, err = g.ensureShaderTarget(prog, pixelW, pixelH, opts.HDR)
		if err != nil {
			return nil, err
		}
		targetView = target.view
	}
	enc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View: targetView, LoadOp: gputypes.LoadOpClear, StoreOp: gputypes.StoreOpStore,
			ClearValue: gputypes.Color{R: 0, G: 0, B: 0, A: 0},
		}},
	})
	if err != nil {
		return nil, err
	}
	pass.SetPipeline(prog.pipeline)
	pass.SetBindGroup(0, prog.bindGroup, nil)
	pass.Draw(gputypes.DrawArgs{VertexCount: 6, InstanceCount: 1})
	if err := pass.End(); err != nil {
		return nil, err
	}
	cmdBuf, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(cmdBuf); err != nil {
		return nil, fmt.Errorf("custom shader submit: %w", err)
	}
	if linear {
		return nil, nil
	}
	copyEnc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	copyEnc.CopyTextureToBuffer(target.tex, target.readback, []wgpu.BufferTextureCopy{{
		BufferLayout: wgpu.ImageDataLayout{Offset: 0, BytesPerRow: uint32(target.bytesPerRow), RowsPerImage: uint32(pixelH)},
		TextureBase:  wgpu.ImageCopyTexture{Texture: target.tex, Aspect: gputypes.TextureAspectAll},
		Size:         wgpu.Extent3D{Width: uint32(pixelW), Height: uint32(pixelH), DepthOrArrayLayers: 1},
	}})
	copyCmd, err := copyEnc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(copyCmd); err != nil {
		return nil, fmt.Errorf("custom shader copy: %w", err)
	}
	if err := target.readback.Map(context.Background(), wgpu.MapModeRead, 0, target.size); err != nil {
		return nil, fmt.Errorf("custom shader map: %w", err)
	}
	mapped, err := target.readback.MappedRange(0, target.size)
	if err != nil {
		return nil, err
	}
	src := mapped.Bytes()
	out := image.NewRGBA(image.Rect(0, 0, pixelW, pixelH))
	if !opts.HDR {
		for y := 0; y < pixelH; y++ {
			copy(out.Pix[y*out.Stride:y*out.Stride+pixelW*4], src[y*target.bytesPerRow:y*target.bytesPerRow+pixelW*4])
		}
	} else {
		exposure := opts.Exposure
		if exposure <= 0 {
			exposure = 0.6
		}
		for y := 0; y < pixelH; y++ {
			row := src[y*target.bytesPerRow : y*target.bytesPerRow+pixelW*8]
			for x := 0; x < pixelW; x++ {
				r := float64(halfToFloat(uint16(row[x*8]) | uint16(row[x*8+1])<<8))
				gg := float64(halfToFloat(uint16(row[x*8+2]) | uint16(row[x*8+3])<<8))
				b := float64(halfToFloat(uint16(row[x*8+4]) | uint16(row[x*8+5])<<8))
				a := float64(halfToFloat(uint16(row[x*8+6]) | uint16(row[x*8+7])<<8))
				at := y*out.Stride + x*4
				out.Pix[at] = widecolor.LinearToSRGB8(widecolor.ToneMapValue(r, exposure, mode))
				out.Pix[at+1] = widecolor.LinearToSRGB8(widecolor.ToneMapValue(gg, exposure, mode))
				out.Pix[at+2] = widecolor.LinearToSRGB8(widecolor.ToneMapValue(b, exposure, mode))
				av := a
				if math.IsNaN(av) || av < 0 {
					av = 0
				} else if av > 1 {
					av = 1
				}
				out.Pix[at+3] = uint8(math.Round(av * 255))
			}
		}
	}
	mapped.Release()
	_ = target.readback.Unmap()
	return out, nil
}

// halfToFloat decodes an IEEE 754 binary16 value (finite, subnormal, Inf/NaN).
func halfToFloat(h uint16) float32 {
	sign := uint32(h>>15) << 31
	exp := int((h >> 10) & 0x1F)
	mant := uint32(h & 0x3FF)
	switch exp {
	case 0:
		if mant == 0 {
			return math.Float32frombits(sign)
		}
		e := -14
		for mant&0x400 == 0 {
			mant <<= 1
			e--
		}
		mant &= 0x3FF
		return math.Float32frombits(sign | uint32(e+127)<<23 | mant<<13)
	case 31:
		if mant == 0 {
			return math.Float32frombits(sign | 0x7F800000)
		}
		return math.Float32frombits(sign | 0x7FC00000 | mant<<13)
	default:
		return math.Float32frombits(sign | uint32(exp-15+127)<<23 | mant<<13)
	}
}
