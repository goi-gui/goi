package ui

import (
	"errors"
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
	hdr            bool
	exposure       float64
	toneMap        string
	resolution     float64
	vertex         string
	textures       int
	frame          uint64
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
		resScale := sh.ResolutionScale()
		pixelW := max(1, int(math.Ceil(b.W*float64(scale)*resScale)))
		pixelH := max(1, int(math.Ceil(b.H*float64(scale)*resScale)))
		const maxShaderPixels = 2048
		if pixelW > maxShaderPixels || pixelH > maxShaderPixels {
			f := min(float64(maxShaderPixels)/float64(pixelW), float64(maxShaderPixels)/float64(pixelH))
			pixelW = max(1, int(float64(pixelW)*f))
			pixelH = max(1, int(float64(pixelH)*f))
		}
		st := a.shaderStates[sh]
		revision := sh.Revision()
		hdr := sh.HDR.Get()
		exposure := sh.Exposure.Get()
		toneMap := sh.ToneMap.Get()
		if toneMap == "" {
			toneMap = "aces"
		}
		vertex := sh.VertexSource()
		texData := sh.Textures()
		if st.failed && st.source == src && st.revision == revision && st.pixelW == pixelW && st.pixelH == pixelH &&
			st.hdr == hdr && st.exposure == exposure && st.toneMap == toneMap &&
			st.resolution == resScale && st.vertex == vertex && st.textures == len(texData) {
			return
		}
		need := !st.ready || st.source != src || st.pixelW != pixelW || st.pixelH != pixelH ||
			st.revision != revision || st.hdr != hdr || st.exposure != exposure || st.toneMap != toneMap ||
			st.resolution != resScale || st.vertex != vertex || st.textures != len(texData) || sh.Animating()
		if !need {
			return
		}
		st.frame++
		var px, py float32 = -1, -1
		if d.input != nil && d.input.pointerInside {
			rect := absoluteRect(sh)
			if rect.W > 0 && rect.H > 0 {
				px = float32((d.input.cursorX - rect.X) / rect.W)
				py = float32((d.input.cursorY - rect.Y) / rect.H)
			}
		}
		opts := render.ShaderRenderOptions{
			HDR: hdr, Exposure: exposure, ToneMap: toneMap,
			Frame: st.frame, Vertex: vertex, Textures: texData,
			Touch: d.input != nil && d.input.pressed != nil,
		}
		theme := a.displayTheme(a.win)
		if theme != nil {
			cols := [4]uint32{theme.Colors.Primary, theme.Colors.Secondary, theme.Colors.Tertiary, theme.Colors.Surface}
			for i, c := range cols {
				opts.Palette[i] = [4]float32{
					float32((c>>24)&255) / 255, float32((c>>16)&255) / 255,
					float32((c>>8)&255) / 255, float32(c&255) / 255,
				}
			}
		}
		frame, err := gpu.RenderShaderEx(src, pixelW, pixelH, float32(b.W), float32(b.H), scale, a.clock.Seconds(), px, py, opts)
		if err != nil {
			a.reportError(fmt.Errorf("ui: shader %s: %w", sh.Base().ID(), err))
			sh.SetError(err.Error())
			a.shaderStates[sh] = shaderState{ready: true, failed: true, source: src, pixelW: pixelW, pixelH: pixelH, revision: revision,
				hdr: hdr, exposure: exposure, toneMap: toneMap, resolution: resScale, vertex: vertex, textures: len(texData), frame: st.frame}
			return
		}
		sh.SetError("")
		sh.SetFrame(frame)
		a.shaderStates[sh] = shaderState{ready: true, source: src, pixelW: pixelW, pixelH: pixelH, revision: revision,
			hdr: hdr, exposure: exposure, toneMap: toneMap, resolution: resScale, vertex: vertex, textures: len(texData), frame: st.frame}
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

// RunCompute dispatches a WGSL compute shader on the window's GPU using the
// renderer's storage-buffer helper. source is prefixed with goiInput and
// goiOutput array<f32> bindings and must define @compute fn main. It is for
// GPU post-processing chains; call it on the UI goroutine or from a goroutine
// serialized by the app (the GPU queue is not thread-safe).
func (a *App) RunCompute(source string, input []float32, outputLen int) ([]float32, error) {
	if a == nil || a.driver == nil {
		return nil, errors.New("ui: compute needs a live window")
	}
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil {
		return nil, errors.New("ui: compute needs a live window")
	}
	gpu, ok := d.gpu.(*render.GPU)
	if !ok || gpu == nil {
		return nil, errors.New("ui: compute renderer unavailable")
	}
	return gpu.RunCompute(source, input, outputLen, 0, 1, 1)
}

// ImageAtlasSize reports the current bitmap atlas dimensions (width, height),
// packed region count and packed pixel count for memory monitoring.
func (a *App) ImageAtlasStats() (width, height, regions, packedPixels int) {
	if a == nil || a.driver == nil {
		return 0, 0, 0, 0
	}
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil {
		return 0, 0, 0, 0
	}
	gpu, ok := d.gpu.(*render.GPU)
	if !ok || gpu == nil {
		return 0, 0, 0, 0
	}
	return gpu.ImageAtlasStats()
}
