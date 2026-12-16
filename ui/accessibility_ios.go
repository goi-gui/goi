package ui

import "github.com/goi-gui/goi/internal/platform"

func init() {
	platform.SetAccessibilityActionHook(PerformAccessibilityAction)
}

// syncPlatformAccessibility publishes a fresh semantic snapshot to VoiceOver
// when a property, focus or layout change marked the tree dirty.
func syncPlatformAccessibility(w *Window) {
	if w == nil || w.tree == nil {
		return
	}
	a11yMu.Lock()
	dirty := a11yDirty
	if dirty {
		a11yDirty = false
	}
	a11yMu.Unlock()
	if !dirty {
		return
	}
	refreshA11y(w)
	a11yMu.Lock()
	snapshot := a11yJSON
	a11yMu.Unlock()
	if snapshot != "" {
		platform.SetIOSA11ySnapshot(snapshot)
	}
}
