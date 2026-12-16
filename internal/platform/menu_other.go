//go:build (!darwin && !windows) || ios

package platform

// SetAppMenu is available on macOS only; other platforms have no standard
// application menu bar and use an in-app Menubar instead.
func SetAppMenu(win *Window, menus []Menu, onSelect func(string)) error {
	return ErrMenuUnsupported
}
