package ui

import (
	"errors"
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

// rootOrSelf returns the App that owns the window group.
func (a *App) rootOrSelf() *App {
	if a == nil {
		return nil
	}
	if a.root != nil {
		return a.root
	}
	return a
}

// allApps returns the root and a snapshot of every secondary window App.
func (a *App) allApps() []*App {
	root := a.rootOrSelf()
	if root == nil {
		return nil
	}
	root.groupMu.Lock()
	out := make([]*App, 0, 1+len(root.children))
	out = append(out, root)
	out = append(out, root.children...)
	root.groupMu.Unlock()
	return out
}

// allAppsInto appends the root and every secondary window App to out, reusing
// its backing array so the event loop does not allocate every wake-up.
func (a *App) allAppsInto(out []*App) []*App {
	out = out[:0]
	root := a.rootOrSelf()
	if root == nil {
		return out
	}
	root.groupMu.Lock()
	out = append(out, root)
	out = append(out, root.children...)
	root.groupMu.Unlock()
	return out
}

// eachApp runs fn for the root and every open secondary window App.
func (a *App) eachApp(fn func(*App)) {
	if a == nil {
		return
	}
	for _, app := range a.rootOrSelf().allApps() {
		fn(app)
	}
}

func (a *App) removeChild(child *App) {
	root := a.rootOrSelf()
	if root == nil || child == nil {
		return
	}
	root.groupMu.Lock()
	kids := root.children[:0]
	for _, c := range root.children {
		if c != child {
			kids = append(kids, c)
		}
	}
	root.children = kids
	root.groupMu.Unlock()
}

// OpenWindow opens another top-level window running entry from the same design
// assets as the first window. It can be called before Run or from a UI handler;
// the new window has its own tree, input focus, renderer, media and caches,
// while the root App drives the shared event loop and owns the platform
// lifetime. The new window does not hot reload independently. Use Window.Close
// to close that window; the app keeps running until its last window closes or
// App.Quit is called.
func (a *App) OpenWindow(entry string) (*Window, error) {
	if a == nil {
		return nil, errors.New("ui: OpenWindow needs an App")
	}
	if !platform.MultiWindowSupported() {
		return nil, errors.New("ui: multiple windows are not supported on this platform")
	}
	root := a.rootOrSelf()
	if root.win == nil || root.assets == nil {
		return nil, errors.New("ui: open the first window before OpenWindow")
	}
	child := &App{
		root:             root,
		noWatch:          true,
		assets:           root.assets,
		vsync:            root.vsync,
		maxFPS:           root.maxFPS,
		msaa:             root.msaa,
		showFPS:          root.showFPS,
		showInspector:    root.showInspector,
		reducedMotion:    root.reducedMotion,
		reducedMotionSet: root.reducedMotionSet,
		imageBudget:      root.imageBudget,
		videoBuffer:      root.videoBuffer,
		useSystemFonts:   root.useSystemFonts,
		fonts:            root.fonts,
		fontFaces:        root.fontFaces,
		fontVariables:    root.fontVariables,
		themes:           root.themes,
		accentColor:      root.accentColor,
		accentOK:         root.accentOK,
		palette:          root.palette,
		paletteOK:        root.paletteOK,
		accentRead:       true,
		language:         root.language,
		fallbackLanguage: root.fallbackLanguage,
		debugUI:          root.debugUI,
		OnError:          root.OnError,
	}
	win, err := child.LoadWindow(entry)
	if err != nil {
		child.closeSelf()
		return nil, err
	}
	root.groupMu.Lock()
	root.children = append(root.children, child)
	root.groupMu.Unlock()
	platform.PostEmptyEvent()
	return win, nil
}

// OpenWindow is App.OpenWindow for a handler that holds the Window.
func (w *Window) OpenWindow(entry string) (*Window, error) {
	if w == nil || w.app == nil {
		return nil, errors.New("ui: OpenWindow needs a window")
	}
	return w.app.OpenWindow(entry)
}

// closeSelf releases one window's tree watchers, media and GPU resources. The
// root App terminates SDL after every window in the group is closed.
func (a *App) closeSelf() {
	if a == nil || a.closed {
		return
	}
	a.closed = true
	if a.accentStop != nil {
		close(a.accentStop)
		a.accentStop = nil
	}
	a.stopSetups()
	ClearBackgroundTasks()
	a.CloseCameraViews()
	a.closeMedia()
	a.closeMermaid()
	if a.watcher != nil {
		a.watcher.Close()
		a.watcher = nil
	}
	if a.driver != nil {
		a.driver.close()
		a.driver = nil
	}
}

func (a *App) closeFromLoop() {
	root := a.rootOrSelf()
	if a != root {
		root.removeChild(a)
	}
	a.closeSelf()
}

// closeGroup closes every window in the group and shuts SDL down once.
func (a *App) closeGroup() {
	root := a.rootOrSelf()
	if root == nil {
		return
	}
	root.groupMu.Lock()
	children := root.children
	root.children = nil
	root.groupMu.Unlock()
	for _, child := range children {
		child.closeSelf()
	}
	root.closeSelf()
	if root.platformReady && !root.terminated {
		root.terminated = true
		platform.Terminate()
	}
}

func minWaitDur(cur, next time.Duration) time.Duration {
	if next <= 0 {
		return cur
	}
	if cur < 0 || next < cur {
		return next
	}
	return cur
}

// runWindowGroup is the shared event loop for one or more windows. Each App
// owns its own tree, frame state and GPU renderer; this loop polls every
// window, advances the frames that need one and sleeps until the next event or
// timer when the whole group is idle.
func runWindowGroup(root *App) error {
	defer root.closeGroup()
	var apps, live []*App
	for {
		apps = root.allAppsInto(apps)
		live = live[:0]
		for _, app := range apps {
			d, ok := app.driver.(*gpuDriver)
			if !ok || d == nil || d.win == nil {
				continue
			}
			if d.stopped.Load() || d.win.ShouldClose() {
				app.closeFromLoop()
				continue
			}
			d.win.PollEvents()
			if d.stopped.Load() || d.win.ShouldClose() {
				app.closeFromLoop()
				continue
			}
			live = append(live, app)
		}
		if len(live) == 0 {
			return nil
		}
		pumpWebviews := platform.PumpWebviews()
		start := time.Now()
		anyFrame := false
		minWait := time.Duration(-1)
		var paceWait time.Duration
		for _, app := range live {
			d, ok := app.driver.(*gpuDriver)
			if !ok || d == nil || d.win == nil {
				continue
			}
			if app.paused {
				if app.hasMediaSession() {
					app.tickMedia(0.2)
					app.syncMediaSession()
					minWait = minWaitDur(minWait, 200*time.Millisecond)
				} else {
					minWait = minWaitDur(minWait, 500*time.Millisecond)
				}
				continue
			}
			app.frame()
			if app.needsFrame {
				anyFrame = true
				if wait := d.paceWait(start); wait > paceWait {
					paceWait = wait
				}
			}
			if app.animWait > 0 {
				minWait = minWaitDur(minWait, app.animWait)
			}
			if app.hasWebviews && pumpWebviews {
				wait := 50 * time.Millisecond
				if platform.WebviewsLoading() {
					wait = 16 * time.Millisecond
				}
				minWait = minWaitDur(minWait, wait)
			}
		}
		closing := false
		for _, app := range live {
			if app.closed {
				closing = true
				break
			}
			if d, ok := app.driver.(*gpuDriver); ok && d != nil &&
				(d.stopped.Load() || d.win == nil || d.win.ShouldClose()) {
				closing = true
				break
			}
		}
		if closing {
			continue
		}
		if anyFrame {
			if paceWait > 0 {
				time.Sleep(paceWait)
			}
			for _, app := range live {
				if app.needsFrame {
					if d, ok := app.driver.(*gpuDriver); ok && d != nil {
						yieldFrame(d)
					}
				}
			}
			continue
		}
		for _, app := range live {
			if d, ok := app.driver.(*gpuDriver); ok && d != nil {
				d.frameAt = time.Time{}
			}
		}
		timeout := time.Duration(0)
		if minWait >= 0 {
			timeout = minWait
		}
		platform.WaitAny(timeout)
	}
}
