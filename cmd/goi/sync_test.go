//go:build !js && !wasip1

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestSyncDirOnlyUpdatesChangedEntries: syncing an app bundle keeps unchanged
// files in place and drops files removed from the source.
func TestSyncDirOnlyUpdatesChangedEntries(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	for name, content := range map[string]string{"keep.txt": "keep", "change.txt": "one", "old.txt": "stale"} {
		if err := os.MkdirAll(src, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := syncDir(src, dst); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dst, "keep.txt")
	old := time.Unix(12345, 0)
	if err := os.Chtimes(keep, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "change.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(src, "old.txt")); err != nil {
		t.Fatal(err)
	}
	if err := syncDir(src, dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(keep)
	if err != nil || !info.ModTime().Equal(old) {
		t.Fatalf("unchanged file was rewritten: %v %v", info, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "change.txt")); string(b) != "two" {
		t.Fatalf("changed file = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "new.txt")); string(b) != "new" {
		t.Fatalf("new file = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dst, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("stale file survived sync: %v", err)
	}
}
