//go:build !js

package platform

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

// MultiWindowSupported reports whether the platform can open more than one
// native window in this process. Desktop does; a phone activity or a browser
// page has one surface.
func MultiWindowSupported() bool { return runtime.GOOS != "android" && runtime.GOOS != "ios" }

// Window is a native window with no graphics context of its own: WebGPU draws
// into it through the handles below.
type Window struct {
	win    unsafe.Pointer
	id     uint32
	input  Input
	width  int
	height int
	scale  float32

	// closing is set when the window manager asks for a close, so the loop can
	// stop without waiting for the next event.
	closing bool

	// imeActive tracks SDL_StartTextInput, which must be paired with a stop.
	imeActive bool

	// cursor/cursorSet skip re-setting the same shape on every mouse move.
	cursor    Cursor
	cursorSet bool

	// resizable mirrors the design's `disableResize`: a non-resizable window
	// also refuses to maximize. minW/minH/maxW/maxH are the design's size
	// limits in logical points; a zero maximum means unbounded.
	resizable  bool
	minW, minH int
	maxW, maxH int
	fullscreen bool

	// surfaceWindow is the native handle WebGPU's surface was built on. It only
	// changes behind an app's back on Android, where the activity's
	// ANativeWindow is destroyed with the surface and a new one arrives on
	// resume, so the renderer has to be pointed at the new one.
	surfaceWindow uintptr
	// minimizable and maximizable have no SDL flag: SDL can always ask the
	// window manager for either. The framework honours them at its own request
	// paths, which covers the design's own title bar and the Go API; the
	// platform's title bar buttons still work, because a compositor gives no way
	// to disable just one of them.
	minimizable bool
	maximizable bool

	// geom* remember the last normal (not maximized, minimized or fullscreen)
	// position and client size, so saving while maximized keeps the bounds the
	// window should return to.
	geomX, geomY, geomW, geomH int
	geomSet                    bool
}

// Ready tells the page the first frame is on screen. The desktop has no page,
// so it does nothing.
func (w *Window) Ready() {}

// SetCursor changes the pointer shape. It is a no-op when the shape is already
// set, so the input layer can call it on every move.
func (p *Window) SetCursor(c Cursor) {
	if p.win == nil || (p.cursorSet && p.cursor == c) {
		return
	}
	sdlSetCursor(int(c))
	p.cursor, p.cursorSet = c, true
}

// SetTextInput tells the input method whether a text field is focused, where its
// caret is, and which keyboard shape it asks for, so composed text and the
// candidate window land in the right place. SDL only delivers text events while
// text input is on.
//
// kind is the design's keyboardType. SDL reads it once, when the on-screen
// keyboard appears, which is why the activity also polls InputType and hands it
// to the shown keyboard: a phone that moves focus between two fields never
// restarts text input, so SDL would keep the first field's keyboard.
func (p *Window) SetTextInput(active bool, x, y, w, h float64, kind string) {
	if p.win == nil {
		return
	}
	if !active {
		setInputType(0)
		if p.imeActive {
			sdlStopTextInput(p.win)
			p.imeActive = false
		}
		return
	}
	t := textInputFor(kind)
	setInputType(t.android)
	if !p.imeActive {
		// A compositor without text-input support ignores this; plain typing
		// still works because it arrives through the same text path.
		if err := sdlStartTextInputWithProps(p.win, t.sdl, int64(t.android), t.multiline); err != nil {
			_ = sdlStartTextInput(p.win)
		}
		p.imeActive = true
	}
	sdlSetTextInputArea(p.win, int(x), int(y), int(w), int(h))
}

// New creates the window. Call Init once on the main goroutine first.
// decorated=false hides the platform title bar, so the design draws its own.
func New(title string, width, height int, decorated bool) (*Window, error) {
	// 0 means "the desktop decides". On Wayland the compositor must choose the
	// initial column; passing a size would make it honour that instead. Other
	// backends keep the old 480x320 start, with a missing side filled from it.
	if width <= 0 || height <= 0 {
		if width <= 0 && height <= 0 && sdlVideoDriver() == "wayland" {
			width, height = 0, 0
		} else {
			if width <= 0 {
				width = 480
			}
			if height <= 0 {
				height = 320
			}
		}
	}
	win, err := sdlCreateWindow(title, width, height, decorated)
	if err != nil {
		return nil, err
	}
	// Show and wait for the first configure before reading the size: on
	// Wayland the compositor's size arrives with that event, not from the
	// request passed to CreateWindow.
	sdlShowWindow(win)
	sdlSyncWindow(win)
	p := &Window{win: win, width: width, height: height, scale: 1, resizable: true, minimizable: true, maximizable: true, id: sdlWindowID(win)}
	if s := sdlWindowScale(win); s > 0 {
		p.scale = s
	}
	registerWindow(p)
	// The compositor may send a second configure right after the one Sync
	// waited for; drain it before the starting size is read.
	p.PollEvents()
	// Adopt the real pixel size, so the first expose does not look like a resize.
	p.resizeToFramebuffer()
	p.captureNormalGeometry()
	return p, nil
}

// captureNormalGeometry records the current position and logical size while the
// window is in its normal state. Compositor-driven move/resize events and the
// initial show call it; a maximized or fullscreen window keeps the previous
// normal bounds so closing it restores the right size next time.
func (p *Window) captureNormalGeometry() {
	if p == nil || p.win == nil || p.Fullscreen() || p.Maximized() || p.Minimized() {
		return
	}
	w, h, wok := sdlWindowSizeLogical(p.win)
	if !wok {
		return
	}
	x, y, xok := sdlWindowPosition(p.win)
	if !xok {
		if p.geomSet {
			x, y = p.geomX, p.geomY
		} else {
			x, y = 0, 0
		}
	}
	p.geomX, p.geomY, p.geomW, p.geomH = x, y, w, h
	p.geomSet = true
}

// Geometry returns the normal position and logical size to remember, plus
// whether the window is currently maximized. A fullscreen window reports its
// last normal bounds and not the fullscreen size.
func (p *Window) Geometry() (x, y, w, h int, maximized bool) {
	if p == nil || p.win == nil {
		return 0, 0, 0, 0, false
	}
	p.captureNormalGeometry()
	maximized = p.Maximized()
	if p.geomSet {
		return p.geomX, p.geomY, p.geomW, p.geomH, maximized
	}
	lw, lh := p.LogicalSize()
	return 0, 0, int(math.Round(lw)), int(math.Round(lh)), maximized
}

// RestoreGeometry puts the window at a remembered normal position and size,
// keeping those bounds as its normal geometry. A compositor may ignore the
// position request (Wayland has no global window positions); the size and
// maximized state still restore.
func (p *Window) RestoreGeometry(x, y, w, h int) {
	if p == nil || p.win == nil {
		return
	}
	if w > 0 && h > 0 {
		p.geomX, p.geomY, p.geomW, p.geomH = x, y, w, h
		p.geomSet = true
		if lw, lh := p.LogicalSize(); int(math.Round(lw)) != w || int(math.Round(lh)) != h {
			sdlSetWindowSize(p.win, w, h)
		}
	}
	sdlSetWindowPosition(p.win, x, y)
}

// DisplayAreas returns the usable desktop rectangles of connected displays,
// primary first.
func DisplayAreas() []ScreenRect { return sdlDisplayAreas() }

var (
	initOnce sync.Once
	initErr  error
)

// Init initializes SDL's video subsystem and locks the goroutine, as macOS
// requires. A missing SDL3 install is reported here instead of crashing later.
func Init() error {
	runtime.LockOSThread()
	initOnce.Do(func() {
		if err := sdlInit(); err != nil {
			initErr = fmt.Errorf("platform: %w", err)
			return
		}
		sdlStarted = true
		// Android's back button belongs to the app: without this hint SDL drops
		// the key and the activity finishes, which leaves a design no way to
		// close what it opened first. The activity hands the gesture to
		// ui.RequestBack; this covers the key. SDL reads the hint when the key
		// arrives, so it is set once the library is loaded.
		if runtime.GOOS == "android" {
			sdlTrapBackButton()
		}
		startThemeWatcher()
		platformStartup()
	})
	return initErr
}

// Terminate releases SDL. Call after every window is destroyed.
func Terminate() {
	stopThemeWatcher()
	sdlQuit()
}

// SetInput installs the input sink. SDL is poll based, so input arrives through
// PollEvents and WaitEvents rather than callbacks.
func (p *Window) SetInput(in Input) { p.input = in }

// SetHitTest installs the region callback a borderless window needs: a press in
// a title bar asks the compositor to move the window, and the outer pixels ask
// it to resize. Each window has its own callback keyed by the SDL window
// pointer, and the callback runs on the UI goroutine.
func (p *Window) SetHitTest(fn func(x, y float64) HitTest) {
	if p.win == nil {
		return
	}
	sdlInstallHitTest(p.win, fn)
}

// PollEvents dispatches every pending event for this window without blocking.
func (p *Window) PollEvents() {
	pumpSDLEvents()
	evMu.Lock()
	q := evQueues[p.id]
	delete(evQueues, p.id)
	evMu.Unlock()
	for _, ev := range q {
		p.dispatch(ev)
	}
}

// WaitEvents blocks until an event arrives, then dispatches this window's
// queued events. PostEmptyEvent wakes it from another goroutine.
func (p *Window) WaitEvents() {
	WaitAny(0)
	p.PollEvents()
}

// WaitEventsTimeout is WaitEvents with a deadline, so a loop with a pending
// animation can sleep until its next frame instead of spinning. It reports
// whether an event arrived.
func (p *Window) WaitEventsTimeout(d time.Duration) bool {
	if d <= 0 {
		p.PollEvents()
		return false
	}
	WaitAny(d)
	p.PollEvents()
	return true
}

func (p *Window) dispatch(ev rawEvent) {
	switch ev.kind {
	case evQuit, evClose:
		p.closing = true
		if p.input != nil {
			p.input.Close()
		}
	case evResize:
		p.applyClientSize(ev.width, ev.height)
	case evGeometry:
		p.captureNormalGeometry()
	case evTheme:
		if p.input != nil {
			p.input.ThemeChanged()
		}
	case evLocale:
		if p.input != nil {
			p.input.LocaleChanged()
		}
	case evLifecycle:
		if p.input != nil {
			p.input.Lifecycle(ev.paused)
		}
	case evExpose:
		// During an interactive resize Wayland holds an implicit grab: SDL
		// defers the configure and its resize event to the next frame, and
		// sends this event to ask for one. Ignoring it stalls the drag until
		// the button is released.
		p.resizeToFramebuffer()
		if p.input != nil {
			p.input.Expose()
		}
	case evFocusIn:
		noteFocusedWindow(p)
		if p.input != nil {
			p.input.Focus(true)
		}
	case evFocusOut:
		if p.input != nil {
			p.input.Focus(false)
		}
	case evMouseLeave:
		if p.input != nil {
			p.input.MouseLeave()
		}
	case evMotion:
		if p.input != nil {
			x, y := p.toPoints(ev.x, ev.y)
			p.input.PointerTouch(ev.touch)
			p.input.MouseMove(x, y)
		}
	case evButton:
		if p.input == nil {
			return
		}
		// Pointer events arrive in the same units as the window size, so they
		// reach the layout through the same division.
		x, y := p.toPoints(ev.x, ev.y)
		p.input.PointerTouch(ev.touch)
		if ev.down {
			// SDL's button event carries no modifier state, so the current one
			// is read instead; it is updated before the event is queued.
			p.input.MouseDown(x, y, ev.button, translateMods(sdlModState()).Shift)
		} else {
			p.input.MouseUp(x, y, ev.button)
		}
	case evPinch:
		if p.input != nil {
			p.input.Pinch(ev.scale)
		}
	case evWheel:
		if p.input != nil {
			// SDL reports whole wheel steps, positive away from the user, which
			// is the same convention the scroll handler expects. The wheel event
			// carries no modifiers, so the current Shift state is read instead.
			p.input.Scroll(ev.wheelX, ev.wheelY, translateMods(sdlModState()).Shift)
		}
	case evKey:
		if p.input != nil {
			p.input.Key(translateKey(ev.scancode), translateMods(ev.mod))
		}
	case evText:
		if p.input != nil {
			// Typing and an IME commit are both committed text in SDL; the text
			// handler clears any composition and inserts the run.
			p.input.CommitText(ev.text)
		}
	case evEditing:
		if p.input != nil {
			p.input.Preedit(ev.text, ev.caret)
		}
	case evDropBegin:
		if p.input != nil {
			p.input.DropBegin()
		}
	case evDropPosition:
		if p.input != nil {
			p.input.DropPosition(ev.x, ev.y)
		}
	case evDropFile:
		if p.input != nil {
			p.input.DropFile(ev.text)
			p.input.DropPosition(ev.x, ev.y)
		}
	case evDropText:
		if p.input != nil {
			p.input.DropText(ev.text)
		}
	case evDropComplete:
		if p.input != nil {
			p.input.DropComplete()
		}
	}
}

// resizeToFramebuffer re-reads the client size and reports it when it changed.
// During an interactive Wayland resize SDL defers the configure and sends only
// an expose, so this is the path a drag actually takes: it must clamp as well,
// or the client would follow the pointer past the design's limits.
func (p *Window) resizeToFramebuffer() {
	w, h := p.FramebufferSize()
	if w <= 0 || h <= 0 {
		return
	}
	p.applyClientSize(w, h)
}

// applyClientSize is the single place a new client size enters the window: it
// clamps to the design's limits, asks the platform for the clamped size when
// the request was outside them, and tells the input sink. Both the resize event
// and the framebuffer read go through here.
func (p *Window) applyClientSize(pw, ph int) {
	if pw <= 0 || ph <= 0 {
		return
	}
	// A design that caps the size is a window that is not meant to fill the
	// screen, so a maximize from the title bar is undone: the compositor owns
	// that button, and this is the only way to keep the cap.
	if p.hasMax() && p.Maximized() && !p.fullscreen {
		sdlRestore(p.win)
	}
	cw, ch := p.clamp(pw, ph)
	if cw != pw || ch != ph {
		p.setWindowPixels(cw, ch)
	}
	if cw == p.width && ch == p.height {
		return
	}
	p.width, p.height = cw, ch
	if p.input != nil {
		p.input.Resize(cw, ch, p.contentScale())
	}
}

func (p *Window) contentScale() float32 {
	if s := sdlWindowScale(p.win); s > 0 {
		p.scale = s
	} else if p.scale <= 0 {
		p.scale = 1
	}
	return p.scale
}

// FramebufferSize returns the device-pixel size of the client area.
func (p *Window) FramebufferSize() (int, int) {
	if w, h := surfaceSize(p.win); w > 0 && h > 0 {
		return w, h
	}
	w, h := sdlWindowSizePixels(p.win)
	if w <= 0 || h <= 0 {
		return p.width, p.height
	}
	return w, h
}

// TakeSurfaceChange reports whether the native surface behind the window was
// replaced since the last call. Only Android does that: the activity's
// ANativeWindow goes with the surface when the app is backgrounded, and resume
// hands over a new one, so a swapchain built on the old handle presents
// nothing. Every other backend keeps one handle for the window's life.
func (p *Window) TakeSurfaceChange() bool {
	_, window, _, err := p.SurfaceHandles()
	if err != nil || window == 0 {
		return false
	}
	changed := p.surfaceWindow != 0 && p.surfaceWindow != window
	p.surfaceWindow = window
	return changed
}

// LogicalSize returns the client size in logical pixels.
func (p *Window) LogicalSize() (float64, float64) {
	w, h := sdlWindowSize(p.win)
	if w <= 0 || h <= 0 {
		return float64(p.width), float64(p.height)
	}
	// Android hands back the window size in pixels while the display still has
	// its own content scale, so the two are split here rather than in the
	// driver.
	if s := p.pointScale(); s > 1 {
		return float64(w) / s, float64(h) / s
	}
	return float64(w), float64(h)
}

// pointScale is what SDL's pixels must be divided by to reach the logical
// points a layout uses. It is 1 everywhere SDL already measures the window in
// points, which is every desktop backend; Android measures it in pixels while
// the display keeps its own content scale.
// toPoints converts an event position into the logical points of a layout.
func (p *Window) toPoints(x, y float64) (float64, float64) {
	s := p.pointScale()
	if s == 1 {
		return x, y
	}
	return x / s, y / s
}

func (p *Window) pointScale() float64 {
	if s := p.Scale(); s > 1 && sdlWindowPixelDensity(p.win) == 1 {
		return float64(s)
	}
	return 1
}

// Scale returns the content scale.
func (p *Window) Scale() float32 { return p.contentScale() }

// Visible reports whether the window is shown (some compositors report a nil
// surface while minimized).
func (p *Window) Visible() bool {
	flags := sdlWindowFlags(p.win)
	return flags&(flagHidden|flagMinimized) == 0
}

// ShouldClose reports whether the user asked to close the window.
func (p *Window) ShouldClose() bool { return p.closing }

// Destroy tears the window down.
func (p *Window) Destroy() {
	if p.win == nil {
		return
	}
	sdlInstallHitTest(p.win, nil)
	unregisterWindow(p)
	sdlDestroyWindow(p.win)
	p.win = nil
	p.cursorSet = false
}

// PostEmptyEvent wakes WaitEvents from another goroutine.
func PostEmptyEvent() { sdlPushUserEvent() }

// SystemTheme returns the desktop's theme as last reported by the platform. It
// is the value SDL caches and updates on SDL_EVENT_SYSTEM_THEME_CHANGED, so it
// is cheap to read on every frame.
func SystemTheme() Theme {
	if t := portalTheme(); t != ThemeUnknown {
		return t
	}
	switch sdlSystemTheme() {
	case 1:
		return ThemeLight
	case 2:
		return ThemeDark
	}
	return ThemeUnknown
}

// SetTitle updates the window title.
func (p *Window) SetTitle(title string) { sdlSetTitle(p.win, title) }

// Minimize hides the window in the platform's task bar. A window the design made
// non-minimizable ignores it.
func (p *Window) Minimize() {
	if p.win == nil || !p.minimizable {
		return
	}
	sdlMinimize(p.win)
}

// SetMinimized minimizes or restores the window. Restoring a minimized window
// uses the same call the title bar's button does.
func (p *Window) SetMinimized(on bool) {
	if p.win == nil {
		return
	}
	if on {
		p.Minimize()
		return
	}
	if p.Minimized() {
		sdlRestore(p.win)
	}
}

// Minimized reports whether the window is minimized.
func (p *Window) Minimized() bool { return sdlWindowFlags(p.win)&flagMinimized != 0 }

// SetMinimizable controls whether the framework minimizes on request.
func (p *Window) SetMinimizable(on bool) {
	if p.win == nil || p.minimizable == on {
		return
	}
	p.minimizable = on
}

// Minimizable reports whether the framework may minimize the window.
func (p *Window) Minimizable() bool { return p.minimizable }

// SetMaximized maximizes or restores the window. Maximizing needs a resizable
// window, because a non-resizable one has no size the user may change.
func (p *Window) SetMaximized(on bool) {
	if p.win == nil {
		return
	}
	if !on {
		if p.Maximized() {
			sdlRestore(p.win)
		}
		return
	}
	if p.maximizable && p.resizable && !p.hasMax() {
		sdlMaximize(p.win)
	}
}

// SetMaximizable controls whether the framework maximizes on request. A window
// that becomes non-maximizable while maximized is restored.
func (p *Window) SetMaximizable(on bool) {
	if p.win == nil || p.maximizable == on {
		return
	}
	p.maximizable = on
	if !on && p.Maximized() {
		sdlRestore(p.win)
	}
}

// Maximizable reports whether the framework may maximize the window.
func (p *Window) Maximizable() bool { return p.maximizable }

// ToggleMaximize maximizes the window, or restores it when already maximized.
// A window the design made non-resizable does not maximize, which is the same
// rule the platform title bar's button follows.
func (p *Window) ToggleMaximize() {
	if p.Maximized() {
		sdlRestore(p.win)
		return
	}
	if !p.maximizable || !p.resizable || p.hasMax() {
		return
	}
	sdlMaximize(p.win)
}

// hasMax reports whether the design capped the window size.
func (p *Window) hasMax() bool { return p.maxW > 0 || p.maxH > 0 }

// SetResizable turns the user's resize and maximize off. A screen-filling
// window is unaffected: fullscreen is a separate switch.
func (p *Window) SetResizable(on bool) {
	if p.win == nil || p.resizable == on {
		return
	}
	p.resizable = on
	sdlSetResizable(p.win, on)
	if !on && p.Maximized() {
		sdlRestore(p.win)
	}
}

// Resizable reports whether the user may resize the window.
func (p *Window) Resizable() bool { return p.resizable }

// SetSizeLimits constrains the window to minW..maxW and minH..maxH logical
// points. A non-positive maximum means "no limit".
func (p *Window) SetSizeLimits(minW, minH, maxW, maxH int) {
	if p.win == nil {
		return
	}
	if minW < 0 {
		minW = 0
	}
	if minH < 0 {
		minH = 0
	}
	p.minW, p.minH, p.maxW, p.maxH = minW, minH, maxW, maxH
	sdlSetSizeLimits(p.win, minW, minH, maxW, maxH)
	p.resizeToClamped()
}

// resizeToClamped brings the current size inside the limits, for a design that
// declares a minimum larger than its start size (or a maximum smaller).
func (p *Window) resizeToClamped() {
	w, h := p.FramebufferSize()
	if w <= 0 || h <= 0 {
		return
	}
	p.applyClientSize(w, h)
}

// clamp returns a pixel size inside the design's limits. SDL talks in logical
// points, so the limits are scaled to pixels here.
func (p *Window) clamp(pw, ph int) (int, int) {
	// Fullscreen and maximize are the platform's own sizes: a fullscreen window
	// fills the display, and a maximized one must keep the exact geometry the
	// compositor assigned or the protocol is violated. The limits apply again
	// when the window returns to a normal one. This is why maximize is not a
	// way to test the limits, and why `disableResize` also refuses to maximize.
	if p.fullscreen || (p.Maximized() && !p.hasMax()) {
		return pw, ph
	}
	s := p.contentScale()
	if s <= 0 {
		s = 1
	}
	return clampSize(p.minW, p.minH, p.maxW, p.maxH, float64(s), pw, ph)
}

// clampSize bounds a pixel size by limits given in logical points. A zero limit
// means "none", which is also how the design's -1 arrives here.
func clampSize(minW, minH, maxW, maxH int, scale float64, pw, ph int) (int, int) {
	w, h := pw, ph
	if minW > 0 && w < int(math.Round(float64(minW)*scale)) {
		w = int(math.Round(float64(minW) * scale))
	}
	if minH > 0 && h < int(math.Round(float64(minH)*scale)) {
		h = int(math.Round(float64(minH) * scale))
	}
	if maxW > 0 && w > int(math.Round(float64(maxW)*scale)) {
		w = int(math.Round(float64(maxW) * scale))
	}
	if maxH > 0 && h > int(math.Round(float64(maxH)*scale)) {
		h = int(math.Round(float64(maxH) * scale))
	}
	return w, h
}

// setWindowPixels asks the platform for a client size given in pixels.
func (p *Window) setWindowPixels(pw, ph int) {
	s := float64(p.contentScale())
	if s <= 0 {
		s = 1
	}
	sdlSetWindowSize(p.win, int(math.Round(float64(pw)/s)), int(math.Round(float64(ph)/s)))
}

// SetFullscreen makes the window fill the display, or returns it to a normal
// window. Fullscreen does not change the resizable flag.
func (p *Window) SetFullscreen(on bool) {
	if p.win == nil || p.fullscreen == on {
		return
	}
	p.fullscreen = on
	sdlSetFullscreen(p.win, on)
}

// Fullscreen reports whether the window fills the display, as the platform sees
// it: a compositor that refuses the request is reported truthfully.
func (p *Window) Fullscreen() bool { return sdlWindowFlags(p.win)&flagFullscreen != 0 }

// SystemLanguage returns the desktop's preferred language as an ISO 639-1 code
// ("tr", "en"), or "" when the platform does not report one.
func SystemLanguage() string { return sdlSystemLanguage() }

// Maximized reports whether the window is maximized.
func (p *Window) Maximized() bool { return sdlWindowFlags(p.win)&flagMaximized != 0 }

// Close asks the window to close, as the platform close button would.
func (p *Window) Close() {
	p.closing = true
	// A loop that is waiting for an event only sees the flag after it wakes, so
	// closing pushes one. The desktop's own close event does the same thing.
	sdlPushUserEvent()
}

// Clipboard returns the clipboard text.
func Clipboard() string { return sdlClipboard() }

// SetClipboard replaces the clipboard text.
func SetClipboard(s string) { sdlSetClipboard(s) }

func translateMods(m int) Mods {
	return Mods{
		Shift: m&sdlKmodShift != 0,
		Ctrl:  m&sdlKmodCtrl != 0,
		Alt:   m&sdlKmodAlt != 0,
		Super: m&sdlKmodGui != 0,
	}
}

// translateKey maps a physical key. Scancodes are used rather than keycodes so
// the shortcuts stay in the same place on a different keyboard layout.
func translateKey(s int) Key {
	switch s {
	case scancodeBackspace:
		return KeyBackspace
	case scancodeDelete:
		return KeyDelete
	case scancodeLeft:
		return KeyLeft
	case scancodeRight:
		return KeyRight
	case scancodeHome:
		return KeyHome
	case scancodeEnd:
		return KeyEnd
	case scancodeReturn, scancodeKPEnter:
		return KeyEnter
	case scancodeTab:
		return KeyTab
	case scancodeSpace:
		return KeySpace
	case scancodeEscape:
		return KeyEscape
	case scancodeBack:
		return KeyBack
	case scancodeUp:
		return KeyUp
	case scancodeDown:
		return KeyDown
	case scancodeA:
		return KeyA
	case scancodeB:
		return KeyB
	case scancodeC:
		return KeyC
	case scancodeD:
		return KeyD
	case scancodeE:
		return KeyE
	case scancodeF:
		return KeyF
	case scancodeG:
		return KeyG
	case scancodeH:
		return KeyH
	case scancodeI:
		return KeyI
	case scancodeJ:
		return KeyJ
	case scancodeK:
		return KeyK
	case scancodeL:
		return KeyL
	case scancodeM:
		return KeyM
	case scancodeN:
		return KeyN
	case scancodeO:
		return KeyO
	case scancodeP:
		return KeyP
	case scancodeQ:
		return KeyQ
	case scancodeR:
		return KeyR
	case scancodeS:
		return KeyS
	case scancodeT:
		return KeyT
	case scancodeU:
		return KeyU
	case scancodeV:
		return KeyV
	case scancodeW:
		return KeyW
	case scancodeX:
		return KeyX
	case scancodeY:
		return KeyY
	case scancodeZ:
		return KeyZ
	}
	return KeyNone
}
