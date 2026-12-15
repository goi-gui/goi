//go:build !js && !android

package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	loadSavedWindowState = loadDesktopWindowState
	saveSavedWindowState = saveDesktopWindowState
}

// loadDesktopWindowState reads a saved state file. A missing or corrupt file is
// treated as "no saved state" so a bad file never blocks startup.
func loadDesktopWindowState(name string) (savedWindowState, bool) {
	path, ok := windowStatePath(name)
	if !ok {
		return savedWindowState{}, false
	}
	return loadDesktopWindowStateFrom(path)
}

func loadDesktopWindowStateFrom(path string) (savedWindowState, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return savedWindowState{}, false
	}
	var disk struct {
		X, Y, W, H int
		Maximized  bool
	}
	if err := json.Unmarshal(b, &disk); err != nil || disk.W <= 0 || disk.H <= 0 {
		return savedWindowState{}, false
	}
	return savedWindowState{X: disk.X, Y: disk.Y, W: disk.W, H: disk.H, Maximized: disk.Maximized}, true
}

// saveDesktopWindowState writes the remembered geometry to the user config
// directory, creating it on first use.
func saveDesktopWindowState(name string, st savedWindowState) error {
	path, ok := windowStatePath(name)
	if !ok || st.W <= 0 || st.H <= 0 {
		return nil
	}
	return saveDesktopWindowStateTo(path, st)
}

func saveDesktopWindowStateTo(path string, st savedWindowState) error {
	if st.W <= 0 || st.H <= 0 {
		return nil
	}
	b, err := json.MarshalIndent(struct {
		X, Y, W, H int
		Maximized  bool
	}{st.X, st.Y, st.W, st.H, st.Maximized}, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	err = os.WriteFile(path, b, 0o644)
	if err != nil && os.IsNotExist(err) {
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr != nil {
			return mkErr
		}
		err = os.WriteFile(path, b, 0o644)
	}
	return err
}

func windowStatePath(name string) (string, bool) {
	if strings.TrimSpace(name) == "" {
		return "", false
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "", false
	}
	return filepath.Join(dir, "goi", "window-"+safeWindowStateName(name)+".json"), true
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
