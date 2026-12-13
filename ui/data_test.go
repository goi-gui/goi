package ui

import (
	"os"
	"testing"
)

// TestDataDirCreatesTheAppDirectory: an app that saves a file needs a directory
// that exists, and a second call must name the same one.
func TestDataDirCreatesTheAppDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)

	first := DataDir()
	if first == "" {
		t.Fatal("DataDir returned an empty path")
	}
	info, err := os.Stat(first)
	if err != nil || !info.IsDir() {
		t.Fatalf("DataDir %q is not a directory: %v", first, err)
	}
	if second := DataDir(); second != first {
		t.Fatalf("second call = %q, want %q", second, first)
	}
}
