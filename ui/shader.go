package ui

import (
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/goi-gui/goi/internal/img"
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
	linear         bool
	resolution     float64
	vertex         string
	textures       int
	frame          uint64
	graphErr       string
	output         *render.ShaderOutput
	wasReferenced  bool
}

func (a *App) releaseShaderStates() {
	for _, st := range a.shaderStates {
		if st.output != nil {
			st.output.Release()
		}
	}
	a.shaderStates = nil
}

// shaderCyclicNodes returns the nodes that sit on a dependency cycle, using
// Tarjan's strongly connected components (a self-edge counts as a cycle too).
func shaderCyclicNodes(nodes []*tree.Shader, deps map[*tree.Shader][]*tree.Shader) map[*tree.Shader]bool {
	index := 0
	indices := map[*tree.Shader]int{}
	low := map[*tree.Shader]int{}
	onStack := map[*tree.Shader]bool{}
	var stack []*tree.Shader
	cyclic := map[*tree.Shader]bool{}
	var strong func(*tree.Shader)
	strong = func(v *tree.Shader) {
		indices[v] = index
		low[v] = index
		index++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range deps[v] {
			if _, ok := indices[w]; !ok {
				strong(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if onStack[w] && indices[w] < low[v] {
				low[v] = indices[w]
			}
		}
		if low[v] != indices[v] {
			return
		}
		var comp []*tree.Shader
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			comp = append(comp, w)
			if w == v {
				break
			}
		}
		if len(comp) > 1 {
			for _, w := range comp {
				cyclic[w] = true
			}
			return
		}
		for _, w := range deps[v] {
			if w == v {
				cyclic[v] = true
				break
			}
		}
	}
	for _, sh := range nodes {
		if _, ok := indices[sh]; !ok {
			strong(sh)
		}
	}
	return cyclic
}

// syncShaders renders dynamic Shader nodes at their laid-out box and reports
// whether any of them wants another frame. It runs before the display list is
// built, on the UI goroutine, so the bitmap ops in that frame carry the latest
// pixels. The shader output is capped at 2048 pixels on its longer side; larger
// boxes downsample instead of allocating huge readback buffers.
//
// Visible shaders are processed in dependency order (parents before children),
// each at most once per UI frame. Linear shaders render into stored RGBA16Float
// targets that consumers sample directly; cycles are reported and skipped.
func (a *App) syncShaders(d *gpuDriver) bool {
	if a.win == nil || a.win.tree == nil || d == nil {
		return false
	}
	gpu, ok := d.gpu.(*render.GPU)
	if !ok || gpu == nil {
		return false
	}
	if !a.hasShaders {
		if len(a.shaderStates) > 0 {
			a.releaseShaderStates()
		}
		gpu.RetainShaderTextures(nil)
		return false
	}
	if a.shaderStates == nil {
		a.shaderStates = map[*tree.Shader]shaderState{}
	}
	var nodes []*tree.Shader
	seen := make(map[*tree.Shader]bool)
	a.win.tree.WalkVisible(func(n tree.Node) {
		sh, ok := n.(*tree.Shader)
		if !ok || seen[sh] {
			return
		}
		seen[sh] = true
		nodes = append(nodes, sh)
	})
	for sh, st := range a.shaderStates {
		if !seen[sh] {
			if st.output != nil {
				st.output.Release()
			}
			delete(a.shaderStates, sh)
		}
	}

	// Build the dependency DAG among visible shaders and count references so
	// linear targets nobody consumes can be released.
	deps := make(map[*tree.Shader][]*tree.Shader)
	children := make(map[*tree.Shader][]*tree.Shader)
	refCount := make(map[*tree.Shader]int)
	missingDep := make(map[*tree.Shader]bool)
	rawInputs := make(map[*tree.Shader][]tree.ShaderInput, len(nodes))
	for _, sh := range nodes {
		inputs := sh.Inputs()
		rawInputs[sh] = inputs
		depSeen := map[*tree.Shader]bool{}
		for _, in := range inputs {
			p := in.Shader
			if p == nil {
				continue
			}
			if !seen[p] {
				missingDep[sh] = true
				continue
			}
			refCount[p]++
			if depSeen[p] {
				continue
			}
			depSeen[p] = true
			deps[sh] = append(deps[sh], p)
			children[p] = append(children[p], sh)
		}
	}

	cyclic := shaderCyclicNodes(nodes, deps)
	indeg := make(map[*tree.Shader]int, len(nodes))
	for _, sh := range nodes {
		indeg[sh] = len(deps[sh])
	}
	queue := make([]*tree.Shader, 0, len(nodes))
	for _, sh := range nodes {
		if indeg[sh] == 0 {
			queue = append(queue, sh)
		}
	}
	order := make([]*tree.Shader, 0, len(nodes))
	for len(queue) > 0 {
		sh := queue[0]
		queue = queue[1:]
		order = append(order, sh)
		for _, c := range children[sh] {
			indeg[c]--
			if indeg[c] == 0 {
				queue = append(queue, c)
			}
		}
	}
	ordered := make(map[*tree.Shader]bool, len(order))
	for _, sh := range order {
		ordered[sh] = true
	}
	for _, sh := range nodes {
		if ordered[sh] {
			continue
		}
		st := a.shaderStates[sh]
		msg := "shader dependency cycle"
		if !cyclic[sh] {
			msg = "shader depends on a dependency cycle"
		}
		if st.graphErr != msg {
			st.graphErr = msg
			sh.SetError(msg)
			a.reportError(fmt.Errorf("ui: shader %s: %s", sh.Base().ID(), msg))
			a.shaderStates[sh] = st
		}
	}

	// Release linear targets whose last consumer detached while the node stays.
	for _, sh := range nodes {
		if !sh.Linear() {
			continue
		}
		st := a.shaderStates[sh]
		if refCount[sh] > 0 {
			st.wasReferenced = true
			a.shaderStates[sh] = st
			continue
		}
		if st.wasReferenced {
			if st.output != nil {
				st.output.Release()
				st.output = nil
			}
			st.ready = false
			st.wasReferenced = false
			a.shaderStates[sh] = st
		}
	}

	animating := false
	changed := map[*tree.Shader]bool{}
	scale := maxScale(d.pendingScale)
	for _, sh := range order {
		st := a.shaderStates[sh]
		if st.graphErr != "" {
			st.graphErr = ""
			st.failed = false
			st.ready = false
			sh.SetError("")
		}
		src := sh.Fragment()
		if src == "" {
			had := st.output != nil || sh.Data != nil || st.ready
			if st.output != nil {
				st.output.Release()
				st.output = nil
			}
			sh.SetFrame(nil)
			st.ready = false
			st.failed = false
			st.source = ""
			st.linear = sh.Linear()
			a.shaderStates[sh] = st
			if had {
				changed[sh] = true
			}
			continue
		}
		b := sh.Bounds()
		if b.W <= 0 || b.H <= 0 {
			a.shaderStates[sh] = st
			continue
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
		linear := sh.Linear()
		hdr := sh.HDR.Get()
		exposure := sh.Exposure.Get()
		toneMap := sh.ToneMap.Get()
		if toneMap == "" {
			toneMap = "aces"
		}
		if linear {
			hdr = false
			exposure = 0
			toneMap = ""
		}
		revision := sh.Revision()
		vertex := sh.VertexSource()
		inputs := rawInputs[sh]
		texCount := len(inputs)
		if st.failed && st.source == src && st.revision == revision && st.pixelW == pixelW && st.pixelH == pixelH &&
			st.hdr == hdr && st.exposure == exposure && st.toneMap == toneMap && st.linear == linear &&
			st.resolution == resScale && st.vertex == vertex && st.textures == texCount {
			a.shaderStates[sh] = st
			continue
		}
		need := !st.ready || st.source != src || st.pixelW != pixelW || st.pixelH != pixelH ||
			st.revision != revision || st.hdr != hdr || st.exposure != exposure || st.toneMap != toneMap ||
			st.linear != linear || st.resolution != resScale || st.vertex != vertex || st.textures != texCount ||
			sh.Animating() || missingDep[sh] || (linear && st.output == nil)
		if !need {
			for _, p := range deps[sh] {
				if changed[p] {
					need = true
					break
				}
			}
		}
		if !need {
			a.shaderStates[sh] = st
			continue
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
			Frame: st.frame, Vertex: vertex,
			Touch: d.input != nil && d.input.pressed != nil,
		}
		copy(opts.Params[:], sh.Params())
		resolved := make([]render.ShaderInput, 0, len(inputs))
		for _, in := range inputs {
			var ri render.ShaderInput
			if in.Shader != nil {
				p := in.Shader
				if seen[p] {
					pst := a.shaderStates[p]
					if p.Linear() {
						if pst.output != nil {
							ri.Output = pst.output
						}
					} else if p.Data != nil {
						ri.Data = p.Data
					}
				}
			} else if in.Data != nil {
				ri.Data = in.Data
			}
			resolved = append(resolved, ri)
		}
		opts.Inputs = resolved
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
		var frame *image.RGBA
		var err error
		if linear {
			if st.output == nil {
				st.output = gpu.NewShaderOutput()
			}
			if st.output == nil {
				err = errors.New("render: shader output unavailable")
			} else {
				err = gpu.RenderShaderLinear(st.output, src, pixelW, pixelH, float32(b.W), float32(b.H), scale, a.clock.Seconds(), px, py, opts)
			}
		} else {
			if st.output != nil {
				st.output.Release()
				st.output = nil
			}
			frame, err = gpu.RenderShaderEx(src, pixelW, pixelH, float32(b.W), float32(b.H), scale, a.clock.Seconds(), px, py, opts)
		}
		if err != nil {
			a.reportError(fmt.Errorf("ui: shader %s: %w", sh.Base().ID(), err))
			sh.SetError(err.Error())
			st.ready = true
			st.failed = true
			st.source = src
			st.pixelW = pixelW
			st.pixelH = pixelH
			st.revision = revision
			st.hdr = hdr
			st.exposure = exposure
			st.toneMap = toneMap
			st.linear = linear
			st.resolution = resScale
			st.vertex = vertex
			st.textures = texCount
			a.shaderStates[sh] = st
			continue
		}
		sh.SetError("")
		if !linear {
			sh.SetFrame(frame)
		}
		st.ready = true
		st.failed = false
		st.source = src
		st.pixelW = pixelW
		st.pixelH = pixelH
		st.revision = revision
		st.hdr = hdr
		st.exposure = exposure
		st.toneMap = toneMap
		st.linear = linear
		st.resolution = resScale
		st.vertex = vertex
		st.textures = texCount
		a.shaderStates[sh] = st
		changed[sh] = true
		if sh.Animating() {
			animating = true
		}
	}

	// Keep only image/bitmap inputs that are still referenced by a visible
	// shader; removed parents and replaced input images release their uploads.
	retain := map[*img.Data]bool{}
	for _, sh := range nodes {
		for _, in := range rawInputs[sh] {
			if in.Shader != nil {
				if seen[in.Shader] && !in.Shader.Linear() && in.Shader.Data != nil {
					retain[in.Shader.Data] = true
				}
			} else if in.Data != nil {
				retain[in.Data] = true
			}
		}
	}
	gpu.RetainShaderTextures(retain)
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
