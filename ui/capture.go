package ui

import (
	"fmt"
	"image"
	"math"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/render"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// CaptureOptions controls a window capture.
//
// Scale zero uses the window's current device scale; a positive value renders
// at that logical-to-pixel ratio. Region crops to a rectangle in logical window
// pixels (nil captures the whole window). Transparent clears the offscreen
// target with alpha zero instead of the theme surface. HideDebug omits the FPS
// and inspector overlays from the display list. FullContent asks for the full
// scrollable content where the layout can provide it (currently unsupported;
// use Region for a visible area).
type CaptureOptions struct {
	Scale       float64
	Region      *Rect
	Transparent bool
	HideDebug   bool
	FullContent bool
}

// captureDisplayList builds the window's current display list and returns the
// driver, logical size and scale along with it. Layout is refreshed when it is
// dirty, shaders are synced, and debug overlays follow the arguments.
func (w *Window) captureDisplayList(opt CaptureOptions) (*paint.List, *gpuDriver, float64, float64, float32, error) {
	if w == nil || w.app == nil || w.tree == nil || w.tree.Root == nil {
		return nil, nil, 0, 0, 0, fmt.Errorf("ui: screenshot needs a window")
	}
	a := w.app
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil || d.win == nil {
		return nil, nil, 0, 0, 0, fmt.Errorf("ui: screenshot needs a live window")
	}
	lw, lh := d.windowLogicalW(), d.windowLogicalH()
	scale := maxScale(d.pendingScale)
	if opt.Scale > 0 {
		scale = float32(opt.Scale)
	}
	if lw <= 0 || lh <= 0 || d.pendingW <= 0 || d.pendingH <= 0 {
		return nil, nil, 0, 0, 0, fmt.Errorf("ui: window has no size yet")
	}
	if kind, dirty := w.tree.Root.Base().Dirty(); dirty && kind == tree.DirtyLayout {
		d.engine.Layout(w.tree.Root, lw, lh)
		w.tree.ApplyAutoScroll()
		markAll(w.tree.Root.Base(), tree.DirtyPaint)
	}
	// Full content expands the layout height by the largest vertical scroll
	// overflow, captures that taller window, then restores the live window
	// layout. This covers the common full-window scroll page; nested fixed-height
	// scrollers still capture their visible viewport.
	originalH := lh
	if opt.FullContent {
		extra := 0.0
		w.tree.WalkVisible(func(n tree.Node) {
			if m := n.Base().ScrollMaxFor(tree.AxisY); m > extra {
				extra = m
			}
		})
		if extra > 0 {
			fullH := lh + extra + 1
			d.engine.Layout(w.tree.Root, lw, fullH)
			w.tree.ApplyAutoScroll()
			lh = fullH
			markAll(w.tree.Root.Base(), tree.DirtyPaint)
		}
	}
	a.syncShaders(d)
	a.syncModels(d)
	list := paint.List{
		Theme:         a.displayTheme(w),
		ReducedMotion: a.reducedMotion,
		Clock:         a.clock,
		Scale:         scale,
		ShowFPS:       a.showFPS && !opt.HideDebug,
		FPS:           d.fps,
		Inspector:     a.showInspector && !opt.HideDebug,
		Measure:       d.list.Measure,
		MeasureFamily: d.list.MeasureFamily,
		Transparent:   opt.Transparent,
	}
	list.Build(w.tree, lw, lh)
	if lh != originalH {
		d.engine.Layout(w.tree.Root, lw, originalH)
		w.tree.ApplyAutoScroll()
		markAll(w.tree.Root.Base(), tree.DirtyLayout)
		a.markDirty(tree.DirtyLayout)
	}
	return &list, d, lw, lh, scale, nil
}

// Capture renders the window with opt. It is the flexible form of Screenshot;
// call it on the UI goroutine. Like Screenshot it needs a GPU adapter and a
// live window.
func (w *Window) Capture(opt CaptureOptions) (*image.RGBA, error) {
	list, _, lw, lh, scale, err := w.captureDisplayList(opt)
	if err != nil {
		return nil, err
	}
	a := w.app
	var setupErr error
	report := func(err error) {
		if setupErr == nil {
			setupErr = err
		}
	}
	g, err := render.NewHeadlessWith(func(lib *text.Library) error {
		a.registerFontsOn(lib, report)
		return setupErr
	})
	if err != nil {
		return nil, fmt.Errorf("ui: screenshot: %w", err)
	}
	defer g.Release()
	pixelW := int(math.Round(lw * float64(scale)))
	pixelH := int(math.Round(lh * float64(scale)))
	if pixelW < 1 {
		pixelW = 1
	}
	if pixelH < 1 {
		pixelH = 1
	}
	img, err := g.RenderOffscreen(list, pixelW, pixelH, scale)
	if err != nil {
		return nil, fmt.Errorf("ui: screenshot: %w", err)
	}
	if opt.Region == nil {
		return img, nil
	}
	r := *opt.Region
	x0 := int(math.Round(r.X * float64(scale)))
	y0 := int(math.Round(r.Y * float64(scale)))
	x1 := int(math.Round((r.X + r.W) * float64(scale)))
	y1 := int(math.Round((r.Y + r.H) * float64(scale)))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > pixelW {
		x1 = pixelW
	}
	if y1 > pixelH {
		y1 = pixelH
	}
	if x1 <= x0 || y1 <= y0 {
		return nil, fmt.Errorf("ui: capture region is outside the window")
	}
	out := image.NewRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	for y := y0; y < y1; y++ {
		copy(out.Pix[(y-y0)*out.Stride:(y-y0)*out.Stride+(x1-x0)*4], img.Pix[y*img.Stride+x0*4:y*img.Stride+x1*4])
	}
	return out, nil
}

// Screenshot renders the window's current tree to an RGBA image at its device
// scale. It builds the display list from the live tree, so a property changed
// just before the call is in the picture even if the next frame has not run
// yet. Call it on the UI goroutine, from Bind, an event handler or App.Post.
//
// Like the window, the screenshot needs a GPU adapter: it renders offscreen
// with goi's own pipelines and the app's registered fonts. A platform without
// a GPU adapter (or a test without a live window) returns an error.
func (w *Window) Screenshot() (*image.RGBA, error) {
	return w.Capture(CaptureOptions{})
}
