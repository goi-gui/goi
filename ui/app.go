package ui

import (
	"errors"
	"fmt"
	"github.com/goi-gui/goi/internal/accent"
	"io/fs"
	"sync"
	"time"

	"github.com/goi-gui/goi/internal/hotreload"
	"github.com/goi-gui/goi/internal/i18n"
	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/mermaid"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/scene3d"
	"github.com/goi-gui/goi/internal/svg"
	"github.com/goi-gui/goi/internal/tree"
)

// App owns the UI goroutine, the posted-function queue and every window's
// state. It is safe to call Post from any goroutine.
type App struct {
	mu     sync.Mutex
	posted []func()

	// setupStop releases the current design's setup instances; setupGen
	// cancels a mount queued by a design that has since been replaced.
	setupStop func()
	setupGen  int
	// setupPump runs the mounted setup instances' effects for a frame.
	setupPump func() error

	// accent is the desktop accent read once at startup and refreshed while the
	// app runs. Only the UI goroutine writes it after the initial read.
	accentColor accent.Color
	accentOK    bool
	palette     accent.Palette
	paletteOK   bool
	accentRead  bool
	accentStop  chan struct{}

	win    *Window
	assets fs.FS
	// root is the App that owns the window group (nil on the root itself);
	// children are secondary windows opened with OpenWindow. Each child App has
	// its own tree, driver, caches and frame state, while the root runs the
	// shared event loop and owns the platform lifetime.
	root          *App
	groupMu       sync.Mutex
	children      []*App
	noWatch       bool
	closed        bool
	platformReady bool
	terminated    bool
	// picked holds the files the user chose with PickFiles this session, keyed
	// by their `goi://picked/…` src, so the image, media and subtitle readers
	// all reach them the way they reach an asset.
	picked     map[string][]byte
	path       string
	driver     driver
	quitOnce   sync.Once
	needsFrame bool
	// paused is set while the app is in the background: the surface is gone,
	// so the loop waits for the return instead of drawing into nothing.
	paused bool
	// reducedMotion is the one animation switch; reducedMotionSet marks an app
	// choice that must win over the platform preference.
	reducedMotion    bool
	reducedMotionSet bool
	// themeFrom/to/display keep a scheme change: a different target starts the
	// effect named by `themeTransition`, and the timestamps drive it.
	themeFrom    *m3.Theme
	themeTo      *m3.Theme
	themeDisplay *m3.Theme
	themeStart   time.Time
	themeDur     time.Duration
	themeFading  bool
	themeWipe    bool
	themeWipeP   float64
	// viewportWait is set when a lazy element or a diagram had no viewport to
	// test yet, so the frame after layout looks again.
	viewportWait bool
	// imageTries counts how many times a node's missing bitmap was retried, so
	// a file that cannot be read is not retried forever.
	imageTries map[*tree.Image]int
	// mermaidTheme is the palette the current frame asked for. A queued render
	// whose theme was superseded is dropped instead of blocking the ones the
	// page now needs; a run of theme switches would otherwise leave a long tail
	// of stale renders.
	mermaidThemeMu sync.RWMutex
	mermaidTheme   string
	// showFPS is the debug overlay switch; off unless the app asks for it.
	showFPS bool
	// showInspector draws the hovered node's outline and metadata; off by default.
	showInspector bool
	// windowStateName is the key RememberWindowState chose; empty disables
	// persistence. restoreWindowState is the file loaded by LoadWindow for the
	// driver to apply before the first frame.
	windowStateName    string
	restoreWindowState *savedWindowState
	// imageBudget is how many decoded image bytes the cache may hold, 0 for
	// the default.
	imageBudget int
	// videoBuffer is the per-player buffered-frame budget, 0 for the defaults.
	videoBuffer int
	// msaa is the multisample count the renderer draws with; 0 keeps the
	// renderer's own default (4).
	msaa int
	// vsync waits for the display refresh; maxFPS caps the drawn frames per
	// second when it does not. Both default to "tied to the display".
	vsync  bool
	maxFPS int
	// debugUI logs every input event except pointer motion; DEBUG_UI turns it
	// on for a run.
	debugUI bool
	// chrome is the window state last applied to the platform, so a frame that
	// did not change it costs one comparison.
	chrome chromeState

	watcher *hotreload.Reloader

	// tweens are the running app animations, touched only on the UI goroutine.
	tweens []*Tween
	// images caches decoded Image assets by path or URL, so a reload is cheap;
	// anims holds the animations among them.
	images     map[string]*img.Data
	anims      map[string]*img.Anim
	imageBytes int
	imageOrder []string
	// shownImages/nextShownImages track the decoded bitmaps drawn last frame,
	// so a picture whose page was hidden or removed tells the atlas to start
	// over and release its old regions. The same pair exists for SVG.
	shownImages     map[*img.Data]bool
	nextShownImages map[*img.Data]bool
	shownSVGs       map[*img.Data]bool
	nextShownSVGs   map[*img.Data]bool
	imageAtlasDirty bool
	// hasAnim is true while the tree holds an animated Image, so the per-frame
	// walk only runs when there is one.
	hasAnim bool
	// animWait is how long until the next animation frame is due; zero means
	// nothing is playing, so the loop may block until input.
	animWait time.Duration
	// svgs caches parsed SVG files by src, and svgData the rasterized bitmaps
	// by src and colour, so a reload or a second node reuses the work. svgRemote
	// holds the bytes of a fetched remote src until it is parsed.
	svgs      map[string]*svg.SVG
	svgData   map[svgKey]*img.Data
	svgRemote map[string][]byte
	// svgPending holds the SVG URLs with a fetch in flight, for the same reason
	// as pending: one request per URL.
	svgPending map[string]bool
	svgBytes   int
	svgOrder   []svgKey
	hasSVG     bool
	// hasImages is true while the tree holds an Image, so the per-frame src
	// check only walks a design that can use one.
	hasImages bool
	// hasMarkdown and hasMermaid mirror hasImages for the per-frame sync passes.
	hasMarkdown bool
	hasMermaid  bool
	// seenStructure is the tree's StructureVersion at the last sync, so a pass
	// only walks when a rebuilt row could have introduced a node kind.
	seenStructure uint64
	// hasMaps is true while the tree holds a Map, so the tile scheduler only
	// walks a design that draws one.
	hasMaps bool
	// hasShaders is true while the tree holds a Shader, and shaderStates keeps
	// what each Shader last rendered so unchanged boxes skip GPU work.
	hasShaders   bool
	shaderStates map[*tree.Shader]shaderState
	// hasModels, modelStates and models mirror the Shader fields for Model3D.
	hasModels   bool
	modelStates map[*tree.Model3D]modelRenderState
	models      map[string]*scene3d.Model
	// colorSpace is the wide-gamut palette/export preference ("srgb" default).
	colorSpace ColorSpace
	// cameraViews tracks open CameraView cameras and retry state.
	cameraViews map[*tree.CameraView]*cameraViewState
	// mapQueue is the tile URLs waiting for one of mapTileParallel downloads;
	// mapPending dedupes them, mapFailed remembers a URL that 404ed so the same
	// blank tile is not requested every frame, and mapKeys is the insertion
	// order the cache cap evicts by.
	mapQueue    []string
	mapPending  map[string]bool
	mapFailed   map[string]bool
	mapKeys     []string
	mapBytes    int
	mapInFlight int
	// hasSVGAnim is true while the tree holds an animated SVG document.
	hasSVGAnim bool
	// mermaid renders diagrams off the UI goroutine. mermaidMu guards the
	// engine and its rasterizer, which is not safe for concurrent use; the
	// cache keeps a diagram shared by several nodes or pages.
	mermaidMu      sync.Mutex
	mermaidEng     *mermaid.Engine
	mermaidErr     error
	mermaidClosed  bool
	mermaidCache   map[string]mermaidBitmap
	mermaidOrder   []string
	mermaidBytes   int
	mermaidPending map[string]bool
	// pending holds the URLs with a fetch in flight, so two nodes with the same
	// src share one request and a reload does not start a second.
	pending map[string]bool
	// pulsing is true while at least one remote image is on the way; loadClock is
	// the phase clock for the loading placeholder.
	pulsing   bool
	loadClock float64
	// clock is how long the window has been drawing, which is what a wave on a
	// wavy progress bar follows. It advances only while frames run.
	clock time.Duration
	// themes are the schemes a `.goi` file may name, keyed by name.
	themes map[string]*Theme
	// hasMedia is true while the tree holds an Audio or Video, and media holds
	// the running players, one per playing node.
	hasMedia bool
	media    []*mediaPlayer
	// webviews are the native browser views, one per WebView node. A view is a
	// platform surface above the GPU layer; focusedWebview receives the keyboard
	// while the pointer last pressed inside one.
	webviews        []*webviewEntry
	webviewFailedAt map[*tree.WebView]time.Time
	hasWebviews     bool
	focusedWebview  *webviewEntry
	// webviewDir is the temp directory embedded pages are extracted to, so
	// relative CSS, scripts and images resolve through file://.
	webviewDir string
	// pressWebview is the view that received the last pointer down, so its
	// release is not lost when the pointer moved a little.
	pressWebview *webviewEntry
	// decoders is the ffmpeg side of playback: the probe cache and the temp
	// files it reads. A browser has no decoder of its own to feed, so the struct
	// is empty there.
	decoders mediaCache
	// fullscreenRestore is the window's fullscreen state before a video took it
	// over, so leaving the video puts it back.
	fullscreenRestore *bool
	// fonts holds the families LoadFont registered, so a window created after
	// the call still finds them. fontFaces holds the weight/style files
	// LoadFontFamily found for a family; fontVariables holds the variable files
	// and the non-weight axes pinned for a family.
	fonts         map[string][]byte
	fontFaces     map[string][]fontFaceFile
	fontVariables map[string][]fontVariable
	// useSystemFonts lets a family the design names but the app did not
	// register resolve to an installed font. A headless test leaves it off, so
	// the machine's fonts cannot change what a test draws.
	useSystemFonts bool
	// catalog is the design's i18n folder, nil when it has none. language and
	// fallbackLanguage are what SetLanguage chose; empty means "follow the
	// desktop", which is why neither needs a startup write.
	catalog          *i18n.Bundle
	language         string
	fallbackLanguage string

	// OnError receives rendering errors (a lost surface, a validation failure).
	// When nil they are printed and the app keeps running.
	OnError func(error)
}

// driver is one window's platform runtime.
type driver interface {
	// wake interrupts a blocking wait (thread-safe).
	wake()
	// quit asks the loop to stop (thread-safe).
	quit()
	// close releases the platform window and GPU resources.
	close()
}

// NewApp creates an app with the platform driver for this OS.
func NewApp() (*App, error) {
	a := &App{vsync: true, debugUI: debugUI(), reducedMotion: platform.ReducedMotion()}
	logg().Debug(logCtx, "ui: starting")
	if err := a.initPlatform(); err != nil {
		logg().Error(logCtx, "ui: platform init failed", "error", err)
		return nil, err
	}
	a.useSystemFonts = true
	return a, nil
}

// newHeadlessApp creates an app without a window, for tests.
func newHeadlessApp() *App { return &App{vsync: true, debugUI: debugUI()} }

// LoadWindow loads entry from the design directory: the ui value in goi.yaml,
// or the working directory when there is no goi.yaml. The entry is a file
// inside that directory, slash-separated; a design may import fragments next to
// it, so it is usually a directory rather than one file.
//
// RegisterAssets supplies an embedded design instead. Hot reload is on by
// default and watches every directory in the design; build with the
// `nohotreload` tag to turn it off. Call Bind afterwards.
func (a *App) LoadWindow(entry string) (*Window, error) {
	start := time.Now()
	assets := a.assets
	if assets == nil {
		assets = registeredAssets()
		if assets == nil {
			dir, err := designDir()
			if err != nil {
				return nil, err
			}
			assets = dirFS(dir)
		}
	}
	name := cleanName(entry)
	b, err := loadBundle(assets, name)
	if err != nil {
		logg().Error(logCtx, "ui: design failed to load", "file", name, "error", err)
		return nil, err
	}
	setupB, err := loadSetups(b.File)
	if err != nil {
		logg().Error(logCtx, "ui: setup failed", "file", name, "error", err)
		return nil, fmt.Errorf("goi: %s: %w", name, err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{
		Marked: a.markDirty, Error: a.reportError, Media: a.mediaRequest, Window: a.windowRequest, Post: a.Post,
		Setup: setupB.hook, SetupHas: setupB.has, Visibility: setupB.visible, Release: setupB.release,
	})
	if err != nil {
		return nil, fmt.Errorf("goi: %s: %w", name, err)
	}
	if roots := tr.Routers(); len(roots) > 1 {
		return nil, fmt.Errorf("goi: %s: a window can have one root Router; nest the others inside a Route", name)
	}
	noteSetups(setupB, tr)
	if setupB.err != nil {
		if err := setupB.err(); err != nil {
			logg().Error(logCtx, "ui: setup failed", "file", name, "error", err)
			return nil, fmt.Errorf("goi: %s: %w", name, err)
		}
	}
	if setupB.bind != nil {
		setupB.bind(tr)
	}
	// i18n is optional: no folder means every t(...) renders its own key. A
	// broken catalog is reported but does not stop the window from loading.
	catalog, cerr := i18n.Load(assets, i18n.Dir)
	if cerr != nil {
		a.reportError(cerr)
	}
	a.catalog = catalog
	tr.SetI18n(catalog)
	tr.SetLanguage(a.language)
	tr.SetFallbackLanguage(a.fallbackLanguage)
	// Families the app registered win; the rest may be installed on the
	// machine, which is what lets a design name a system font directly.
	a.loadSystemFonts(tr)

	w := &Window{tree: tr, app: a, title: tr.Root.Title.Get()}
	// A design that names neither size gets the platform's own default: the
	// platform creates the window and the driver adopts the size it came back
	// with, instead of the framework forcing 480x320.
	if v, ok := tr.Root.PropValue("width"); ok {
		if f, ok := v.(float64); ok && f > 0 {
			w.width = int(f)
		}
	}
	if v, ok := tr.Root.PropValue("height"); ok {
		if f, ok := v.(float64); ok && f > 0 {
			w.height = int(f)
		}
	}
	a.restoreWindowState = nil
	if a.windowStateName != "" {
		if st, ok := loadSavedWindowState(a.windowStateName); ok {
			if st.W > 0 && st.H > 0 {
				w.width, w.height = st.W, st.H
			}
			a.restoreWindowState = &st
		}
	}
	a.stopSetups()
	a.win, a.assets, a.path = w, assets, name
	a11yWindow = w
	a11yMu.Lock()
	a11yJSON, a11yByID, a11yDirty = "", nil, true
	a11yMu.Unlock()
	w.noteMissingFonts(tr)
	if a.themes == nil {
		a.themes = map[string]*Theme{"light": m3.Light(), "dark": m3.Dark()}
	}
	// Images resolve against the container above, so this runs after it is set.
	// Settle the Router first so only the active route's pictures decode at
	// startup; the other pages load when they are shown.
	tr.SyncRouters()
	a.loadImages(tr)
	a.loadMedia(tr)
	if err := a.initWindow(w); err != nil {
		return nil, err
	}
	a.startSetups(setupB)
	logg().Debug(logCtx, "ui: window loaded", "file", name, "took", time.Since(start).String())
	// An embedded design has no directory to watch; reload needs the disk.
	if _, ok := watchRoot(assets); defaultHotReload && ok && !a.noWatch {
		if err := a.enableWatcher(b); err != nil {
			logg().Error(logCtx, "ui: hot reload unavailable", "error", err)
			return nil, err
		}
	}
	// A browser build has no directory either. When goi serve injected the
	// marker, the stream from it supplies the same reload path.
	a.startWebReload()
	a.startWebPush()
	return w, nil
}

// Bind registers the handler-attachment function and runs it immediately.
// It runs again after every hot reload, so app state must live outside it.
func (w *Window) Bind(fn func(*Window) error) error {
	w.binding = fn
	w.shortcuts = nil
	w.keyCapture = nil
	w.menuMu.Lock()
	w.menuHandlers = nil
	w.menuMu.Unlock()
	w.trayMu.Lock()
	w.trayHandlers = nil
	w.trayMu.Unlock()
	if fn == nil {
		return nil
	}
	err := fn(w)
	// A range can call a handler, and a handler only exists after Bind. Fill
	// those loops once with what the calls now return.
	if w.tree != nil {
		w.tree.RefreshLoops()
	}
	return err
}

// ShowInspector turns the visual inspector overlay on or off. While on, moving
// the pointer highlights the topmost node under it and labels its kind, id and
// size; the frame loop keeps painting so the highlight follows the pointer. It
// is a debugging aid, not a design element: call it from the UI goroutine, such
// as inside Window.Bind. Press Ctrl+Shift+I on Windows/Linux or Cmd+Shift+I on
// macOS to toggle the same switch from the keyboard in development builds made
// by goi run or goi serve; release builds omit the shortcut. Use
// Window.InspectAt for the same hit test from code.
func (a *App) ShowInspector(show bool) {
	if a == nil {
		return
	}
	a.eachApp(func(app *App) {
		if app.showInspector == show {
			return
		}
		app.showInspector = show
		app.markDirty(0)
	})
}

// Inspector reports whether the visual inspector overlay is on.
func (a *App) Inspector() bool { return a != nil && a.showInspector }

// ShowFPS draws the frame rate in the top-right corner. It is off by default and
// is a debugging aid, not a design element: call it from the UI goroutine, such
// as inside Window.Bind.
func (a *App) ShowFPS(show bool) {
	a.eachApp(func(app *App) {
		app.showFPS = show
		app.needsFrame = true
		if app.driver != nil {
			app.driver.wake()
		}
	})
}

// VSync ties the frame rate to the display refresh; it is on by default.
// Turning it off presents each frame as soon as it is ready, so the app can
// draw faster than the panel and ShowFPS reports the renderer's rate rather
// than the display's. MaxFPS is the usual companion: uncapped alone goes as
// fast as the GPU allows and burns the battery. Call it from the UI goroutine,
// such as inside Window.Bind.
func (a *App) VSync(on bool) {
	a.eachApp(func(app *App) {
		app.vsync = on
		app.needsFrame = true
		if d, ok := app.driver.(*gpuDriver); ok && d.gpu != nil {
			if err := d.gpu.SetVSync(on); err != nil {
				app.reportError(err)
			}
		}
		if app.driver != nil {
			app.driver.wake()
		}
	})
}

// MSAA sets the multisample count the window draws with: 1 turns it off, and
// 2, 4 and 8 ask for that many samples per pixel. A device that cannot draw the
// surface at the requested count falls back to 4 and then to 1, so the call
// never fails the app; the renderer's Samples reports what it settled on.
//
// One, the default, keeps the memory and fill-rate of a multisampled target;
// curves and text are drawn from signed distances that already fade their own
// edges, so a higher count only refines the last step.
// ImageCache sets how many decoded image bytes the cache may hold; 0 keeps the
// default (64 MB). The oldest picture is dropped, and the element showing it
// reloads from disk when it comes back. A photo wall on a small device can lower
// this; a design that swaps many large pictures can raise it.
func (a *App) ImageCache(bytes int) {
	if bytes < 0 {
		return
	}
	a.eachApp(func(app *App) { app.imageBudget = bytes })
}

// VideoBuffer sets how many bytes one media player may hold in buffered video
// frames; 0 keeps the defaults (16 MB, 32 MB for a live feed). A 1080p frame is
// about 8 MB, so a design's `buffer` seconds are clamped by this. A player
// that already opened keeps the budget it started with.
func (a *App) VideoBuffer(bytes int) {
	if bytes < 0 {
		return
	}
	a.eachApp(func(app *App) { app.videoBuffer = bytes })
}

func (a *App) MSAA(samples int) {
	if samples < 0 {
		return
	}
	if samples != 0 && samples != 1 && samples != 2 && samples != 4 && samples != 8 {
		a.reportError(fmt.Errorf("ui: MSAA(%d): use 1, 2, 4 or 8", samples))
		return
	}
	a.eachApp(func(app *App) {
		app.msaa = samples
		app.needsFrame = true
		if d, ok := app.driver.(*gpuDriver); ok && d.gpu != nil && samples > 0 {
			if err := d.gpu.SetSamples(samples); err != nil {
				app.reportError(err)
			}
		}
		if app.driver != nil {
			app.driver.wake()
		}
	})
}

// MaxFPS caps the drawn frames per second; 0 (the default) means no cap. A cap
// below the display refresh only takes effect together with VSync(false), so a
// 60 Hz panel still shows 60 unless vsync is off.
func (a *App) MaxFPS(fps int) {
	if fps < 0 {
		fps = 0
	}
	a.eachApp(func(app *App) {
		app.maxFPS = fps
		app.needsFrame = true
		if app.driver != nil {
			app.driver.wake()
		}
	})
}

// SetLanguage chooses the language `t(...)` reads first, as an ISO 639-1 code
// ("tr", "en"). An empty code follows the desktop again. A code the design does
// not ship falls through to the fallback language entry by entry.
//
// From Go: a language menu calls this on selection. A design reads the result
// as `app.language`.
func (a *App) SetLanguage(code string) {
	a.eachApp(func(app *App) {
		app.language = code
		if app.win != nil {
			app.win.tree.SetLanguage(code)
		}
		app.requestFrame()
	})
}

// SetFallbackLanguage chooses the language a missing translation falls back to.
// An empty code follows the desktop, which is the default.
func (a *App) SetFallbackLanguage(code string) {
	a.eachApp(func(app *App) {
		app.fallbackLanguage = code
		if app.win != nil {
			app.win.tree.SetFallbackLanguage(code)
		}
		app.requestFrame()
	})
}

// Language reports the active language: the code SetLanguage chose, or the
// desktop's when none was set. The design reads the same value as
// `app.language`.
func (a *App) Language() string {
	if a.win != nil && a.win.tree != nil {
		return a.win.tree.Language()
	}
	return a.language
}

// SystemLanguage reports the desktop's preferred language as an ISO 639-1 code,
// or "" when the platform does not report one. A design reads the same value as
// `app.systemLanguage`.
func (a *App) SystemLanguage() string {
	if a.win != nil && a.win.tree != nil {
		return a.win.tree.SystemLanguage()
	}
	return systemLanguage()
}

// requestFrame schedules one frame, for state that changes what expressions
// resolve rather than a property cell.
func (a *App) requestFrame() {
	a.needsFrame = true
	if a.driver != nil {
		a.driver.wake()
	}
}

// Post runs fn on the UI goroutine, in FIFO order with other posted functions.
// Use it from a background goroutine that has finished fetching or computing
// something and now needs to touch a property, SetData or a window method.
func (a *App) Post(fn func()) {
	if fn == nil {
		return
	}
	a.mu.Lock()
	a.posted = append(a.posted, fn)
	a.mu.Unlock()
	if a.driver != nil {
		a.driver.wake()
	}
}

// drainPosted runs every queued function. Called by the frame loop only.
func (a *App) drainPosted() {
	a.mu.Lock()
	fns := a.posted
	a.posted = nil
	a.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// Run starts the event loop and blocks until Quit or the last window closes.
// It drives the primary window and every window opened with OpenWindow.
func (a *App) Run() error {
	if a.driver == nil {
		return errors.New("ui: Run needs a platform driver (use NewApp)")
	}
	a.startSystemAccent()
	// An app configures VSync and MaxFPS after LoadWindow, so the start of the
	// loop is where the values it will actually use are known.
	if goiDebug() {
		width, height := 0, 0
		if a.win != nil {
			width, height = a.win.Size()
		}
		logg().Debug(logCtx, "ui: window", "width", width, "height", height, "vsync", a.vsync, "maxFPS", a.maxFPS)
	}
	return runWindowGroup(a.rootOrSelf())
}

// Close releases every window, the file watcher and platform resources. Run
// closes the group on exit; call it yourself only when you never call Run.
func (a *App) Close() {
	if a == nil {
		return
	}
	a.rootOrSelf().closeGroup()
}

// Quit stops the event loop for every window.
func (a *App) Quit() {
	if a == nil {
		return
	}
	root := a.rootOrSelf()
	root.quitOnce.Do(func() {
		for _, app := range root.allApps() {
			if d, ok := app.driver.(*gpuDriver); ok && d != nil {
				d.stopped.Store(true)
			}
		}
		platform.PostEmptyEvent()
	})
}

// markDirty is the tree's hook: a change means the next frame must run.
// SetReducedMotion turns motion into hard cuts: page transitions, in/out
// effects, property transitions, accordions, flips, tweens, switches and the
// decorative loading loops all land on their end state. The platform
// preference is the default; this explicit choice wins over it.
func (a *App) SetReducedMotion(on bool) {
	if a == nil {
		return
	}
	a.eachApp(func(app *App) {
		app.reducedMotion, app.reducedMotionSet = on, true
		if app.win != nil && app.win.tree != nil {
			app.win.tree.SetReducedMotion(on)
		}
		app.markDirty(0)
	})
}

// ReducedMotion reports the switch.
func (a *App) ReducedMotion() bool {
	return a != nil && a.reducedMotion
}

func (a *App) markDirty(tree.DirtyKind) {
	a11yMu.Lock()
	a11yDirty = true
	a11yMu.Unlock()
	a.needsFrame = true
	if a.driver != nil {
		a.driver.wake()
	}
}
