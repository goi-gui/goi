//go:build !js && !android

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveAndLoadWindowStateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "goi", "window-main.json")
	want := savedWindowState{X: -20, Y: 40, W: 900, H: 640, Maximized: true}
	if err := saveDesktopWindowStateTo(path, want); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"Maximized": true`) {
		t.Fatalf("state file = %s", b)
	}
	got, ok := loadDesktopWindowStateFrom(path)
	if !ok || got != want {
		t.Fatalf("loaded %+v ok=%v, want %+v", got, ok, want)
	}
}

func TestLoadWindowStateIgnoresBadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadDesktopWindowStateFrom(path); ok {
		t.Fatal("corrupt state file loaded")
	}
	if err := os.WriteFile(path, []byte(`{"X":0,"Y":0,"W":0,"H":100}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadDesktopWindowStateFrom(path); ok {
		t.Fatal("zero-size state loaded")
	}
}

func BenchmarkFeature_WindowState(b *testing.B) {
	path := filepath.Join(b.TempDir(), "window-state.json")
	st := savedWindowState{X: 120, Y: 80, W: 1280, H: 720, Maximized: true}
	if err := saveDesktopWindowStateTo(path, st); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := saveDesktopWindowStateTo(path, st); err != nil {
			b.Fatal(err)
		}
		got, ok := loadDesktopWindowStateFrom(path)
		if !ok || got != st {
			b.Fatalf("state = %+v ok=%v", got, ok)
		}
	}
}
