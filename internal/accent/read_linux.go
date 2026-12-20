//go:build linux && !android

package accent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

func read() (Color, error) {
	if c, ok := readDMS(); ok {
		return c, nil
	}
	if c, ok := readPortal(); ok {
		return c, nil
	}
	if c, ok := readKDE(); ok {
		return c, nil
	}
	if c, ok := readGSettings(); ok {
		return c, nil
	}
	return Color{}, ErrUnsupported
}

func dmsRunning() bool {
	pids, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, p := range pids {
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			continue
		}
		args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		if len(args) < 2 {
			continue
		}
		base := filepath.Base(args[0])
		if base == "dms" && (args[1] == "run" || args[1] == "qs") {
			return true
		}
	}
	return false
}

func dmsColorsPath() string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "DankMaterialShell", "dms-colors.json")
}

func readDMS() (Color, bool) {
	if !dmsRunning() {
		return Color{}, false
	}
	p := dmsColorsPath()
	if p == "" {
		return Color{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Color{}, false
	}
	return parseDMS(b)
}

func readPortal() (Color, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	conn, err := dbus.SessionBus()
	if err != nil {
		return Color{}, false
	}
	var v dbus.Variant
	obj := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	if err := obj.CallWithContext(ctx, "org.freedesktop.portal.Settings.Read", 0,
		"org.freedesktop.appearance", "accent-color").Store(&v); err != nil {
		return Color{}, false
	}
	return parsePortalValue(v)
}

func readKDE() (Color, bool) {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Color{}, false
		}
		config = filepath.Join(home, ".config")
	}
	b, err := os.ReadFile(filepath.Join(config, "kdeglobals"))
	if err != nil {
		return Color{}, false
	}
	return parseKDE(b)
}

func readGSettings() (Color, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gsettings", "get", "org.gnome.desktop.interface", "accent-color").Output()
	if err != nil {
		return Color{}, false
	}
	return parseGsettings(out)
}
