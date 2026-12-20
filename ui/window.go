package ui

import (
	"errors"
	"fmt"
	"image"
	"sync"

	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// Window wraps a live node tree. Its methods must only be called from the UI
// goroutine (inside Bind or via App.Post).
type Window struct {
	tree       *tree.Tree
	app        *App
	title      string
	width      int
	height     int
	binding    func(*Window) error
	keys       tree.Event[tree.KeyEvent]
	keyCapture []func(tree.KeyEvent) bool
	shortcuts  []shortcutBinding
	// menuMu guards menuHandlers, which native menu item clicks read.
	menuMu       sync.Mutex
	menuHandlers map[string]func()
	// trayMu guards trayHandlers, which system tray item clicks read.
	trayMu       sync.Mutex
	trayHandlers map[string]func()
	// trayIcon/tooltip/items hold the current tray so UpdateTrayMenu and
	// SetTrayIcon can re-apply it without the caller repeating everything.
	trayIcon    *image.RGBA
	trayTooltip string
	trayItems   []TrayItem
	// lifecycle is the app's callback for foreground changes, registered in
	// Bind. The driver calls it from the UI goroutine.
	lifecycle func(paused bool)
	// shortcutClick handles dynamic/static launcher shortcut taps; nil routes
	// the URL through Router.
	shortcutClick func(id, url string)
	dropFiles     tree.Event[tree.DropFileEvent]

	// customColors holds the names the app defined with SetCustomColor, and
	// missingColors the names a design used that nobody defined, so the warning
	// is logged once. Both are guarded because SetCustomColor may be called from
	// any goroutine while a frame resolves colours.
	colorMu       sync.RWMutex
	customColors  map[string]uint32
	missingColors map[string]bool

	// missingThemes holds the names a design asked for that nothing defined, so
	// the warning is logged once rather than every frame.
	themeMu       sync.Mutex
	missingThemes map[string]bool

	// missingFonts is the same for an unknown fontFamily. The painter already
	// falls back to Roboto; this only says why the design looks different.
	fontMu       sync.Mutex
	missingFonts map[string]bool
}

// DefineTheme registers a scheme under its Name, so a design can select it with
// `theme: <name>`. Call it after the window exists — inside Bind is the usual
// place — and call it again with a new scheme of the same name to replace it:
//
//	win.DefineTheme(ui.NewThemeFromSeed(0x6750A4FF, false))
//	win.DefineTheme(ui.NewThemeFromSeed(0x6750A4FF, true))
//
// `light` and `dark` are built in and can be overridden by the same name. The
// design resolves the name on the next frame, so a theme defined after
// LoadWindow still applies without a reload.
func (w *Window) DefineTheme(t *Theme) {
	if w == nil || t == nil || t.Name == "" || w.app == nil {
		return
	}
	if w.app.themes == nil {
		w.app.themes = map[string]*Theme{}
	}
	w.app.themes[t.Name] = t
	w.app.eachApp(func(app *App) { app.markDirty(tree.DirtyPaint) })
}

// SetReducedMotion turns motion into hard cuts. It is the window's shorthand
// for App.SetReducedMotion.
func (w *Window) SetReducedMotion(on bool) {
	if w != nil && w.app != nil {
		w.app.SetReducedMotion(on)
	}
}

// Router returns the window's one root Router, or nil when the design has
// none. Nested routers live inside its pages and are reached by their id.
func (w *Window) Router() *Router {
	if w == nil || w.tree == nil {
		return nil
	}
	return w.tree.Router()
}

// noteMissingFonts checks the effective family of every node. A family the app
// did not register (and not the built-in Roboto) draws with Roboto and gets one
// warning, so a typo is visible instead of silent.
func (w *Window) noteMissingFonts(tr *tree.Tree) {
	if w == nil || w.app == nil || tr == nil {
		return
	}
	for _, n := range tr.All() {
		family := n.Base().FontFamily()
		if family == "" || family == "Roboto" {
			continue
		}
		if _, ok := w.app.fonts[family]; ok {
			continue
		}
		if _, ok := w.app.fontFaces[family]; ok {
			continue
		}
		if _, ok := w.app.fontVariables[family]; ok {
			continue
		}
		if !w.noteMissingFont(family) {
			continue
		}
		logg().Warn(logCtx, "ui: unknown font family, using Roboto",
			"family", family, "file", w.app.path,
			"hint", "register it with ui.LoadFont or install it on the system")
	}
}

func (w *Window) noteMissingFont(name string) bool {
	w.fontMu.Lock()
	defer w.fontMu.Unlock()
	if w.missingFonts[name] {
		return false
	}
	if w.missingFonts == nil {
		w.missingFonts = map[string]bool{}
	}
	w.missingFonts[name] = true
	return true
}

// noteMissingTheme records a name no theme defines and reports whether this is
// the first time it was seen, so the warning is not per frame.
func (w *Window) noteMissingTheme(name string) bool {
	w.themeMu.Lock()
	defer w.themeMu.Unlock()
	if w.missingThemes[name] {
		return false
	}
	if w.missingThemes == nil {
		w.missingThemes = map[string]bool{}
	}
	w.missingThemes[name] = true
	return true
}

// OnLifecycle subscribes to the app leaving and returning to the foreground. A
// phone backgrounds it when the user goes home: media players pause there and
// the ones that were playing resume on return, and this callback lets an app
// save or refresh what it was showing. Register it in Bind; a reload replaces
// it.
func (w *Window) OnLifecycle(fn func(paused bool)) { w.lifecycle = fn }

// OnKey subscribes to key presses in this window, whether or not a text field
// has focus. A drawer or a dialog uses it to close on Escape.
func (w *Window) OnKey(fn func(KeyEvent)) (off func()) { return w.keys.On(fn) }

// CaptureKey registers a key handler that runs before shortcuts and field
// editing and can consume the press by returning true. It is meant for modal
// editor UI such as an IntelliSense popup; Bind clears it on every run.
func (w *Window) CaptureKey(fn func(KeyEvent) bool) (off func()) {
	idx := len(w.keyCapture)
	w.keyCapture = append(w.keyCapture, fn)
	return func() {
		if idx >= 0 && idx < len(w.keyCapture) {
			w.keyCapture[idx] = nil
		}
	}
}

// OnDropFile subscribes to files the operating system drops on the window
// outside every DropTarget. A drop inside a DropTarget with an onDropFile
// handler goes there instead.
func (w *Window) OnDropFile(fn func(DropFileEvent)) (off func()) {
	return w.dropFiles.On(fn)
}

// T returns the underlying tree. Internal use and tests.
func (w *Window) T() *tree.Tree { return w.tree }

// Root returns the root node.
func (w *Window) Root() *WindowNode { return w.tree.Root }

// Title returns the window title from the .goi file.
func (w *Window) Title() string { return w.title }

// Size returns the client size in logical pixels.
func (w *Window) Size() (int, int) { return w.width, w.height }

// windowRequest runs a window control a design called from an event, such as
// `onClick: window.close`. It returns false when no live window exists, which
// lets a headless tree fall back to the state properties.
func (a *App) windowRequest(method string, args []any) bool {
	w := a.win
	if w == nil {
		return false
	}
	boolArg := func() (bool, bool) {
		if len(args) != 1 {
			return false, false
		}
		b, ok := args[0].(bool)
		return b, ok
	}
	switch method {
	case "toggleMaximize":
		w.ToggleMaximize()
	case "maximize":
		b, ok := boolArg()
		if !ok {
			return false
		}
		w.Maximize(b)
	case "minimize":
		w.Minimize()
	case "close":
		w.Close()
	case "fullscreen":
		b, ok := boolArg()
		if !ok {
			return false
		}
		w.Fullscreen(b)
	default:
		return false
	}
	return true
}

// native returns the live platform window, or nil in headless tests.
func (w *Window) native() *platform.Window {
	if w.app == nil {
		return nil
	}
	d, _ := w.app.driver.(*gpuDriver)
	if d == nil {
		return nil
	}
	return d.win
}

// Minimize hides the window in the task bar. It is SetMinimized(true).
func (w *Window) Minimize() { w.SetMinimized(true) }

// ToggleMaximize maximizes the window, or restores it when already maximized.
// A headless window only has the state props, so it flips those.
func (w *Window) ToggleMaximize() {
	if p := w.native(); p != nil {
		p.ToggleMaximize()
		return
	}
	if r := w.root(); r != nil {
		r.Maximized.Set(!r.Maximized.Get())
	}
}

// Minimized reports whether the window is minimized. The platform reports the
// state back every frame, so this is the real one, not just the last request.
func (w *Window) Minimized() bool {
	r := w.root()
	if r == nil {
		return false
	}
	if min, _, _, known := r.PlatformState(); known {
		return min
	}
	return r.Minimized.Get()
}

// SetMinimized minimizes or restores the window. A design can do the same by
// writing `minimized: true` on the Window element.
func (w *Window) SetMinimized(on bool) {
	if r := w.root(); r != nil {
		w.requestState(&r.Minimized, on, (*platform.Window).SetMinimized)
	}
}

// Minimizable reports whether the framework may minimize the window.
func (w *Window) Minimizable() bool {
	r := w.root()
	return r != nil && r.Minimizable.Get()
}

// SetMinimizable allows or refuses the framework's minimize requests. The
// platform's own title bar button cannot be disabled through SDL, so this is
// what a design's custom title bar follows.
func (w *Window) SetMinimizable(on bool) {
	if w == nil || w.tree == nil {
		return
	}
	w.tree.Root.Minimizable.Set(on)
}

// Maximized reports whether the window is maximized.
func (w *Window) Maximized() bool {
	r := w.root()
	if r == nil {
		return false
	}
	if _, max, _, known := r.PlatformState(); known {
		return max
	}
	return r.Maximized.Get()
}

// SetMaximized maximizes or restores the window.
func (w *Window) SetMaximized(on bool) {
	if r := w.root(); r != nil {
		w.requestState(&r.Maximized, on, (*platform.Window).SetMaximized)
	}
}

// Maximize maximizes the window with true and restores it with false. It is
// SetMaximized under the name a handler reads best.
func (w *Window) Maximize(on bool) { w.SetMaximized(on) }

// requestState writes a state prop, which the frame loop then applies. When the
// prop already holds the value — the user maximized from the title bar, so the
// prop is behind the window — the platform is nudged directly, otherwise the
// request would look like "nothing changed" and never reach it.
func (w *Window) requestState(p *tree.Prop[bool], on bool, apply func(*platform.Window, bool)) {
	if p.Get() == on {
		if pw := w.native(); pw != nil {
			apply(pw, on)
		}
		return
	}
	p.Set(on)
}

// Maximizable reports whether the framework may maximize the window.
func (w *Window) Maximizable() bool {
	r := w.root()
	return r != nil && r.Maximizable.Get()
}

// SetMaximizable allows or refuses the framework's maximize requests. A window
// that becomes non-maximizable while maximized is restored.
func (w *Window) SetMaximizable(on bool) {
	if w == nil || w.tree == nil {
		return
	}
	w.tree.Root.Maximizable.Set(on)
}

// Resizable reports whether the user may resize the window.
func (w *Window) Resizable() bool {
	if w == nil || w.tree == nil {
		return false
	}
	return w.tree.Root.Resizable.Get() && !w.tree.Root.DisableResize.Get()
}

// SetResizable allows or refuses the user's resize. It follows `resizable` in the
// design, and `disableResize` still works as its inverse.
func (w *Window) SetResizable(on bool) {
	if w == nil || w.tree == nil {
		return
	}
	w.tree.Root.Resizable.Set(on)
}

// Fullscreen reports whether the window fills the display. With an argument it
// is also the setter: Fullscreen(true) makes it fullscreen, Fullscreen(false)
// returns it to a normal window, and the return is the state after the request
// (the live platform value once the next frame has reported it).
func (w *Window) Fullscreen(on ...bool) bool {
	if len(on) > 0 {
		w.SetFullscreen(on[0])
	}
	r := w.root()
	if r == nil {
		return false
	}
	if _, _, full, known := r.PlatformState(); known {
		return full
	}
	return r.Fullscreen.Get()
}

// SetFullscreen makes the window fill the display, or returns it to a normal
// window. Fullscreen(true) is the shorter form.
func (w *Window) SetFullscreen(on bool) {
	if w == nil || w.tree == nil {
		return
	}
	w.tree.Root.Fullscreen.Set(on)
}

// root returns the Window node, or nil when the window has no tree yet.
func (w *Window) root() *tree.Window {
	if w == nil || w.tree == nil {
		return nil
	}
	return w.tree.Root
}

// SystemLanguage returns the desktop's preferred language as an ISO 639-1 code
// ("tr", "en"), or "" when the platform does not report one. The design side
// reads the same value as `app.systemLanguage`.
func (w *Window) SystemLanguage() string {
	if w == nil || w.tree == nil {
		return ""
	}
	return w.tree.SystemLanguage()
}

// Language returns the active language code: what App.SetLanguage chose, or the
// desktop's when none was set. The design side reads it as `app.language`.
func (w *Window) Language() string {
	if w == nil || w.tree == nil {
		return ""
	}
	return w.tree.Language()
}

// Close asks the window to close, as the platform's close button would. The
// event loop returns after the current frame.
func (w *Window) Close() {
	if p := w.native(); p != nil {
		p.Close()
	}
}

// ByID returns the node with the given id, typed, the same as the package
// function. It is a method so a Bind body reads the lookup as the window's:
//
//	btn, err := w.ByID[*ui.Button]("inc")
//
// Ask for ui.Node when only the id matters.
func (w *Window) ByID[T Node](id string) (T, error) {
	return ByID[T](w, id)
}

// MustByID is ByID but panics, the form used inside Bind:
//
//	btn := w.MustByID[*ui.Button]("inc")
func (w *Window) MustByID[T Node](id string) T {
	return MustByID[T](w, id)
}

// Tree returns the live tree for tests and debugging.
func (w *Window) Tree() *tree.Tree { return w.tree }

// Mode reports whether the window currently shows a light or a dark scheme.
// It follows the resolved `theme`, so a registered dark theme reports ModeDark
// too. The design side reads the same value as `app.mode`.
//
//	switch w.Mode() {
//	case ui.ModeDark:
//		icon.Icon.Set("dark_mode")
//	}
func (w *Window) Mode() Mode {
	if w == nil || w.tree == nil {
		return ModeLight
	}
	return w.tree.Mode()
}

// SystemMode reports the desktop's light/dark preference, or ModeUnknown when
// the platform does not report one. A design can follow it without any Go code
// by naming it as the theme:
//
//	Window { theme: app.systemMode }
func (w *Window) SystemMode() Mode {
	if w == nil || w.tree == nil {
		return ModeUnknown
	}
	return w.tree.SystemMode()
}

// ByID returns the node with the given id, typed. The id must exist and must
// name a node of type T (for example *ui.Button):
//
//	btn, err := w.ByID[*ui.Button]("inc")
//
// A missing id or a type mismatch returns an error explaining which. The window
// carries the same call, so a Bind body usually writes `w.ByID`.
func ByID[T Node](w *Window, id string) (T, error) {
	var zero T
	n, ok := w.tree.ByID(id)
	if !ok {
		return zero, fmt.Errorf("ui: no element with id %q", id)
	}
	t, ok := n.(T)
	if !ok {
		return zero, fmt.Errorf("ui: element %q is %s, not %T", id, n.Kind(), zero)
	}
	return t, nil
}

// MustByID is ByID but panics. Use it inside Bind where a missing id is a
// programming error rather than a runtime condition. The window carries it too,
// which is the form a Bind body reads best:
//
//	inc := w.MustByID[*ui.Button]("inc")
func MustByID[T Node](w *Window, id string) T {
	n, err := ByID[T](w, id)
	if err != nil {
		panic(err)
	}
	return n
}

// Parent returns the parent of n, typed, the Go side of `parent` in a design:
//
//	column, err := ui.Parent[*ui.Column](icon)
//
// A missing parent or a type mismatch returns an error explaining which.
func Parent[T Node](n Node) (T, error) {
	var zero T
	if n == nil || n.Base() == nil {
		return zero, errors.New("ui: a nil node has no parent")
	}
	p := n.Base().Parent()
	if p == nil {
		return zero, fmt.Errorf("ui: element %q is the root, so it has no parent", n.Base().ID())
	}
	t, ok := p.(T)
	if !ok {
		return zero, fmt.Errorf("ui: parent of %q is %s, not %T", n.Base().ID(), p.Kind(), zero)
	}
	return t, nil
}

// MustParent is Parent but panics, for a Bind body where the parent is part of
// the design.
func MustParent[T Node](n Node) T {
	p, err := Parent[T](n)
	if err != nil {
		panic(err)
	}
	return p
}
