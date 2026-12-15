package update

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func makeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestAppBundlePathsAndExtraction(t *testing.T) {
	root, ok := appBundleRoot("/Applications/Mail.app/Contents/MacOS/Mail")
	if !ok || root != "/Applications/Mail.app" {
		t.Errorf("bundle root = %q ok=%v", root, ok)
	}
	if _, ok := appBundleRoot("/usr/local/bin/tool"); ok {
		t.Error("plain binary treated as bundle")
	}
	dir := t.TempDir()
	zp := filepath.Join(dir, "new.zip")
	makeZip(t, zp, map[string]string{
		"Mail.app/Contents/Info.plist": "plist",
		"Mail.app/Contents/MacOS/Mail": "binary",
	})
	out, err := extractAppBundleZip(zp, filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "Contents", "MacOS", "Mail")); err != nil {
		t.Errorf("extracted bundle missing binary: %v", err)
	}
	// Path traversal is rejected.
	bad := filepath.Join(dir, "bad.zip")
	makeZip(t, bad, map[string]string{"Evil.app/../../escape": "x"})
	if _, err := extractAppBundleZip(bad, filepath.Join(dir, "out2")); err == nil {
		t.Error("path traversal zip accepted")
	}
	// Zip without a top-level .app is rejected.
	noapp := filepath.Join(dir, "noapp.zip")
	makeZip(t, noapp, map[string]string{"Contents/Info.plist": "x"})
	if _, err := extractAppBundleZip(noapp, filepath.Join(dir, "out3")); err == nil {
		t.Error("zip without .app accepted")
	}
}
