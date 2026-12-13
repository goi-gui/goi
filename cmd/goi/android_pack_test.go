//go:build !js && !wasip1

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAndroidProjectCarriesTheVersion: goi.yaml's version and versionCode reach
// the generated Gradle project, and the release hook is applied from the start.
func TestAndroidProjectCarriesTheVersion(t *testing.T) {
	cfg := config{Name: "App", ID: "com.example.app", Version: "1.2.3", Android: android{VersionCode: 7}}
	files := androidProjectFiles(cfg)
	build := files["app/build.gradle"]
	for _, want := range []string{"versionCode 7", "versionName '1.2.3'", "apply from: 'goi-release.gradle'"} {
		if !strings.Contains(build, want) {
			t.Errorf("app/build.gradle does not carry %q", want)
		}
	}
	if _, ok := files["app/goi-release.gradle"]; !ok {
		t.Error("the release signing script is not part of the project")
	}
	// A project without a version still builds, at the development default.
	plain := androidProjectFiles(config{Name: "App", ID: "com.example.app"})["app/build.gradle"]
	if !strings.Contains(plain, "versionName '0.1'") || !strings.Contains(plain, "versionCode 1") {
		t.Errorf("the version defaults are not in place:\n%s", plain)
	}
}

// TestAndroidEntryDropsTheDevLog: a release entry keeps the splash and the JNI
// hooks but writes no log and reads no pushed design.
func TestAndroidEntryDropsTheDevLog(t *testing.T) {
	dev := androidEntrySource("com.example.app", config{}, true)
	if !strings.Contains(dev, "\tgoiDevLog()") || !strings.Contains(dev, "goiDevDesign()") {
		t.Fatal("the development entry has no dev log")
	}
	release := androidEntrySource("com.example.app", config{}, false)
	if strings.Contains(release, "\tgoiDevLog()") || strings.Contains(release, "if dir := goiDevDesign()") {
		t.Fatal("the release entry still turns on the development log")
	}
	for _, want := range []string{"goiDismissSplash()", "main()", "goiInsets", "goiInputType", "goiShare"} {
		if !strings.Contains(release, want) {
			t.Errorf("the release entry does not carry %q", want)
		}
	}
}

// TestAndroidEntryPinsTheOrientation: a design that names one gets it before the
// window exists, which is when SDL reads its own orientation hint.
func TestAndroidEntryPinsTheOrientation(t *testing.T) {
	cfg := config{Android: android{Orientation: "portrait"}}
	if src := androidEntrySource("com.example.app", cfg, false); !strings.Contains(src, `ui.SetOrientation("portrait")`) {
		t.Fatal("the entry does not pin the orientation")
	}
	if src := androidEntrySource("com.example.app", config{}, false); strings.Contains(src, "ui.SetOrientation(") {
		t.Fatal("the entry pins an orientation nobody asked for")
	}
}

// TestEnsureGeneratedGradleRefreshesTheVersion: a generated project picks up a
// new version, and a hand-edited one is left alone.
func TestEnsureGeneratedGradleRefreshesTheVersion(t *testing.T) {
	dir := t.TempDir()
	cfg := config{Name: "App", ID: "com.example.app", Version: "0.1", Android: android{VersionCode: 1}}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Version, cfg.Android.VersionCode = "2.0.0", 9
	if err := ensureGeneratedGradle(project, cfg); err != nil {
		t.Fatal(err)
	}
	build, err := os.ReadFile(filepath.Join(project.dir, "app", "build.gradle"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(build), "versionName '2.0.0'") || !strings.Contains(string(build), "versionCode 9") {
		t.Fatalf("the build did not follow the version:\n%s", build)
	}

	// A file a user edited (no generated marker) keeps its own content.
	edited := "plugins { id 'com.android.application' }\nandroid { }\n"
	path := filepath.Join(project.dir, "app", "build.gradle")
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureGeneratedGradle(project, cfg); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != edited {
		t.Fatal("a hand-edited build.gradle was overwritten")
	}
}

// TestAndroidManifestSurvivesConfigChanges: the generated manifest keeps the
// activity alive through a dark-mode or language change, and an older generated
// manifest is patched to do the same.
func TestAndroidManifestSurvivesConfigChanges(t *testing.T) {
	old := `<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android">
    <application android:theme="@android:style/Theme.NoTitleBar.Fullscreen">
        <activity android:name=".MainActivity"
            android:configChanges="orientation|screenSize|keyboardHidden|screenLayout|smallestScreenSize" />
    </application>
</manifest>
`
	path := filepath.Join(t.TempDir(), "AndroidManifest.xml")
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := patchAndroidManifest(path, nil, "", "counter"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"uiMode", "locale", "fontScale"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("configChanges does not keep %q from restarting the app:\n%s", want, b)
		}
	}

	// An orientation the design names is added to the activity, and a later
	// value replaces it.
	if err := patchAndroidManifest(path, nil, "portrait", "counter"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `android:screenOrientation="portrait"`) {
		t.Fatalf("the orientation was not added:\n%s", b)
	}
	if err := patchAndroidManifest(path, nil, "landscape", "counter"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if !strings.Contains(string(b), `android:screenOrientation="landscape"`) ||
		strings.Contains(string(b), `android:screenOrientation="portrait"`) {
		t.Fatalf("the orientation was not replaced:\n%s", b)
	}
}

// TestAdaptiveIconIsWritten: the launcher icon becomes an adaptive one with a
// themed-icon silhouette, not just legacy PNGs.
func TestAdaptiveIconIsWritten(t *testing.T) {
	res := t.TempDir()
	if err := writeAndroidIcons(t.TempDir(), config{Name: "App"}, res); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"mipmap-anydpi-v26/ic_launcher.xml",
		"values/goi_icon.xml",
		"mipmap-xxhdpi/ic_launcher_foreground.png",
		"mipmap-xxhdpi/ic_launcher.png",
	} {
		if !isFile(filepath.Join(res, filepath.FromSlash(name))) {
			t.Errorf("%s was not written", name)
		}
	}
	b, err := os.ReadFile(filepath.Join(res, "mipmap-anydpi-v26", "ic_launcher.xml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<foreground", "<monochrome", "@color/goi_icon_background"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the adaptive icon does not carry %q", want)
		}
	}
}

// TestBuildPointsAndroidAtPack: an Android binary is not a desktop build.
func TestBuildPointsAndroidAtPack(t *testing.T) {
	if _, err := buildProject(t.TempDir(), "android", "arm64", nil, io.Discard, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "goi pack --os android") {
		t.Fatalf("build for android = %v, want a pointer to goi pack", err)
	}
}

// TestAndroidSigning: a release needs a keystore and its password, and
// --debug-sign takes the keystore goi run leaves behind.
func TestAndroidSigning(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GOI_ANDROID_KEYSTORE", "")
	t.Setenv("GOI_ANDROID_KEYSTORE_PASSWORD", "")
	t.Setenv("GOI_ANDROID_KEY_ALIAS", "")
	t.Setenv("GOI_ANDROID_KEY_PASSWORD", "")

	if _, err := androidSigningFor(t.TempDir(), config{}, false); err == nil ||
		!strings.Contains(err.Error(), "GOI_ANDROID_KEYSTORE_PASSWORD") {
		t.Fatalf("no keystore = %v, want the missing variables named", err)
	}

	debug := filepath.Join(home, ".android", "debug.keystore")
	if err := os.MkdirAll(filepath.Dir(debug), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(debug, []byte("keystore"), 0o644); err != nil {
		t.Fatal(err)
	}
	signing, err := androidSigningFor(t.TempDir(), config{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !signing.debug || signing.store != debug || signing.alias != "androiddebugkey" {
		t.Fatalf("debug signing = %+v", signing)
	}

	// goi.yaml may name the keystore and alias; the password still comes from
	// the environment.
	project := t.TempDir()
	key := filepath.Join(project, "release.jks")
	if err := os.WriteFile(key, []byte("keystore"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOI_ANDROID_KEYSTORE_PASSWORD", "secret")
	cfg := config{Android: android{Keystore: "release.jks", KeyAlias: "app"}}
	signing, err = androidSigningFor(project, cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if signing.store != key || signing.alias != "app" || signing.storePassword != "secret" || signing.keyPassword != "secret" {
		t.Fatalf("goi.yaml signing = %+v", signing)
	}
}
