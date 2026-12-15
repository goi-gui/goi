package ui

import (
	"fmt"
	"math"

	"github.com/goi-gui/goi/internal/render"
	"github.com/goi-gui/goi/internal/tree"
)

// shaderState is what one Shader node last rendered.
type shaderState struct {
	ready          bool
	failed         bool
	source         string
	pixelW, pixelH int
	revision       uint64
}

// syncShaders renders dynamic Shader nodes at their laid-out box and reports
// whether any of them wants another frame. It runs before the display list is
// built, on the UI goroutine, so the bitmap ops in that frame carry the latest
// pixels. The shader output is capped at 2048 pixels on its longer side; larger
// boxes downsample instead of allocating huge readback buffers.
func (a *App) syncShaders(d *gpuDriver) bool {
	if !a.hasShaders || a.win == nil || a.win.tree == nil || d == nil {
		return false
	}
	gpu, ok := d.gpu.(*render.GPU)
	if !ok || gpu == nil {
		return false
	}
	if a.shaderStates == nil {
		a.shaderStates = map[*tree.Shader]shaderState{}
	}
	seen := make(map[*tree.Shader]bool)
	animating := false
	scale := maxScale(d.pendingScale)
	a.win.tree.WalkVisible(func(n tree.Node) {
		sh, ok := n.(*tree.Shader)
		if !ok {
			return
		}
		seen[sh] = true
		src := sh.Fragment()
		if src == "" {
			sh.SetFrame(nil)
			return
		}
		b := sh.Bounds()
		if b.W <= 0 || b.H <= 0 {
			return
		}
		pixelW := max(1, int(math.Ceil(b.W*float64(scale))))
		pixelH := max(1, int(math.Ceil(b.H*float64(scale))))
		const maxShaderPixels = 2048
		if pixelW > maxShaderPixels || pixelH > maxShaderPixels {
			f := min(float64(maxShaderPixels)/float64(pixelW), float64(maxShaderPixels)/float64(pixelH))
			pixelW = max(1, int(float64(pixelW)*f))
			pixelH = max(1, int(float64(pixelH)*f))
		}
		st := a.shaderStates[sh]
		revision := sh.Revision()
		if st.failed && st.source == src && st.revision == revision && st.pixelW == pixelW && st.pixelH == pixelH {
			return
		}
		need := !st.ready || st.source != src || st.pixelW != pixelW || st.pixelH != pixelH ||
			st.revision != revision || sh.Animating()
		if !need {
			return
		}
		var px, py float32 = -1, -1
		if d.input != nil && d.input.pointerInside {
			rect := absoluteRect(sh)
			if rect.W > 0 && rect.H > 0 {
				px = float32((d.input.cursorX - rect.X) / rect.W)
				py = float32((d.input.cursorY - rect.Y) / rect.H)
			}
		}
		img, err := gpu.RenderShader(src, pixelW, pixelH, float32(b.W), float32(b.H), scale, a.clock.Seconds(), px, py)
		if err != nil {
			a.reportError(fmt.Errorf("ui: shader %s: %w", sh.Base().ID(), err))
			a.shaderStates[sh] = shaderState{ready: true, failed: true, source: src, pixelW: pixelW, pixelH: pixelH, revision: revision}
			return
		}
		sh.SetFrame(img)
		a.shaderStates[sh] = shaderState{ready: true, source: src, pixelW: pixelW, pixelH: pixelH, revision: revision}
		if sh.Animating() {
			animating = true
		}
	})
	for sh := range a.shaderStates {
		if !seen[sh] {
			delete(a.shaderStates, sh)
		}
	}
	return animating
}
