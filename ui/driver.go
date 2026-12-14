package ui

import (
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/render"
	"github.com/goi-gui/goi/internal/tree"
)

// gpuDriver is the SDL3 + WebGPU event loop. It runs on the main goroutine.
type gpuDriver struct {
	app    *App
	win    *platform.Window
	gpu    render.Renderer
	list   paint.List
	engine *layout.Engine
	// kind is the surface the renderer draws into. Android shrinks it for the
	// keyboard behind SDL's back, so a size change there needs a new surface.
	kind  render.TargetKind
	input *interactor
	// barStatusLight and barNavLight are the last icon choices (-1 unknown), and
	// barIconsAt when they were made, so a scrolling backdrop does not flicker.
	barStatusLight int
	barNavLight    int
	barIconsAt     time.Time
	// imeNow is how much of the window the keyboard takes, in logical pixels, as
	// the design eases towards the reported height, and imeVel how fast that is
	// changing: the spring that keeps the design with the keyboard.
	imeNow, imeVel float64

	stopped atomic.Bool
	closing bool

	pendingW, pendingH int
	pendingScale       float32
	resized            bool

	// lastTick drives the animations (ripples), which run on wall-clock time.
	lastTick time.Time

	// Frame rate for the overlay: only drawn frames count, so the number is the
	// paint rate and not the loop's wakeups.
	fps    int
	frames int
	fpsAt  time.Time
	// frameAt is the deadline of the next paced frame, from App.MaxFPS.
	frameAt time.Time
}

func (a *App) initPlatform() error {
	if err := platform.Init(); err != nil {
		return fmt.Errorf("ui: %w", err)
	}
	return nil
}

// initWindow creates the native window, the renderer and the input handler.
func (a *App) initWindow(w *Window) error {
	// A WebView needs GTK's Wayland display before SDL starts its video
	// subsystem, so the two libraries share one wl_display. A design without one
	// never loads GTK or WebKitGTK.
	if treeHasWebview(w.tree) {
		if err := platform.InitWebview(); err != nil {
			a.reportError(fmt.Errorf("ui: web view: %w", err))
		}
	}
	if err := platform.StartVideo(); err != nil {
		return fmt.Errorf("ui: start video: %w", err)
	}
	restore := a.restoreWindowState
	a.restoreWindowState = nil
	if restore != nil {
		fitted := fitWindowState(*restore, platformScreenRects(platform.DisplayAreas()))
		restore = &fitted
		if fitted.W > 0 && fitted.H > 0 {
			w.width, w.height = fitted.W, fitted.H
		}
	}
	// A custom title bar means the platform draws no decorations of its own.
	pw, err := platform.New(w.title, w.width, w.height, w.tree.Root.TitleBar.Get() != "custom")
	if err != nil {
		return fmt.Errorf("ui: create window: %w", err)
	}
	// Adopt the size the window actually got. On Wayland that is the
	// compositor's first configure, which platform.New has already waited for;
	// layout starts from this, never from a requested constant.
	if lw, lh := pw.LogicalSize(); lw >= 1 && lh >= 1 {
		w.width, w.height = int(math.Round(lw)), int(math.Round(lh))
	} else {
		pw.Destroy()
		w.width, w.height = 1024, 768
		pw, err = platform.New(w.title, w.width, w.height, w.tree.Root.TitleBar.Get() != "custom")
		if err != nil {
			return fmt.Errorf("ui: create window: %w", err)
		}
	}
	if restore != nil {
		pw.RestoreGeometry(restore.X, restore.Y, restore.W, restore.H)
		if restore.W > 0 && restore.H > 0 {
			w.width, w.height = restore.W, restore.H
		}
		if restore.Maximized && !w.tree.Root.Maximized.Written() {
			w.tree.Root.Maximized.Set(true)
		}
	}
	display, handle, kind, err := pw.SurfaceHandles()
	if err != nil {
		pw.Destroy()
		return fmt.Errorf("ui: %w", err)
	}
	gpu, err := render.NewGPU(display, handle, render.TargetKind(kind))
	if err != nil {
		pw.Destroy()
		return fmt.Errorf("ui: %w", err)
	}
	if !a.vsync {
		// The surface is configured on the first frame, so this only has to set
		// the mode before that happens.
		if err := gpu.SetVSync(false); err != nil {
			a.reportError(err)
		}
	}
	if a.msaa > 0 {
		if err := gpu.SetSamples(a.msaa); err != nil {
			a.reportError(err)
		}
	}
	// Families the app loaded before this window existed.
	if lib, ok := render.FontLibrary(gpu); ok {
		for name, data := range a.fonts {
			if err := lib.RegisterFamily(name, data); err != nil {
				a.reportError(err)
			}
		}
		for name, faces := range a.fontFaces {
			for _, face := range faces {
				if err := lib.RegisterFamilyFaceAt(name, face.weight, face.italic, face.data, face.index); err != nil && !face.system {
					a.reportError(err)
				}
			}
		}
		for name, variables := range a.fontVariables {
			loaded := false
			for _, variable := range variables {
				if err := lib.RegisterVariableFamilyAt(name, variable.data, variable.index, variable.axes); err != nil {
					if !variable.system {
						a.reportError(err)
					}
					continue
				}
				loaded = true
			}
			if !loaded {
				delete(a.fontVariables, name)
			}
		}
	}
	meas := textMeasurer{lib: gpu.Text()}
	// A family a Go setter names after the window is up is not in the design,
	// so the library asks for it when the face is first needed. The design's
	// own families were resolved before the window was created.
	if meas.lib != nil {
		meas.lib.SetFamilyResolver(a.resolveSystemFamily)
	}
	d := &gpuDriver{
		app:            a,
		win:            pw,
		gpu:            gpu,
		kind:           render.TargetKind(kind),
		barStatusLight: barIconsUnread,
		barNavLight:    barIconsUnread,
		engine:         layout.New(meas),
	}
	d.list.Measure = func(s string, size float64, weight int) float64 {
		w, _ := meas.MeasureWeight(s, size, weight)
		return w
	}
	d.list.MeasureFamily = func(s string, size float64, weight int, family string) float64 {
		w, _ := meas.MeasureFamily(s, size, weight, family)
		return w
	}
	d.list.Theme = themeFor(w)
	d.lastTick = time.Now()
	d.fpsAt = time.Now()
	d.input = &interactor{app: a, tree: w.tree, measure: d.list.Measure, setCursor: pw.SetCursor, open: OpenLink}
	// A design that draws its own title bar also owns the window edges, so the
	// platform asks us what each press means: drag, resize or a normal click.
	if w.tree.Root.TitleBar.Get() == "custom" {
		d.input.resizeEdges = true
		pw.SetHitTest(d.input.chromeHitTest)
	}
	pw.SetInput(d.input)
	a.driver = d
	// The window properties must hold from the first frame: a design that asks
	// for a minimum larger than its start size is resized here, before layout.
	a.chrome = chromeOf(w)
	a.applyChrome(pw, a.chrome)
	// The language is a startup read; a locale change event updates it.
	w.tree.SetSystemLanguage(systemLanguage())

	fw, fh := pw.FramebufferSize()
	d.pendingW, d.pendingH, d.pendingScale = fw, fh, pw.Scale()
	d.resized = true
	// The first frame must lay out even though nothing has changed yet.
	w.tree.Root.Base().MarkDirty(tree.DirtyLayout)
	a.needsFrame = true
	return nil
}

func (d *gpuDriver) run(frame func()) error {
	defer d.close()
	for {
		if d.stopped.Load() || d.win.ShouldClose() {
			return nil
		}
		d.win.PollEvents()
		if d.app.paused {
			// A phone took the surface away. The loop keeps polling so the
			// return is seen, but there is nothing to draw into. A published
			// media session still needs its clock and its lock-screen commands,
			// so tick the audio player without painting.
			if d.app.hasMediaSession() {
				d.app.tickMedia(0.2)
				d.app.syncMediaSession()
				d.win.WaitEventsTimeout(200 * time.Millisecond)
				continue
			}
			d.win.WaitEventsTimeout(500 * time.Millisecond)
			continue
		}
		pumpWebviews := platform.PumpWebviews()
		start := time.Now()
		frame()
		// Only block when there is nothing left to draw: that is what keeps an
		// idle app at ~0% CPU. A pending animation sleep is bounded by its next
		// frame, so the loop wakes once per frame the clip actually shows
		// rather than once per display refresh.
		if !d.app.needsFrame {
			// Closing wakes the loop with an event, which PollEvents has already
			// taken; without this check the wait below would sleep through it.
			if d.win.ShouldClose() {
				return nil
			}
			switch {
			case d.app.animWait > 0:
				d.win.WaitEventsTimeout(d.app.animWait)
			case d.app.hasWebviews && pumpWebviews:
				// WebKit renders on GTK's loop, which this goroutine advances.
				// A loading page needs a fast poll; a settled one only needs
				// the loop kept alive, which a slow poll does for far less CPU.
				wait := 50 * time.Millisecond
				if platform.WebviewsLoading() {
					wait = 16 * time.Millisecond
				}
				d.win.WaitEventsTimeout(wait)
			default:
				d.win.WaitEvents()
			}
			d.frameAt = time.Time{}
			continue
		}
		paceFrame(d, start)
	}
}

// pace holds the loop to App.MaxFPS. The deadline is absolute, so a late frame
// is caught up on the next one instead of adding its lateness to every frame.
// With vsync on, a period shorter than the refresh never sleeps: acquire is
// already the pacer.
func (d *gpuDriver) pace(start time.Time) {
	limit := d.app.maxFPS
	if limit <= 0 {
		return
	}
	period := time.Second / time.Duration(limit)
	if d.frameAt.IsZero() || start.Sub(d.frameAt) > 4*period {
		d.frameAt = start
	}
	d.frameAt = d.frameAt.Add(period)
	if wait := time.Until(d.frameAt); wait > 0 {
		time.Sleep(wait)
	}
}

func (d *gpuDriver) wake() { platform.PostEmptyEvent() }

func (d *gpuDriver) quit() {
	d.stopped.Store(true)
	platform.PostEmptyEvent()
}

func (d *gpuDriver) close() {
	if d.closing {
		return
	}
	d.closing = true
	if d.app.watcher != nil {
		d.app.watcher.Close()
		d.app.watcher = nil
	}
	d.app.closeWebviews()
	// Audio streams are SDL objects: destroying one after SDL_Quit frees
	// memory SDL has already torn down. Run's close happens before App.Close,
	// so the players go here and Close's second call finds none.
	d.app.closeMedia()
	if d.gpu != nil {
		d.gpu.Release()
		d.gpu = nil
	}
	if d.win != nil {
		if d.app != nil && d.app.windowStateName != "" {
			x, y, w, h, max := d.win.Geometry()
			if w > 0 && h > 0 {
				if err := saveSavedWindowState(d.app.windowStateName, savedWindowState{
					X: x, Y: y, W: w, H: h, Maximized: max,
				}); err != nil {
					d.app.reportError(fmt.Errorf("ui: save window state: %w", err))
				}
			}
		}
		d.win.Destroy()
		d.win = nil
	}
	platform.Terminate()
}

// frame is one loop iteration: posted work, then layout and paint only when
// something is dirty, then a single draw.
func (a *App) frame() {
	a.drainPosted()
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil || a.win == nil {
		return
	}

	// A back request arrives from the activity through ui.RequestBack; it runs
	// here, where the rest of the input does.
	if backRequested.Swap(false) && d.input != nil {
		d.input.back()
	}
	if imeHidden.Swap(false) && d.input != nil {
		d.input.blurField()
	}

	// Android hands back a new ANativeWindow when the app returns from the
	// background, and everything drawn into the old one is gone. Rebinding is
	// cheap and happens once per surface, so it is checked every frame.
	if d.win.TakeSurfaceChange() {
		display, handle, kind, err := d.win.SurfaceHandles()
		if err != nil {
			a.reportError(err)
		} else if err := d.gpu.RebindSurface(display, handle, render.TargetKind(kind)); err != nil {
			a.reportError(err)
		}
		// The new surface has no image yet, so this frame has to draw.
		a.needsFrame = true
	}

	// SDL reports the window rather than the surface, so a size change can arrive
	// with no event at all. Reading the framebuffer every frame keeps the
	// swapchain the size of the surface; without it the presented image is
	// stretched to a size the renderer never adopted.
	if fw, fh := d.win.FramebufferSize(); fw > 0 && fh > 0 && (fw != d.pendingW || fh != d.pendingH) {
		// Through the input path, so the tree lays out again for the new size:
		// a resize the renderer adopts alone leaves the design at the old one.
		if d.input != nil {
			d.input.Resize(fw, fh, d.win.Scale())
		} else {
			d.pendingW, d.pendingH, d.pendingScale = fw, fh, d.win.Scale()
			d.resized = true
		}
	}

	// The system bars a phone sits under, in logical pixels: a design pads with
	// them when it does not want to draw under them. A platform without bars
	// reports zero, so the layout only hears about a real change.
	if a.win.tree.Root != nil {
		scale := float64(maxScale(d.pendingScale))
		left, top, right, bottom := platform.SystemInsets()
		if a.win.tree.Root.SetInsets(left/scale, top/scale, right/scale, bottom/scale) {
			a.win.tree.Root.Base().MarkDirty(tree.DirtyLayout)
			a.needsFrame = true
		}
	}

	// Store watchers run here, before layout: a value one of them writes lands
	// in this frame, and a frame that wrote three fields calls each watcher once.
	if a.win.tree != nil {
		if err := a.win.tree.DrainWatch(); err != nil {
			a.reportError(err)
		}
	}
	// Setup effects run next, on the same frame and before layout, so a value
	// one of them writes is in this frame's paint.
	if a.setupPump != nil {
		if err := a.setupPump(); err != nil {
			a.reportError(err)
		}
	}

	if d.resized {
		d.resized = false
		logg().Debug(logCtx, "ui: framebuffer", "width", d.pendingW, "height", d.pendingH, "scale", d.pendingScale)
		if err := d.gpu.Resize(d.pendingW, d.pendingH, d.pendingScale); err != nil {
			a.reportError(err)
			return
		}
		// Window.Size is logical, the surface is in pixels; the scale is what
		// keeps a high-DPI resize from reporting twice the real size.
		scale := maxScale(d.pendingScale)
		a.win.width = int(float64(d.pendingW) / float64(scale))
		a.win.height = int(float64(d.pendingH) / float64(scale))
		logg().Debug(logCtx, "ui: logical", "width", a.win.width, "height", a.win.height)
		// A phone resizes the surface for the keyboard behind SDL's back, and a
		// reconfigured swapchain keeps presenting the image it had. A surface
		// made after the new size is known is what shows the new one.
		if d.kind == render.TargetAndroid {
			if display, handle, kind, err := d.win.SurfaceHandles(); err == nil {
				if err := d.gpu.RebindSurface(display, handle, render.TargetKind(kind)); err != nil {
					a.reportError(err)
				}
			}
		}
	}

	// Advance animations before the frame check so they can ask for a frame.
	now := time.Now()
	dt := now.Sub(d.lastTick).Seconds()
	d.lastTick = now
	if dt > 0.1 {
		dt = 0.1 // don't jump after a long idle
	}
	var inputWait time.Duration
	if d.input != nil {
		changed, wait := d.input.tick(dt)
		if changed {
			a.needsFrame = true
		}
		inputWait = wait
	}
	if a.tickImageLoads(dt) {
		a.needsFrame = true
	}
	// One walk advances both kinds of clip; a design with none pays a flag read.
	// Only a frame that actually changed asks for a paint, and the wait tells
	// the loop how long it may sleep before the next one is due.
	changed, animWait := a.tickAnimations(dt)
	a.animWait = animWait
	if inputWait > 0 && (a.animWait == 0 || inputWait < a.animWait) {
		a.animWait = inputWait
	}
	if changed {
		a.needsFrame = true
	}
	// A playing video advances its clock, takes the newest decoded frame and
	// asks for a paint at its own rate, which is what keeps 30 fps video from
	// driving the window at 30 fps when nothing else changed.
	mediaChanged, mediaWait := a.tickMedia(dt)
	if mediaChanged {
		a.needsFrame = true
	}
	if mediaWait > 0 && (a.animWait == 0 || mediaWait < a.animWait) {
		a.animWait = mediaWait
	}
	if a.tickTweens() {
		a.needsFrame = true
	}
	// A wave on a progress bar moves with time, so the clock it reads advances
	// with the frames. It stops with the loop, so a sleeping window costs
	// nothing.
	a.clock += time.Duration(dt * float64(time.Second))

	// The keyboard keeps the surface whole and the design makes room for it, so
	// the client area eases towards the reported height instead of landing on it
	// in the frame the phone reports it. Layout reads the eased height from the
	// window; the viewport here gives expressions the same value.
	logicalW := float64(d.pendingW) / float64(maxScale(d.pendingScale))
	logicalH := float64(d.pendingH) / float64(maxScale(d.pendingScale))
	ime, imeMoving := d.advanceIme(platform.ImeInset()/float64(maxScale(d.pendingScale)), dt)
	if a.win.tree.Root != nil {
		a.win.tree.Root.SetKeyboard(ime)
	}
	if ime != 0 || imeMoving {
		a.win.height = int(logicalH - ime)
	}
	if imeMoving {
		if a.win.tree.Root != nil {
			a.win.tree.Root.Base().MarkDirty(tree.DirtyLayout)
		}
		a.needsFrame = true
	}
	a.win.tree.SetViewport(logicalW, logicalH-ime)
	a.win.tree.ApplyBreakpoints(logicalW)
	// The desktop preference is read before anything resolves, so a design that
	// follows it with `theme: app.systemMode` switches on this frame.
	a.win.tree.SetSystemMode(systemMode())
	// `app.mode` and `app.dark` have to be settled before expressions run,
	// because a design's conditional may read them. They come from the resolved
	// scheme only, so they need no expression pass first.
	a.win.tree.SetMode(modeFor(themeFor(a.win)))
	if !a.reducedMotionSet {
		a.reducedMotion = platform.ReducedMotion()
	}
	a.win.tree.SetReducedMotion(a.reducedMotion)
	// A phone's font-size setting reaches a design as `app.textScale`; the
	// framework's own text keeps its sizes.
	a.win.tree.SetTextScale(platform.TextScale())
	// Expressions run before the theme resolver: a conditional can pick a role,
	// and the role then resolves in the same frame. They also run before the
	// frame check, because a Go property change may be what an expression reads.
	a.win.tree.ApplyExpressions()
	// Role colors follow the scheme and custom colours follow SetCustomColor, so
	// a theme change needs no per-component work and a name declared in .goi
	// never goes stale. The theme is resolved again: an expression may have just
	// changed it.
	if a.resolveColors() {
		a.needsFrame = true
	}
	if a.win.tree.AdvanceTransitions(dt) {
		a.needsFrame = true
	}
	// A path change picks the next Route and starts its page transition, so
	// the visibility pass below sees both pages. An idle wake-up has nothing
	// to match, so the walk only runs when a cell changed.
	if a.needsFrame {
		a.win.tree.SyncRouters()
	}
	// A visibility change starts its in or out effect here, before layout: an
	// outgoing node has to keep its box so the effect can play in place.
	if a.win.tree.SyncEnterExit() {
		a.needsFrame = true
	}
	// The layout box opens and closes ahead of layout, so the rows below it
	// move with the animation instead of jumping.
	if a.win.tree.AdvanceSpace(dt) {
		a.needsFrame = true
	}
	// An accordion opens and closes its body over a moment, so the rows below
	// move with it instead of jumping.
	if a.win.tree.AdvanceAccordions(dt) {
		a.needsFrame = true
	}
	// A role may just have given an SVG its colour, and Go may have changed it
	// between frames. This runs before layout, so a changed src can still size.
	a.syncSVGs()
	// An Image src written as an expression, or a row built by a loop, only has
	// its value once the expression pass above has run.
	a.syncImages()
	// A Mermaid diagram renders off the UI goroutine; this starts one when its
	// box is on screen and applies a finished bitmap.
	if a.syncMermaid() {
		a.needsFrame = true
	}
	// A Markdown's children are built from its source, so a text change from Go
	// or an expression has to land before layout measures them.
	if a.syncMarkdown() {
		a.needsFrame = true
	}
	// A player follows its design: a changed src restarts the decoder, a muted
	// switch silences it, and autoplay starts on the frame the node appears.
	if a.syncMedia() {
		a.needsFrame = true
	}
	// A fullscreen video takes the window with it, whether the design wrote the
	// property or a button called the method.
	a.syncVideoFullscreen()
	// The window properties can change from Go or an expression, and the
	// platform has to hear about them before the frame is measured.
	a.syncChrome()

	if !a.needsFrame {
		return
	}
	a.needsFrame = false

	root := a.win.tree.Root
	kind, dirty := root.Base().Dirty()
	if dirty && kind == tree.DirtyLayout {
		d.engine.Layout(root, logicalW, logicalH)
		// A chat's auto-scroll follows after layout, when the new content has
		// its height; it moves children, so it lands before the repaint mark.
		a.win.tree.ApplyAutoScroll()
		// A relayout moves children, so everything must be repainted.
		markAll(root.Base(), tree.DirtyPaint)
	}
	// A keyed fill may have moved a row; layout has just put it in its new slot,
	// so the slide can start from the old one.
	if a.win.tree.StartFlip() {
		a.needsFrame = true
	}
	// Effects step after layout, so a slide can move the box the node just got.
	if a.win.tree.AdvanceEnterExit(dt) {
		a.needsFrame = true
	}
	if a.win.tree.AdvanceFlip(dt) {
		a.needsFrame = true
	}
	// Auto focus runs after layout, when a newly shown field has its bounds for
	// the IME anchor, and before the display list is built.
	if d.input != nil {
		d.input.applyAutoFocus()
	}
	// A native web view follows its node's laid-out box. The sync runs before
	// the display list is built, so the placeholder and the view agree.
	if a.hasWebviews || treeHasWebview(a.win.tree) {
		a.syncWebviews(d.win)
	}
	// A map's viewport is its laid-out box, which a bbox fits against, and the
	// tiles it needs follow the camera. This runs before the display list is
	// built, so a new tile or a fitted view lands on this frame.
	if a.hasMaps {
		a.syncMaps()
	}
	if a.viewportWait {
		a.viewportWait = false
		a.needsFrame = true
	}
	// Half a second is long enough to smooth frame-time jitter and short enough
	// that a stutter shows up while it is still happening.
	now = time.Now()
	d.frames++
	if span := now.Sub(d.fpsAt); span >= 500*time.Millisecond {
		d.fps = int(float64(d.frames)/span.Seconds() + 0.5)
		d.frames, d.fpsAt = 0, now
	}
	d.list.ShowFPS = a.showFPS
	d.list.FPS = d.fps
	d.list.Inspector = a.showInspector
	d.list.InspectRect = tree.Rect{}
	d.list.InspectLabel = ""
	if a.showInspector && d.input != nil && d.input.pointerInside {
		if n := d.input.hit(d.input.cursorX, d.input.cursorY); n != nil {
			info := nodeInfo(n)
			d.list.InspectRect = info.Bounds
			d.list.InspectLabel = inspectLabel(n, info.Bounds)
		}
	}
	d.list.Clock = a.clock
	d.list.ReducedMotion = a.reducedMotion
	d.list.Scale = maxScale(d.pendingScale)
	if a.showFPS || a.showInspector {
		// The overlays follow live state (frame rate, pointer hover), so the
		// loop keeps painting while one is on. Only a debug build pays this.
		a.needsFrame = true
	}
	lw, lh := float64(d.pendingW)/float64(maxScale(d.pendingScale)), float64(d.pendingH)/float64(maxScale(d.pendingScale))
	theme := a.displayTheme(a.win)
	if a.themeWipe {
		a.buildWipeList(&d.list, a.win.tree, lw, lh)
	} else {
		d.list.Theme = theme
		d.list.Build(a.win.tree, lw, lh)
	}
	d.updateBarIcons(lw, lh)
	if err := d.gpu.Render(&d.list, d.pendingW, d.pendingH); err != nil {
		a.reportError(err)
	} else {
		atomic.AddUint64(&drawnFrames, 1)
		// The browser page can cover the canvas until this first presented
		// frame; the desktop method is a no-op.
		d.win.Ready()
	}
	// Paint knows whether it drew something that moves on its own, so the next
	// frame is asked for here rather than by a walk over the tree.
	if d.list.Animating {
		a.needsFrame = true
	}
	clearAll(root.Base())
}

// reportError prints a rendering problem instead of killing the app: a lost
// surface or a transient validation error should not end the session.
func (a *App) reportError(err error) {
	logg().Error(logCtx, "ui: runtime error", "error", err)
	if a.OnError != nil {
		a.OnError(err)
	}
}

func markAll(b *tree.NodeBase, kind tree.DirtyKind) {
	for _, k := range b.Kids() {
		k.MarkDirty(kind)
		markAll(k, kind)
	}
}

func clearAll(b *tree.NodeBase) {
	b.ClearDirty()
	for _, k := range b.Kids() {
		clearAll(k)
	}
}

func maxScale(s float32) float32 {
	if s <= 0 {
		return 1
	}
	return s
}

func (d *gpuDriver) windowLogicalW() float64 {
	return float64(d.pendingW) / float64(maxScale(d.pendingScale))
}

func (d *gpuDriver) windowLogicalH() float64 {
	return float64(d.pendingH) / float64(maxScale(d.pendingScale))
}

// modeFor maps a resolved scheme to its light/dark mood.
func modeFor(t *m3.Theme) tree.Mode {
	if t.Dark {
		return tree.ModeDark
	}
	return tree.ModeLight
}

// systemLanguage reads the desktop's preferred language code. It runs on the UI
// goroutine, which is where SDL may be called.
func systemLanguage() string {
	return platform.SystemLanguage()
}

// systemMode reads the desktop's preference. It runs on the UI goroutine, which
// is where SDL may be called.
func systemMode() tree.Mode {
	switch platform.SystemTheme() {
	case platform.ThemeDark:
		return tree.ModeDark
	case platform.ThemeLight:
		return tree.ModeLight
	}
	return tree.ModeUnknown
}

// themeFor resolves the window's theme name against the app's registry.
func themeFor(w *Window) *m3.Theme {
	if w == nil || w.tree == nil || w.tree.Root == nil {
		return m3.Light()
	}
	name := w.tree.Root.Theme.Get()
	if w.app != nil {
		if t, ok := w.app.themes[name]; ok {
			return t
		}
	}
	if name == "dark" {
		return m3.Dark()
	}
	return m3.Light()
}
