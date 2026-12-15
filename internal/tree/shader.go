package tree

import (
	"image"

	"github.com/goi-gui/goi/internal/img"
)

// Shader is a box filled by a custom WGSL fragment shader. SetFragment gives
// the shader source; the renderer supplies the vertex shader, the uv varying
// and two uniforms:
//
//	goi.size.xy   box width and height in logical pixels
//	goi.size.z    device pixel ratio
//	goi.size.w    time in seconds (when Animate is on, or the clock when drawn)
//	goi.pointer.xy pointer position across the box, 0..1, or -1 when outside
//
// The source must define:
//
//	@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f
//
// Data is the latest rendered frame, painted like a bitmap in the box. Go owns
// the source and frame; .goi files only declare the box and its common props.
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
	textures []*img.Data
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
	s.MarkDirty(DirtyPaint)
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
	s.MarkDirty(DirtyPaint)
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
	s.MarkDirty(DirtyPaint)
}

// Revision changes when the source, animation switch or an Invalidate changes,
// so the UI layer knows when to render again.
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
	s.MarkDirty(DirtyPaint)
}

// VertexSource returns the installed vertex shader, or "" for the default.
func (s *Shader) VertexSource() string {
	if s == nil {
		return ""
	}
	return s.vertex
}

// SetTextures installs up to four optional image inputs bound as goiTex0..3.
// Extra images are ignored; nil clears them.
func (s *Shader) SetTextures(images ...image.Image) {
	if s == nil {
		return
	}
	out := make([]*img.Data, 0, len(images))
	for i, im := range images {
		if i >= 4 {
			break
		}
		if im == nil {
			out = append(out, nil)
			continue
		}
		out = append(out, img.FromImage(im))
	}
	s.textures = out
	s.revision++
	s.Error = ""
	s.MarkDirty(DirtyPaint)
}

// Textures returns the installed texture inputs.
func (s *Shader) Textures() []*img.Data {
	if s == nil {
		return nil
	}
	return s.textures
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
	s.MarkDirty(DirtyPaint)
}

// FrameImage returns the latest rendered frame as an image.Image view, or nil
// before the first frame. Passing it to another Shader's SetTextures builds a
// render-to-texture chain.
func (s *Shader) FrameImage() image.Image {
	if s == nil || s.Data == nil || s.Data.W <= 0 || s.Data.H <= 0 {
		return nil
	}
	return &image.RGBA{Pix: s.Data.Pix, Stride: s.Data.W * 4, Rect: image.Rect(0, 0, s.Data.W, s.Data.H)}
}

// SetFrame stores a rendered frame, reusing the bitmap when its size matches.
func (s *Shader) SetFrame(src *image.RGBA) {
	if s == nil {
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
