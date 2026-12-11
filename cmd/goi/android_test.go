//go:build !js && !wasip1

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAndroidDevices(t *testing.T) {
	out := `List of devices attached
435fdb57               device usb:1-5 product:sweet model:M2101K6G device:sweet transport_id:1
emulator-5554          unauthorized transport_id:2
192.168.1.7:5555       offline transport_id:3
`
	got := parseAndroidDevices(out)
	if len(got) != 3 {
		t.Fatalf("got %d devices, want 3: %+v", len(got), got)
	}
	if got[0].Serial != "435fdb57" || got[0].State != "device" || got[0].Model != "M2101K6G" {
		t.Errorf("first device = %+v", got[0])
	}
	// An entry without a model falls back to the serial, so a selector line is
	// never empty.
	if got[1].Model != "emulator-5554" || got[1].State != "unauthorized" {
		t.Errorf("second device = %+v", got[1])
	}
	if got[2].State != "offline" {
		t.Errorf("third device = %+v", got[2])
	}
}

func TestAndroidDiffSplitsDesignFromCode(t *testing.T) {
	before := map[string]fileStamp{"a/ui/Main.goi": {}, "a/main.go": {}}

	design := map[string]fileStamp{"a/ui/Main.goi": {size: 1}, "a/main.go": {}}
	if goChanged, designChanged := androidDiff(before, design); goChanged || !designChanged {
		t.Errorf("design edit = (%v, %v), want (false, true)", goChanged, designChanged)
	}

	code := map[string]fileStamp{"a/ui/Main.goi": {}, "a/main.go": {size: 1}}
	if goChanged, designChanged := androidDiff(before, code); !goChanged || designChanged {
		t.Errorf("code edit = (%v, %v), want (true, false)", goChanged, designChanged)
	}

	removed := map[string]fileStamp{"a/ui/Main.goi": {}}
	if goChanged, _ := androidDiff(before, removed); !goChanged {
		t.Error("a deleted file must rebuild")
	}
}

func TestEnsureAndroidProjectWritesTheAppId(t *testing.T) {
	dir := t.TempDir()
	cfg := config{Name: "Counter", ID: "com.example.counter", Assets: "assets", Entrypoint: "."}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	activity := filepath.Join(project.dir, "app", "src", "main", "java", "com", "example", "counter", "MainActivity.java")
	if _, err := os.Stat(activity); err != nil {
		t.Fatalf("activity: %v", err)
	}
	build, err := os.ReadFile(filepath.Join(project.dir, "app", "build.gradle"))
	if err != nil || !strings.Contains(string(build), "applicationId 'com.example.counter'") {
		t.Fatalf("application id: %v %s", err, build)
	}
	// A directory a user already tuned is never rewritten.
	settings := filepath.Join(project.dir, "settings.gradle")
	if err := os.WriteFile(settings, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureAndroidProject(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(settings); string(b) != "edited" {
		t.Error("an existing android/ directory was rewritten")
	}
}
