package m3

import "strings"

// Kbd keycap geometry.
const (
	KbdKeyHeight = 24.0
	KbdKeyPadX   = 6.0
	KbdGap       = 4.0
	KbdMinKeyW   = 24.0
	KbdGlyphSize = 16.0
	// KbdWindowsGlyph marks the Windows key, which paint draws as four panes
	// because Material Symbols has no Windows logo.
	KbdWindowsGlyph = "windows_logo"
)

// KbdKeys splits a shortcut at `+`, trimming spaces and dropping empty keys.
// `PLUS` or an escaped `\+` names the plus key itself.
func KbdKeys(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	var b strings.Builder
	flush := func() {
		key := strings.TrimSpace(b.String())
		b.Reset()
		if key == "" {
			return
		}
		if strings.EqualFold(key, "plus") {
			key = "+"
		}
		out = append(out, key)
	}
	escaped := false
	for _, r := range s {
		if escaped {
			b.WriteRune(r)
			escaped = false
			continue
		}
		switch r {
		case '\\':
			escaped = true
		case '+':
			flush()
		default:
			b.WriteRune(r)
		}
	}
	if escaped {
		b.WriteRune('\\')
	}
	flush()
	return out
}

// KbdGlyph maps a key name to the symbol painted instead of its text, or "" to
// draw the key as text.
func KbdGlyph(key string) string {
	switch strings.ToLower(strings.Join(strings.Fields(key), " ")) {
	case "command", "cmd", "meta", "super", "⌘":
		return "keyboard_command_key"
	case "option", "opt", "alt", "⌥":
		return "keyboard_option_key"
	case "control", "ctrl", "⌃":
		return "keyboard_control_key"
	case "shift", "⇧":
		return "shift"
	case "tab", "⇥":
		return "keyboard_tab"
	case "enter", "return", "⏎":
		return "keyboard_return"
	case "backspace", "⌫":
		return "keyboard_backspace"
	case "capslock", "caps lock", "⇪":
		return "keyboard_capslock"
	case "space", "spacebar", "␣":
		return "space_bar"
	case "windows", "win", "⊞":
		return KbdWindowsGlyph
	}
	return ""
}

// KbdName is the readable name a hover tooltip shows for a symbol key.
func KbdName(key string) string {
	switch strings.ToLower(strings.Join(strings.Fields(key), " ")) {
	case "command", "cmd", "⌘":
		return "Command"
	case "option", "opt", "⌥":
		return "Option"
	case "alt":
		return "Alt"
	case "control", "ctrl", "⌃":
		return "Control"
	case "shift", "⇧":
		return "Shift"
	case "tab", "⇥":
		return "Tab"
	case "enter", "return", "⏎":
		return "Enter"
	case "backspace", "⌫":
		return "Backspace"
	case "capslock", "caps lock", "⇪":
		return "Caps Lock"
	case "space", "spacebar", "␣":
		return "Space"
	case "meta":
		return "Meta"
	case "super":
		return "Super"
	case "windows", "win", "⊞":
		return "Windows"
	}
	return key
}

// KbdKeyWidth is a keycap's width for one label's measured width.
func KbdKeyWidth(textW float64) float64 {
	if w := textW + 2*KbdKeyPadX; w > KbdMinKeyW {
		return w
	}
	return KbdMinKeyW
}
