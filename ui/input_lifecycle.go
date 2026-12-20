package ui

import (
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

func (i *interactor) Focus(focused bool) {
	i.event("Focus", "focused", focused)
	platform.SetWebviewFocus(focused)
	if term, ok := i.kbd.(*tree.Terminal); ok {
		term.WriteFocus(focused)
	}
	if !focused {
		i.setFocus(nil)
	}
}

func (i *interactor) Resize(width, height int, scale float32) {
	i.event("Resize", "width", width, "height", height, "scale", scale)
	if width <= 0 || height <= 0 {
		return
	}
	if d, ok := i.app.driver.(*gpuDriver); ok {
		d.pendingW, d.pendingH, d.pendingScale = width, height, scale
		d.resized = true
	}
	i.viewportW = float64(width) / float64(maxScale(scale))
	i.viewportH = float64(height) / float64(maxScale(scale))
	if i.tree.Root != nil {
		i.tree.Root.Base().MarkDirty(tree.DirtyLayout)
	}
	i.markDirty()
}

// Expose asks for a frame without touching the tree: the window system needs a
// buffer to finish an interactive resize, but nothing about the design changed.
func (i *interactor) Expose() {
	i.event("Expose")
	i.app.needsFrame = true
}

// ThemeChanged follows the desktop switching between light and dark: the tree
// re-reads the preference and a design that said `theme: app.systemMode` picks
// the other scheme on the next frame.
func (i *interactor) ThemeChanged() {
	i.event("ThemeChanged")
	if i.tree != nil {
		i.tree.SetSystemMode(systemMode())
	}
	i.app.needsFrame = true
}

// Lifecycle follows the app leaving and returning to the foreground. A phone
// shows the home screen and takes the surface away: players pause there, so the
// sound stops with the picture, and the ones that were running resume on
// return. The app hears it through Window.OnLifecycle.
func (i *interactor) Lifecycle(paused bool) {
	i.event("Lifecycle", "paused", paused)
	if i.app == nil {
		return
	}
	i.app.paused = paused
	if paused {
		i.pausedMedia = i.app.pauseAllMedia()
	} else if len(i.pausedMedia) > 0 {
		i.app.resumeMedia(i.pausedMedia)
		i.pausedMedia = nil
	}
	if i.app.win != nil && i.app.win.lifecycle != nil {
		i.app.win.lifecycle(paused)
	}
	i.markDirty()
}

// LocaleChanged follows the desktop's language setting: the tree re-reads it and
// a design that reads `app.systemLanguage` sees the new value on the next frame.
func (i *interactor) LocaleChanged() {
	i.event("LocaleChanged")
	if i.tree != nil {
		i.tree.SetSystemLanguage(systemLanguage())
	}
	i.app.needsFrame = true
}

func (i *interactor) Close() {
	i.event("Close")
	i.app.Quit()
}

func (i *interactor) markDirty() {
	// Every edit ends here, so this is the one place that keeps the input
	// method's caret in step with the field. The platform layer drops repeats.
	i.imeSync()
	i.app.needsFrame = true
	if i.app.driver != nil {
		i.app.driver.wake()
	}
}
