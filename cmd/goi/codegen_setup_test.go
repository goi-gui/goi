//go:build !js && !wasip1

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodegenCompilesSetupAndCleansUp(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	design := "setup {\n\tvar count = 0\n\tfunc inc() { count++ }\n}\nWindow {\n\tColumn {\n\t\tText { text: formatf(\"%d\", count) }\n\t\tButton { label: \"Go\" onClick: inc }\n\t}\n}"
	if err := os.WriteFile(filepath.Join(dir, "assets", "ui", "Main.goi"), []byte(design), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanup, designs, unsupported, err := prepareDesignCodegenDetailed(dir, "cmd", "assets")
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
	source, err := os.ReadFile(filepath.Join(dir, "goi_gen_setup", "p0", "setup.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"package setup0", "setupgen.RegisterCompiled", "func GoiNewSetup", "goiBridge"} {
		if !strings.Contains(string(source), want) {
			t.Errorf("generated setup package missing %q:\n%s", want, source)
		}
	}
	cleanup()
	for _, path := range []string{"cmd/goi_design_gen.go", "cmd/goi_setup_gen.go", "goi_gen_setup"} {
		if _, err := os.Stat(filepath.Join(dir, path)); err == nil {
			t.Fatalf("%s was not cleaned up", path)
		}
	}
}
