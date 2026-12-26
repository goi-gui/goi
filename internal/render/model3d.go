//go:build !nogpu

package render

import (
	"context"
	"errors"
	"fmt"
	"image"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/scene3d"
)

const modelShaderWGSL = `
struct Frame {
	viewProj: mat4x4f,
	camera: vec4f,
	lightDir: vec4f,
	lightColor: vec4f,
	ambient: vec4f,
};
@group(0) @binding(0) var<uniform> frame: Frame;

struct Draw {
	model: mat4x4f,
	normalMat: mat4x4f,
	baseColor: vec4f,
	flags: vec4f, // x hasTexture, y reserved, z unlit, w unused
};
@group(0) @binding(1) var<uniform> draw: Draw;
@group(0) @binding(2) var tex: texture_2d<f32>;
@group(0) @binding(3) var samp: sampler;

struct VIn {
	@location(0) pos: vec3f,
	@location(1) normal: vec3f,
	@location(2) uv: vec2f,
	@location(3) color: vec4f,
};

struct VOut {
	@builtin(position) pos: vec4f,
	@location(0) worldPos: vec3f,
	@location(1) normal: vec3f,
	@location(2) uv: vec2f,
	@location(3) color: vec4f,
};

@vertex
fn vs_main(in: VIn) -> VOut {
	var out: VOut;
	let wp = draw.model * vec4f(in.pos, 1.0);
	out.pos = frame.viewProj * wp;
	out.worldPos = wp.xyz;
	out.normal = normalize((draw.normalMat * vec4f(in.normal, 0.0)).xyz);
	out.uv = in.uv;
	out.color = in.color * draw.baseColor;
	return out;
}

@fragment
fn fs_main(in: VOut) -> @location(0) vec4f {
	var color = in.color;
	if (draw.flags.x > 0.5) {
		let t = textureSample(tex, samp, in.uv);
		color = vec4f(color.rgb * t.rgb, color.a * t.a);
	}
	if (draw.flags.z > 0.5) {
		return color;
	}
	let n = normalize(in.normal);
	let l = normalize(-frame.lightDir.xyz);
	let ndl = max(dot(n, l), 0.0);
	let viewDir = normalize(frame.camera.xyz - in.worldPos);
	let h = normalize(l + viewDir);
	let spec = pow(max(dot(n, h), 0.0), 32.0) * 0.30 * ndl;
	let lit = color.rgb * (frame.ambient.rgb + frame.lightColor.rgb * ndl) + vec3f(spec) * frame.lightColor.rgb;
	return vec4f(lit, color.a);
}
`

type modelMeshGPU struct {
	vertexBuffer *wgpu.Buffer
	indexBuffer  *wgpu.Buffer
	indexCount   uint32
	wireBuffer   *wgpu.Buffer
	wireCount    uint32
}

type modelTexture struct {
	tex  *wgpu.Texture
	view *wgpu.TextureView
	gen  int
	seq  uint64
}

type modelRenderer struct {
	g          *GPU
	shader     *wgpu.ShaderModule
	bindLayout *wgpu.BindGroupLayout
	layout     *wgpu.PipelineLayout
	back       *wgpu.RenderPipeline
	noCull     *wgpu.RenderPipeline
	wireBack   *wgpu.RenderPipeline
	wireNoCull *wgpu.RenderPipeline
	sampler    *wgpu.Sampler
	whiteTex   *wgpu.Texture
	whiteView  *wgpu.TextureView
	meshes     map[*scene3d.Mesh]*modelMeshGPU
	textures   map[*img.Data]*modelTexture
}

// Model3DRenderOptions configures a Model3D offscreen render.
type Model3DRenderOptions struct {
	Wireframe      bool
	LightDirection scene3d.Vec3 // direction the light travels
	LightColor     scene3d.Vec3
	Ambient        scene3d.Vec3
	// NoFrustumCull disables CPU culling (useful for debugging).
	NoFrustumCull bool
}

func (g *GPU) ensureModelRenderer() (*modelRenderer, error) {
	if g.model3d != nil {
		return g.model3d, nil
	}
	m := &modelRenderer{g: g, meshes: map[*scene3d.Mesh]*modelMeshGPU{}, textures: map[*img.Data]*modelTexture{}}
	shader, err := g.device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "model3d", WGSL: modelShaderWGSL})
	if err != nil {
		return nil, fmt.Errorf("model3d shader: %w", err)
	}
	m.shader = shader
	bindEntries := []gputypes.BindGroupLayoutEntry{
		{Binding: 0, Visibility: gputypes.ShaderStageVertex | gputypes.ShaderStageFragment, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
		{Binding: 1, Visibility: gputypes.ShaderStageVertex | gputypes.ShaderStageFragment, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
		{Binding: 2, Visibility: gputypes.ShaderStageFragment, Texture: &gputypes.TextureBindingLayout{
			SampleType: gputypes.TextureSampleTypeFloat, ViewDimension: gputypes.TextureViewDimension2D, Multisampled: false,
		}},
		{Binding: 3, Visibility: gputypes.ShaderStageFragment, Sampler: &gputypes.SamplerBindingLayout{Type: gputypes.SamplerBindingTypeFiltering}},
	}
	bl, err := g.device.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{Label: "model3d-layout", Entries: bindEntries})
	if err != nil {
		m.release()
		return nil, fmt.Errorf("model3d bind layout: %w", err)
	}
	m.bindLayout = bl
	pl, err := g.device.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{Label: "model3d-pipeline-layout", BindGroupLayouts: []*wgpu.BindGroupLayout{bl}})
	if err != nil {
		m.release()
		return nil, fmt.Errorf("model3d pipeline layout: %w", err)
	}
	m.layout = pl
	verts := []gputypes.VertexAttribute{
		{Format: gputypes.VertexFormatFloat32x3, Offset: 0, ShaderLocation: 0},
		{Format: gputypes.VertexFormatFloat32x3, Offset: 12, ShaderLocation: 1},
		{Format: gputypes.VertexFormatFloat32x2, Offset: 24, ShaderLocation: 2},
		{Format: gputypes.VertexFormatFloat32x4, Offset: 32, ShaderLocation: 3},
	}
	stride := uint64(48)
	blend := &gputypes.BlendState{
		Color: gputypes.BlendComponent{SrcFactor: gputypes.BlendFactorSrcAlpha, DstFactor: gputypes.BlendFactorOneMinusSrcAlpha, Operation: gputypes.BlendOperationAdd},
		Alpha: gputypes.BlendComponent{SrcFactor: gputypes.BlendFactorOne, DstFactor: gputypes.BlendFactorOneMinusSrcAlpha, Operation: gputypes.BlendOperationAdd},
	}
	build := func(label string, topology gputypes.PrimitiveTopology, cull gputypes.CullMode) (*wgpu.RenderPipeline, error) {
		return g.device.CreateRenderPipeline(&wgpu.RenderPipelineDescriptor{
			Label:  label,
			Layout: pl,
			Vertex: wgpu.VertexState{Module: shader, EntryPoint: "vs_main", Buffers: []gputypes.VertexBufferLayout{{
				ArrayStride: stride, StepMode: gputypes.VertexStepModeVertex, Attributes: verts,
			}}},
			Fragment: &wgpu.FragmentState{Module: shader, EntryPoint: "fs_main", Targets: []gputypes.ColorTargetState{{
				Format: gputypes.TextureFormatRGBA8Unorm, Blend: blend, WriteMask: gputypes.ColorWriteMaskAll,
			}}},
			Primitive:   gputypes.PrimitiveState{Topology: topology, FrontFace: gputypes.FrontFaceCCW, CullMode: cull},
			Multisample: gputypes.MultisampleState{Count: 1, Mask: 0xFFFFFFFF},
			DepthStencil: &wgpu.DepthStencilState{
				Format: gputypes.TextureFormatDepth24Plus, DepthWriteEnabled: true, DepthCompare: gputypes.CompareFunctionLess,
				StencilReadMask: 0xFFFFFFFF, StencilWriteMask: 0xFFFFFFFF,
			},
		})
	}
	if m.back, err = build("model3d-back", gputypes.PrimitiveTopologyTriangleList, gputypes.CullModeBack); err != nil {
		m.release()
		return nil, fmt.Errorf("model3d pipeline: %w", err)
	}
	if m.noCull, err = build("model3d-nocull", gputypes.PrimitiveTopologyTriangleList, gputypes.CullModeNone); err != nil {
		m.release()
		return nil, fmt.Errorf("model3d no-cull pipeline: %w", err)
	}
	if m.wireBack, err = build("model3d-wire", gputypes.PrimitiveTopologyLineList, gputypes.CullModeNone); err != nil {
		m.release()
		return nil, fmt.Errorf("model3d wire pipeline: %w", err)
	}
	if m.wireNoCull, err = build("model3d-wire-nocull", gputypes.PrimitiveTopologyLineList, gputypes.CullModeNone); err != nil {
		m.release()
		return nil, fmt.Errorf("model3d wire no-cull pipeline: %w", err)
	}
	sampler, err := g.device.CreateSampler(&wgpu.SamplerDescriptor{
		Label:        "model3d-sampler",
		AddressModeU: gputypes.AddressModeRepeat, AddressModeV: gputypes.AddressModeRepeat, AddressModeW: gputypes.AddressModeRepeat,
		MagFilter: gputypes.FilterModeLinear, MinFilter: gputypes.FilterModeLinear,
	})
	if err != nil {
		m.release()
		return nil, fmt.Errorf("model3d sampler: %w", err)
	}
	m.sampler = sampler
	if err := m.initWhite(); err != nil {
		m.release()
		return nil, err
	}
	g.model3d = m
	return m, nil
}

func (m *modelRenderer) initWhite() error {
	tex, err := m.g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label: "model3d-white", Size: wgpu.Extent3D{Width: 1, Height: 1, DepthOrArrayLayers: 1},
		MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D,
		Format: gputypes.TextureFormatRGBA8Unorm, Usage: gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return fmt.Errorf("model3d white texture: %w", err)
	}
	view, err := m.g.device.CreateTextureView(tex, nil)
	if err != nil {
		tex.Release()
		return fmt.Errorf("model3d white view: %w", err)
	}
	if err := m.g.queue.WriteTexture(
		&wgpu.ImageCopyTexture{Texture: tex},
		[]byte{255, 255, 255, 255},
		&wgpu.ImageDataLayout{BytesPerRow: 4, RowsPerImage: 1},
		&wgpu.Extent3D{Width: 1, Height: 1, DepthOrArrayLayers: 1},
	); err != nil {
		view.Release()
		tex.Release()
		return fmt.Errorf("model3d white write: %w", err)
	}
	m.whiteTex, m.whiteView = tex, view
	return nil
}

func (m *modelRenderer) meshGPU(mesh *scene3d.Mesh) (*modelMeshGPU, error) {
	if gm := m.meshes[mesh]; gm != nil {
		return gm, nil
	}
	if len(mesh.Vertices) == 0 || len(mesh.Indices) == 0 {
		return nil, errors.New("model3d: mesh has no geometry")
	}
	type gpuVertex struct {
		Pos    [3]float32
		Normal [3]float32
		UV     [2]float32
		Color  [4]float32
	}
	verts := make([]gpuVertex, len(mesh.Vertices))
	for i, v := range mesh.Vertices {
		verts[i] = gpuVertex{
			Pos:    [3]float32{float32(v.Position.X), float32(v.Position.Y), float32(v.Position.Z)},
			Normal: [3]float32{float32(v.Normal.X), float32(v.Normal.Y), float32(v.Normal.Z)},
			UV:     [2]float32{float32(v.UV.X), float32(v.UV.Y)},
			Color:  v.Color,
		}
	}
	vb, err := m.g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "model3d-vertices", Usage: gputypes.BufferUsageVertex | gputypes.BufferUsageCopyDst,
		Size: uint64(len(verts) * int(unsafe.Sizeof(gpuVertex{}))),
	})
	if err != nil {
		return nil, fmt.Errorf("model3d vertex buffer: %w", err)
	}
	if err := m.g.queue.WriteBuffer(vb, 0, unsafe.Slice((*byte)(unsafe.Pointer(&verts[0])), len(verts)*int(unsafe.Sizeof(gpuVertex{})))); err != nil {
		vb.Release()
		return nil, fmt.Errorf("model3d vertex write: %w", err)
	}
	ib, err := m.g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "model3d-indices", Usage: gputypes.BufferUsageIndex | gputypes.BufferUsageCopyDst,
		Size: uint64(len(mesh.Indices) * 4),
	})
	if err != nil {
		vb.Release()
		return nil, fmt.Errorf("model3d index buffer: %w", err)
	}
	if err := m.g.queue.WriteBuffer(ib, 0, unsafe.Slice((*byte)(unsafe.Pointer(&mesh.Indices[0])), len(mesh.Indices)*4)); err != nil {
		vb.Release()
		ib.Release()
		return nil, fmt.Errorf("model3d index write: %w", err)
	}
	type edge struct{ a, b uint32 }
	seen := map[edge]bool{}
	var lines []uint32
	addEdge := func(a, b uint32) {
		if a > b {
			a, b = b, a
		}
		e := edge{a, b}
		if seen[e] {
			return
		}
		seen[e] = true
		lines = append(lines, a, b)
	}
	for i := 0; i+2 < len(mesh.Indices); i += 3 {
		a, b, c := mesh.Indices[i], mesh.Indices[i+1], mesh.Indices[i+2]
		addEdge(a, b)
		addEdge(b, c)
		addEdge(c, a)
	}
	var wb *wgpu.Buffer
	if len(lines) > 0 {
		wb, err = m.g.device.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "model3d-wire-indices", Usage: gputypes.BufferUsageIndex | gputypes.BufferUsageCopyDst,
			Size: uint64(len(lines) * 4),
		})
		if err != nil {
			vb.Release()
			ib.Release()
			return nil, fmt.Errorf("model3d wire buffer: %w", err)
		}
		if err := m.g.queue.WriteBuffer(wb, 0, unsafe.Slice((*byte)(unsafe.Pointer(&lines[0])), len(lines)*4)); err != nil {
			vb.Release()
			ib.Release()
			wb.Release()
			return nil, fmt.Errorf("model3d wire write: %w", err)
		}
	}
	gm := &modelMeshGPU{vertexBuffer: vb, indexBuffer: ib, indexCount: uint32(len(mesh.Indices)), wireBuffer: wb, wireCount: uint32(len(lines))}
	m.meshes[mesh] = gm
	return gm, nil
}

// trimMeshes bounds the mesh cache, keeping every mesh the current draw uses so
// eviction never frees a buffer before the frame that references it is done.
func (m *modelRenderer) trimMeshes(keep map[*scene3d.Mesh]bool) {
	if len(m.meshes) < 128 {
		return
	}
	for k, old := range m.meshes {
		if keep[k] {
			continue
		}
		releaseModelMesh(old)
		delete(m.meshes, k)
		if len(m.meshes) < 64 {
			break
		}
	}
}

func releaseModelMesh(m *modelMeshGPU) {
	if m == nil {
		return
	}
	if m.vertexBuffer != nil {
		m.vertexBuffer.Release()
	}
	if m.indexBuffer != nil {
		m.indexBuffer.Release()
	}
	if m.wireBuffer != nil {
		m.wireBuffer.Release()
	}
}

func (m *modelRenderer) textureFor(d *img.Data) (*wgpu.TextureView, error) {
	if d == nil || d.W <= 0 || d.H <= 0 || len(d.Pix) < d.W*d.H*4 {
		return m.whiteView, nil
	}
	if t := m.textures[d]; t != nil && t.gen == d.Gen {
		return t.view, nil
	} else if t != nil {
		if t.view != nil {
			t.view.Release()
		}
		if t.tex != nil {
			t.tex.Release()
		}
		delete(m.textures, d)
	}
	tex, err := m.g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label: "model3d-texture", Size: wgpu.Extent3D{Width: uint32(d.W), Height: uint32(d.H), DepthOrArrayLayers: 1},
		MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D,
		Format: gputypes.TextureFormatRGBA8Unorm, Usage: gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return nil, fmt.Errorf("model3d texture: %w", err)
	}
	view, err := m.g.device.CreateTextureView(tex, nil)
	if err != nil {
		tex.Release()
		return nil, fmt.Errorf("model3d texture view: %w", err)
	}
	if err := m.g.queue.WriteTexture(
		&wgpu.ImageCopyTexture{Texture: tex},
		d.Pix[:d.W*d.H*4],
		&wgpu.ImageDataLayout{BytesPerRow: uint32(d.W * 4), RowsPerImage: uint32(d.H)},
		&wgpu.Extent3D{Width: uint32(d.W), Height: uint32(d.H), DepthOrArrayLayers: 1},
	); err != nil {
		view.Release()
		tex.Release()
		return nil, fmt.Errorf("model3d texture write: %w", err)
	}
	t := &modelTexture{tex: tex, view: view, gen: d.Gen}
	m.textures[d] = t
	return view, nil
}

func (m *modelRenderer) release() {
	if m == nil {
		return
	}
	for _, gm := range m.meshes {
		releaseModelMesh(gm)
	}
	m.meshes = nil
	for _, t := range m.textures {
		if t.view != nil {
			t.view.Release()
		}
		if t.tex != nil {
			t.tex.Release()
		}
	}
	m.textures = nil
	for _, r := range []interface{ Release() }{
		m.whiteView, m.whiteTex, m.sampler, m.wireNoCull, m.wireBack, m.noCull, m.back, m.layout, m.bindLayout, m.shader,
	} {
		if r != nil {
			r.Release()
		}
	}
	m.whiteView, m.whiteTex, m.sampler = nil, nil, nil
	m.wireNoCull, m.wireBack, m.noCull, m.back, m.layout, m.bindLayout, m.shader = nil, nil, nil, nil, nil, nil, nil
}

// RenderModel3D renders model with camera into a fresh RGBA image of pixelW by
// pixelH. The background is transparent; the caller draws the bitmap in a
// component. Meshes/textures are cached on the GPU so repeated frames only
// update uniforms and draw.
func (g *GPU) RenderModel3D(model *scene3d.Model, pixelW, pixelH int, camera scene3d.OrbitCamera, opts Model3DRenderOptions) (*image.RGBA, error) {
	if g == nil || g.closed {
		return nil, errors.New("render: renderer is closed")
	}
	if model == nil || len(model.Parts) == 0 {
		return nil, errors.New("model3d: no model geometry")
	}
	if pixelW <= 0 || pixelH <= 0 {
		return nil, fmt.Errorf("model3d: size must be positive, got %dx%d", pixelW, pixelH)
	}
	m, err := g.ensureModelRenderer()
	if err != nil {
		return nil, err
	}
	lightDir := opts.LightDirection
	if lightDir.Length() < 1e-9 {
		lightDir = scene3d.Vec3{X: -0.5, Y: -1, Z: -0.4}.Normalize()
	} else {
		lightDir = lightDir.Normalize()
	}
	lightColor := opts.LightColor
	if lightColor.Length() < 1e-9 {
		lightColor = scene3d.Vec3{X: 1, Y: 1, Z: 1}
	}
	ambient := opts.Ambient
	if ambient.Length() < 1e-9 {
		ambient = scene3d.Vec3{X: 0.25, Y: 0.25, Z: 0.25}
	}
	aspect := float64(pixelW) / float64(pixelH)
	camera.Ortho = false
	vp := camera.ViewProjection(aspect)
	eye := camera.Eye()

	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label: "model3d-target", Size: wgpu.Extent3D{Width: uint32(pixelW), Height: uint32(pixelH), DepthOrArrayLayers: 1},
		MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D,
		Format: gputypes.TextureFormatRGBA8Unorm, Usage: gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc,
	})
	if err != nil {
		return nil, fmt.Errorf("model3d target: %w", err)
	}
	defer tex.Release()
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		return nil, fmt.Errorf("model3d target view: %w", err)
	}
	defer view.Release()
	depth, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label: "model3d-depth", Size: wgpu.Extent3D{Width: uint32(pixelW), Height: uint32(pixelH), DepthOrArrayLayers: 1},
		MipLevelCount: 1, SampleCount: 1, Dimension: gputypes.TextureDimension2D,
		Format: gputypes.TextureFormatDepth24Plus, Usage: gputypes.TextureUsageRenderAttachment,
	})
	if err != nil {
		return nil, fmt.Errorf("model3d depth: %w", err)
	}
	defer depth.Release()
	depthView, err := g.device.CreateTextureView(depth, nil)
	if err != nil {
		return nil, fmt.Errorf("model3d depth view: %w", err)
	}
	defer depthView.Release()

	frameData := make([]float32, 32)
	copy(frameData[0:16], float32s16(vp))
	frameData[16], frameData[17], frameData[18] = float32(eye.X), float32(eye.Y), float32(eye.Z)
	frameData[20], frameData[21], frameData[22] = float32(lightDir.X), float32(lightDir.Y), float32(lightDir.Z)
	frameData[24], frameData[25], frameData[26] = float32(lightColor.X), float32(lightColor.Y), float32(lightColor.Z)
	frameData[28], frameData[29], frameData[30] = float32(ambient.X), float32(ambient.Y), float32(ambient.Z)
	frameUB, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "model3d-frame", Usage: gputypes.BufferUsageUniform | gputypes.BufferUsageCopyDst, Size: 128,
	})
	if err != nil {
		return nil, fmt.Errorf("model3d frame uniform: %w", err)
	}
	defer frameUB.Release()
	if err := g.queue.WriteBuffer(frameUB, 0, floatsToBytes(frameData)); err != nil {
		return nil, fmt.Errorf("model3d frame write: %w", err)
	}

	visible := scene3d.VisibleParts(model, vp)
	if opts.NoFrustumCull || len(visible) == 0 {
		if opts.NoFrustumCull {
			visible = visible[:0]
			for i := range model.Parts {
				visible = append(visible, i)
			}
		}
	}
	if len(visible) == 0 {
		// Nothing visible: return a transparent target image.
		out := image.NewRGBA(image.Rect(0, 0, pixelW, pixelH))
		return out, nil
	}

	// Build all uniform buffers and bind groups before encoding so a resource
	// error leaves no half-submitted pass.
	type drawRes struct {
		gm        *modelMeshGPU
		wire      bool
		bindGroup *wgpu.BindGroup
		ubuf      *wgpu.Buffer
		pipeline  *wgpu.RenderPipeline
	}
	draws := make([]drawRes, 0, len(visible))
	keepMeshes := make(map[*scene3d.Mesh]bool, len(visible))
	cleanupDraws := func() {
		for _, d := range draws {
			if d.bindGroup != nil {
				d.bindGroup.Release()
			}
			if d.ubuf != nil {
				d.ubuf.Release()
			}
		}
	}
	defer cleanupDraws()
	for _, pi := range visible {
		part := model.Parts[pi]
		if part.Mesh == nil {
			continue
		}
		gm, err := m.meshGPU(part.Mesh)
		if err != nil {
			return nil, err
		}
		keepMeshes[part.Mesh] = true
		texView, err := m.textureFor(part.Mesh.Material.Texture)
		if err != nil {
			return nil, err
		}
		drawData := make([]float32, 40)
		copy(drawData[0:16], float32s16(part.Transform))
		copy(drawData[16:32], float32s16(part.Transform.NormalMatrix()))
		bc := part.Mesh.Material.BaseColor
		if bc == [4]float64{} {
			bc = [4]float64{1, 1, 1, 1}
		}
		drawData[32], drawData[33], drawData[34], drawData[35] = float32(bc[0]), float32(bc[1]), float32(bc[2]), float32(bc[3])
		if part.Mesh.Material.Texture != nil {
			drawData[36] = 1
		}
		if part.Mesh.Material.Unlit {
			drawData[38] = 1
		}
		ubuf, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "model3d-draw", Usage: gputypes.BufferUsageUniform | gputypes.BufferUsageCopyDst, Size: 160,
		})
		if err != nil {
			return nil, fmt.Errorf("model3d draw uniform: %w", err)
		}
		draws = append(draws, drawRes{ubuf: ubuf})
		if err := g.queue.WriteBuffer(ubuf, 0, floatsToBytes(drawData)); err != nil {
			return nil, fmt.Errorf("model3d draw write: %w", err)
		}
		bg, err := g.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label: "model3d-bind", Layout: m.bindLayout,
			Entries: []wgpu.BindGroupEntry{
				{Binding: 0, Buffer: frameUB, Size: 128},
				{Binding: 1, Buffer: ubuf, Size: 160},
				{Binding: 2, TextureView: texView},
				{Binding: 3, Sampler: m.sampler},
			},
		})
		if err != nil {
			return nil, fmt.Errorf("model3d bind group: %w", err)
		}
		draws[len(draws)-1].bindGroup = bg
		draws[len(draws)-1].gm = gm
		wire := opts.Wireframe || false
		draws[len(draws)-1].wire = wire
		pipe := m.back
		if wire {
			pipe = m.wireBack
		} else if part.Mesh.Material.DoubleSided {
			pipe = m.noCull
		}
		draws[len(draws)-1].pipeline = pipe
	}

	enc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View: view, LoadOp: gputypes.LoadOpClear, StoreOp: gputypes.StoreOpStore,
			ClearValue: gputypes.Color{R: 0, G: 0, B: 0, A: 0},
		}},
		DepthStencilAttachment: &wgpu.RenderPassDepthStencilAttachment{
			View: depthView, DepthLoadOp: gputypes.LoadOpClear, DepthStoreOp: gputypes.StoreOpStore, DepthClearValue: 1,
		},
	})
	if err != nil {
		return nil, err
	}
	for _, d := range draws {
		if d.gm == nil || d.gm.indexCount == 0 || d.pipeline == nil {
			continue
		}
		pass.SetPipeline(d.pipeline)
		pass.SetBindGroup(0, d.bindGroup, nil)
		pass.SetVertexBuffer(0, d.gm.vertexBuffer, 0)
		if d.wire {
			if d.gm.wireBuffer == nil || d.gm.wireCount == 0 {
				continue
			}
			pass.SetIndexBuffer(d.gm.wireBuffer, gputypes.IndexFormatUint32, 0)
			pass.DrawIndexed(gputypes.DrawIndexedArgs{IndexCount: d.gm.wireCount, InstanceCount: 1})
		} else {
			pass.SetIndexBuffer(d.gm.indexBuffer, gputypes.IndexFormatUint32, 0)
			pass.DrawIndexed(gputypes.DrawIndexedArgs{IndexCount: d.gm.indexCount, InstanceCount: 1})
		}
	}
	if err := pass.End(); err != nil {
		return nil, err
	}
	cmdBuf, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(cmdBuf); err != nil {
		return nil, fmt.Errorf("model3d submit: %w", err)
	}
	m.trimMeshes(keepMeshes)
	return g.readbackModel3D(tex, pixelW, pixelH)
}

func (g *GPU) readbackModel3D(tex *wgpu.Texture, width, height int) (*image.RGBA, error) {
	const align = 256
	bytesPerRow := ((width*4 + align - 1) / align) * align
	size := uint64(bytesPerRow * height)
	readback, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "model3d-readback", Size: size, Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead,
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
		BufferLayout: wgpu.ImageDataLayout{Offset: 0, BytesPerRow: uint32(bytesPerRow), RowsPerImage: uint32(height)},
		TextureBase:  wgpu.ImageCopyTexture{Texture: tex, Aspect: gputypes.TextureAspectAll},
		Size:         wgpu.Extent3D{Width: uint32(width), Height: uint32(height), DepthOrArrayLayers: 1},
	}})
	cmd, err := copyEnc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(cmd); err != nil {
		return nil, fmt.Errorf("model3d copy: %w", err)
	}
	if err := readback.Map(context.Background(), wgpu.MapModeRead, 0, size); err != nil {
		return nil, fmt.Errorf("model3d map: %w", err)
	}
	mapped, err := readback.MappedRange(0, size)
	if err != nil {
		return nil, err
	}
	src := mapped.Bytes()
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		copy(out.Pix[y*out.Stride:y*out.Stride+width*4], src[y*bytesPerRow:y*bytesPerRow+width*4])
	}
	mapped.Release()
	_ = readback.Unmap()
	return out, nil
}

func float32s16(m scene3d.Mat4) []float32 {
	out := make([]float32, 16)
	for i, v := range m {
		out[i] = float32(v)
	}
	return out
}
