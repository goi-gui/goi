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
