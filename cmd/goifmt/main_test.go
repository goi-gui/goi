package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectWalksDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "parts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Main.goi", filepath.Join("parts", "Sidebar.goi"), "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("Window {}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := collect([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("collect = %v, want the two .goi files", got)
	}
	for _, name := range got {
		if filepath.Ext(name) != ".goi" {
			t.Errorf("collect included %q", name)
		}
	}
}

func TestUnifiedShowsChanges(t *testing.T) {
	got := string(unified("Main.goi", []byte("a\nb\n"), []byte("a\nc\n")))
	if !strings.Contains(got, " a\n") || !strings.Contains(got, "-b\n") || !strings.Contains(got, "+c\n") {
		t.Fatalf("diff = %q", got)
	}
}
