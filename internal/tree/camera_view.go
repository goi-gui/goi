package tree

import (
	"image"

	"github.com/goi-gui/goi/internal/img"
)

// CameraView is a live camera preview. The ui layer opens a camera when the
// view is active and in the foreground, streams frames into Data, and closes it
// when hidden, inactive or backgrounded. Facing chooses a front/back camera,
// Mirror flips horizontally, Fit crops like Image, Zoom is a digital zoom
// factor (1 = full frame) and Resolution/FPS are requested opening specs.
type CameraView struct {
	NodeBase
	Facing     Prop[string]
	Mirror     Prop[bool]
	Fit        Prop[string]
	Active     Prop[bool]
	Resolution Prop[string]
	FPS        Prop[float64]
	Zoom       Prop[float64]

	// Data is the latest preview frame painted in the box.
	Data *img.Data
	// LoadErr is the last open/stream error, nil once frames flow.
	LoadErr error
	// State is "idle", "opening", "pending", "streaming", "denied", "busy",
	// "disconnected" or "error".
	State string
	// cameraIndex overrides Facing when >= 0 (SetCamera).
	cameraIndex int
}

// Kind implements Node.
func (*CameraView) Kind() string { return "CameraView" }

// CameraFacingValues are the accepted facing values.
var CameraFacingValues = []string{"any", "front", "back"}

func (c *CameraView) namedProps() []NamedProp {
	return append(
		commonProps(&c.NodeBase, 7),
		EnumProp(&c.NodeBase, "facing", DirtyPaint, &c.Facing, CameraFacingValues),
		BoolProp(&c.NodeBase, "mirror", DirtyPaint, &c.Mirror),
		EnumProp(&c.NodeBase, "fit", DirtyPaint, &c.Fit, FitValues),
		BoolProp(&c.NodeBase, "active", DirtyPaint, &c.Active),
		StringProp(&c.NodeBase, "resolution", &c.Resolution),
		NumberProp(&c.NodeBase, "fps", DirtyPaint, &c.FPS),
		NumberProp(&c.NodeBase, "zoom", DirtyPaint, &c.Zoom),
	)
}

// SetFrame stores a camera frame, reusing the bitmap when its size matches.
func (c *CameraView) SetFrame(src *image.RGBA) {
	if c == nil {
		return
	}
	if src == nil {
		if c.Data != nil {
			c.Data = nil
			c.MarkDirty(DirtyPaint)
		}
		return
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if c.Data == nil || c.Data.W != w || c.Data.H != h {
		c.Data = &img.Data{W: w, H: h, Pix: make([]byte, w*h*4)}
	} else {
		c.Data.Gen++
	}
	for y := 0; y < h; y++ {
		copy(c.Data.Pix[y*w*4:(y+1)*w*4], src.Pix[y*src.Stride:y*src.Stride+w*4])
	}
	c.MarkDirty(DirtyPaint)
}

// SetCamera forces a camera index instead of choosing by Facing. Pass -1 to go
// back to automatic selection.
func (c *CameraView) SetCamera(index int) {
	if c == nil {
		return
	}
	if index < 0 {
		index = -1
	}
	if c.cameraIndex != index {
		c.cameraIndex = index
		c.MarkDirty(DirtyPaint)
	}
}

// CameraIndex returns the forced index, or -1 for automatic selection.
func (c *CameraView) CameraIndex() int {
	if c == nil || c.cameraIndex < 0 {
		return -1
	}
	return c.cameraIndex
}

// SetActive turns the live preview on or off.
func (c *CameraView) SetActive(on bool) {
	if c == nil {
		return
	}
	c.Active.Set(on)
}

// SetMirror flips the preview horizontally.
func (c *CameraView) SetMirror(on bool) {
	if c == nil {
		return
	}
	c.Mirror.Set(on)
}

// SetZoom sets the digital zoom factor, clamped to 0.5..10.
func (c *CameraView) SetZoom(z float64) {
	if c == nil {
		return
	}
	if z < 0.5 {
		z = 0.5
	}
	if z > 10 {
		z = 10
	}
	c.Zoom.Set(z)
}

// SetFacing selects "any", "front" or "back" and clears a forced index.
func (c *CameraView) SetFacing(facing string) {
	if c == nil {
		return
	}
	c.cameraIndex = -1
	c.Facing.Set(facing)
}
