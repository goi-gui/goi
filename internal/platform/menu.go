package platform

import (
	"errors"
	"strings"
)

// ErrMenuUnsupported is returned where no native application menu backend
// exists (Linux, Android, the browser); use an in-app Menubar there.
var ErrMenuUnsupported = errors.New("goi: native application menu is not supported on this platform")

// Menu is one top-level native application menu.
type Menu struct {
	Label string
	Items []MenuItem
}

// MenuItem is one native menu row. ID is the value delivered to the onSelect
// callback; Shortcut uses BindShortcut syntax (Mod+N, Ctrl+Shift+S, ...).
type MenuItem struct {
	ID        string
	Label     string
	Shortcut  string
	Disabled  bool
	Checked   bool
	Separator bool
	Submenu   []MenuItem
}

// Menu modifier bits from ParseMenuShortcut. Mod maps to Command on macOS and
// Control on Windows/Linux.
const (
	MenuModMod uint8 = 1 << iota
	MenuModCtrl
	MenuModAlt
	MenuModShift
	MenuModSuper
)

// ParseMenuShortcut reads "Mod+Shift+S" into a canonical key ("S", "F5",
// "Enter", "Escape", ...) and modifier bits. It reports false for an empty or
// malformed shortcut; callers may still show the label without an accelerator.
func ParseMenuShortcut(s string) (key string, mods uint8, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", 0, false
	}
	parts := strings.Split(s, "+")
	for i, raw := range parts {
		token := strings.TrimSpace(raw)
		if token == "" {
			return "", 0, false
		}
		if i < len(parts)-1 {
			switch strings.ToLower(token) {
			case "mod", "cmdorctrl":
				mods |= MenuModMod
			case "ctrl", "control":
				mods |= MenuModCtrl
			case "alt", "option":
				mods |= MenuModAlt
			case "shift":
				mods |= MenuModShift
			case "super", "cmd", "command", "meta":
				mods |= MenuModSuper
			default:
				return "", 0, false
			}
			continue
		}
		if key != "" {
			return "", 0, false
		}
		key = canonicalMenuKey(token)
		if key == "" {
			return "", 0, false
		}
	}
	if key == "" {
		return "", 0, false
	}
	return key, mods, true
}

func canonicalMenuKey(token string) string {
	if len(token) == 1 {
		c := token[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return string(c)
		}
	}
	switch strings.ToLower(token) {
	case "enter", "return":
		return "Enter"
	case "esc", "escape":
		return "Escape"
	case "tab":
		return "Tab"
	case "space":
		return "Space"
	case "backspace":
		return "Backspace"
	case "delete", "del":
		return "Delete"
	case "up":
		return "Up"
	case "down":
		return "Down"
	case "left":
		return "Left"
	case "right":
		return "Right"
	}
	if len(token) >= 2 && (token[0] == 'f' || token[0] == 'F') {
		n := 0
		for _, r := range token[1:] {
			if r < '0' || r > '9' || n > 99 {
				return ""
			}
			n = n*10 + int(r-'0')
		}
		if n >= 1 && n <= 12 {
			return "F" + token[1:]
		}
	}
	return ""
}
