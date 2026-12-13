//go:build !js && !wasip1

package main

import (
	"image"
	"image/color"
	"image/png"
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

func TestEnsureAndroidResourcesUsesTheDesignIcon(t *testing.T) {
	dir := t.TempDir()
	iconPath := filepath.Join(dir, "assets", "icon.png")
	if err := os.MkdirAll(filepath.Dir(iconPath), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for x := 0; x < 256; x++ {
		for y := 0; y < 256; y++ {
			img.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	f, err := os.Create(iconPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()

	cfg := config{Name: "Counter", ID: "com.example.counter", Icon: "assets/icon.png", Assets: "assets", Entrypoint: "."}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		t.Fatal(err)
	}

	written, err := os.Open(filepath.Join(project.dir, "app", "src", "main", "res", "mipmap-xxxhdpi", "ic_launcher.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer written.Close()
	got, err := png.Decode(written)
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 192 || b.Dy() != 192 {
		t.Errorf("icon is %dx%d, want 192x192", b.Dx(), b.Dy())
	}
	if r, _, _, _ := got.At(96, 96).RGBA(); r>>8 < 200 {
		t.Errorf("icon pixel is not the design's red: %d", r>>8)
	}

	stat, err := os.Open(filepath.Join(project.dir, "app", "src", "main", "res", "drawable-xxxhdpi", "ic_stat_goi.png"))
	if err != nil {
		t.Fatalf("notification icon: %v", err)
	}
	defer stat.Close()
	statImg, err := png.Decode(stat)
	if err != nil {
		t.Fatal(err)
	}
	if b := statImg.Bounds(); b.Dx() != 96 || b.Dy() != 96 {
		t.Errorf("notification icon is %dx%d, want 96x96", b.Dx(), b.Dy())
	}
	if r, g, b, _ := statImg.At(48, 48).RGBA(); r != g || g != b {
		t.Errorf("notification icon is not white: %d %d %d", r>>8, g>>8, b>>8)
	}

	manifest, err := os.ReadFile(filepath.Join(project.dir, "app", "src", "main", "AndroidManifest.xml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	for _, want := range []string{`android:icon="@mipmap/ic_launcher"`, `android:theme="@style/GoiTheme"`} {
		if !strings.Contains(text, want) {
			t.Errorf("manifest is missing %s:\n%s", want, text)
		}
	}
}

func TestAndroidPermissions(t *testing.T) {
	got, err := androidPermissions([]string{"internet", " camera ", "android.permission.READ_CONTACTS", "internet"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"android.permission.INTERNET", "android.permission.CAMERA", "android.permission.READ_CONTACTS"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if _, err := androidPermissions([]string{"internet access"}); err == nil {
		t.Error("a name with a space was accepted")
	}
}

func TestPatchAndroidManifestAddsPermissionsOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "AndroidManifest.xml")
	source := `<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android">
    <uses-permission android:name="android.permission.INTERNET" />
    <application android:label="Counter">
        <activity android:name=".MainActivity" android:theme="@android:style/Theme.NoTitleBar.Fullscreen" />
    </application>
</manifest>
`
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	permissions, err := androidPermissions([]string{"internet", "camera"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := patchAndroidManifest(path, permissions, "", "counter"); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{
		`<uses-permission android:name="android.permission.CAMERA" />`,
		`android:icon="@mipmap/ic_launcher"`,
		`android:theme="@style/GoiTheme"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("manifest is missing %s:\n%s", want, text)
		}
	}
	if n := strings.Count(text, "android.permission.INTERNET"); n != 1 {
		t.Errorf("INTERNET is declared %d times:\n%s", n, text)
	}
	if n := strings.Count(text, "android.permission.CAMERA"); n != 1 {
		t.Errorf("CAMERA is declared %d times:\n%s", n, text)
	}

	// A permission added later still lands: the manifest already carries the
	// theme and the icon, so nothing else marks it as changed.
	more, err := androidPermissions([]string{"internet", "camera", "microphone"})
	if err != nil {
		t.Fatal(err)
	}
	if err := patchAndroidManifest(path, more, "", "counter"); err != nil {
		t.Fatal(err)
	}
	late, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(late), "android.permission.MICROPHONE") {
		t.Errorf("a later permission was not added:\n%s", late)
	}
}

func TestAndroidScheme(t *testing.T) {
	if got := androidScheme(config{ID: "com.example.auth"}); got != "auth" {
		t.Errorf("default scheme = %q, want auth", got)
	}
	if got := androidScheme(config{ID: "com.example.auth", Android: android{Scheme: "myapp"}}); got != "myapp" {
		t.Errorf("configured scheme = %q, want myapp", got)
	}
	for _, ok := range []string{"auth", "my-app+1.0"} {
		if !validAndroidScheme(ok) {
			t.Errorf("%q was rejected", ok)
		}
	}
	for _, bad := range []string{"", "Auth", "my app", "my_app"} {
		if validAndroidScheme(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// TestAndroidLinksAndShareTarget: the manifest makes the app openable by a link
// on its own scheme and a target for shared text, without stacking a second
// activity and without duplicating the filters on the next run.
func TestAndroidLinksAndShareTarget(t *testing.T) {
	dir := t.TempDir()
	cfg := config{Name: "Auth", ID: "com.example.auth", Assets: "assets", Entrypoint: "."}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := ensureAndroidResources(dir, cfg, project); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(project.dir, "app", "src", "main", "AndroidManifest.xml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{
		`android:scheme="auth"`,
		`android:launchMode="singleTask"`,
		`android:mimeType="text/plain"`,
		`android:name="android.permission.ACCESS_NETWORK_STATE"`,
		`android.intent.action.SEND`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("manifest is missing %s:\n%s", want, text)
		}
	}
	for _, once := range []string{`android:scheme="auth"`, `android:launchMode="singleTask"`} {
		if n := strings.Count(text, once); n != 1 {
			t.Errorf("%s appears %d times:\n%s", once, n, text)
		}
	}
}

func TestAndroidTargets(t *testing.T) {
	arm, ok := androidTargetByABI("arm64-v8a")
	if !ok || arm.GOARCH != "arm64" || arm.Triple != "aarch64-linux-android" ||
		arm.OpenSSL != "android-arm64" || arm.Dir != "arm64" {
		t.Errorf("arm64 target = %+v", arm)
	}
	x86, ok := androidTargetByABI("x86_64")
	if !ok || x86.GOARCH != "amd64" || x86.Triple != "x86_64-linux-android" ||
		x86.OpenSSL != "android-x86_64" || x86.Dir != "x86_64" {
		t.Errorf("x86_64 target = %+v", x86)
	}
	if _, ok := androidTargetByABI("armeabi-v7a"); ok {
		t.Error("armeabi-v7a is not a target goi builds")
	}
	if got := defaultAndroidTarget().ABI; got != "arm64-v8a" {
		t.Errorf("default target = %s, want arm64-v8a", got)
	}
}

// TestInstallAndroidLibsKeepsOneABI: a leftover directory from a build for
// another device would be packaged too, and the ABI this device cannot run is
// what makes the install fail.
func TestInstallAndroidLibsKeepsOneABI(t *testing.T) {
	dir := t.TempDir()
	for _, abi := range []string{"arm64-v8a", "x86_64"} {
		if err := os.MkdirAll(filepath.Join(dir, abi), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	x86, _ := androidTargetByABI("x86_64")
	if err := installAndroidLibs(dir, x86); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "arm64-v8a")); !os.IsNotExist(err) {
		t.Error("the arm64 library survived an x86_64 build")
	}
	if _, err := os.Stat(filepath.Join(dir, "x86_64")); err != nil {
		t.Errorf("the x86_64 directory is missing: %v", err)
	}
}

// TestAndroidGradleHasNoAbiFilter: the ABI comes from whatever goi put in
// jniLibs, so one project builds for a phone and for an emulator.
func TestAndroidGradleHasNoAbiFilter(t *testing.T) {
	files := androidProjectFiles(config{Name: "App", ID: "com.example.app"})
	gradle := files["app/build.gradle"]
	if strings.Contains(gradle, "abiFilters") {
		t.Errorf("the generated gradle pins an ABI:\n%s", gradle)
	}
	if !strings.Contains(gradle, "versionCode 1") || !strings.Contains(gradle, "applicationId 'com.example.app'") {
		t.Errorf("the version fields did not survive the template change:\n%s", gradle)
	}
}
