package ui

import (
	"fmt"
	"image"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/render"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// Screenshot renders the window's current tree to an RGBA image at its device
// scale. It builds the display list from the live tree, so a property changed
// just before the call is in the picture even if the next frame has not run
// yet. Call it on the UI goroutine, from Bind, an event handler or App.Post.
//
// Like the window, the screenshot needs a GPU adapter: it renders offscreen
// with goi's own pipelines and the app's registered fonts. A platform without
// a GPU adapter (or a test without a live window) returns an error.
func (w *Window) Screenshot() (*image.RGBA, error) {
	if w == nil || w.app == nil || w.tree == nil || w.tree.Root == nil {
		return nil, fmt.Errorf("ui: screenshot needs a window")
	}
	a := w.app
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil || d.win == nil {
		return nil, fmt.Errorf("ui: screenshot needs a live window")
	}
	lw, lh := d.windowLogicalW(), d.windowLogicalH()
	scale := maxScale(d.pendingScale)
	if lw <= 0 || lh <= 0 || d.pendingW <= 0 || d.pendingH <= 0 {
		return nil, fmt.Errorf("ui: window has no size yet")
	}
	if kind, dirty := w.tree.Root.Base().Dirty(); dirty && kind == tree.DirtyLayout {
		d.engine.Layout(w.tree.Root, lw, lh)
		w.tree.ApplyAutoScroll()
		markAll(w.tree.Root.Base(), tree.DirtyPaint)
	}
	a.syncShaders(d)
	list := paint.List{
		Theme:         a.displayTheme(w),
		ReducedMotion: a.reducedMotion,
		Clock:         a.clock,
		Scale:         scale,
		ShowFPS:       a.showFPS,
		FPS:           d.fps,
		Inspector:     a.showInspector,
		Measure:       d.list.Measure,
		MeasureFamily: d.list.MeasureFamily,
	}
	list.Build(w.tree, lw, lh)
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
	img, err := g.RenderOffscreen(&list, d.pendingW, d.pendingH, scale)
	if err != nil {
		return nil, fmt.Errorf("ui: screenshot: %w", err)
	}
	return img, nil
}
