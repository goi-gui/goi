//go:build !nogpu && !js

package ui

import (
	"image"
	"strings"
	"testing"

	_ "github.com/ebitengine/purego"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/render"
)

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func paintFrameForTest(w, h int) *image.RGBA {
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

func shaderGPUFix(t *testing.T, src string) (*App, *Window, *gpuDriver, *render.GPU) {
	t.Helper()
	g, err := render.NewHeadless()
	if err != nil {
		t.Skipf("no headless GPU adapter: %v", err)
	}
	a, win, _ := inputFixture(t, src, 64, 64)
	d := &gpuDriver{gpu: g, pendingScale: 1}
	return a, win, d, g
}

const (
	linearParamSrc = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(goiParams[0].x, 2.0, -0.5, 1.0);
	}`
	linearCopySrc = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let t = textureSample(goiTex0, goiSamp, uv);
		return vec4f(t.r + goiParams[0].x, t.g, t.b, 1.0);
	}`
	linearFinishSrc = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let t = textureSample(goiTex0, goiSamp, uv);
		return vec4f(t.r / 8.0, (t.g + 1.0) / 4.0, (t.b + 1.0) / 2.0, 1.0);
	}`
)

func TestShaderLinearChainUpdatesInOneFrame(t *testing.T) {
	// Child before parent in tree order: dependency order must still win.
	const design = `Window {
		Stack {
			Shader { id: fin width: 32 height: 32 }
			Shader { id: p2 width: 32 height: 32 }
			Shader { id: p1 width: 32 height: 32 }
		}
	}`
	a, win, d, g := shaderGPUFix(t, design)
	defer g.Release()
	p1 := MustByID[*Shader](win, "p1")
	p2 := MustByID[*Shader](win, "p2")
	fin := MustByID[*Shader](win, "fin")
	p1.SetFragment(linearParamSrc)
	p2.SetFragment(linearCopySrc)
	fin.SetFragment(linearFinishSrc)
	p1.SetLinear(true)
	p2.SetLinear(true)
	p1.SetParams(4.0)
	p2.SetParams(0.25)
	p2.SetTextures(p1)
	fin.SetTextures(p2)
	a.loadImages(win.tree)

	if a.syncShaders(d) {
		t.Error("static chain asked for another frame")
	}
	if p1.Data != nil || p1.FrameImage() != nil || p2.FrameImage() != nil {
		t.Fatal("linear stages produced CPU bitmaps")
	}
	if fin.FrameImage() == nil {
		t.Fatal("final SDR stage has no frame")
	}
	check := func(label string, wantR int) {
		t.Helper()
		img := fin.Data
		if img == nil || img.W != 32 || img.H != 32 {
			t.Fatalf("%s: final frame = %+v", label, img)
		}
		px := []byte{img.Pix[0], img.Pix[1], img.Pix[2], img.Pix[3]}
		if absInt(int(px[0])-wantR) > 1 || absInt(int(px[1])-191) > 1 || absInt(int(px[2])-64) > 1 || px[3] != 255 {
			t.Errorf("%s: final pixel = %v, want r=%d g=191 b=64 a=255", label, px, wantR)
		}
	}
	check("initial", 135)

	// Changing the first stage alone must refresh the final frame in one sync.
	p1.SetParams(5.0)
	if a.syncShaders(d) {
		t.Error("param update asked for repeated frames")
	}
	check("after p1.SetParams", 167)

	// A no-op sync renders nothing again.
	f1 := a.shaderStates[p1]
	f2 := a.shaderStates[p2]
	ff := a.shaderStates[fin]
	a.syncShaders(d)
	if a.shaderStates[p1].frame != f1.frame ||
		a.shaderStates[p2].frame != f2.frame ||
		a.shaderStates[fin].frame != ff.frame {
		t.Error("clean chain rendered again")
	}
}

func TestShaderDiamondRendersParentOnceAndDirtiesTransitively(t *testing.T) {
	const design = `Window {
		Stack {
			Shader { id: p width: 24 height: 24 }
			Shader { id: a width: 24 height: 24 }
			Shader { id: b width: 24 height: 24 }
			Shader { id: fin width: 24 height: 24 }
		}
	}`
	a, win, d, g := shaderGPUFix(t, design)
	defer g.Release()
	p := MustByID[*Shader](win, "p")
	sa := MustByID[*Shader](win, "a")
	sb := MustByID[*Shader](win, "b")
	fin := MustByID[*Shader](win, "fin")
	const makeSrc = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(0.25, goiParams[0].x, 0.5, 1.0);
	}`
	const copySrc = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return textureSample(goiTex0, goiSamp, uv);
	}`
	const joinSrc = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		let x = textureSample(goiTex0, goiSamp, uv);
		let y = textureSample(goiTex1, goiSamp, uv);
		return vec4f(x.r + y.r, x.g, x.b, 1.0);
	}`
	p.SetFragment(makeSrc)
	sa.SetFragment(copySrc)
	sb.SetFragment(copySrc)
	fin.SetFragment(joinSrc)
	for _, sh := range []*Shader{p, sa, sb} {
		sh.SetLinear(true)
	}
	p.SetParams(0.5)
	sa.SetTextures(p)
	sb.SetTextures(p)
	fin.SetTextures(sa, sb)
	a.loadImages(win.tree)

	if a.syncShaders(d) {
		t.Error("static diamond asked for repeated frames")
	}
	if got := a.shaderStates[p].frame; got != 1 {
		t.Errorf("shared parent rendered %d times, want 1", got)
	}
	if fin.FrameImage() == nil {
		t.Fatal("final sibling missing frame")
	}

	clearAll(win.tree.Root.Base())
	a.needsFrame = false
	p.SetParams(0.75)
	if !a.needsFrame {
		t.Error("param update did not schedule a frame")
	}
	for name, sh := range map[string]*Shader{"a": sa, "b": sb, "fin": fin} {
		if _, dirty := sh.Base().Dirty(); !dirty {
			t.Errorf("%s was not marked dirty transitively", name)
		}
	}
	a.syncShaders(d)
	if got := a.shaderStates[p].frame; got != 2 {
		t.Errorf("shared parent rendered %d times across two frames, want 2", got)
	}
	if got := fin.Data.Pix[0]; absInt(int(got)-128) > 1 {
		t.Errorf("diamond final red = %d, want ~128", got)
	}
}

func TestShaderCycleReportsErrorSkipsAndRecovers(t *testing.T) {
	const design = `Window {
		Stack {
			Shader { id: a width: 16 height: 16 }
			Shader { id: b width: 16 height: 16 }
		}
	}`
	a, win, d, g := shaderGPUFix(t, design)
	defer g.Release()
	sa := MustByID[*Shader](win, "a")
	sb := MustByID[*Shader](win, "b")
	const src = `@fragment fn fs_main(@location(0) uv: vec2f) -> @location(0) vec4f {
		return vec4f(1.0, 0.0, 0.0, 1.0);
	}`
	sa.SetFragment(src)
	sb.SetFragment(src)
	sa.SetTextures(sb)
	sb.SetTextures(sa)
	var reports []string
	a.OnError = func(err error) { reports = append(reports, err.Error()) }
	a.loadImages(win.tree)

	a.syncShaders(d)
	if len(reports) == 0 {
		t.Fatal("cycle was not reported through App.OnError")
	}
	if !strings.Contains(strings.ToLower(sa.Error), "cycle") || !strings.Contains(strings.ToLower(sb.Error), "cycle") {
		t.Errorf("cycle errors = %q / %q", sa.Error, sb.Error)
	}
	if sa.Data != nil || sb.Data != nil {
		t.Error("cyclic chain was drawn")
	}

	// Removing the cycle clears the errors and renders both cleanly.
	sb.SetTextures(nil)
	reports = nil
	a.syncShaders(d)
	if sa.Error != "" || sb.Error != "" {
		t.Errorf("cycle errors not cleared: %q / %q", sa.Error, sb.Error)
	}
	if sa.FrameImage() == nil || sb.FrameImage() == nil {
		t.Error("recovered shaders did not render")
	}
	for _, r := range reports {
		if strings.Contains(strings.ToLower(r), "cycle") {
			t.Errorf("stale cycle error after recovery: %s", r)
		}
	}
}

func TestShaderLinearProducesNoBitmapOrPaintOps(t *testing.T) {
	const design = `Window { Shader { id: p width: 20 height: 20 } }`
	a, win, d, g := shaderGPUFix(t, design)
	defer g.Release()
	p := MustByID[*Shader](win, "p")
	p.SetFragment(linearParamSrc)
	p.SetLinear(true)
	p.SetParams(2.0)
	a.loadImages(win.tree)
	a.syncShaders(d)

	if p.Data != nil || p.FrameImage() != nil {
		t.Fatalf("linear shader has bitmap data: %+v", p.Data)
	}
	p.SetFrame(paintFrameForTest(4, 4))
	if p.Data != nil || p.FrameImage() != nil {
		t.Error("linear shader accepted a bitmap frame")
	}
	list := &paint.List{Theme: M3LightTheme()}
	list.Build(win.T(), 64, 64)
	for _, op := range list.Ops {
		if op.Kind == paint.Bitmap || op.Kind == paint.Text || op.Kind == paint.Fill {
			t.Errorf("linear shader added paint op %v", op.Kind)
		}
	}
}
