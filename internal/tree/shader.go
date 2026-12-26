package tree

import (
	"image"

	"github.com/goi-gui/goi/internal/img"
)

// ShaderParamFloats is the number of float32 values exposed to a shader as
// goiParams; the uniform always holds 64 vec4 records.
const ShaderParamFloats = 256

// ShaderInput is one texture input of a Shader: either image pixels (Data) or
// another Shader whose stored GPU output is sampled directly (Shader).
type ShaderInput struct {
	Data   *img.Data
	Shader *Shader
}

// Shader is a box filled by a custom WGSL fragment shader. SetFragment gives
// the shader source; the renderer supplies the vertex shader, the uv varying
// and two uniforms:
//
//	goi.size.xy   box width and height in logical pixels
//	goi.size.z    device pixel ratio
//	goi.size.w    time in seconds (when Animate is on, or the clock when drawn)
//	goi.pointer.xy pointer position across the box, 0..1, or -1 when outside
//	goiParams[i].xyzw custom float parameters (64 vec4 records, SetParams)
//
// The source must define:
//
//	@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f
//
// Data is the latest rendered frame, painted like a bitmap in the box. A
// linear Shader stores its frame in a GPU RGBA16Float target instead and has
// no bitmap. Go owns the source and frame; .goi files only declare the box and
// its common props.
type Shader struct {
	NodeBase
	// HDR renders the shader into an RGBA16Float target first, then tone maps
	// with Exposure (<=0 uses 0.6) and ToneMap ("aces", "reinhard", "filmic" or
	// "linear") into SDR RGBA. Without HDR the SDR pipeline is unchanged.
	HDR      Prop[bool]
	Exposure Prop[float64]
	ToneMap  Prop[string]
	source   string
	animate  bool
	revision uint64
	// Data is the rendered RGBA frame painted in the box.
	Data *img.Data
	// Error is the last compile/render error, shown on the component when no
	// frame is available and reported through App.OnError.
	Error string
	// vertex overrides goi's default fullscreen vertex shader when non-empty.
	vertex string
	// textures are optional inputs bound as goiTex0..goiTex3.
	textures []ShaderInput
	// dependents are the Shaders that consume this one as a texture input, so
	// a change here also invalidates every downstream stage.
	dependents map[*Shader]struct{}
	// params is the 1 KB goiParams uniform, zero when SetParams was never called.
	params [ShaderParamFloats]float32
	// linear renders into a stored RGBA16Float target without readback,
	// tone mapping or a bitmap frame, for GPU-side chaining.
	linear bool
	// resolutionScale multiplies the offscreen pixel size (0.25..2, default 1).
	resolutionScale float64
}

// Kind implements Node.
func (*Shader) Kind() string { return "Shader" }

// ToneMapValues lists the accepted tone-map curve names for HDR props.
var ToneMapValues = []string{"aces", "reinhard", "filmic", "linear"}

func (s *Shader) namedProps() []NamedProp {
	return append(
		commonProps(&s.NodeBase, 3),
		BoolProp(&s.NodeBase, "hdr", DirtyPaint, &s.HDR),
		NumberProp(&s.NodeBase, "exposure", DirtyPaint, &s.Exposure),
		EnumProp(&s.NodeBase, "toneMap", DirtyPaint, &s.ToneMap, ToneMapValues),
	)
}

func (s *Shader) addDependent(d *Shader) {
	if s == nil || d == nil {
		return
	}
	if s.dependents == nil {
		s.dependents = map[*Shader]struct{}{}
	}
	s.dependents[d] = struct{}{}
}

func (s *Shader) removeDependent(d *Shader) {
	if s == nil || s.dependents == nil {
		return
	}
	delete(s.dependents, d)
}

// markShaderDirty marks this shader and every direct or transitive dependent
// dirty, stopping at a node that is already visited so cycles stay safe.
func (s *Shader) markShaderDirty() {
	seen := map[*Shader]bool{}
	var walk func(*Shader)
	walk = func(n *Shader) {
		if n == nil || seen[n] {
			return
		}
		seen[n] = true
		n.MarkDirty(DirtyPaint)
		for d := range n.dependents {
			walk(d)
		}
	}
	walk(s)
}

// SetFragment installs the WGSL fragment source. Passing "" clears the frame
// and leaves the node's background. Changing the source recompiles it on the
// next frame; a compile or validation error is reported through App.OnError.
func (s *Shader) SetFragment(source string) {
	if s == nil {
		return
	}
	if s.source != source {
		s.source = source
		s.revision++
		s.Error = ""
		if source == "" {
			s.Data = nil
		}
	}
	s.markShaderDirty()
}

// Fragment returns the installed WGSL fragment source.
func (s *Shader) Fragment() string {
	if s == nil {
		return ""
	}
	return s.source
}

// Animate controls whether the shader is re-rendered every frame with an
// advancing goi.size.w. It starts off, so a static procedural background only
// renders once. Turning it on is what makes time-based shaders move.
func (s *Shader) Animate(on bool) {
	if s == nil {
		return
	}
	if s.animate != on {
		s.animate = on
		s.revision++
	}
	s.markShaderDirty()
}

// Animating reports whether per-frame rendering is on.
func (s *Shader) Animating() bool { return s != nil && s.animate }

// Invalidate asks for one more render with the current time and pointer, for a
// shader whose frame depends on state the uniforms do not carry.
func (s *Shader) Invalidate() {
	if s == nil {
		return
	}
	s.revision++
	s.markShaderDirty()
}

// SetParams writes up to 256 float32 values into goiParams. Short slices are
// zero-filled to the full buffer and values past 256 are ignored. The values
// persist on the node; an update only rewrites the 1 KB uniform buffer on the
// next frame without recompiling the shader or rebuilding its bind group.
func (s *Shader) SetParams(v ...float32) {
	if s == nil {
		return
	}
	var p [ShaderParamFloats]float32
	copy(p[:], v)
	s.params = p
	s.revision++
	s.Error = ""
	s.markShaderDirty()
}

// Params returns a copy of the full 256-float goiParams buffer.
func (s *Shader) Params() []float32 {
	out := make([]float32, ShaderParamFloats)
	if s != nil {
		copy(out, s.params[:])
	}
	return out
}

// SetLinear renders into a stored RGBA16Float target without tone mapping,
// readback or a bitmap frame, so another Shader can sample its output directly
// on the GPU. The sizing rules stay the same; hdr, exposure and toneMap are
// ignored while linear mode is on.
func (s *Shader) SetLinear(on bool) {
	if s == nil {
		return
	}
	if s.linear != on {
		s.linear = on
		if on {
			s.Data = nil
		}
		s.revision++
		s.Error = ""
		s.markShaderDirty()
		return
	}
	s.MarkDirty(DirtyPaint)
}

// Linear reports whether the shader renders into a stored RGBA16Float target.
func (s *Shader) Linear() bool { return s != nil && s.linear }

// Revision changes when the source, animation switch, params, textures, linear
// mode or an Invalidate changes, so the UI layer knows when to render again.
func (s *Shader) Revision() uint64 {
	if s == nil {
		return 0
	}
	return s.revision
}

// SetVertex installs an optional WGSL vertex shader replacing goi's default
// fullscreen quad. It must declare @vertex fn goi_vs(@builtin(vertex_index) vi: u32) -> GoiOut
// using the GoiOut struct and GoiUniforms/texture declarations goi prepends.
func (s *Shader) SetVertex(source string) {
	if s == nil {
		return
	}
	if s.vertex != source {
		s.vertex = source
		s.revision++
		s.Error = ""
	}
	s.markShaderDirty()
}

// VertexSource returns the installed vertex shader, or "" for the default.
func (s *Shader) VertexSource() string {
	if s == nil {
		return ""
	}
	return s.vertex
}

// SetTextures installs up to four optional inputs bound as goiTex0..3. Each
// input may be an image.Image (uploaded as RGBA8), another *Shader (its stored
// GPU output is sampled directly) or nil (white fallback). Anything else
// behaves like nil; extra inputs past four are ignored.
func (s *Shader) SetTextures(inputs ...any) {
	if s == nil {
		return
	}
	for _, old := range s.textures {
		if old.Shader != nil {
			old.Shader.removeDependent(s)
		}
	}
	out := make([]ShaderInput, 0, len(inputs))
	for i, input := range inputs {
		if i >= 4 {
			break
		}
		var in ShaderInput
		switch v := input.(type) {
		case nil:
		case *Shader:
			if v != nil {
				in.Shader = v
			}
		case image.Image:
			if v != nil {
				in.Data = img.FromImage(v)
			}
		default:
			// Unknown values fall back to the white texture like nil.
		}
		out = append(out, in)
	}
	s.textures = out
	for _, in := range s.textures {
		if in.Shader != nil {
			in.Shader.addDependent(s)
		}
	}
	s.revision++
	s.Error = ""
	s.markShaderDirty()
}

// Inputs returns a copy of the installed texture inputs in binding order.
func (s *Shader) Inputs() []ShaderInput {
	if s == nil {
		return nil
	}
	out := make([]ShaderInput, len(s.textures))
	copy(out, s.textures)
	return out
}

// Textures returns the image inputs as *img.Data; a Shader or nil input is
// represented by a nil slot.
func (s *Shader) Textures() []*img.Data {
	if s == nil {
		return nil
	}
	out := make([]*img.Data, len(s.textures))
	for i, in := range s.textures {
		if in.Shader == nil {
			out[i] = in.Data
		}
	}
	return out
}

// SetResolutionScale scales the offscreen shader target (0.25..2, 1 default).
// Lower values trade sharpness for speed on large or animated boxes.
func (s *Shader) SetResolutionScale(scale float64) {
	if s == nil {
		return
	}
	if scale <= 0 {
		scale = 1
	}
	if scale < 0.25 {
		scale = 0.25
	}
	if scale > 2 {
		scale = 2
	}
	if s.resolutionScale == 0 {
		s.resolutionScale = 1
	}
	if s.resolutionScale != scale {
		s.resolutionScale = scale
		s.revision++
		s.markShaderDirty()
		return
	}
	s.MarkDirty(DirtyPaint)
}

// ResolutionScale returns the offscreen resolution multiplier.
func (s *Shader) ResolutionScale() float64 {
	if s == nil || s.resolutionScale <= 0 {
		return 1
	}
	return s.resolutionScale
}

// SetError records or clears the visible render error on the component.
func (s *Shader) SetError(msg string) {
	if s == nil || s.Error == msg {
		return
	}
	s.Error = msg
	s.MarkDirty(DirtyPaint)
}

// Reload forces recompilation and a fresh frame even when the source is
// unchanged, which is how a hot-reloaded shader picks up edits or recovers
// after a GPU context error.
func (s *Shader) Reload() {
	if s == nil {
		return
	}
	s.revision++
	s.Error = ""
	s.markShaderDirty()
}

// FrameImage returns the latest rendered frame as an image.Image view, or nil
// before the first frame and in linear mode, which has no CPU bitmap.
func (s *Shader) FrameImage() image.Image {
	if s == nil || s.linear || s.Data == nil || s.Data.W <= 0 || s.Data.H <= 0 {
		return nil
	}
	return &image.RGBA{Pix: s.Data.Pix, Stride: s.Data.W * 4, Rect: image.Rect(0, 0, s.Data.W, s.Data.H)}
}

// SetFrame stores a rendered frame, reusing the bitmap when its size matches.
// Linear shaders have no bitmap frame, so it is ignored there.
func (s *Shader) SetFrame(src *image.RGBA) {
	if s == nil {
		return
	}
	if s.linear {
		if s.Data != nil {
			s.Data = nil
			s.MarkDirty(DirtyPaint)
		}
		return
	}
	if src == nil {
		if s.Data != nil {
			s.Data = nil
			s.MarkDirty(DirtyPaint)
		}
		return
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if s.Data == nil || s.Data.W != w || s.Data.H != h {
		s.Data = &img.Data{W: w, H: h, Pix: make([]byte, w*h*4)}
	} else {
		s.Data.Gen++
	}
	for y := 0; y < h; y++ {
		copy(s.Data.Pix[y*w*4:(y+1)*w*4], src.Pix[y*src.Stride:y*src.Stride+w*4])
	}
	s.MarkDirty(DirtyPaint)
}
