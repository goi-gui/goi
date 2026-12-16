//go:build !js && !wasip1

package main

import (
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/asset"
)

func TestCompileDesignAssetsRunsAtBuildTime(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	designs, err := compileDesignAssets(filepath.Join(dir, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(designs) != 1 || designs[0].name != "ui/Main.goi" {
		t.Fatalf("designs = %+v", designs)
	}
	raw, err := base64.StdEncoding.DecodeString(designs[0].data)
	if err != nil {
		t.Fatal(err)
	}
	b, err := asset.DecodeCompiledBundle(raw)
	if err != nil {
		t.Fatal(err)
	}
	if b.File == nil || b.File.Root == nil || b.File.Root.Name != "Window" {
		t.Fatalf("decoded design root = %+v", b.File)
	}
}

func TestBuildProjectRejectsInvalidDesignBeforeGoBuild(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	if err := os.WriteFile(filepath.Join(dir, "assets", "ui", "Main.goi"), []byte("Window { NotAComponent { } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	_, err := buildProject(dir, runtime.GOOS, runtime.GOARCH, func(string, []string, io.Writer, io.Writer, []string) error {
		called = true
		return nil
	}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "NotAComponent") {
		t.Fatalf("err = %v, want unknown component diagnostic", err)
	}
	if called {
		t.Fatal("go build ran despite invalid design")
	}
}

func TestBuildProjectCompilesFragmentsIntoEntry(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	if err := os.WriteFile(filepath.Join(dir, "assets", "ui", "Part.goi"), []byte("Column { Text { text: \"part\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "ui", "Main.goi"), []byte("import \"./Part.goi\"\nWindow { Part { } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	designs, err := compileDesignAssets(filepath.Join(dir, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(designs) != 1 || designs[0].name != "ui/Main.goi" {
		t.Fatalf("designs = %+v", designs)
	}
}
