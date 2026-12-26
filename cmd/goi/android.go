//go:build !js && !wasip1

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
)

// Android is the one target built as a c-shared library that a Java activity
// starts, so it needs cgo, an NDK, Gradle and an SDL3 package. None of that is
// on the desktop path.
const (
	androidMinAPI       = 29
	androidSDK          = 36
	androidAGP          = "9.5.3"
	androidGooglePlugin = "4.6.0"
	androidFirebaseMsg  = "26.0.3"
	androidNDKGlob      = "ndk/*"
)

// androidTarget is one ABI a build produces: what Go and clang compile for, the
// directory SDL's prefab package carries the library in, and the name Android
// puts in lib/.
type androidTarget struct {
	ABI     string // arm64-v8a, x86_64
	GOARCH  string // arm64, amd64
	FFArch  string // ffmpeg --arch
	FFCPU   string // ffmpeg --cpu
	Triple  string // clang prefix, aarch64-linux-android
	OpenSSL string // openssl's ./Configure target
	Dir     string // dist/android-<Dir>
}

// androidTargets are the ABIs goi builds for. A phone is arm64-v8a; the emulator
// on a computer is normally x86_64, and the ARM images some Macs run answer
// arm64-v8a like a phone.
var androidTargets = []androidTarget{
	{ABI: "arm64-v8a", GOARCH: "arm64", FFArch: "aarch64", FFCPU: "armv8-a",
		Triple: "aarch64-linux-android", OpenSSL: "android-arm64", Dir: "arm64"},
	{ABI: "x86_64", GOARCH: "amd64", FFArch: "x86_64", FFCPU: "x86-64",
		Triple: "x86_64-linux-android", OpenSSL: "android-x86_64", Dir: "x86_64"},
}

// defaultAndroidTarget is what goi pack builds with no device to ask: the ABI a
// phone and the Play Store take.
func defaultAndroidTarget() androidTarget { return androidTargets[0] }

// androidTargetByABI finds one of the ABIs goi builds, by its Android name.
func androidTargetByABI(abi string) (androidTarget, bool) {
	for _, t := range androidTargets {
		if t.ABI == abi {
			return t, true
		}
	}
	return androidTarget{}, false
}

// androidTargetFor asks the device for its primary ABI, which is what decides
// whether this build is for a phone or for an emulator.
func androidTargetFor(tools androidTools, device androidDevice) (androidTarget, error) {
	out, err := exec.Command(tools.adb, "-s", device.Serial,
		"shell", "getprop", "ro.product.cpu.abi").Output()
	if err != nil {
		return androidTarget{}, fmt.Errorf("adb getprop ro.product.cpu.abi: %w", err)
	}
	abi := strings.TrimSpace(string(out))
	if target, ok := androidTargetByABI(abi); ok {
		return target, nil
	}
	return androidTarget{}, fmt.Errorf("this device's ABI is %q; goi builds for arm64-v8a and x86_64", abi)
}

// androidDevice is one phone adb reports.
type androidDevice struct {
	Serial string
	Model  string
	State  string // device, unauthorized, offline
}

// parseAndroidDevices reads `adb devices -l`. A line is a serial, a state and
// then key:value pairs, of which model is the one worth showing.
func parseAndroidDevices(out string) []androidDevice {
	var devices []androidDevice
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] == "List" {
			continue
		}
		switch fields[1] {
		case "device", "unauthorized", "offline":
		default:
			continue
		}
		d := androidDevice{Serial: fields[0], Model: fields[0], State: fields[1]}
		for _, f := range fields[2:] {
			if model, ok := strings.CutPrefix(f, "model:"); ok {
				d.Model = strings.ReplaceAll(model, "_", " ")
			}
		}
		devices = append(devices, d)
	}
	return devices
}

// androidTools is everything a phone build needs, found the way goi finds the
// rest of its toolchain: from the environment, with a few well-known defaults.
type androidTools struct {
	sdk, adb, ndk, gradle, sdl3, java string
}

func detectAndroidTools() (androidTools, error) {
	t := androidTools{}
	var missing []string

	t.sdk = os.Getenv("ANDROID_HOME")
	if !isDir(t.sdk) {
		t.sdk = filepath.Join(homeDir(), "Android", "Sdk")
	}
	if !isDir(t.sdk) {
		missing = append(missing, "the Android SDK (ANDROID_HOME)")
	}

	t.adb = filepath.Join(t.sdk, "platform-tools", "adb")
	if !isFile(t.adb) {
		t.adb, _ = exec.LookPath("adb")
	}
	if t.adb == "" {
		missing = append(missing, "adb (Android SDK platform-tools)")
	}

	t.ndk = os.Getenv("ANDROID_NDK_HOME")
	if !isDir(t.ndk) {
		t.ndk = newestMatch(filepath.Join(t.sdk, "ndk"), "*")
	}
	if !isDir(t.ndk) {
		missing = append(missing, "an NDK (sdkmanager \"ndk;29.0.14206865\")")
	}

	// Gradle has no standard install location on Linux, so an unset GOI_GRADLE
	// falls back to PATH and then to the directory goi's own setup leaves it in.
	t.gradle = os.Getenv("GOI_GRADLE")
	if t.gradle == "" {
		t.gradle, _ = exec.LookPath("gradle")
	}
	if t.gradle == "" {
		if dir := newestMatch(filepath.Join(homeDir(), "android-deps"), "gradle-*"); dir != "" {
			t.gradle = filepath.Join(dir, "bin", "gradle")
		}
	}
	if !isFile(t.gradle) {
		missing = append(missing, "Gradle 9 (GOI_GRADLE, or gradle in PATH)")
	}

	// SDL3 ships as an AAR; GOI_SDL3_AAR names it, otherwise the newest one in
	// the goi dependencies directory is used.
	t.sdl3 = os.Getenv("GOI_SDL3_AAR")
	if !isFile(t.sdl3) {
		t.sdl3 = newestFile(filepath.Join(homeDir(), "android-deps", "sdl3-android"), ".aar")
	}
	if !isFile(t.sdl3) {
		missing = append(missing, "the SDL3 Android package (GOI_SDL3_AAR)")
	}

	t.java = os.Getenv("JAVA_HOME")
	if !isDir(t.java) {
		t.java = filepath.Join("/opt", "android-studio", "jbr")
	}
	if !isDir(t.java) {
		t.java = ""
	}

	if len(missing) > 0 {
		return t, fmt.Errorf("goi run -d android needs %s", strings.Join(missing, ", "))
	}
	return t, nil
}

// androidDeviceOrAsk lists the phones and asks which one to use when more than
// one is plugged in.
func androidDeviceOrAsk(tools androidTools, stdout io.Writer) (androidDevice, error) {
	out, err := exec.Command(tools.adb, "devices", "-l").Output()
	if err != nil {
		return androidDevice{}, fmt.Errorf("adb devices: %w", err)
	}
	devices := parseAndroidDevices(string(out))
	var ready []androidDevice
	for _, d := range devices {
		if d.State == "device" {
			ready = append(ready, d)
			continue
		}
		reason := "is not ready"
		if d.State == "unauthorized" {
			reason = "has not authorized this computer; accept the USB debugging prompt on the phone"
		}
		fmt.Fprintf(stdout, "goi: %s (%s) %s\n", d.Model, d.Serial, reason)
	}
	// ANDROID_SERIAL picks the device without the prompt, the way adb itself
	// reads it, which is what a machine with a phone and an emulator both
	// plugged in needs for an unattended run.
	if serial := os.Getenv("ANDROID_SERIAL"); serial != "" {
		for _, d := range ready {
			if d.Serial == serial {
				return d, nil
			}
		}
		return androidDevice{}, fmt.Errorf("ANDROID_SERIAL=%s is not a ready device", serial)
	}
	switch len(ready) {
	case 0:
		return androidDevice{}, errors.New("no Android device: plug in a phone with USB debugging enabled")
	case 1:
		return ready[0], nil
	}
	options := make([]huh.Option[int], len(ready))
	for i, d := range ready {
		options[i] = huh.NewOption(fmt.Sprintf("%s (%s)", d.Model, d.Serial), i)
	}
	choice := 0
	err = huh.NewSelect[int]().
		Title("Which device?").
		Options(options...).
		Value(&choice).
		Run()
	if err != nil {
		return androidDevice{}, err
	}
	return ready[choice], nil
}

// runAndroidProject builds the project for the phone, installs it on the
// selected device and keeps it in step with the project while it runs: a design
// edit is pushed to the device and reloaded there, a Go edit rebuilds the
// library and installs it again.
func runAndroidProject(dir string, stdout, stderr io.Writer) error {
	cfg, err := loadConfig(dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, cfg.Entrypoint, "main.go")); err != nil {
		return fmt.Errorf("no %s/main.go in %s; run goi init first", cfg.Entrypoint, dir)
	}
	if cfg.ID == "" {
		return errors.New("goi.yaml has no id; add id: com.example.myapp")
	}
	flags, err := resolveFlags(dir, cfg.Assets, cfg.RunFlags)
	if err != nil {
		return err
	}
	tools, err := detectAndroidTools()
	if err != nil {
		return err
	}
	device, err := androidDeviceOrAsk(tools, stdout)
	if err != nil {
		return err
	}
	target, err := androidTargetFor(tools, device)
	if err != nil {
		return err
	}
	if err := requireX86_64Deps(dir, target); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "goi: device %s (%s, %s)\n", device.Model, device.Serial, target.ABI)

	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		return err
	}
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		return err
	}
	warnAdreno(dir, stderr)

	build := func() error {
		if err := buildAndroidLibrary(dir, cfg, flags, tools, target, stdout, stderr); err != nil {
			return err
		}
		apk, err := androidAssemble(project, tools, stdout, stderr)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, "goi: installing", filepath.Base(apk))
		if err := adbRun(stdout, tools, device, "install", "-r", apk); err != nil {
			return err
		}
		return nil
	}
	assets := resolvePath(dir, cfg.Assets)
	launch := func() error {
		if err := pushAndroidDesign(assets, cfg.ID, tools, device, stdout); err != nil {
			return err
		}
		return adbRun(stdout, tools, device, "shell", "am", "start", "-n", cfg.ID+"/.MainActivity")
	}

	if err := build(); err != nil {
		return err
	}
	if err := launch(); err != nil {
		return err
	}
	logs := make(chan struct{})
	defer close(logs)
	go streamAndroidLog(cfg.ID, tools, device, stdout, logs)
	fmt.Fprintln(stdout, "goi: watching for changes; Ctrl-C to stop")

	return watchAndroidProject(dir, cfg, stdout, stderr, func(goChanged bool) error {
		if !goChanged {
			return pushAndroidDesign(assets, cfg.ID, tools, device, stdout)
		}
		fmt.Fprintln(stdout, "goi: Go changed, rebuilding")
		if err := build(); err != nil {
			return err
		}
		return launch()
	})
}

// requireX86_64Deps refuses an x86_64 build whose GPU modules are not patched.
// gogpu/wgpu registers no Vulkan backend for android/amd64, and goffi has no
// errno shim there, so the app would build and then panic at the first frame
// with "no HAL instance available". An arm64 emulator, and every phone, needs
// none of this.
func requireX86_64Deps(dir string, target androidTarget) error {
	if target.ABI != "x86_64" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return err
	}
	mod := string(b)
	if strings.Contains(mod, "gogpu/wgpu =>") && strings.Contains(mod, "go-webgpu/goffi =>") {
		return nil
	}
	return fmt.Errorf(`an x86_64 device needs patched GPU modules: gogpu/wgpu registers no backend for
android/amd64, and goffi has no errno shim there. Point go.mod at the goi-gui
forks:
    replace github.com/gogpu/wgpu => github.com/goi-gui/wgpu v0.35.7-goi.2
    replace github.com/go-webgpu/goffi => github.com/goi-gui/goffi v0.6.8-goi.1
The docs' Run page, "x86_64 emulators", also covers a local patched copy`)
}

// streamAndroidLog prints the app's debug log as it grows. A phone has no
// console, so a development build keeps its output in files/goi.log; reading it
// twice a second is what makes a print show up in this terminal. A rebuild
// truncates the file, and the printed offset starts over.
func streamAndroidLog(id string, tools androidTools, device androidDevice, stdout io.Writer, done <-chan struct{}) {
	var printed int
	for {
		select {
		case <-done:
			return
		case <-time.After(500 * time.Millisecond):
		}
		out, err := exec.Command(tools.adb, "-s", device.Serial,
			"shell", "run-as", id, "cat", "files/goi.log").Output()
		if err != nil {
			continue
		}
		if len(out) < printed {
			printed = 0
		}
		if len(out) == printed {
			continue
		}
		stdout.Write(out[printed:])
		printed = len(out)
	}
}

// warnAdreno points at the one known phone-only failure: an Adreno driver
// crashes on the bounds-check SPIR-V naga emits for a storage array, and the
// workaround is a wgpu replace that a project has to add itself.
func warnAdreno(dir string, stderr io.Writer) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || strings.Contains(string(b), "gogpu/wgpu =>") {
		return
	}
	fmt.Fprintln(stderr, "goi: this app does not replace gogpu/wgpu. On an Adreno phone the driver crashes on the\n"+
		"shader naga emits for a storage array. Use the goi-gui fork:\n"+
		"    replace github.com/gogpu/wgpu => github.com/goi-gui/wgpu v0.35.7-goi.2\n"+
		"    replace github.com/go-webgpu/goffi => github.com/goi-gui/goffi v0.6.8-goi.1")
}

// watchAndroidProject calls changed whenever the project's files change. A
// build of its own does not count: the generated embed files are gone before
// the next scan, and android/ and dist/ are build output.
func watchAndroidProject(dir string, cfg config, stdout, stderr io.Writer, changed func(goChanged bool) error) error {
	seen := androidSnapshot(dir, cfg)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)

	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-signals:
			return nil
		case <-ticker.C:
		}
		next := androidSnapshot(dir, cfg)
		goChanged, designChanged := androidDiff(seen, next)
		seen = next
		if !goChanged && !designChanged {
			continue
		}
		if err := changed(goChanged); err != nil {
			// A broken edit keeps the watcher alive, like goi run does.
			fmt.Fprintf(stderr, "goi: %v\n", err)
		}
	}
}

// androidSnapshot stamps the files a rebuild or a design reload depends on.
func androidSnapshot(dir string, cfg config) map[string]fileStamp {
	out := map[string]fileStamp{}
	skip := map[string]bool{".git": true, "android": true, "ios": true, "dist": true, "node_modules": true, ".idea": true, ".vscode": true, "goi_gen_setup": true}
	_ = filepath.WalkDir(dir, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if p != dir && skip[entry.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		switch entry.Name() {
		case "goi_embed_gen.go", "goi_android_gen.go", "goi_ios_gen.go", "goi_design_gen.go", "goi_setup_gen.go":
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		out[p] = fileStamp{mod: info.ModTime(), size: info.Size()}
		return nil
	})
	return out
}

// androidDiff reports whether the change needs a Go build or only a design
// push. A .goi edit, an image or a catalog reloads the design; everything else
// is code.
func androidDiff(before, after map[string]fileStamp) (goChanged, designChanged bool) {
	for p, stamp := range after {
		if before[p] == stamp {
			continue
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".goi", ".json", ".yaml", ".yml", ".svg", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".ttf", ".woff", ".woff2":
			designChanged = true
		default:
			goChanged = true
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			goChanged = true
		}
	}
	return goChanged, designChanged
}

// androidProject is the generated Gradle project next to the goi project.
type androidProject struct {
	dir string
	id  string
}

// ensureAndroidProject writes the Gradle project the first time a project is
// run on a phone. A hand-edited android/ directory is left alone.
func ensureAndroidProject(dir string, cfg config) (androidProject, error) {
	project := androidProject{dir: filepath.Join(dir, "android"), id: cfg.ID}
	if isDir(project.dir) {
		return project, nil
	}
	files := androidProjectFiles(cfg)
	for name, content := range files {
		full := filepath.Join(project.dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return project, err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return project, err
		}
	}
	for _, d := range []string{
		filepath.Join(project.dir, "app", "libs"),
		filepath.Join(project.dir, "app", "src", "main", "jniLibs"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return project, err
		}
	}
	return project, nil
}

const androidConfigChanges = "orientation|screenSize|keyboardHidden|screenLayout|smallestScreenSize|uiMode|locale|fontScale|density"

// androidOrientations are the values android:screenOrientation takes. goi.yaml
// spells them the way Android does, so a design never needs the ActivityInfo
// names.
var androidOrientations = []string{
	"unspecified", "portrait", "landscape", "reversePortrait", "reverseLandscape",
	"sensor", "sensorPortrait", "sensorLandscape", "fullSensor", "fullUser", "locked",
}

func validAndroidOrientation(v string) bool {
	for _, allowed := range androidOrientations {
		if v == allowed {
			return true
		}
	}
	return false
}

// androidOrientationAttr is the attribute line the manifest carries, or nothing
// when the design follows the phone's own rotation.
func androidOrientationAttr(cfg config) string {
	v := strings.TrimSpace(cfg.Android.Orientation)
	if v == "" {
		return ""
	}
	return "\n            android:screenOrientation=\"" + v + "\""
}

// androidVersionName is the version a build carries: goi.yaml's version, or a
// development default so goi run needs no version.
func androidVersionName(cfg config) string {
	if v := strings.TrimSpace(cfg.Version); v != "" {
		return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v)
	}
	return "0.1"
}

// androidVersionCode is the integer Play compares; a project that never wrote
// one still builds, at 1.
func androidVersionCode(cfg config) int {
	if cfg.Android.VersionCode > 0 {
		return cfg.Android.VersionCode
	}
	return 1
}

// androidReleaseGradle signs and configures a release build. The passwords come
// from the environment, so they never land in the project or in goi.yaml.
func androidReleaseGradle() string {
	return `// Code generated by goi pack --os android. DO NOT EDIT.
//
// goi pack sets these variables for the Gradle run: GOI_ANDROID_KEYSTORE,
// GOI_ANDROID_KEYSTORE_PASSWORD, GOI_ANDROID_KEY_ALIAS and
// GOI_ANDROID_KEY_PASSWORD. Without a keystore a release build is unsigned.
def goiStore = System.getenv("GOI_ANDROID_KEYSTORE")

android {
    signingConfigs {
        release {
            if (goiStore) {
                storeFile file(goiStore)
                storePassword System.getenv("GOI_ANDROID_KEYSTORE_PASSWORD")
                keyAlias System.getenv("GOI_ANDROID_KEY_ALIAS")
                keyPassword System.getenv("GOI_ANDROID_KEY_PASSWORD")
            }
        }
    }
    buildTypes {
        release {
            if (goiStore) {
                signingConfig signingConfigs.release
            }
            minifyEnabled false
        }
    }
}
`
}
