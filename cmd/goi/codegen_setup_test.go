//go:build !js && !wasip1

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodegenCompilesSetupAndReusesGeneratedFiles(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	design := "setup {\n\tvar count = 0\n\tfunc inc() { count++ }\n}\nWindow {\n\tColumn {\n\t\tText { text: formatf(\"%d\", count) }\n\t\tButton { label: \"Go\" onClick: inc }\n\t}\n}"
	if err := os.WriteFile(filepath.Join(dir, "assets", "ui", "Main.goi"), []byte(design), 0o644); err != nil {
		t.Fatal(err)
	}
	designs, unsupported, err := prepareDesignCodegenDetailed(dir, "cmd", "assets")
	if err != nil {
		t.Fatal(err)
	}
	if designs != 1 {
		t.Fatalf("designs = %d, want 1", designs)
	}
	if len(unsupported) != 0 {
		t.Fatalf("unsupported setup programs = %v", unsupported)
	}
	setupGen, err := os.ReadFile(filepath.Join(dir, "cmd", "goi_setup_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(setupGen), "/goi_gen_setup/p0") {
		t.Fatalf("setup import file:\n%s", setupGen)
	}
	setupPath := filepath.Join(dir, "goi_gen_setup", "p0", "setup.go")
	source, err := os.ReadFile(setupPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"//go:build goi_compiled_setup", "package setup0", "setupgen.RegisterCompiled", "func GoiNewSetup", "goiBridge"} {
		if !strings.Contains(string(source), want) {
			t.Errorf("generated setup package missing %q:\n%s", want, source)
		}
	}

	// A second unchanged build leaves the generated files and their mtimes alone.
	old := time.Unix(12345, 0)
	generated := []string{
		filepath.Join(dir, "cmd", "goi_design_gen.go"),
		filepath.Join(dir, "cmd", "goi_setup_gen.go"),
		setupPath,
	}
	for _, path := range generated {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	// A stale generated package from a previous build is dropped; a package
	// without the generated mark belongs to the project, so it is kept.
	setupStale := filepath.Join(dir, "goi_gen_setup", "p1")
	if err := os.MkdirAll(setupStale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(setupStale, "setup.go"), []byte(buildGeneratedMark+"\n\npackage setup1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	userSetup := filepath.Join(dir, "goi_gen_setup", "p2")
	if err := os.MkdirAll(userSetup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userSetup, "note.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := prepareDesignCodegenDetailed(dir, "cmd", "assets"); err != nil {
		t.Fatal(err)
	}
	for _, path := range generated {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(old) {
			t.Errorf("%s was rewritten unchanged", path)
		}
	}
	if _, err := os.Stat(setupStale); !os.IsNotExist(err) {
		t.Fatalf("stale generated setup package survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(userSetup, "note.txt")); err != nil {
		t.Fatalf("a project file in goi_gen_setup was removed: %v", err)
	}
}
