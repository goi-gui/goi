//go:build !js && !wasip1

package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildProjectRejectsUnsupportedSetup(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\nbuildFlags: [auto]\n")
	design := "setup {\n\tvar n = 0\n\ttype T struct{ n int }\n\tfunc (t T) M() int { return n }\n}\nWindow { Text { text: \"x\" } }\n"
	if err := os.WriteFile(filepath.Join(dir, "assets", "ui", "Main.goi"), []byte(design), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	_, err := buildProject(dir, runtime.GOOS, runtime.GOARCH, func(string, []string, io.Writer, io.Writer, []string) error {
		called = true
		return nil
	}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "cannot be compiled natively") {
		t.Fatalf("err = %v, want native setup compile error", err)
	}
	if called {
		t.Fatal("go build ran despite unsupported setup")
	}
}
