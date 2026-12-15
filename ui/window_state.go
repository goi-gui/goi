package ui

import (
	"strings"

	"github.com/goi-gui/goi/internal/platform"
)

// savedWindowState is the desktop window geometry remembered between runs.
// Maximized is stored separately from the normal bounds, so unmaximizing after
// a restart returns to the size and place the user last had.
type savedWindowState struct {
	X, Y, W, H int
	Maximized  bool
}

// screenRect is one display's usable desktop rectangle, in the same logical
// screen coordinates as the saved position.
type screenRect struct {
	X, Y, W, H int
}

// RememberWindowState saves the window's normal size, position and maximized
// state under name in the user config directory, and restores them the next
// time LoadWindow runs. Call it before LoadWindow. The browser and Android
// builds accept the call but do not persist window geometry; on Wayland the
// compositor may ignore the position request.
func (a *App) RememberWindowState(name string) {
	if a == nil {
		return
	}
	a.windowStateName = name
}

// loadSavedWindowState is replaced by the desktop build; the other builds do
// not persist window geometry.
var loadSavedWindowState = func(name string) (savedWindowState, bool) {
	return savedWindowState{}, false
}

// saveSavedWindowState is replaced by the desktop build; the other builds do
// not persist window geometry.
var saveSavedWindowState = func(name string, st savedWindowState) error {
	return nil
}

// fitWindowState keeps a remembered window on a connected display. It clamps an
// oversized window to the primary display and centres a window that would be
// offscreen (for example after a monitor was unplugged), while leaving a rect
// that still overlaps a screen by a usable title-bar corner alone.
func fitWindowState(st savedWindowState, screens []screenRect) savedWindowState {
	if len(screens) == 0 || st.W <= 0 || st.H <= 0 {
		return st
	}
	primary := screens[0]
	if st.W > primary.W {
		st.W = primary.W
	}
	if st.H > primary.H {
		st.H = primary.H
	}
	const minVisible = 32
	needX := min(minVisible, st.W)
	needY := min(minVisible, st.H)
	for _, s := range screens {
		ox := min(st.X+st.W, s.X+s.W) - max(st.X, s.X)
		oy := min(st.Y+st.H, s.Y+s.H) - max(st.Y, s.Y)
		if ox >= needX && oy >= needY {
			return st
		}
	}
	st.X = primary.X + (primary.W-st.W)/2
	st.Y = primary.Y + (primary.H-st.H)/2
	return st
}

func platformScreenRects(areas []platform.ScreenRect) []screenRect {
	out := make([]screenRect, 0, len(areas))
	for _, a := range areas {
		out = append(out, screenRect{X: a.X, Y: a.Y, W: a.W, H: a.H})
	}
	return out
}

func safeWindowStateName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	s := strings.Trim(b.String(), ".")
	if s == "" {
		return "window"
	}
	return s
}
