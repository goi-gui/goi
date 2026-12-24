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

func TestUninstallLinuxFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "share"))
	t.Setenv("PATH", filepath.Join(home, ".local", "bin"))

	src := t.TempDir()
	binary := filepath.Join(src, "myapp")
	if err := os.WriteFile(binary, []byte("ELF"), 0o755); err != nil {
		t.Fatal(err)
	}
	icon := filepath.Join(src, "icon.png")
	writePackIcon(t, icon, 256, 256)
	cfg := config{Name: "myapp", ID: "com.example.myapp"}
	if err := installLinuxFiles(cfg, binary, icon, "", io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	if err := uninstallLinuxFiles(cfg, &stdout); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "myapp"),
		filepath.Join(home, ".local", "lib", "myapp"),
		filepath.Join(home, "share", "applications", "com.example.myapp.desktop"),
		filepath.Join(home, "share", "icons", "hicolor", "256x256", "apps", "com.example.myapp.png"),
	} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still exists: %v", p, err)
		}
	}
	if !strings.Contains(stdout.String(), "uninstalled") {
		t.Fatalf("stdout = %q", stdout.String())
	}

	stdout.Reset()
	if err := uninstallLinuxFiles(cfg, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "not installed") {
		t.Fatalf("second uninstall = %q, want not installed", stdout.String())
	}
}

func TestUninstallDarwinBundle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := filepath.Join(home, "Applications", "myapp.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "myapp"), []byte("ELF"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config{Name: "myapp", ID: "com.example.myapp"}
	var stdout bytes.Buffer
	if err := uninstallDarwinBundle(cfg, &stdout); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(app); !os.IsNotExist(err) {
		t.Fatalf("bundle still exists: %v", err)
	}
	if !strings.Contains(stdout.String(), "uninstalled") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestUninstallWindowsRunsUninstallerSilent(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	uninstaller := filepath.Join(local, "Programs", "myapp", "uninstall.exe")
	if err := os.MkdirAll(filepath.Dir(uninstaller), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uninstaller, []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	var gotPath string
	var gotArgs []string
	runTool := func(path string, args, _ []string, _, _ io.Writer) error {
		gotPath, gotArgs = path, args
		return nil
	}
	cfg := config{Name: "myapp", ID: "com.example.myapp"}
	var stdout bytes.Buffer
	if err := uninstallWindows(cfg, runTool, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if gotPath != uninstaller || len(gotArgs) != 1 || gotArgs[0] != "/S" {
		t.Fatalf("uninstaller call = %q %v, want /S", gotPath, gotArgs)
	}

	stdout.Reset()
	if err := uninstallWindows(config{Name: "other", ID: "com.example.other"}, runTool, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "not installed") {
		t.Fatalf("stdout = %q, want not installed", stdout.String())
	}
}

func TestUninstallRejectsUnsafeName(t *testing.T) {
	dir := buildProjectDir(t, "name: ../victim\nid: com.example.myapp\n")
	if _, err := loadUninstallConfig(dir); err == nil || !strings.Contains(err.Error(), "package name") {
		t.Fatalf("err = %v, want an unsafe name error", err)
	}
}

func TestUninstallRejectsUnknownDevice(t *testing.T) {
	err := uninstallProject(".", uninstallOptions{Device: "plan9"}, nil, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "only android and ios") {
		t.Fatalf("err = %v, want an unsupported device error", err)
	}
}
