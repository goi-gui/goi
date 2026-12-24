//go:build !js && !wasip1

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGeneratedFilesAreReused: a repeated build keeps the same files and
// writes only the one whose content changed.
func TestGeneratedFilesAreReused(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	old := time.Unix(12345, 0)
	stamp := func(path string) {
		t.Helper()
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	unchanged := func(path string) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(old) {
			t.Errorf("%s was rewritten unchanged", path)
		}
	}

	androidConfig := config{ID: "com.example.app", Entrypoint: "cmd", Assets: "assets"}
	if err := prepareEmbed(dir, "cmd", "assets", true); err != nil {
		t.Fatal(err)
	}
	if err := prepareAndroidEntry(dir, androidConfig, true); err != nil {
		t.Fatal(err)
	}
	embedFile := filepath.Join(dir, "assets", "goi_embed_gen.go")
	cmdEmbed := filepath.Join(dir, "cmd", "goi_embed_gen.go")
	androidEntry := filepath.Join(dir, "cmd", "goi_android_gen.go")
	for _, path := range []string{embedFile, cmdEmbed, androidEntry} {
		stamp(path)
	}
	if err := prepareEmbed(dir, "cmd", "assets", true); err != nil {
		t.Fatal(err)
	}
	if err := prepareAndroidEntry(dir, androidConfig, true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{embedFile, cmdEmbed, androidEntry} {
		unchanged(path)
	}

	// Adding an asset updates the embed manifest without touching the entry's
	// registration file.
	if err := os.WriteFile(filepath.Join(dir, "assets", "extra.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := prepareEmbed(dir, "cmd", "assets", true); err != nil {
		t.Fatal(err)
	}
	unchanged(cmdEmbed)
	if b, _ := os.ReadFile(embedFile); !strings.Contains(string(b), "extra.txt") {
		t.Fatalf("embed manifest did not pick up the new asset:\n%s", b)
	}
	// Switching between dev and release updates the generated entry in place.
	if err := prepareAndroidEntry(dir, androidConfig, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(androidEntry); strings.Contains(string(b), "\tgoiDevLog()") {
		t.Fatalf("release entry still calls the dev log:\n%s", b)
	}
}

// TestPrepareAndroidEntryRemovesStaleGeneratedFile: once the project writes its
// own SDL_main entry, a generated entry left by an earlier build must not stay
// beside it and compile twice.
func TestPrepareAndroidEntryRemovesStaleGeneratedFile(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	cfg := config{ID: "com.example.app", Entrypoint: "cmd", Assets: "assets"}
	if err := prepareAndroidEntry(dir, cfg, true); err != nil {
		t.Fatal(err)
	}
	generated := filepath.Join(dir, "cmd", "goi_android_gen.go")
	if _, err := os.Stat(generated); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(dir, "cmd", "sdl_main.go")
	if err := os.WriteFile(own, []byte("package main\n\n// SDL_main\nfunc userMain() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := prepareAndroidEntry(dir, cfg, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(generated); !os.IsNotExist(err) {
		t.Fatalf("stale generated entry survived beside the user's own: %v", err)
	}
}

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
