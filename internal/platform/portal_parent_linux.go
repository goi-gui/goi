package platform

import (
	"strconv"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

// ActivePortalParent returns the xdg-desktop-portal FileChooser parent_window
// identifier for the focused window: "wayland:<handle>" on Wayland (SDL exports
// the toplevel handle) or "x11:<hex id>" on X11. An empty string means the
// desktop has no parent to attach to.
func ActivePortalParent() string {
	p := activeWindowRef()
	if p == nil || p.win == nil {
		return ""
	}
	if props, err := (*sdl.Window)(p.win).Properties(); err == nil {
		if h := props.StringProperty(sdl.PROP_WINDOW_WAYLAND_XDG_TOPLEVEL_EXPORT_HANDLE_STRING, ""); h != "" {
			return "wayland:" + h
		}
	}
	if _, id := sdlX11Handles(p.win); id != 0 {
		return "x11:" + strconv.FormatUint(uint64(id), 16)
	}
	return ""
}
