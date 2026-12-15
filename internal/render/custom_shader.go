//go:build !nogpu

package render

import (
	"context"
	"fmt"
	"image"
	"math"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
	"github.com/goi-gui/goi/internal/widecolor"
)

const customShaderHeader = `struct GoiUniforms {
	size: vec4f,    // box width and height in logical pixels, device scale, time in seconds
	pointer: vec4f, // pointer x and y in 0..1 across the box, z and w unused
};
@group(0) @binding(0) var<uniform> goi: GoiUniforms;

struct GoiOut {
	@builtin(position) pos: vec4f,
	@location(0) uv: vec2f,
};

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

// customShader is one compiled user fragment program and its uniform slot.
type customShader struct {
	module    *wgpu.ShaderModule
	layout    *wgpu.BindGroupLayout
	pl        *wgpu.PipelineLayout
	pipeline  *wgpu.RenderPipeline
	bindGroup *wgpu.BindGroup
	uniform   *wgpu.Buffer
}

func (s *customShader) release() {
	for _, r := range []interface{ Release() }{
		s.bindGroup, s.uniform, s.pipeline, s.pl, s.layout, s.module,
	} {
		if r != nil {
			r.Release()
		}
	}
}

func (g *GPU) shaderProgram(source string, hdr bool) (*customShader, error) {
	key := source
	targetFormat := gputypes.TextureFormatRGBA8Unorm
	if hdr {
		key = "\x00hdr\x00" + source
		targetFormat = gputypes.TextureFormatRGBA16Float
	}
	if g.customShaders != nil {
		if p := g.customShaders[key]; p != nil {
			return p, nil
		}
	}
	module, err := g.device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		Label: "custom-shader",
		WGSL:  customShaderHeader + source,
	})
	if err != nil {
		return nil, fmt.Errorf("custom shader: %w", err)
	}
	layout, err := g.device.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{
		Label: "custom-shader-layout",
		Entries: []gputypes.BindGroupLayoutEntry{{
			Binding:    0,
			Visibility: gputypes.ShaderStageFragment,
			Buffer:     &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform},
		}},
	})
	if err != nil {
		module.Release()
		return nil, fmt.Errorf("custom shader layout: %w", err)
	}
	pl, err := g.device.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{
		Label:            "custom-shader-pipeline-layout",
		BindGroupLayouts: []*wgpu.BindGroupLayout{layout},
	})
	if err != nil {
		layout.Release()
		module.Release()
		return nil, fmt.Errorf("custom shader pipeline layout: %w", err)
	}
	pipeline, err := g.device.CreateRenderPipeline(&wgpu.RenderPipelineDescriptor{
		Label:  "custom-shader",
		Layout: pl,
		Vertex: wgpu.VertexState{
			Module:     module,
			EntryPoint: "goi_vs",
		},
		Fragment: &wgpu.FragmentState{
			Module:     module,
			EntryPoint: "fs_main",
			Targets: []gputypes.ColorTargetState{{
				Format: targetFormat,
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
		Label: "custom-shader-uniform",
		Usage: gputypes.BufferUsageUniform | gputypes.BufferUsageCopyDst,
		Size:  32,
	})
	if err != nil {
		pipeline.Release()
		pl.Release()
		layout.Release()
		module.Release()
		return nil, fmt.Errorf("custom shader uniform: %w", err)
	}
	bindGroup, err := g.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Label:  "custom-shader-bind",
		Layout: layout,
		Entries: []wgpu.BindGroupEntry{{
			Binding: 0,
			Buffer:  uniform,
			Size:    32,
		}},
	})
	if err != nil {
		uniform.Release()
		pipeline.Release()
		pl.Release()
		layout.Release()
		module.Release()
		return nil, fmt.Errorf("custom shader bind group: %w", err)
	}
	s := &customShader{module: module, layout: layout, pl: pl, pipeline: pipeline, bindGroup: bindGroup, uniform: uniform}
	if g.customShaders == nil {
		g.customShaders = map[string]*customShader{}
	}
	g.customShaders[key] = s
	return s, nil
}

// RenderShader renders a custom WGSL fragment shader into a fresh RGBA image.
// source is appended after goi's vertex shader and uniforms; it must define
// @fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f. The
// uniform goi.size is (logical width, logical height, device scale, seconds)
// and goi.pointer is the pointer position across the box in 0..1.
func (g *GPU) RenderShader(source string, pixelW, pixelH int, logicalW, logicalH, scale float32, seconds float64, pointerX, pointerY float32) (*image.RGBA, error) {
	if g == nil || g.closed {
		return nil, fmt.Errorf("render: renderer is closed")
	}
	if source == "" {
		return nil, fmt.Errorf("render: custom shader source is empty")
	}
	if pixelW <= 0 || pixelH <= 0 {
		return nil, fmt.Errorf("render: custom shader size must be positive, got %dx%d", pixelW, pixelH)
	}
	if scale <= 0 {
		scale = 1
	}
	prog, err := g.shaderProgram(source, false)
	if err != nil {
		return nil, err
	}
	uniform := [8]float32{logicalW, logicalH, scale, float32(seconds), pointerX, pointerY, 0, 0}
	if err := g.queue.WriteBuffer(prog.uniform, 0, floatsToBytes(uniform[:])); err != nil {
		return nil, fmt.Errorf("custom shader uniform: %w", err)
	}
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "custom-shader-target",
		Size:          wgpu.Extent3D{Width: uint32(pixelW), Height: uint32(pixelH), DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA8Unorm,
		Usage:         gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc,
	})
	if err != nil {
		return nil, fmt.Errorf("custom shader target: %w", err)
	}
	defer tex.Release()
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		return nil, fmt.Errorf("custom shader target view: %w", err)
	}
	defer view.Release()

	enc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View:       view,
			LoadOp:     gputypes.LoadOpClear,
			StoreOp:    gputypes.StoreOpStore,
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

	const align = 256
	bytesPerRow := ((pixelW*4 + align - 1) / align) * align
	size := uint64(bytesPerRow * pixelH)
	readback, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "custom-shader-readback",
		Size:  size,
		Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead,
	})
	if err != nil {
		return nil, err
	}
	defer readback.Release()
	copyEnc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	copyEnc.CopyTextureToBuffer(tex, readback, []wgpu.BufferTextureCopy{{
		BufferLayout: wgpu.ImageDataLayout{Offset: 0, BytesPerRow: uint32(bytesPerRow), RowsPerImage: uint32(pixelH)},
		TextureBase:  wgpu.ImageCopyTexture{Texture: tex, Aspect: gputypes.TextureAspectAll},
		Size:         wgpu.Extent3D{Width: uint32(pixelW), Height: uint32(pixelH), DepthOrArrayLayers: 1},
	}})
	copyCmd, err := copyEnc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(copyCmd); err != nil {
		return nil, fmt.Errorf("custom shader copy: %w", err)
	}
	if err := readback.Map(context.Background(), wgpu.MapModeRead, 0, size); err != nil {
		return nil, fmt.Errorf("custom shader map: %w", err)
	}
	mapped, err := readback.MappedRange(0, size)
	if err != nil {
		return nil, err
	}
	src := mapped.Bytes()
	out := image.NewRGBA(image.Rect(0, 0, pixelW, pixelH))
	for y := 0; y < pixelH; y++ {
		copy(out.Pix[y*out.Stride:y*out.Stride+pixelW*4], src[y*bytesPerRow:y*bytesPerRow+pixelW*4])
	}
	mapped.Release()
	_ = readback.Unmap()
	return out, nil
}

// ShaderHDRResult is the output of an HDR custom shader render.
type ShaderHDRResult struct {
	Image *image.RGBA
}

// RenderShaderHDR renders the fragment shader into an RGBA16Float intermediate
// target, reads the linear values back and tone maps them to SDR sRGB RGBA8.
// Shaders rendered this way should return linear scene-referred colours and may
// emit values above 1; exposure <= 0 uses 0.6 and mode is "aces" (default),
// "reinhard", "filmic" or "linear".
func (g *GPU) RenderShaderHDR(source string, pixelW, pixelH int, logicalW, logicalH, scale float32, seconds float64, pointerX, pointerY float32, exposure float64, mode string) (*image.RGBA, error) {
	if g == nil || g.closed {
		return nil, fmt.Errorf("render: renderer is closed")
	}
	if source == "" {
		return nil, fmt.Errorf("render: custom shader source is empty")
	}
	if pixelW <= 0 || pixelH <= 0 {
		return nil, fmt.Errorf("render: custom shader size must be positive, got %dx%d", pixelW, pixelH)
	}
	switch mode {
	case "", "aces", "reinhard", "filmic", "linear":
		if mode == "" {
			mode = "aces"
		}
	default:
		return nil, fmt.Errorf("render: unknown tone map %q", mode)
	}
	if scale <= 0 {
		scale = 1
	}
	prog, err := g.shaderProgram(source, true)
	if err != nil {
		return nil, err
	}
	uniform := [8]float32{logicalW, logicalH, scale, float32(seconds), pointerX, pointerY, 0, 0}
	if err := g.queue.WriteBuffer(prog.uniform, 0, floatsToBytes(uniform[:])); err != nil {
		return nil, fmt.Errorf("custom shader uniform: %w", err)
	}
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "custom-shader-hdr-target",
		Size:          wgpu.Extent3D{Width: uint32(pixelW), Height: uint32(pixelH), DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA16Float,
		Usage:         gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc,
	})
	if err != nil {
		return nil, fmt.Errorf("custom shader hdr target: %w", err)
	}
	defer tex.Release()
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		return nil, fmt.Errorf("custom shader hdr target view: %w", err)
	}
	defer view.Release()
	enc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View:       view,
			LoadOp:     gputypes.LoadOpClear,
			StoreOp:    gputypes.StoreOpStore,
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
		return nil, fmt.Errorf("custom shader hdr submit: %w", err)
	}
	const align = 256
	rowBytes := pixelW * 8 // four 16-bit channels
	bytesPerRow := ((rowBytes + align - 1) / align) * align
	size := uint64(bytesPerRow * pixelH)
	readback, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "custom-shader-hdr-readback",
		Size:  size,
		Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead,
	})
	if err != nil {
		return nil, err
	}
	defer readback.Release()
	copyEnc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	copyEnc.CopyTextureToBuffer(tex, readback, []wgpu.BufferTextureCopy{{
		BufferLayout: wgpu.ImageDataLayout{Offset: 0, BytesPerRow: uint32(bytesPerRow), RowsPerImage: uint32(pixelH)},
		TextureBase:  wgpu.ImageCopyTexture{Texture: tex, Aspect: gputypes.TextureAspectAll},
		Size:         wgpu.Extent3D{Width: uint32(pixelW), Height: uint32(pixelH), DepthOrArrayLayers: 1},
	}})
	copyCmd, err := copyEnc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(copyCmd); err != nil {
		return nil, fmt.Errorf("custom shader hdr copy: %w", err)
	}
	if err := readback.Map(context.Background(), wgpu.MapModeRead, 0, size); err != nil {
		return nil, fmt.Errorf("custom shader hdr map: %w", err)
	}
	mapped, err := readback.MappedRange(0, size)
	if err != nil {
		return nil, err
	}
	src := mapped.Bytes()
	out := image.NewRGBA(image.Rect(0, 0, pixelW, pixelH))
	for y := 0; y < pixelH; y++ {
		row := src[y*bytesPerRow : y*bytesPerRow+pixelW*8]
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
	mapped.Release()
	_ = readback.Unmap()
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
		// Subnormal: normalize mantissa.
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
