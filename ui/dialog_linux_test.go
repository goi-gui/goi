//go:build linux && !android && !js

package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestFileURIToPath(t *testing.T) {
	cases := map[string]string{
		"file:///tmp/a%20b.txt":     "/tmp/a b.txt",
		"file://localhost/tmp/x.go": "/tmp/x.go",
	}
	for uri, want := range cases {
		if got, err := fileURIToPath(uri); err != nil || got != want {
			t.Errorf("fileURIToPath(%q) = %q, %v; want %q", uri, got, err, want)
		}
	}
	for _, uri := range []string{"https://example.com/a", "file://remote/tmp/a"} {
		if _, err := fileURIToPath(uri); err == nil {
			t.Errorf("fileURIToPath(%q) succeeded", uri)
		}
	}
}

func TestPortalFilterSignature(t *testing.T) {
	pf := portalFilters([]FileFilter{
		{Name: "Goi", Patterns: []string{"*.goi", "*.txt"}},
		{Patterns: []string{"*"}},
	})
	if len(pf) != 2 || pf[0].Name != "Goi" || len(pf[0].Rules) != 2 || pf[0].Rules[0].Type != 0 {
		t.Fatalf("portalFilters = %+v", pf)
	}
	if got := dbus.SignatureOf(pf).String(); got != "a(sa(us))" {
		t.Fatalf("portal filters signature = %q, want a(sa(us))", got)
	}
	_ = dbus.MakeVariantWithSignature(pf, dbus.SignatureOf(pf))
}

func TestCommandDialogArgs(t *testing.T) {
	o := newDialogOptions([]DialogOption{
		DialogTitle("Pick"),
		DialogDir("/tmp"),
		DialogFilename("note.txt"),
		DialogFilters(FileFilter{Name: "Text", Patterns: []string{"*.txt"}}),
	})
	kd := strings.Join(kdialogArgs(linuxOpenFile, o), " ")
	if !strings.Contains(kd, "--getopenfilename") || !strings.Contains(kd, "/tmp") || !strings.Contains(kd, "Text (*.txt)") {
		t.Fatalf("kdialog open args = %q", kd)
	}
	kf := strings.Join(kdialogArgs(linuxOpenFolder, o), " ")
	if !strings.Contains(kf, "--getexistingdirectory") || strings.Contains(kf, "Text (*.txt)") {
		t.Fatalf("kdialog folder args = %q", kf)
	}
	yad := strings.Join(yadArgs(linuxSaveFile, o), " ")
	if !strings.Contains(yad, "--save") || !strings.Contains(yad, "/tmp/note.txt") || !strings.Contains(yad, "Text|*.txt") {
		t.Fatalf("yad save args = %q", yad)
	}
}

func TestPortalContextCancelable(t *testing.T) {
	// A caller context that is already done must not open anything.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, used, err := portalFileDialog(linuxOpenFile, newDialogOptions([]DialogOption{DialogContext(ctx)}))
	if used && err == nil {
		t.Fatal("canceled context returned a file dialog result")
	}
}
