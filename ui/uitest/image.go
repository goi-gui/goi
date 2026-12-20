//go:build !js && !wasip1 && !nogpu

package uitest

import (
	"errors"
	"fmt"
	"image"
	"math"

	// purego carries the fake C runtime that goffi (used by wgpu) needs when
	// cgo is disabled; an app links it through internal/platform, but a
	// screenshot test imports only this package.
	_ "github.com/ebitengine/purego"

	"github.com/goi-gui/goi/internal/render"
)

// Image renders the scene to an RGBA screenshot at 1x with the engine's own GPU
// pipelines. It requires a Vulkan, Metal or D3D12 adapter (a software adapter
// such as lavapipe works); the caller releases nothing because the temporary
// renderer is closed before returning.
func (s *Scene) Image() (*image.RGBA, error) { return s.ImageAt(1) }

// ImageAt is Image at a device scale: 2 returns twice the pixels, like a 2x
// display. The display list is laid out in logical pixels and the renderer
// applies the scale to glyphs, snapping and the viewport.
func (s *Scene) ImageAt(scale float64) (*image.RGBA, error) {
	if s == nil || s.list == nil {
		return nil, errors.New("uitest: nil scene")
	}
	if scale <= 0 {
		scale = 1
	}
	w := int(math.Round(s.width * scale))
	h := int(math.Round(s.height * scale))
	if w < 1 || h < 1 {
		return nil, fmt.Errorf("uitest: image size must be positive, got %dx%d", w, h)
	}
	g, err := render.NewHeadless()
	if err != nil {
		return nil, err
	}
	defer g.Release()
	return g.RenderOffscreen(s.list, w, h, float32(scale))
}
