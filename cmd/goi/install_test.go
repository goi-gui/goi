//go:build !js && !wasip1

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallLinuxFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	data := filepath.Join(home, "share")
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("PATH", filepath.Join(home, ".local", "bin"))

	src := t.TempDir()
	binary := filepath.Join(src, "myapp")
	if err := os.WriteFile(binary, []byte("ELF"), 0o755); err != nil {
		t.Fatal(err)
	}
	icon := filepath.Join(src, "icon.png")
	writePackIcon(t, icon, 256, 256)
	sdl := filepath.Join(src, "libSDL3.so.0")
	if err := os.WriteFile(sdl, []byte("SDL"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config{Name: "myapp", ID: "com.example.myapp"}
	var stdout, stderr bytes.Buffer
	if err := installLinuxFiles(cfg, binary, icon, sdl, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}

	appDir := filepath.Join(home, ".local", "lib", "myapp")
	installed := filepath.Join(appDir, "myapp")
	if b, err := os.ReadFile(installed); err != nil || string(b) != "ELF" {
		t.Fatalf("binary = %q, %v", b, err)
	}
	if info, err := os.Stat(installed); err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("binary mode = %v, %v; want 0755", info.Mode().Perm(), err)
	}
	if b, err := os.ReadFile(filepath.Join(appDir, "libSDL3.so.0")); err != nil || string(b) != "SDL" {
		t.Fatalf("SDL3 = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "SDL3-LICENSE.txt")); err != nil {
		t.Fatalf("SDL3 license missing: %v", err)
	}

	link := filepath.Join(home, ".local", "bin", "myapp")
	if target, err := os.Readlink(link); err != nil || target != installed {
		t.Fatalf("link target = %q, %v; want %q", target, err, installed)
	}
	if _, err := os.Stat(filepath.Join(data, "icons", "hicolor", "256x256", "apps", "com.example.myapp.png")); err != nil {
		t.Fatalf("icon missing: %v", err)
	}
	desktop, err := os.ReadFile(filepath.Join(data, "applications", "com.example.myapp.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Type=Application",
		"Name=myapp",
		`Exec="` + link + `"`,
		"Icon=com.example.myapp",
		"Terminal=false",
	} {
		if !strings.Contains(string(desktop), want) {
			t.Fatalf("desktop entry lacks %q:\n%s", want, desktop)
		}
	}
	if !strings.Contains(stdout.String(), link) {
		t.Fatalf("stdout = %q, want the installed path", stdout.String())
	}
}

func TestInstallLinuxWarnsMissingPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "share"))
	t.Setenv("PATH", "")

	src := t.TempDir()
	binary := filepath.Join(src, "myapp")
	icon := filepath.Join(src, "icon.png")
	if err := os.WriteFile(binary, []byte("ELF"), 0o755); err != nil {
		t.Fatal(err)
	}
	writePackIcon(t, icon, 256, 256)

	var stdout, stderr bytes.Buffer
	cfg := config{Name: "myapp", ID: "com.example.myapp"}
	if err := installLinuxFiles(cfg, binary, icon, "", &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "not in PATH") {
		t.Fatalf("stderr = %q, want a PATH warning", stderr.String())
	}
}

func TestDesktopExecQuotesReservedChars(t *testing.T) {
	if got := desktopExec("/home/a b/myapp"); got != `"/home/a b/myapp"` {
		t.Fatalf("desktopExec = %s", got)
	}
	if got := desktopExec(`/home/$a"b/myapp`); got != `"/home/\$a\"b/myapp"` {
		t.Fatalf("desktopExec escaped = %s", got)
	}
}

func TestInstallDarwinBundle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	src := filepath.Join(t.TempDir(), "myapp.app")
	if err := os.MkdirAll(filepath.Join(src, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "Contents", "MacOS", "myapp"), []byte("NEW"), 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(home, "Applications", "myapp.app")
	if err := os.MkdirAll(filepath.Join(dst, "Contents", "Old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "Contents", "Old", "stale"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	cfg := config{Name: "myapp", ID: "com.example.myapp"}
	if err := installDarwinBundle(cfg, src, &stdout); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "Contents", "MacOS", "myapp")); err != nil || string(b) != "NEW" {
		t.Fatalf("installed binary = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "Contents", "Old")); !os.IsNotExist(err) {
		t.Fatalf("stale bundle file survived: %v", err)
	}
}

func TestInstallWindowsPackageRunsSilent(t *testing.T) {
	var gotPath string
	var gotArgs []string
	runTool := func(path string, args, _ []string, _, _ io.Writer) error {
		gotPath, gotArgs = path, args
		return nil
	}
	if err := installWindowsPackage(`C:\dist\myapp-setup.exe`, runTool, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if gotPath != `C:\dist\myapp-setup.exe` || len(gotArgs) != 1 || gotArgs[0] != "/S" {
		t.Fatalf("installer call = %q %v, want /S", gotPath, gotArgs)
	}
}

func TestInstallRejectsUnknownDevice(t *testing.T) {
	err := installProject(".", installOptions{Device: "plan9"}, nil, nil, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "only android and ios") {
		t.Fatalf("err = %v, want an unsupported device error", err)
	}
}
