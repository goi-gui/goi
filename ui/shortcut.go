package ui

import (
	"fmt"
	"strings"

	"github.com/goi-gui/goi/internal/tree"
)

// shortcutBinding is one registered global accelerator.
type shortcutBinding struct {
	key                          tree.Key
	mod, ctrl, shift, alt, super bool
	fn                           func()
}

// sameCombo reports whether two bindings name the same key combination.
func (b shortcutBinding) sameCombo(o shortcutBinding) bool {
	return b.key == o.key && b.mod == o.mod && b.ctrl == o.ctrl &&
		b.shift == o.shift && b.alt == o.alt && b.super == o.super
}

// matches reports whether a key press satisfies the binding. Mod matches the
// platform's primary modifier (Ctrl elsewhere, Super on macOS); explicit Ctrl
// and Super only match themselves. Shift and Alt must match exactly.
func (b shortcutBinding) matches(k tree.Key, m tree.Mods) bool {
	if b.key != k || b.shift != m.Shift || b.alt != m.Alt {
		return false
	}
	if b.mod {
		if !m.Control() {
			return false
		}
		if b.ctrl && !m.Ctrl {
			return false
		}
		if b.super && !m.Super {
			return false
		}
		return true
	}
	return m.Ctrl == b.ctrl && m.Super == b.super
}

// parseShortcut reads a spec such as "Mod+K", "Ctrl+Shift+P" or "Alt+Left".
// Modifiers are Mod/Primary, Ctrl/Control, Shift, Alt/Option and
// Super/Meta/Cmd/Command. A global shortcut needs a non-Shift modifier, so
// typing a plain or shifted key in a text field never fires one.
func parseShortcut(spec string) (shortcutBinding, error) {
	var b shortcutBinding
	parts := strings.Split(spec, "+")
	if len(parts) == 0 {
		return b, fmt.Errorf("shortcut %q: empty", spec)
	}
	havenKey := false
	for _, raw := range parts {
		tok := strings.ToUpper(strings.TrimSpace(raw))
		if tok == "" {
			return b, fmt.Errorf("shortcut %q: empty part", spec)
		}
		switch tok {
		case "MOD", "PRIMARY":
			b.mod = true
			continue
		case "CTRL", "CONTROL":
			b.ctrl = true
			continue
		case "SHIFT":
			b.shift = true
			continue
		case "ALT", "OPTION":
			b.alt = true
			continue
		case "SUPER", "META", "CMD", "COMMAND", "WIN":
			b.super = true
			continue
		}
		if havenKey {
			return b, fmt.Errorf("shortcut %q: more than one key", spec)
		}
		key, ok := shortcutKey(tok)
		if !ok {
			return b, fmt.Errorf("shortcut %q: unknown key %q", spec, raw)
		}
		b.key = key
		havenKey = true
	}
	if !havenKey {
		return b, fmt.Errorf("shortcut %q: no key", spec)
	}
	if !b.mod && !b.ctrl && !b.alt && !b.super {
		return b, fmt.Errorf("shortcut %q: needs Ctrl, Mod, Alt or Super", spec)
	}
	return b, nil
}

// shortcutKey maps a key token to a tree.Key.
func shortcutKey(tok string) (tree.Key, bool) {
	if len(tok) == 1 && tok[0] >= 'A' && tok[0] <= 'Z' {
		return tree.KeyA + tree.Key(tok[0]-'A'), true
	}
	switch tok {
	case "ENTER", "RETURN":
		return tree.KeyEnter, true
	case "ESC", "ESCAPE":
		return tree.KeyEscape, true
	case "SPACE":
		return tree.KeySpace, true
	case "TAB":
		return tree.KeyTab, true
	case "BACKSPACE", "BACK":
		return tree.KeyBackspace, true
	case "DELETE", "DEL":
		return tree.KeyDelete, true
	case "LEFT", "ARROWLEFT":
		return tree.KeyLeft, true
	case "RIGHT", "ARROWRIGHT":
		return tree.KeyRight, true
	case "UP", "ARROWUP":
		return tree.KeyUp, true
	case "DOWN", "ARROWDOWN":
		return tree.KeyDown, true
	case "HOME":
		return tree.KeyHome, true
	case "END":
		return tree.KeyEnd, true
	}
	return tree.KeyNone, false
}

// BindShortcut registers a window-wide keyboard shortcut that fires whether or
// not a text field has focus, such as "Mod+K" to open a command palette:
//
//	if err := win.BindShortcut("Mod+K", palette.Toggle); err != nil { ... }
//
// Register shortcuts in Bind; a hot reload runs Bind again and replaces the
// table. Binding the same combination again replaces its handler, and a nil
// handler removes it. BindShortcut returns an error for an unknown key or a
// spec without Ctrl, Mod, Alt or Super.
func (w *Window) BindShortcut(spec string, fn func()) error {
	if w == nil {
		return fmt.Errorf("shortcut %q: no window", spec)
	}
	b, err := parseShortcut(spec)
	if err != nil {
		return err
	}
	for i := range w.shortcuts {
		if w.shortcuts[i].sameCombo(b) {
			if fn == nil {
				w.shortcuts = append(w.shortcuts[:i], w.shortcuts[i+1:]...)
			} else {
				w.shortcuts[i].fn = fn
			}
			return nil
		}
	}
	if fn == nil {
		return nil
	}
	b.fn = fn
	w.shortcuts = append(w.shortcuts, b)
	return nil
}

// handleShortcut runs the first registered shortcut that matches and reports
// whether one consumed the key.
func (w *Window) handleShortcut(k tree.Key, mods tree.Mods) bool {
	if w == nil {
		return false
	}
	for _, b := range w.shortcuts {
		if b.fn != nil && b.matches(k, mods) {
			fn := b.fn
			fn()
			return true
		}
	}
	return false
}
