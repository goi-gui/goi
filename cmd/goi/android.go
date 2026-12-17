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
    replace github.com/gogpu/wgpu => github.com/goi-gui/wgpu v0.35.7-goi.1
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
		"    replace github.com/gogpu/wgpu => github.com/goi-gui/wgpu v0.35.7-goi.1\n"+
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
	skip := map[string]bool{".git": true, "android": true, "ios": true, "dist": true, "node_modules": true, ".idea": true, ".vscode": true}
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
		case "goi_embed_gen.go", "goi_android_gen.go", "goi_ios_gen.go":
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

// androidMediaServiceSource is the foreground service that keeps a published
// audio session alive: the lock screen, the media notification and the headset
// buttons talk to it, and it reads the state Go publishes.
func androidMediaServiceSource(id string) string {
	return `// Code generated by goi run -d android. DO NOT EDIT.
package ` + id + `;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.graphics.drawable.Icon;
import android.media.MediaMetadata;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.PowerManager;

import org.json.JSONObject;

public class GoiMediaService extends Service {
    static boolean running;

    private static final String CHANNEL = "goi_media";
    private MediaSession session;
    private Handler handler;
    private PowerManager.WakeLock wakeLock;
    private String shownTitle = "";
    private String shownArtist = "";
    private boolean shownPlaying;

    private final Runnable poll = new Runnable() {
        @Override
        public void run() {
            pollState();
        }
    };

    @Override
    public void onCreate() {
        super.onCreate();
        running = true;
        createChannel();
        PowerManager power = getSystemService(PowerManager.class);
        if (power != null) {
            wakeLock = power.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "goi:media");
            wakeLock.setReferenceCounted(false);
        }
        session = new MediaSession(this, "goi");
        session.setCallback(new MediaSession.Callback() {
            @Override
            public void onPlay() {
                MainActivity.goiMediaCommand("play", 0);
            }

            @Override
            public void onPause() {
                MainActivity.goiMediaCommand("pause", 0);
            }

            @Override
            public void onStop() {
                MainActivity.goiMediaCommand("stop", 0);
            }

            @Override
            public void onSeekTo(long position) {
                MainActivity.goiMediaCommand("seek", position);
            }
        });
        session.setActive(true);
        handler = new Handler(Looper.getMainLooper());
        handler.post(poll);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        startInForeground(buildNotification("Audio", "", false));
        String action = intent == null ? null : intent.getAction();
        if ("goi.toggle".equals(action)) {
            MainActivity.goiMediaCommand(shownPlaying ? "pause" : "play", 0);
        } else if ("goi.stop".equals(action)) {
            MainActivity.goiMediaCommand("stop", 0);
            stopSelf();
        }
        pollState();
        return START_NOT_STICKY;
    }

    private void createChannel() {
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager == null) {
            return;
        }
        NotificationChannel channel = new NotificationChannel(
                CHANNEL, "Playback", NotificationManager.IMPORTANCE_LOW);
        channel.setShowBadge(false);
        manager.createNotificationChannel(channel);
    }

    private void startInForeground(Notification notification) {
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(1, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK);
            return;
        }
        startForeground(1, notification);
    }

    private void pollState() {
        if (!running) {
            return;
        }
        String json = MainActivity.goiMediaState();
        if (json == null) {
            stopSelf();
            return;
        }
        JSONObject state;
        try {
            state = new JSONObject(json);
        } catch (Exception e) {
            return;
        }
        if (!state.optBoolean("enabled")) {
            stopSelf();
            return;
        }
        String title = state.optString("title", "Audio");
        String artist = state.optString("artist", "");
        boolean playing = state.optBoolean("playing");
        long position = state.optLong("position", 0);
        long duration = state.optLong("duration", 0);
        if (wakeLock != null) {
            if (playing && !wakeLock.isHeld()) {
                wakeLock.acquire();
            } else if (!playing && wakeLock.isHeld()) {
                wakeLock.release();
            }
        }

        session.setMetadata(new MediaMetadata.Builder()
                .putString(MediaMetadata.METADATA_KEY_TITLE, title)
                .putString(MediaMetadata.METADATA_KEY_ARTIST, artist)
                .putLong(MediaMetadata.METADATA_KEY_DURATION, duration)
                .build());
        session.setPlaybackState(new PlaybackState.Builder()
                .setActions(PlaybackState.ACTION_PLAY | PlaybackState.ACTION_PAUSE
                        | PlaybackState.ACTION_PLAY_PAUSE | PlaybackState.ACTION_SEEK_TO
                        | PlaybackState.ACTION_STOP)
                .setState(playing ? PlaybackState.STATE_PLAYING : PlaybackState.STATE_PAUSED,
                        position, playing ? 1f : 0f)
                .build());

        if (!title.equals(shownTitle) || !artist.equals(shownArtist) || playing != shownPlaying) {
            shownTitle = title;
            shownArtist = artist;
            shownPlaying = playing;
            NotificationManager manager = getSystemService(NotificationManager.class);
            if (manager != null) {
                manager.notify(1, buildNotification(title, artist, playing));
            }
        }
        handler.removeCallbacks(poll);
        handler.postDelayed(poll, 500);
    }

    private Notification buildNotification(String title, String artist, boolean playing) {
        Intent open = new Intent(this, MainActivity.class);
        open.setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent content = PendingIntent.getActivity(this, 0, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);

        Intent toggle = new Intent(this, GoiMediaService.class).setAction("goi.toggle");
        PendingIntent toggleIntent = PendingIntent.getService(this, 1, toggle,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Intent stop = new Intent(this, GoiMediaService.class).setAction("goi.stop");
        PendingIntent stopIntent = PendingIntent.getService(this, 2, stop,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);

        Notification.Action action = new Notification.Action.Builder(
                Icon.createWithResource(this,
                        playing ? android.R.drawable.ic_media_pause : android.R.drawable.ic_media_play),
                playing ? "Pause" : "Play", toggleIntent).build();
        Notification.Action stopAction = new Notification.Action.Builder(
                Icon.createWithResource(this, android.R.drawable.ic_menu_close_clear_cancel),
                "Stop", stopIntent).build();
        return new Notification.Builder(this, CHANNEL)
                .setSmallIcon(getApplicationInfo().icon)
                .setContentTitle(title)
                .setContentText(artist)
                .setContentIntent(content)
                .setVisibility(Notification.VISIBILITY_PUBLIC)
                .setCategory(Notification.CATEGORY_TRANSPORT)
                .setOngoing(playing)
                .addAction(action)
                .addAction(stopAction)
                .setStyle(new Notification.MediaStyle()
                        .setMediaSession(session.getSessionToken())
                        .setShowActionsInCompactView(0))
                .build();
    }

    @Override
    public void onDestroy() {
        running = false;
        if (handler != null) {
            handler.removeCallbacksAndMessages(null);
        }
        if (session != null) {
            session.setActive(false);
            session.release();
        }
        if (wakeLock != null && wakeLock.isHeld()) {
            wakeLock.release();
        }
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
`
}

// androidTaskServiceSource is the foreground service that keeps the process
// alive while ui.StartBackground has active tasks. It shows an ongoing
// data-sync notification and reads the task summary Go publishes.
func androidTaskServiceSource(id string) string {
	return `// Code generated by goi run -d android. DO NOT EDIT.
package ` + id + `;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;

import org.json.JSONArray;
import org.json.JSONObject;

public class GoiTaskService extends Service {
    static boolean running;

    private static final String CHANNEL = "goi_task";
    private static final String CHANNEL_SILENT = "goi_task_silent";
    private Handler handler;
    private String shownSignature = "";
    private final java.util.Map<Integer, Boolean> shownIds = new java.util.HashMap<>();

    private final Runnable poll = new Runnable() {
        @Override
        public void run() {
            pollState();
        }
    };

    @Override
    public void onCreate() {
        super.onCreate();
        running = true;
        createChannels();
        handler = new Handler(Looper.getMainLooper());
        handler.post(poll);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null) {
            String action = intent.getStringExtra("goi_action");
            int taskId = intent.getIntExtra("goi_task_id", 0);
            if (action != null && taskId != 0) {
                MainActivity.goiTaskAction(taskId, action);
            }
        }
        try {
            startInForeground(buildNotification("Working", "", -1, false, false, 0));
        } catch (Exception e) {
            stopSelf();
            return START_NOT_STICKY;
        }
        pollState();
        return START_NOT_STICKY;
    }

    private void createChannels() {
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager == null) {
            return;
        }
        NotificationChannel channel = new NotificationChannel(
                CHANNEL, "Background task", NotificationManager.IMPORTANCE_LOW);
        channel.setShowBadge(false);
        manager.createNotificationChannel(channel);
        NotificationChannel silent = new NotificationChannel(
                CHANNEL_SILENT, "Background task (silent)", NotificationManager.IMPORTANCE_MIN);
        silent.setShowBadge(false);
        manager.createNotificationChannel(silent);
    }

    private void startInForeground(Notification notification) {
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(2, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
            return;
        }
        startForeground(2, notification);
    }

    private void pollState() {
        if (!running) {
            return;
        }
        String json = MainActivity.goiTaskState();
        if (json == null) {
            clearNotifications();
            stopSelf();
            return;
        }
        try {
            JSONObject state = new JSONObject(json);
            if (!state.optBoolean("enabled")) {
                clearNotifications();
                stopSelf();
                return;
            }
            JSONArray tasks = state.optJSONArray("tasks");
            boolean canNotify = Build.VERSION.SDK_INT < 33 || checkSelfPermission(
                    "android.permission.POST_NOTIFICATIONS")
                    == android.content.pm.PackageManager.PERMISSION_GRANTED;
            NotificationManager manager = getSystemService(NotificationManager.class);
            String signature = state.optString("title", "Working") + "|" + state.optString("body", "")
                    + "|" + tasks.length();
            if (tasks != null) {
                java.util.HashSet<Integer> active = new java.util.HashSet<>();
                for (int i = 0; i < tasks.length(); i++) {
                    JSONObject task = tasks.optJSONObject(i);
                    if (task == null) continue;
                    int id = task.optInt("id", 0);
                    if (id == 0) continue;
                    active.add(id);
                    String title = task.optString("title", "Working");
                    String body = task.optString("body", "");
                    double progress = task.optDouble("progress", -1);
                    boolean indeterminate = task.optBoolean("indeterminate", false);
                    boolean silent = task.optBoolean("silent", false);
                    int notifId = 1000 + id;
                    signature += "|" + id + ":" + title + ":" + body + ":" + progress + ":" + indeterminate + ":" + silent;
                    if (canNotify && manager != null) {
                        manager.notify(notifId, buildNotification(title, body, progress, indeterminate, silent, id));
                    }
                    shownIds.put(id, true);
                }
                for (Integer old : new java.util.ArrayList<>(shownIds.keySet())) {
                    if (!active.contains(old)) {
                        if (manager != null) {
                            manager.cancel(1000 + old);
                        }
                        shownIds.remove(old);
                    }
                }
            }
            if (!signature.equals(shownSignature)) {
                shownSignature = signature;
                if (canNotify && manager != null) {
                    String title = state.optString("title", "Working");
                    String body = state.optString("body", "");
                    double progress = state.optDouble("progress", -1);
                    boolean indeterminate = state.optBoolean("indeterminate", false);
                    boolean silent = state.optBoolean("silent", false);
                    int taskId = 0;
                    if (tasks != null && tasks.length() > 0) {
                        taskId = tasks.optJSONObject(tasks.length() - 1).optInt("id", 0);
                    }
                    manager.notify(2, buildNotification(title, body, progress, indeterminate, silent, taskId));
                }
            }
        } catch (Exception ignored) {
        }
        handler.removeCallbacks(poll);
        handler.postDelayed(poll, 500);
    }

    private void clearNotifications() {
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager != null) {
            for (Integer old : shownIds.keySet()) {
                manager.cancel(1000 + old);
            }
        }
        shownIds.clear();
    }

    private PendingIntent actionIntent(String action, int taskId, int requestCode) {
        Intent intent = new Intent(this, GoiTaskService.class);
        intent.putExtra("goi_action", action);
        intent.putExtra("goi_task_id", taskId);
        return PendingIntent.getService(this, requestCode, intent,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private Notification buildNotification(String title, String body, double progress,
            boolean indeterminate, boolean silent, int taskId) {
        Intent open = new Intent(this, MainActivity.class);
        open.setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent content = PendingIntent.getActivity(this, 0, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Notification.Builder builder = new Notification.Builder(this, silent ? CHANNEL_SILENT : CHANNEL)
                .setSmallIcon(getApplicationInfo().icon)
                .setContentTitle(title)
                .setContentText(body)
                .setContentIntent(content)
                .setVisibility(Notification.VISIBILITY_PUBLIC)
                .setCategory(Notification.CATEGORY_PROGRESS)
                .setOngoing(true)
                .setOnlyAlertOnce(true);
        if (progress >= 0 || indeterminate) {
            builder.setProgress(100, (int) Math.max(0, Math.min(100, progress)), indeterminate);
        }
        if (taskId != 0) {
            builder.addAction(new Notification.Action.Builder(
                    android.R.drawable.ic_media_pause, "Pause", actionIntent("pause", taskId, 2100 + taskId)).build());
            builder.addAction(new Notification.Action.Builder(
                    android.R.drawable.ic_menu_close_clear_cancel, "Cancel", actionIntent("cancel", taskId, 2200 + taskId)).build());
        }
        return builder.build();
    }

    @Override
    public void onDestroy() {
        running = false;
        clearNotifications();
        if (handler != null) {
            handler.removeCallbacksAndMessages(null);
        }
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
`
}

// androidJobServiceSource is the JobScheduler service that wakes the app for a
// persisted background job. Android runs it in the app process; it starts the
// activity so Go resumes due jobs and then finishes the job.
func androidJobServiceSource(id string) string {
	return `// Code generated by goi run -d android. DO NOT EDIT.
package ` + id + `;

import android.app.job.JobParameters;
import android.app.job.JobService;
import android.content.Intent;

public class GoiJobService extends JobService {
    @Override
    public boolean onStartJob(JobParameters params) {
        try {
            Intent launch = getPackageManager().getLaunchIntentForPackage(getPackageName());
            if (launch != null) {
                launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
                startActivity(launch);
            }
        } catch (Exception ignored) {
        }
        return false;
    }

    @Override
    public boolean onStopJob(JobParameters params) {
        return true;
    }
}
`
}

// androidProjectFiles is the Gradle project, with the app's name and id filled
// in. It is generated rather than embedded from files so a project carries one
// small set of files a user can edit.
func androidProjectFiles(cfg config) map[string]string {
	name := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(cfg.Name)
	pkgPath := strings.ReplaceAll(cfg.ID, ".", "/")
	rootPlugin := ""
	appPlugin := ""
	firebaseDep := ""
	if androidFCMEnabled(cfg) {
		rootPlugin = "\n    id 'com.google.gms.google-services' version '" + androidGooglePlugin + "' apply false"
		appPlugin = "; id 'com.google.gms.google-services'"
		firebaseDep = "\n    implementation 'com.google.firebase:firebase-messaging:" + androidFirebaseMsg + "'"
	}
	return map[string]string{
		"settings.gradle": fmt.Sprintf(`pluginManagement {
    repositories { google(); mavenCentral(); gradlePluginPortal() }
}
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories { google(); mavenCentral() }
}
rootProject.name = '%s'
include ":app"
`, name),
		"build.gradle": fmt.Sprintf(`// Code generated by goi run -d android.
plugins {
    id 'com.android.application' version '%s' apply false%s
}
`, androidAGP, rootPlugin),
		"app/build.gradle": fmt.Sprintf(`// Code generated by goi run -d android.
plugins { id 'com.android.application'%[6]s }

apply from: 'goi-release.gradle'

android {
    namespace '%[1]s'
    compileSdk %[2]d

    defaultConfig {
        applicationId '%[1]s'
        minSdk %[3]d
        targetSdk %[2]d
        versionCode %[4]d
        versionName '%[5]s'
        // The APK carries whichever ABI goi put in jniLibs, so one project
        // builds for a phone and for an emulator.
    }

    compileOptions {
        sourceCompatibility JavaVersion.VERSION_17
        targetCompatibility JavaVersion.VERSION_17
    }

    packagingOptions {
        jniLibs { useLegacyPackaging true }
    }
}

dependencies {
    implementation fileTree(dir: 'libs', include: ['*.aar'])%[7]s
}
`, cfg.ID, androidSDK, androidMinAPI, androidVersionCode(cfg), androidVersionName(cfg), appPlugin, firebaseDep),
		"app/goi-release.gradle": androidReleaseGradle(),
		"app/src/main/AndroidManifest.xml": fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android">
    <uses-permission android:name="android.permission.INTERNET" />
    <uses-permission android:name="android.permission.VIBRATE" />
    <uses-permission android:name="android.permission.POST_NOTIFICATIONS" />
    <uses-permission android:name="android.permission.USE_BIOMETRIC" />
    <uses-permission android:name="android.permission.FOREGROUND_SERVICE" />
    <uses-permission android:name="android.permission.FOREGROUND_SERVICE_MEDIA_PLAYBACK" />
    <uses-permission android:name="android.permission.FOREGROUND_SERVICE_DATA_SYNC" />
    <uses-permission android:name="android.permission.WAKE_LOCK" />
    <application
        android:allowBackup="false"
        android:extractNativeLibs="true"
        android:label="%s"
        android:theme="@android:style/Theme.NoTitleBar.Fullscreen">
        <activity
            android:name=".MainActivity"
            android:configChanges="%[2]s"%[3]s
            android:exported="true"
            android:windowSoftInputMode="adjustNothing">
            <intent-filter>
                <action android:name="android.intent.action.MAIN" />
                <category android:name="android.intent.category.LAUNCHER" />
            </intent-filter>
        </activity>
        <service
            android:name=".GoiMediaService"
            android:exported="false"
            android:foregroundServiceType="mediaPlayback" />
        <service
            android:name=".GoiTaskService"
            android:exported="false"
            android:foregroundServiceType="dataSync" />
        <service
            android:name=".GoiJobService"
            android:exported="false"
            android:permission="android.permission.BIND_JOB_SERVICE" />
        <receiver
            android:name=".GoiAlarmReceiver"
            android:exported="false" />
    </application>
</manifest>
`, cfg.Name, androidConfigChanges, androidOrientationAttr(cfg)),
		"app/src/main/java/" + pkgPath + "/MainActivity.java":     androidActivitySourceFor(cfg.ID, androidFCMEnabled(cfg), cfg.Android.Widget),
		"app/src/main/java/" + pkgPath + "/GoiMediaService.java":  androidMediaServiceSource(cfg.ID),
		"app/src/main/java/" + pkgPath + "/GoiTaskService.java":   androidTaskServiceSource(cfg.ID),
		"app/src/main/java/" + pkgPath + "/GoiJobService.java":    androidJobServiceSource(cfg.ID),
		"app/src/main/java/" + pkgPath + "/GoiAlarmReceiver.java": androidAlarmReceiverSource(cfg.ID),
		"app/src/main/java/org/libsdl/app/GoiTextEdit.java":       androidAutofillEditSource(cfg.ID),
	}
}

// androidAutofillEditSource is the SDL hidden keyboard view's subclass that
// carries Android autofill hints for the focused goi field. It calls back into
// the generated activity to write the filled text into the tree.
func androidAutofillEditSource(id string) string {
	return `// Code generated by goi run -d android.
package org.libsdl.app;

import android.content.Context;
import android.util.SparseArray;
import android.view.View;
import android.view.ViewStructure;
import android.view.autofill.AutofillManager;
import android.view.autofill.AutofillValue;

import org.json.JSONObject;

public class GoiTextEdit extends SDLDummyEdit {
    private String hint = "";
    private String label = "";
    private String value = "";
    private int semanticId;
    private int boxX;
    private int boxY;
    private int boxW;
    private int boxH;
    private boolean active;

    public GoiTextEdit(Context context) {
        super(context);
        setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
    }

    public void setGoiAutofill(String json) {
        if (json == null || json.isEmpty()) {
            if (active) {
                active = false;
                hint = "";
                label = "";
                value = "";
                semanticId = 0;
                setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
                AutofillManager afm = getContext().getSystemService(AutofillManager.class);
                if (afm != null) {
                    try {
                        if (isAttachedToWindow()) {
                            afm.notifyViewExited(this);
                        }
                        afm.commit();
                    } catch (Exception ignored) {
                    }
                }
            }
            return;
        }
        String newHint;
        String newLabel;
        String newValue;
        int newId;
        int x;
        int y;
        int w;
        int h;
        try {
            JSONObject req = new JSONObject(json);
            newHint = req.optString("hint", "");
            newLabel = req.optString("label", "");
            newValue = req.optString("value", "");
            newId = req.optInt("id", 0);
            x = (int) Math.round(req.optDouble("x", 0));
            y = (int) Math.round(req.optDouble("y", 0));
            w = (int) Math.round(req.optDouble("w", 0));
            h = (int) Math.round(req.optDouble("h", 0));
        } catch (Exception e) {
            return;
        }
        if (newHint.isEmpty()) {
            setGoiAutofill(null);
            return;
        }
        boolean changed = !active || !newHint.equals(hint) || !newLabel.equals(label)
                || newId != semanticId;
        hint = newHint;
        label = newLabel;
        value = newValue;
        semanticId = newId;
        boxX = x;
        boxY = y;
        boxW = w;
        boxH = h;
        active = true;
        setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_YES);
        AutofillManager afm = getContext().getSystemService(AutofillManager.class);
        if (afm != null && afm.isEnabled()) {
            try {
                if (isAttachedToWindow()) {
                    if (changed) {
                        afm.notifyViewExited(this);
                    }
                    afm.notifyViewEntered(this);
                    if (!changed) {
                        afm.notifyValueChanged(this);
                    }
                }
            } catch (Exception ignored) {
            }
        }
    }

    private static String[] androidHints(String hint) {
        switch (hint) {
            case "name": return new String[]{"name"};
            case "username": return new String[]{"username"};
            case "newUsername": return new String[]{"newUsername"};
            case "email": return new String[]{"emailAddress"};
            case "phone": return new String[]{"phone"};
            case "password": return new String[]{"password"};
            case "newPassword": return new String[]{"newPassword"};
            case "oneTimeCode": return new String[]{"smsOTP"};
            case "address": return new String[]{"postalAddress"};
            case "postalCode": return new String[]{"postalCode"};
            case "creditCardNumber": return new String[]{"creditCardNumber"};
            case "creditCardSecurityCode": return new String[]{"creditCardSecurityCode"};
            case "creditCardExpiration": return new String[]{"creditCardExpirationDate"};
            default: return new String[]{hint};
        }
    }

    @Override
    public int getAutofillType() {
        return active ? View.AUTOFILL_TYPE_TEXT : View.AUTOFILL_TYPE_NONE;
    }

    @Override
    public String[] getAutofillHints() {
        return active ? androidHints(hint) : null;
    }

    @Override
    public AutofillValue getAutofillValue() {
        return active ? AutofillValue.forText(value) : null;
    }

    @Override
    public void onProvideAutofillStructure(ViewStructure structure, int flags) {
        super.onProvideAutofillStructure(structure, flags);
        if (!active) {
            return;
        }
        structure.setClassName("android.widget.EditText");
        structure.setAutofillId(getAutofillId());
        structure.setAutofillType(View.AUTOFILL_TYPE_TEXT);
        structure.setAutofillHints(androidHints(hint));
        structure.setHint(label);
        structure.setContentDescription(label);
        structure.setAutofillValue(AutofillValue.forText(value));
        structure.setInputType(input_type);
        structure.setDataIsSensitive(hint.equals("password") || hint.equals("newPassword"));
        structure.setVisibility(View.VISIBLE);
        structure.setEnabled(true);
        structure.setFocusable(true);
        structure.setFocused(isFocused());
        int x = boxX;
        int y = boxY;
        int w = boxW;
        int h = boxH;
        if (w <= 0 || h <= 0) {
            x = getLeft();
            y = getTop();
            w = Math.max(getWidth(), 1);
            h = Math.max(getHeight(), 1);
        }
        structure.setDimens(x, y, 0, 0, w, h);
    }

    @Override
    public void autofill(AutofillValue value) {
        if (value == null || !value.isText() || semanticId == 0) {
            return;
        }
        String text = value.getTextValue().toString();
        this.value = text;
        ` + id + `.MainActivity.goiAutofillAction(semanticId, "setText", text);
        AutofillManager afm = getContext().getSystemService(AutofillManager.class);
        if (afm != null) {
            try {
                afm.notifyValueChanged(this);
            } catch (Exception ignored) {
            }
        }
    }
}
`
}

// androidAlarmReceiverSource posts a scheduled notification when its
// AlarmManager alarm fires, without needing the app process alive.
func androidAlarmReceiverSource(id string) string {
	return `// Code generated by goi run -d android.
package ` + id + `;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;

public class GoiAlarmReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null) {
            return;
        }
        if (Build.VERSION.SDK_INT >= 33
                && context.checkSelfPermission("android.permission.POST_NOTIFICATIONS")
                != PackageManager.PERMISSION_GRANTED) {
            return;
        }
        int id = intent.getIntExtra("id", 0);
        String title = intent.getStringExtra("title");
        String body = intent.getStringExtra("body");
        if (title == null || title.isEmpty()) {
            return;
        }
        NotificationManager manager =
                (NotificationManager) context.getSystemService(Context.NOTIFICATION_SERVICE);
        if (manager == null) {
            return;
        }
        NotificationChannel channel = new NotificationChannel("goi",
                context.getApplicationInfo().loadLabel(context.getPackageManager()),
                NotificationManager.IMPORTANCE_DEFAULT);
        channel.setDescription("Notes from the app");
        manager.createNotificationChannel(channel);
        Intent open = context.getPackageManager().getLaunchIntentForPackage(context.getPackageName());
        Notification.Builder builder = new Notification.Builder(context, "goi")
                .setSmallIcon(R.drawable.ic_stat_goi)
                .setContentTitle(title)
                .setContentText(body == null ? "" : body)
                .setAutoCancel(true);
        if (open != null) {
            open.setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
            PendingIntent tap = PendingIntent.getActivity(context, id, open,
                    PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
            builder.setContentIntent(tap);
        }
        manager.notify(id, builder.build());
    }
}
`
}

// androidActivitySourceFor builds the generated activity; push asks
// GoiFirebaseMessagingService for the current FCM token on launch, and widget
// drains live home-screen widget updates. Their generated classes only exist
// when those features are enabled in goi.yaml.
func androidActivitySourceFor(id string, push, widget bool) string {
	src := `// Code generated by goi run -d android.
package ` + id + `;

import android.app.AlertDialog;
import android.content.DialogInterface;
import android.content.Intent;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.hardware.camera2.CameraCharacteristics;
import android.hardware.camera2.CameraManager;
import android.content.SharedPreferences;
import android.graphics.Rect;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityNodeProvider;
import android.util.Base64;
import android.webkit.JavascriptInterface;
import android.webkit.PermissionRequest;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

import org.json.JSONArray;
import org.json.JSONObject;

public class MainActivity extends org.libsdl.app.SDLActivity {
    // imeBottom is the keyboard's last inset, so a keyboard that goes away on its
    // own is told apart from one that was never there.
    private int imeBottom;
    // a11yView exposes the semantic tree; lastA11y is the JSON it last parsed.
    private GoiA11yView a11yView;
    private String lastA11y;

    static {
        // The activity calls into the app, so the library has to be loaded even
        // before SDL runs it.
        System.loadLibrary("main");
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        // Before SDL starts the library: media looks for ffmpeg by the path this
        // call sets, so it has to be there before the app loads.
        goiNativeDir(getApplicationInfo().nativeLibraryDir);
        reportCameraOrientations();
        super.onCreate(savedInstanceState);
        // Install our autofill-aware subclass before SDL lazily creates its
        // hidden keyboard view, so the focused goi field exposes hints to the
        // system password manager.
        if (mTextEdit == null && mLayout != null) {
            mTextEdit = new org.libsdl.app.GoiTextEdit(this);
            mLayout.addView(mTextEdit, new android.widget.RelativeLayout.LayoutParams(0, 0));
        }
        final ViewGroup content = findViewById(android.R.id.content);
        final View root = content.getChildAt(0);
        if (root == null) {
            return;
        }
        // TalkBack explores the semantic view, not the bare surface.
        root.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        // Edge-to-edge, which Android 15 asks for anyway: the window covers the
        // display, the activity draws under the system bars, and the listener
        // below reports their heights to the app instead of insetting the
        // surface. Before API 30 the insets cannot tell the navigation bar from
        // the keyboard, so those versions keep the safe-area layout and the
        // design reads zero.
        if (Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
        }
        // The design draws under the status and navigation bars, so the surface
        // keeps the whole window. The bars are reported to the app instead:
        // a design pads with app.statusBarHeight and app.navigationBarHeight
        // when it does not want to draw under them.
        //
        // The keyboard does not shrink the surface either. Its height goes to
        // the app, which makes room for it in the layout and eases the design up
        // over the same quarter second the keyboard slides, so the design moves
        // with the keyboard instead of jumping a frame before it.
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            if (Build.VERSION.SDK_INT < 30) {
                // The old insets lump the navigation bar and the keyboard
                // together, so the surface keeps clear of both and the design
                // hears nothing.
                v.setPadding(insets.getSystemWindowInsetLeft(), insets.getSystemWindowInsetTop(),
                        insets.getSystemWindowInsetRight(), insets.getSystemWindowInsetBottom());
                return insets;
            }
            android.graphics.Insets bars = insets.getInsets(
                    WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
            android.graphics.Insets ime = insets.getInsets(WindowInsets.Type.ime());
            if (imeBottom > 0 && ime.bottom == 0) {
                // The system took the keyboard away, as it does on back: the
                // app drops the field, and the keyboard stays down.
                goiImeHidden();
                hideKeyboard();
            }
            imeBottom = ime.bottom;
            // The sides are the cutout a phone held sideways shows; a phone held
            // upright reports zero there.
            goiInsets(bars.left, bars.top, bars.right, bars.bottom, ime.bottom);
            // The insets are passed on: SDL listens on the surface below and
            // stops asking for the keyboard once it hears the keyboard is gone.
            // Consuming them here left it believing the keyboard was still up.
            return insets;
        });
        root.requestApplyInsets();
        showSplash(content);
        a11yView = new GoiA11yView(this);
        content.addView(a11yView, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        startSystemPoll();
        goiFontScale(getResources().getConfiguration().fontScale);
        // A link or a share that started this activity arrives here; one that
        // arrives while it is open comes through onNewIntent.
        handleIntent(getIntent());

        // Android 13 and newer route the back gesture through a dispatcher
        // instead of onBackPressed; Android 14 adds the predictive progress
        // callbacks, so a Router can follow the gesture before it commits.
        if (Build.VERSION.SDK_INT >= 34) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT,
                    new android.window.OnBackAnimationCallback() {
                        @Override public void onBackStarted(android.window.BackEvent e) {
                            goiBackStart(e.getSwipeEdge());
                        }
                        @Override public void onBackProgressed(android.window.BackEvent e) {
                            goiBackProgress(e.getProgress());
                        }
                        @Override public void onBackCancelled() { goiBackCancel(); }
                        @Override public void onBackInvoked() { goiBackInvoke(); }
                    });
        } else if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::onBackPressed);
        }
    }

    // reportCameraOrientations sends each camera's sensor rotation to Go, so
    // previews and captured photos can be turned upright on a portrait phone.
    private void reportCameraOrientations() {
        try {
            CameraManager manager = (CameraManager) getSystemService(CAMERA_SERVICE);
            if (manager == null) {
                return;
            }
            // Physical rear cameras are hidden from getCameraIdList on many
            // phones, so ask for numeric ids too and keep the ones that exist.
            java.util.ArrayList<String> ids = new java.util.ArrayList<>(java.util.Arrays.asList(manager.getCameraIdList()));
            for (int n = 0; n < 16; n++) {
                String numeric = Integer.toString(n);
                if (!ids.contains(numeric)) {
                    ids.add(numeric);
                }
            }
            for (String id : ids) {
                try {
                    CameraCharacteristics chars = manager.getCameraCharacteristics(id);
                    Integer lens = chars.get(CameraCharacteristics.LENS_FACING);
                    Integer rotation = chars.get(CameraCharacteristics.SENSOR_ORIENTATION);
                    if (lens == null || rotation == null) {
                        continue;
                    }
                    int facing = 2;
                    if (lens == CameraCharacteristics.LENS_FACING_FRONT) {
                        facing = 0;
                    } else if (lens == CameraCharacteristics.LENS_FACING_BACK) {
                        facing = 1;
                    }
                    float focal = 0;
                    float[] focals = chars.get(CameraCharacteristics.LENS_INFO_AVAILABLE_FOCAL_LENGTHS);
                    if (focals != null && focals.length > 0) {
                        focal = focals[0];
                    }
                    float physW = 0;
                    float physH = 0;
                    android.util.SizeF phys = chars.get(CameraCharacteristics.SENSOR_INFO_PHYSICAL_SIZE);
                    if (phys != null) {
                        physW = phys.getWidth();
                        physH = phys.getHeight();
                    }
                    float minFocus = 0;
                    Float focus = chars.get(CameraCharacteristics.LENS_INFO_MINIMUM_FOCUS_DISTANCE);
                    if (focus != null) {
                        minFocus = focus;
                    }
                    goiCameraDetails(id, facing, rotation, focal, physW, physH, minFocus);
                    try {
                        android.hardware.camera2.params.StreamConfigurationMap map =
                                chars.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP);
                        if (map != null) {
                            android.util.Size[] sizes = map.getOutputSizes(android.graphics.ImageFormat.YUV_420_888);
                            if (sizes != null) {
                                for (android.util.Size size : sizes) {
                                    if (size != null) {
                                        goiCameraFormat(id, size.getWidth(), size.getHeight(), 30);
                                    }
                                }
                            }
                        }
                    } catch (Throwable ignored) {
                    }
                } catch (Throwable ignored) {
                }
            }
        } catch (Throwable ignored) {
        }
    }

    // onBackPressed hands the press to the app instead of letting the system
    // finish the activity: the framework takes the keyboard down, cancels a
    // drag, or closes the window, so a dialog or a field gets the first press.
    @Override
    public void onBackPressed() {
        goiBack();
    }

    // onConfigurationChanged keeps the font-size setting current: SDL handles
    // the theme and the locale itself, and this is goi's half of the change.
    @Override
    public void onConfigurationChanged(Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        goiFontScale(newConfig.fontScale);
    }

    // onResume reads the system's remove-animations setting, which the user
    // can change while the app is in the background.
    @Override
    public void onResume() {
        super.onResume();
        goiReducedMotion(reduceMotionEnabled());
    }

    // reduceMotionEnabled is Android's "Remove animations" switch: either
    // animator scale at zero means the user asked for a still interface.
    private boolean reduceMotionEnabled() {
        float animator = Settings.Global.getFloat(getContentResolver(),
                Settings.Global.ANIMATOR_DURATION_SCALE, 1f);
        float transition = Settings.Global.getFloat(getContentResolver(),
                Settings.Global.TRANSITION_ANIMATION_SCALE, 1f);
        return animator == 0f || transition == 0f;
    }

    private static native void goiBack();

    private static native void goiBackStart(int edge);

    private static native void goiBackProgress(float progress);

    private static native void goiBackCancel();

    private static native void goiBackInvoke();

    private static native void goiImeHidden();

    // goiInsets reports the system bars and the keyboard, in pixels.
    private static native void goiInsets(int left, int top, int right, int bottom, int ime);

    // goiBarIcons reports the icon colour the app chose for the bars: -1 leaves
    // it to the system, bit 0 is light status icons, bit 1 light navigation
    // icons.
    private static native int goiBarIcons();

    // goiInputType is the Android keyboard the focused field asks for, 0 when no
    // field has focus.
    private static native int goiInputType();

    // goiShare is the text a design asked to share, or null.
    private static native String goiShare();

    // goiNotification is the note ui.Notify queued, as "title\nbody", or null.
    private static native String goiNotification();

    // goiScheduledNotification is the next ui.NotifyAt schedule or cancel
    // request as JSON, or null.
    private static native String goiScheduledNotification();

    // goiPermissionRequest is the runtime permission ui.RequestPermission waits
    // on, or null.
    private static native String goiPermissionRequest();

    // goiPermissionResult carries the user's answer back to Go.
    private static native void goiPermissionResult(int granted);

    // goiLocationRequest is the pending ui.Locate request id, or 0 when none.
    private static native int goiLocationRequest();

    // goiLocationResult carries a fix or an error code back to Go.
    private static native void goiLocationResult(int id, double lat, double lon, float accuracy, long timestamp, String error);

    // goiLocationCoarse is 1 for a coarse-only pending request.
    private static native int goiLocationCoarse();

    // goiLocationSettings is 1 when the app asked for the system location
    // settings screen.
    private static native int goiLocationSettings();

    // goiLocationEnabled reports whether a location provider is enabled.
    private static native void goiLocationEnabled(boolean on);

    // goiSensorsWanted is 1 while an open Sensors handle wants extra sensors.
    private static native int goiSensorsWanted();

    // goiSensorValues carries one SensorManager reading (kind, a, b, c, d).
    private static native void goiSensorValues(int kind, float a, float b, float c, float d);

    // goiCameraDetails carries one camera's sensor rotation and geometry:
    // facing is 0 front, 1 back, 2 other; rotation is clockwise degrees to
    // upright; focal and physical size identify lens modes.
    private static native void goiCameraDetails(String id, int facing, int rotation, float focal, float physW, float physH, float minFocus);

    // goiCameraFormat carries one camera's supported YUV preview size.
    private static native void goiCameraFormat(String id, int width, int height, int fps);

    // goiTaskAction carries a background task notification Pause/Cancel.
    public static native void goiTaskAction(int id, String action);

    // goiJobRequest is the next persistent job schedule/cancel request as JSON.
    private static native String goiJobRequest();

    // goiShortcutRequest is the next dynamic ShortcutManager request as JSON.
    private static native String goiShortcutRequest();

    // goiWidgetRequest is the next live home-screen widget update as JSON.
    private static native String goiWidgetRequest();

    // goiShortcutClick carries a dynamic shortcut tap (id, url) to Go.
    private static native void goiShortcutClick(String id, String url);

    // goiFileRequest is the picker request, "mime\n1" for several files and
    // "mime\n0" for one, or null.
    private static native String goiFileRequest();

    // goiFileResult is the picked paths, newline separated, or null when the
    // user canceled.
    private static native void goiFileResult(String paths);

    // goiFontScale is the phone's font-size setting, which a design reads as
    // app.textScale.
    private static native void goiFontScale(float scale);

    // goiWebviewCommand is the next command for a native web view, or null.
    private static native String goiWebviewCommand();

    // goiWebviewMessage is a message a page posted through its bridge.
    private static native void goiWebviewMessage(int id, String message);

    // goiAwake is 1 while a design asked the screen to stay on.
    private static native int goiAwake();

    // goiAnnouncement is the accessibility line ui.Announce queued, or null.
    private static native String goiAnnouncement();

    // goiA11yTree is the semantic tree as JSON, or null while it builds.
    private static native String goiA11yTree();

    // goiA11yAction carries a screen-reader action back to Go.
    private static native void goiA11yAction(int id, String action, String text);

    // goiAutofillAction is called by GoiTextEdit when the autofill service fills
    // the focused field; setText carries the value through the same path a
    // screen reader uses. It is public because GoiTextEdit lives in SDL's
    // package.
    public static void goiAutofillAction(int id, String action, String text) {
        goiA11yAction(id, action, text);
    }

    // goiAutofill is the focused field's autofill description as JSON, or null.
    private static native String goiAutofill();

    // goiReducedMotion carries Android's remove-animations setting to Go.
    private static native void goiReducedMotion(boolean on);

    // goiSecureRequest is the next secure storage or biometrics request, or
    // null when the queue is empty.
    private static native String goiSecureRequest();

    // goiSecureResult carries the answer: the value for a get, "ok" for auth,
    // and a short reason for a missing key or a canceled prompt.
    private static native void goiSecureResult(int id, String value, String error);

    // goiMediaState is the audio session the service shows, as JSON, or null.
    static native String goiMediaState();

    // goiMediaCommand carries a play, pause, seek or stop from the media
    // session back to Go.
    static native void goiMediaCommand(String action, long position);

    // goiTaskState is the active background task summary as JSON, or null.
    static native String goiTaskState();

    // goiPushEnabled is 1 when Firebase Cloud Messaging is enabled.
    private static native int goiPushEnabled();

    // goiPushToken reports a new FCM registration token to Go.
    static native void goiPushToken(String token);

    // goiPushMessage reports an incoming FCM message as JSON to Go.
    static native void goiPushMessage(String json);

    // goiPushClick reports a notification click route to Go.
    static native void goiPushClick(String route);

    // goiNetwork reports whether the phone has a connection, when the answer
    // changes.
    private static native void goiNetwork(boolean online);

    // goiIncoming carries the link or the shared text the activity was opened
    // with, or received while it was open. Either may be null.
    private static native void goiIncoming(String url, String text);

    // goiNativeDir is the directory the system extracted the APK's native
    // libraries into: the one place Android lets the app execute a binary, and
    // where media finds the ffmpeg goi built for the phone.
    private static native void goiNativeDir(String dir);

    // goiSaveRequest is the save ui.SaveBytes queued, as "name\nmime\npath",
    // or null when there is nothing to save.
    private static native String goiSaveRequest();

    // goiSaveResult carries the user's answer to the create-document dialog: 1
    // when the file was saved, 0 when it was dismissed.
    private static native void goiSaveResult(int saved);

    // goiWebviews holds the native views the design asked for, by the id Go gave
    // them. They sit above the SDL surface, so a page takes its own touches and
    // shows its own keyboard.
    private final java.util.HashMap<Integer, WebView> goiWebviews = new java.util.HashMap<>();

    // goiWebviewBridge lets a page written for the desktop engines post here:
    // WebKit exposes window.webkit.messageHandlers.goi, and the Android view
    // exposes window.goiHost instead.
    private static final String GOI_WEBVIEW_BRIDGE =
            "window.webkit=window.webkit||{};" +
            "window.webkit.messageHandlers=window.webkit.messageHandlers||{};" +
            "window.webkit.messageHandlers.goi={postMessage:function(m){" +
            "window.goiHost.postMessage(String(m));}};";

    private class GoiWebviewBridge {
        private final int id;

        GoiWebviewBridge(int id) {
            this.id = id;
        }

        @JavascriptInterface
        public void postMessage(String message) {
            goiWebviewMessage(id, message);
        }
    }

    private static final int GOI_PERMISSION_REQUEST = 4101;
    private static final int GOI_FILE_REQUEST = 4103;
    private static final int GOI_NOTIFICATION_REQUEST = 4102;
    private static final int GOI_WEBVIEW_FILE_REQUEST = 4104;
    private static final int GOI_SAVE_REQUEST = 4105;
    private int nextNotificationId = 1;
    private String pendingNotification;
    private String lastAutofill;
    private final List<String> pendingSchedules = new ArrayList<>();
    private boolean notificationPromptOpen;
    private boolean pushPermissionAsked;
    // goiFileChooser is the page's unanswered file input, if any.
    private ValueCallback<Uri[]> goiFileChooser;
    // pendingSavePath is the file Go wrote for a save dialog that is still open.
    private String pendingSavePath;

    private final Handler systemPollHandler = new Handler(Looper.getMainLooper());
    private int activeLocationId;
    private android.location.LocationListener activeLocationListener;
    private android.location.LocationManager activeLocationManager;
    private Runnable activeLocationTimeout;
    private int lastLocationEnabled = -1;

    // Extra sensors (magnetometer, orientation, pressure, light, proximity)
    // come from SensorManager; SDL only opens accelerometer and gyroscope.
    private android.hardware.SensorManager goiSensorManager;
    private android.hardware.SensorEventListener goiSensorListener;
    private boolean goiSensorsRegistered;

    private void goiSetExtraSensors(boolean on) {
        if (on == goiSensorsRegistered) {
            return;
        }
        if (goiSensorManager == null) {
            goiSensorManager = (android.hardware.SensorManager) getSystemService(SENSOR_SERVICE);
        }
        if (goiSensorManager == null) {
            return;
        }
        if (goiSensorListener == null) {
            goiSensorListener = new android.hardware.SensorEventListener() {
                @Override
                public void onSensorChanged(android.hardware.SensorEvent event) {
                    float[] v = event.values;
                    if (v == null) {
                        return;
                    }
                    switch (event.sensor.getType()) {
                        case android.hardware.Sensor.TYPE_MAGNETIC_FIELD:
                            if (v.length >= 3) goiSensorValues(1, v[0], v[1], v[2], 0);
                            break;
                        case android.hardware.Sensor.TYPE_ROTATION_VECTOR:
                            if (v.length >= 3) goiSensorValues(2, v[0], v[1], v[2], v.length >= 4 ? v[3] : 0);
                            break;
                        case android.hardware.Sensor.TYPE_PRESSURE:
                            goiSensorValues(3, v[0], 0, 0, 0);
                            break;
                        case android.hardware.Sensor.TYPE_LIGHT:
                            goiSensorValues(4, v[0], 0, 0, 0);
                            break;
                        case android.hardware.Sensor.TYPE_PROXIMITY:
                            goiSensorValues(5, v[0], 0, 0, 0);
                            break;
                    }
                }

                @Override
                public void onAccuracyChanged(android.hardware.Sensor sensor, int accuracy) {
                }
            };
        }
        if (on) {
            boolean any = false;
            int[] types = new int[]{
                android.hardware.Sensor.TYPE_MAGNETIC_FIELD,
                android.hardware.Sensor.TYPE_ROTATION_VECTOR,
                android.hardware.Sensor.TYPE_PRESSURE,
                android.hardware.Sensor.TYPE_LIGHT,
                android.hardware.Sensor.TYPE_PROXIMITY
            };
            for (int type : types) {
                android.hardware.Sensor sensor = goiSensorManager.getDefaultSensor(type);
                if (sensor != null) {
                    goiSensorManager.registerListener(goiSensorListener, sensor,
                            android.hardware.SensorManager.SENSOR_DELAY_GAME);
                    any = true;
                }
            }
            goiSensorsRegistered = any;
        } else {
            goiSensorManager.unregisterListener(goiSensorListener);
            goiSensorsRegistered = false;
        }
    }

    @Override
    protected void onPause() {
        goiSetExtraSensors(false);
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        cancelActiveLocation();
        goiSetExtraSensors(false);
        systemPollHandler.removeCallbacksAndMessages(null);
        super.onDestroy();
    }

    // ---- secure storage and biometrics ----

    private static final String goiSecurePrefs = "goi_secure";
    private static final String goiSecureAlias = "goi.secure.v1";

    // goiSecureKey returns the per-install AES key, creating it on first use.
    // The key never leaves the AndroidKeyStore.
    private static SecretKey goiSecureKey() throws Exception {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        java.security.Key existing = store.getKey(goiSecureAlias, null);
        if (existing instanceof SecretKey) {
            return (SecretKey) existing;
        }
        KeyGenerator generator = KeyGenerator.getInstance(
                KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        generator.init(new KeyGenParameterSpec.Builder(goiSecureAlias,
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build());
        return generator.generateKey();
    }

    // goiSecureSlot names one service/key pair in the preferences safely: the
    // two strings can contain any character, including dots and newlines.
    private static String goiSecureSlot(String service, String key) {
        return Base64.encodeToString(service.getBytes(StandardCharsets.UTF_8),
                Base64.NO_WRAP | Base64.URL_SAFE)
                + "."
                + Base64.encodeToString(key.getBytes(StandardCharsets.UTF_8),
                Base64.NO_WRAP | Base64.URL_SAFE);
    }

    private SharedPreferences goiSecurePreferences() {
        return getSharedPreferences(goiSecurePrefs, MODE_PRIVATE);
    }

    private void goiSecureSet(String service, String key, String value) throws Exception {
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.ENCRYPT_MODE, goiSecureKey());
        byte[] encrypted = cipher.doFinal(value.getBytes(StandardCharsets.UTF_8));
        String stored = Base64.encodeToString(cipher.getIV(), Base64.NO_WRAP)
                + ":" + Base64.encodeToString(encrypted, Base64.NO_WRAP);
        if (!goiSecurePreferences().edit()
                .putString(goiSecureSlot(service, key), stored).commit()) {
            throw new IOException("secure preferences write failed");
        }
    }

    private String goiSecureGet(String service, String key) throws Exception {
        String stored = goiSecurePreferences().getString(goiSecureSlot(service, key), null);
        if (stored == null) {
            return null;
        }
        int sep = stored.indexOf(':');
        if (sep <= 0) {
            throw new IOException("secure value is corrupt");
        }
        byte[] iv = Base64.decode(stored.substring(0, sep), Base64.NO_WRAP);
        byte[] encrypted = Base64.decode(stored.substring(sep + 1), Base64.NO_WRAP);
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.DECRYPT_MODE, goiSecureKey(), new GCMParameterSpec(128, iv));
        return new String(cipher.doFinal(encrypted), StandardCharsets.UTF_8);
    }

    private void goiSecureDelete(String service, String key) {
        goiSecurePreferences().edit().remove(goiSecureSlot(service, key)).commit();
    }

    // handleSecure runs one request from Go. A get or delete is immediate; an
    // auth opens the system prompt and answers later.
    private void handleSecure(String line) {
        int id = -1;
        try {
            JSONObject request = new JSONObject(line);
            id = request.optInt("id", -1);
            String op = request.optString("op", "");
            String service = request.optString("service", "");
            String key = request.optString("key", "");
            if (op.equals("set")) {
                goiSecureSet(service, key, request.optString("value", ""));
                goiSecureResult(id, "", "");
            } else if (op.equals("get")) {
                String value = goiSecureGet(service, key);
                if (value == null) {
                    goiSecureResult(id, "", "not found");
                } else {
                    goiSecureResult(id, value, "");
                }
            } else if (op.equals("delete")) {
                goiSecureDelete(service, key);
                goiSecureResult(id, "", "");
            } else if (op.equals("auth")) {
                goiSecureAuth(id, request.optString("reason", ""));
            } else {
                goiSecureResult(id, "", "unknown secure operation");
            }
        } catch (Exception e) {
            String reason = e.getMessage();
            if (reason == null || reason.isEmpty()) {
                reason = e.getClass().getSimpleName();
            }
            goiSecureResult(id, "", reason);
        }
    }

    private void goiSecureAuth(int id, String reason) {
        BiometricManager manager = getSystemService(BiometricManager.class);
        boolean can = false;
        if (manager != null) {
            if (Build.VERSION.SDK_INT >= 30) {
                can = manager.canAuthenticate(BiometricManager.Authenticators.BIOMETRIC_WEAK)
                        == BiometricManager.BIOMETRIC_SUCCESS;
            } else {
                can = manager.canAuthenticate() == BiometricManager.BIOMETRIC_SUCCESS;
            }
        }
        if (!can) {
            goiSecureResult(id, "", "biometric unavailable");
            return;
        }
        BiometricPrompt.Builder builder = new BiometricPrompt.Builder(this)
                .setTitle(reason.isEmpty() ? "Authenticate" : reason)
                .setNegativeButton("Cancel", getMainExecutor(),
                        (dialog, which) -> goiSecureResult(id, "", "canceled"));
        if (Build.VERSION.SDK_INT >= 30) {
            builder.setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_WEAK);
        }
        builder.setConfirmationRequired(false);
        BiometricPrompt prompt = builder.build();
        prompt.authenticate(null, getMainExecutor(), new BiometricPrompt.AuthenticationCallback() {
            @Override
            public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
                goiSecureResult(id, "ok", "");
            }

            @Override
            public void onAuthenticationError(int errorCode, CharSequence errString) {
                goiSecureResult(id, "", "canceled");
            }
        });
    }

    // cancelActiveLocation removes the listener and timeout for a pending fix.
    private void cancelActiveLocation() {
        if (activeLocationListener != null && activeLocationManager != null) {
            try {
                activeLocationManager.removeUpdates(activeLocationListener);
            } catch (Exception ignored) {
            }
        }
        if (activeLocationTimeout != null) {
            systemPollHandler.removeCallbacks(activeLocationTimeout);
        }
        activeLocationListener = null;
        activeLocationManager = null;
        activeLocationTimeout = null;
        activeLocationId = 0;
    }

    // finishLocation answers the waiting Go call once and tears the request down.
    private void finishLocation(int id, android.location.Location loc, String error) {
        if (id != activeLocationId) {
            return;
        }
        cancelActiveLocation();
        if (loc != null) {
            float accuracy = loc.hasAccuracy() ? loc.getAccuracy() : 0f;
            long when = loc.getTime() > 0 ? loc.getTime() : System.currentTimeMillis();
            goiLocationResult(id, loc.getLatitude(), loc.getLongitude(), accuracy, when, "");
        } else {
            goiLocationResult(id, 0, 0, 0, 0, error == null ? "unavailable" : error);
        }
    }

    // handleLocationRequest asks LocationManager for one fresh fix. coarseOnly
    // or a coarse-only permission skips GPS; the best last-known location is the
    // fallback if no provider answers in 15 seconds.
    private void handleLocationRequest(final int id, boolean coarseOnly) {
        if (activeLocationId != 0) {
            finishLocation(activeLocationId, null, "superseded");
        }
        boolean fine = checkSelfPermission(android.Manifest.permission.ACCESS_FINE_LOCATION)
                == android.content.pm.PackageManager.PERMISSION_GRANTED;
        boolean coarse = checkSelfPermission(android.Manifest.permission.ACCESS_COARSE_LOCATION)
                == android.content.pm.PackageManager.PERMISSION_GRANTED;
        if (!fine && !coarse) {
            goiLocationResult(id, 0, 0, 0, 0, "denied");
            return;
        }
        final android.location.LocationManager lm =
                (android.location.LocationManager) getSystemService(LOCATION_SERVICE);
        if (lm == null) {
            goiLocationResult(id, 0, 0, 0, 0, "unavailable");
            return;
        }
        boolean gpsOn = false;
        boolean netOn = false;
        try {
            gpsOn = lm.isProviderEnabled(android.location.LocationManager.GPS_PROVIDER);
            netOn = lm.isProviderEnabled(android.location.LocationManager.NETWORK_PROVIDER);
        } catch (Exception ignored) {
        }
        if (!gpsOn && !netOn) {
            goiLocationResult(id, 0, 0, 0, 0, "disabled");
            return;
        }
        final List<String> providers;
        try {
            providers = new ArrayList<>();
            for (String p : lm.getProviders(true)) {
                if ((coarseOnly || !fine) && android.location.LocationManager.GPS_PROVIDER.equals(p)) {
                    continue;
                }
                providers.add(p);
            }
        } catch (Exception e) {
            goiLocationResult(id, 0, 0, 0, 0, "unavailable");
            return;
        }
        android.location.Location fallback = null;
        for (String provider : providers) {
            try {
                android.location.Location loc = lm.getLastKnownLocation(provider);
                if (loc != null && (fallback == null || loc.getTime() > fallback.getTime())) {
                    fallback = loc;
                }
            } catch (Exception ignored) {
            }
        }
        final android.location.Location fallbackLocation = fallback;
        activeLocationId = id;
        activeLocationManager = lm;
        activeLocationListener = new android.location.LocationListener() {
            @Override
            public void onLocationChanged(android.location.Location loc) {
                if (activeLocationId == id && loc != null) {
                    finishLocation(id, loc, null);
                }
            }

            @Override
            public void onProviderEnabled(String provider) {
            }

            @Override
            public void onProviderDisabled(String provider) {
            }

            @Override
            public void onStatusChanged(String provider, int status, Bundle extras) {
            }
        };
        activeLocationTimeout = new Runnable() {
            @Override
            public void run() {
                if (activeLocationId != id) {
                    return;
                }
                cancelActiveLocation();
                if (fallbackLocation != null) {
                    float accuracy = fallbackLocation.hasAccuracy() ? fallbackLocation.getAccuracy() : 0f;
                    long when = fallbackLocation.getTime() > 0 ? fallbackLocation.getTime() : System.currentTimeMillis();
                    goiLocationResult(id, fallbackLocation.getLatitude(), fallbackLocation.getLongitude(), accuracy, when, "");
                } else {
                    goiLocationResult(id, 0, 0, 0, 0, "timeout");
                }
            }
        };
        int added = 0;
        for (String provider : providers) {
            if (android.location.LocationManager.PASSIVE_PROVIDER.equals(provider)) {
                continue;
            }
            try {
                lm.requestLocationUpdates(provider, 0, 0, activeLocationListener, Looper.getMainLooper());
                added++;
            } catch (Exception ignored) {
            }
        }
        if (added == 0) {
            cancelActiveLocation();
            if (fallbackLocation != null) {
                float accuracy = fallbackLocation.hasAccuracy() ? fallbackLocation.getAccuracy() : 0f;
                long when = fallbackLocation.getTime() > 0 ? fallbackLocation.getTime() : System.currentTimeMillis();
                goiLocationResult(id, fallbackLocation.getLatitude(), fallbackLocation.getLongitude(), accuracy, when, "");
            } else {
                goiLocationResult(id, 0, 0, 0, 0, "unavailable");
            }
            return;
        }
        systemPollHandler.postDelayed(activeLocationTimeout, 15000);
    }

    // handleDynamicShortcut applies one ShortcutManager operation queued by
    // ui.SetDynamicShortcuts/AddDynamicShortcut/Remove/Clear.
    private void handleDynamicShortcut(String raw) {
        try {
            JSONObject req = new JSONObject(raw);
            String op = req.optString("op", "");
            android.content.pm.ShortcutManager manager =
                    (android.content.pm.ShortcutManager) getSystemService(SHORTCUT_SERVICE);
            if (manager == null) {
                return;
            }
            if ("clear".equals(op)) {
                manager.removeAllDynamicShortcuts();
                return;
            }
            if ("remove".equals(op)) {
                JSONArray ids = req.optJSONArray("ids");
                List<String> list = new ArrayList<>();
                if (ids != null) {
                    for (int i = 0; i < ids.length(); i++) {
                        list.add(ids.optString(i));
                    }
                }
                if (!list.isEmpty()) {
                    manager.removeDynamicShortcuts(list);
                }
                return;
            }
            JSONArray arr = req.optJSONArray("shortcuts");
            if (arr == null) {
                return;
            }
            List<android.content.pm.ShortcutInfo> infos = new ArrayList<>();
            int max = manager.getMaxShortcutCountPerActivity();
            int iconRes = getApplicationInfo().icon;
            for (int i = 0; i < arr.length() && infos.size() < max; i++) {
                JSONObject sc = arr.optJSONObject(i);
                if (sc == null) continue;
                String id = sc.optString("id", "");
                String label = sc.optString("shortLabel", id);
                String longLabel = sc.optString("longLabel", label);
                String url = sc.optString("url", "goi://shortcuts/" + id);
                String iconName = sc.optString("icon", "");
                int useIcon = iconRes;
                if (!iconName.isEmpty()) {
                    int res = getResources().getIdentifier(iconName, "drawable", getPackageName());
                    if (res == 0) {
                        res = getResources().getIdentifier(iconName, "mipmap", getPackageName());
                    }
                    if (res != 0) {
                        useIcon = res;
                    }
                }
                Intent intent = new Intent(Intent.ACTION_VIEW, android.net.Uri.parse(url));
                intent.setClass(this, MainActivity.class);
                intent.putExtra("goi_shortcut_id", id);
                intent.putExtra("goi_shortcut_url", url);
                android.content.pm.ShortcutInfo.Builder builder =
                        new android.content.pm.ShortcutInfo.Builder(this, id)
                                .setShortLabel(label)
                                .setLongLabel(longLabel)
                                .setIntent(intent)
                                .setIcon(android.graphics.drawable.Icon.createWithResource(this, useIcon));
                infos.add(builder.build());
            }
            if ("add".equals(op) && infos.size() == 1) {
                manager.pushDynamicShortcut(infos.get(0));
            } else {
                manager.setDynamicShortcuts(infos);
            }
        } catch (Exception ignored) {
        }
    }

    // handleBackgroundJobRequest schedules or cancels a persisted job wake-up
    // through JobScheduler. GoiJobService starts the activity so the Go runtime
    // can resume the job when the process was dead.
    private void handleBackgroundJobRequest(String raw) {
        try {
            JSONObject req = new JSONObject(raw);
            String op = req.optString("op", "");
            String id = req.optString("id", "");
            if (id.isEmpty()) {
                return;
            }
            int jobId = id.hashCode() & 0x7fffffff;
            android.app.job.JobScheduler scheduler =
                    (android.app.job.JobScheduler) getSystemService(JOB_SCHEDULER_SERVICE);
            if (scheduler == null) {
                return;
            }
            if ("cancel".equals(op)) {
                scheduler.cancel(jobId);
                return;
            }
            long at = req.optLong("at", System.currentTimeMillis());
            long delay = Math.max(0, at - System.currentTimeMillis());
            android.content.ComponentName component = new android.content.ComponentName(this, GoiJobService.class);
            android.app.job.JobInfo.Builder builder =
                    new android.app.job.JobInfo.Builder(jobId, component)
                            .setMinimumLatency(delay)
                            .setOverrideDeadline(delay + 60000)
                            .setPersisted(true);
            scheduler.schedule(builder.build());
        } catch (Exception ignored) {
        }
    }

    // startSystemPoll asks the app for the two things only it knows: the bar
    // icon colour, which it reads from what it draws behind each bar, and the
    // keyboard the focused field asks for. Polling is the return path, so
    // neither needs a native callback into Java.
    private void startSystemPoll() {
        final Handler handler = systemPollHandler;
        handler.postDelayed(new Runnable() {
            private int last = -2;
            private int lastAwake = -1;
            private int lastOnline = -1;

            @Override
            public void run() {
                int bits = goiBarIcons();
                if (bits != last) {
                    last = bits;
                    applyBarIcons(bits);
                }
                int awake = goiAwake();
                if (awake != lastAwake) {
                    lastAwake = awake;
                    applyAwake(awake != 0);
                }
                int online = isOnline() ? 1 : 0;
                if (online != lastOnline) {
                    lastOnline = online;
                    goiNetwork(online != 0);
                }
                applyInputType(goiInputType());
                String autofill = goiAutofill();
                if (autofill == null ? lastAutofill != null : !autofill.equals(lastAutofill)) {
                    lastAutofill = autofill;
                    if (mTextEdit instanceof org.libsdl.app.GoiTextEdit) {
                        ((org.libsdl.app.GoiTextEdit) mTextEdit).setGoiAutofill(autofill);
                    }
                }
                String share = goiShare();
                if (share != null) {
                    shareText(share);
                }
                String note = goiNotification();
                if (note != null) {
                    postNotification(note);
                }
                String scheduled;
                while ((scheduled = goiScheduledNotification()) != null) {
                    handleScheduledNotification(scheduled);
                }
                String announcement = goiAnnouncement();
                if (announcement != null) {
                    getWindow().getDecorView().announceForAccessibility(announcement);
                }
                String a11y = goiA11yTree();
                if (a11y != null && !a11y.equals(lastA11y)) {
                    lastA11y = a11y;
                    if (a11yView != null) {
                        a11yView.setTree(a11y);
                    }
                }
                String secure;
                while ((secure = goiSecureRequest()) != null) {
                    handleSecure(secure);
                }
                boolean mediaOn = false;
                String media = goiMediaState();
                if (media != null) {
                    try {
                        mediaOn = new JSONObject(media).optBoolean("enabled");
                    } catch (Exception ignored) {
                    }
                }
                if (mediaOn && !GoiMediaService.running) {
                    try {
                        startForegroundService(new Intent(MainActivity.this, GoiMediaService.class));
                    } catch (Exception ignored) {
                        // Android 12+ refuses a foreground start from the
                        // background; the next foreground poll tries again.
                    }
                } else if (!mediaOn && GoiMediaService.running) {
                    stopService(new Intent(MainActivity.this, GoiMediaService.class));
                }
                boolean taskOn = false;
                String taskState = goiTaskState();
                if (taskState != null) {
                    try {
                        taskOn = new JSONObject(taskState).optBoolean("enabled");
                    } catch (Exception ignored) {
                    }
                }
                if (taskOn && !GoiTaskService.running) {
                    if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission("android.permission.POST_NOTIFICATIONS")
                            != android.content.pm.PackageManager.PERMISSION_GRANTED) {
                        askNotificationPermission();
                    }
                    try {
                        startForegroundService(new Intent(MainActivity.this, GoiTaskService.class));
                    } catch (Exception ignored) {
                        // Android 12+ refuses a foreground start from the
                        // background; the next foreground poll tries again.
                    }
                } else if (!taskOn && GoiTaskService.running) {
                    stopService(new Intent(MainActivity.this, GoiTaskService.class));
                }
                if (goiPushEnabled() != 0) {
                    if (!pushPermissionAsked && Build.VERSION.SDK_INT >= 33
                            && checkSelfPermission("android.permission.POST_NOTIFICATIONS")
                            != android.content.pm.PackageManager.PERMISSION_GRANTED) {
                        pushPermissionAsked = true;
                        askNotificationPermission();
                    }
                    /* GOI_PUSH_TOKEN_SYNC */
                }
                String permission = goiPermissionRequest();
                if (permission != null) {
                    if ("android.permission.ACCESS_FINE_LOCATION".equals(permission)) {
                        requestPermissions(new String[]{
                                android.Manifest.permission.ACCESS_FINE_LOCATION,
                                android.Manifest.permission.ACCESS_COARSE_LOCATION
                        }, GOI_PERMISSION_REQUEST);
                    } else {
                        requestPermissions(new String[]{permission}, GOI_PERMISSION_REQUEST);
                    }
                }
                int locationId = goiLocationRequest();
                if (locationId != 0) {
                    handleLocationRequest(locationId, goiLocationCoarse() != 0);
                }
                if (goiLocationSettings() != 0) {
                    try {
                        startActivity(new Intent(android.provider.Settings.ACTION_LOCATION_SOURCE_SETTINGS));
                    } catch (Exception ignored) {
                    }
                }
                boolean locOn = false;
                try {
                    android.location.LocationManager locLm =
                            (android.location.LocationManager) getSystemService(LOCATION_SERVICE);
                    locOn = locLm != null && (locLm.isProviderEnabled(android.location.LocationManager.GPS_PROVIDER)
                            || locLm.isProviderEnabled(android.location.LocationManager.NETWORK_PROVIDER));
                } catch (Exception ignored) {
                }
                int locBit = locOn ? 1 : 0;
                if (locBit != lastLocationEnabled) {
                    lastLocationEnabled = locBit;
                    goiLocationEnabled(locOn);
                }
                goiSetExtraSensors(goiSensorsWanted() != 0);
                String jobReq;
                while ((jobReq = goiJobRequest()) != null) {
                    handleBackgroundJobRequest(jobReq);
                }
                String shortcutReq;
                while ((shortcutReq = goiShortcutRequest()) != null) {
                    handleDynamicShortcut(shortcutReq);
                }
                /* GOI_WIDGET_SYNC */
                String pick = goiFileRequest();
                if (pick != null) {
                    openFilePicker(pick);
                }
                String save = goiSaveRequest();
                if (save != null) {
                    openSaveDialog(save);
                }
                String command;
                while ((command = goiWebviewCommand()) != null) {
                    applyWebviewCommand(command);
                }
                handler.postDelayed(this, 200);
            }
        }, 200);
    }

    // onNewIntent is where a link or a share arrives while the app is open: the
    // activity is singleTask, so the system reuses it instead of starting a
    // second copy behind the first.
    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        handleIntent(intent);
    }

    // handleIntent reads the two intents the app answers to: a VIEW on its own
    // scheme, and a plain-text share from another app.
    private void handleIntent(Intent intent) {
        if (intent == null) {
            return;
        }
        String pushRoute = intent.getStringExtra("goi_push_route");
        if (pushRoute == null) {
            pushRoute = intent.getStringExtra("route");
        }
        if (pushRoute == null) {
            pushRoute = intent.getStringExtra("url");
        }
        if (pushRoute != null && !pushRoute.isEmpty()) {
            goiPushClick(pushRoute);
        }
        String shortcutID = intent.getStringExtra("goi_shortcut_id");
        if (shortcutID != null && !shortcutID.isEmpty()) {
            String shortcutURL = intent.getStringExtra("goi_shortcut_url");
            if (shortcutURL == null && intent.getData() != null) {
                shortcutURL = intent.getData().toString();
            }
            if (shortcutURL == null) {
                shortcutURL = "";
            }
            goiShortcutClick(shortcutID, shortcutURL);
            return;
        }
        String action = intent.getAction();
        if (Intent.ACTION_VIEW.equals(action) && intent.getData() != null) {
            goiIncoming(intent.getData().toString(), "");
            return;
        }
        if (Intent.ACTION_SEND.equals(action)) {
            String text = intent.getStringExtra(Intent.EXTRA_TEXT);
            if (text != null) {
                goiIncoming("", text);
            }
        }
    }

    // applyAwake keeps the display on while a design asked for it, which is what
    // a video or a recipe needs; the flag goes away with the request.
    private void applyAwake(boolean on) {
        if (on) {
            getWindow().addFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        } else {
            getWindow().clearFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        }
    }

    // isOnline asks the system for the active network's internet capability. A
    // network without it, such as a captive portal before the login, counts as
    // offline.
    private boolean isOnline() {
        android.net.ConnectivityManager cm =
                (android.net.ConnectivityManager) getSystemService(CONNECTIVITY_SERVICE);
        if (cm == null) {
            return true;
        }
        android.net.Network network = cm.getActiveNetwork();
        android.net.NetworkCapabilities caps =
                network == null ? null : cm.getNetworkCapabilities(network);
        return caps != null
                && caps.hasCapability(android.net.NetworkCapabilities.NET_CAPABILITY_INTERNET);
    }

    // shareText opens the system chooser with what a design asked to share, so
    // the user picks the application the way every other phone app does.
    private void shareText(String text) {
        Intent send = new Intent(Intent.ACTION_SEND);
        send.setType("text/plain");
        send.putExtra(Intent.EXTRA_TEXT, text);
        startActivity(Intent.createChooser(send, null));
    }

    // postNotification puts a queued note in the shade. Android 13 asks the user
    // first; the note waits for the answer instead of being dropped.
    private void postNotification(String note) {
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission("android.permission.POST_NOTIFICATIONS")
                != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            pendingNotification = note;
            askNotificationPermission();
            return;
        }
        showNotification(note);
    }

    private void askNotificationPermission() {
        if (notificationPromptOpen) {
            return;
        }
        notificationPromptOpen = true;
        requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"},
                GOI_NOTIFICATION_REQUEST);
    }

    // handleScheduledNotification arms or cancels an AlarmManager alarm from a
    // ui.NotifyAt request. Without POST_NOTIFICATIONS on Android 13+ the request
    // waits until the permission answer arrives; a granted permission schedules
    // it, a refusal drops it.
    private void handleScheduledNotification(String request) {
        JSONObject req;
        try {
            req = new JSONObject(request);
        } catch (Exception e) {
            return;
        }
        String op = req.optString("op");
        int id = req.optInt("id");
        if ("cancel".equals(op)) {
            cancelScheduledNotification(id);
            return;
        }
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission("android.permission.POST_NOTIFICATIONS")
                != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            pendingSchedules.add(request);
            askNotificationPermission();
            return;
        }
        scheduleNotificationAlarm(id, req.optString("title"), req.optString("body"), req.optLong("at"));
    }

    private void scheduleNotificationAlarm(int id, String title, String body, long at) {
        android.app.AlarmManager alarms =
                (android.app.AlarmManager) getSystemService(ALARM_SERVICE);
        if (alarms == null) {
            return;
        }
        Intent intent = new Intent(this, GoiAlarmReceiver.class);
        intent.setAction("goi.scheduled." + id);
        intent.putExtra("id", id);
        intent.putExtra("title", title);
        intent.putExtra("body", body);
        android.app.PendingIntent pending = android.app.PendingIntent.getBroadcast(
                this, id, intent,
                android.app.PendingIntent.FLAG_UPDATE_CURRENT | android.app.PendingIntent.FLAG_IMMUTABLE);
        long when = Math.max(at, System.currentTimeMillis());
        boolean exact = Build.VERSION.SDK_INT < 31 || alarms.canScheduleExactAlarms();
        if (exact && Build.VERSION.SDK_INT >= 23) {
            alarms.setExactAndAllowWhileIdle(android.app.AlarmManager.RTC_WAKEUP, when, pending);
        } else if (Build.VERSION.SDK_INT >= 23) {
            alarms.setAndAllowWhileIdle(android.app.AlarmManager.RTC_WAKEUP, when, pending);
        } else {
            alarms.set(android.app.AlarmManager.RTC_WAKEUP, when, pending);
        }
    }

    private void cancelScheduledNotification(int id) {
        Intent intent = new Intent(this, GoiAlarmReceiver.class);
        intent.setAction("goi.scheduled." + id);
        android.app.PendingIntent pending = android.app.PendingIntent.getBroadcast(
                this, id, intent,
                android.app.PendingIntent.FLAG_NO_CREATE | android.app.PendingIntent.FLAG_IMMUTABLE);
        if (pending != null) {
            android.app.AlarmManager alarms =
                    (android.app.AlarmManager) getSystemService(ALARM_SERVICE);
            if (alarms != null) {
                alarms.cancel(pending);
            }
            pending.cancel();
        }
        android.app.NotificationManager manager =
                (android.app.NotificationManager) getSystemService(NOTIFICATION_SERVICE);
        if (manager != null) {
            manager.cancel(id);
        }
    }

    private void showNotification(String note) {
        int cut = note.indexOf('\n');
        String title = cut < 0 ? note : note.substring(0, cut);
        String body = cut < 0 ? "" : note.substring(cut + 1);
        android.app.NotificationManager manager =
                (android.app.NotificationManager) getSystemService(NOTIFICATION_SERVICE);
        if (manager == null) {
            return;
        }
        android.app.NotificationChannel channel = new android.app.NotificationChannel(
                "goi", getApplicationInfo().loadLabel(getPackageManager()),
                android.app.NotificationManager.IMPORTANCE_DEFAULT);
        channel.setDescription("Notes from the app");
        manager.createNotificationChannel(channel);
        // Tapping the note opens the app, the way every other notification does.
        // The small icon is the app's mark as a white silhouette, which is all
        // Android draws there; a colour icon comes out as a solid square.
        Intent open = new Intent(this, MainActivity.class)
                .setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP);
        int id = nextNotificationId++;
        android.app.PendingIntent tap = android.app.PendingIntent.getActivity(
                this, id, open, android.app.PendingIntent.FLAG_IMMUTABLE);
        android.app.Notification notification = new android.app.Notification.Builder(this, "goi")
                .setSmallIcon(R.drawable.ic_stat_goi)
                .setContentTitle(title)
                .setContentText(body)
                .setContentIntent(tap)
                .setAutoCancel(true)
                .build();
        manager.notify(id, notification);
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        boolean granted = grantResults.length > 0
                && grantResults[0] == android.content.pm.PackageManager.PERMISSION_GRANTED;
        if (requestCode == GOI_PERMISSION_REQUEST) {
            boolean locGranted = false;
            for (int i = 0; i < permissions.length && i < grantResults.length; i++) {
                if (("android.permission.ACCESS_FINE_LOCATION".equals(permissions[i])
                        || "android.permission.ACCESS_COARSE_LOCATION".equals(permissions[i]))
                        && grantResults[i] == android.content.pm.PackageManager.PERMISSION_GRANTED) {
                    locGranted = true;
                }
            }
            if (permissions.length > 0 && ("android.permission.ACCESS_FINE_LOCATION".equals(permissions[0])
                    || "android.permission.ACCESS_COARSE_LOCATION".equals(permissions[0]))) {
                granted = locGranted;
            }
            goiPermissionResult(granted ? 1 : 0);
            return;
        }
        if (requestCode == GOI_NOTIFICATION_REQUEST) {
            notificationPromptOpen = false;
            String note = pendingNotification;
            pendingNotification = null;
            if (granted) {
                if (note != null) {
                    showNotification(note);
                }
                if (!pendingSchedules.isEmpty()) {
                    List<String> queued = new ArrayList<>(pendingSchedules);
                    pendingSchedules.clear();
                    for (String request : queued) {
                        handleScheduledNotification(request);
                    }
                }
            } else {
                pendingSchedules.clear();
            }
        }
    }

    // openFilePicker shows the system's document picker. request is "mime\n1" for
    // several files and "mime\n0" for one, which the poll took from Go.
    private void openFilePicker(String request) {
        int cut = request.indexOf('\n');
        String mime = cut < 0 ? "*/*" : request.substring(0, cut);
        boolean multiple = cut >= 0 && request.charAt(cut + 1) == '1';
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        intent.setType(mime == null || mime.isEmpty() ? "*/*" : mime);
        if (multiple) {
            intent.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        }
        startActivityForResult(intent, GOI_FILE_REQUEST);
    }

    // openSaveDialog shows the system's create-document dialog. request is
    // "name\nmime\npath", where path is a file Go wrote and the activity
    // copies into the document the user names.
    private void openSaveDialog(String request) {
        String[] parts = request.split("\n", 3);
        if (parts.length < 3) {
            goiSaveResult(0);
            return;
        }
        pendingSavePath = parts[2];
        Intent intent = new Intent(Intent.ACTION_CREATE_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        intent.setType(parts[1].isEmpty() ? "application/octet-stream" : parts[1]);
        intent.putExtra(Intent.EXTRA_TITLE, parts[0]);
        try {
            startActivityForResult(intent, GOI_SAVE_REQUEST);
        } catch (android.content.ActivityNotFoundException e) {
            pendingSavePath = null;
            goiSaveResult(0);
        }
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        if (requestCode == GOI_SAVE_REQUEST) {
            boolean saved = false;
            String from = pendingSavePath;
            pendingSavePath = null;
            if (resultCode == RESULT_OK && data != null && data.getData() != null && from != null) {
                try (java.io.InputStream in = new java.io.FileInputStream(from);
                     java.io.OutputStream out = getContentResolver().openOutputStream(data.getData())) {
                    if (out != null) {
                        byte[] buffer = new byte[8192];
                        int n;
                        while ((n = in.read(buffer)) > 0) {
                            out.write(buffer, 0, n);
                        }
                        saved = true;
                    }
                } catch (java.io.IOException ignored) {
                }
            }
            goiSaveResult(saved ? 1 : 0);
            return;
        }
        if (requestCode == GOI_WEBVIEW_FILE_REQUEST) {
            Uri[] results = null;
            if (resultCode == RESULT_OK && data != null) {
                android.content.ClipData clip = data.getClipData();
                if (clip != null) {
                    results = new Uri[clip.getItemCount()];
                    for (int i = 0; i < clip.getItemCount(); i++) {
                        results[i] = clip.getItemAt(i).getUri();
                    }
                } else if (data.getData() != null) {
                    results = new Uri[]{data.getData()};
                }
            }
            if (goiFileChooser != null) {
                goiFileChooser.onReceiveValue(results);
                goiFileChooser = null;
            }
            return;
        }
        if (requestCode != GOI_FILE_REQUEST) {
            super.onActivityResult(requestCode, resultCode, data);
            return;
        }
        if (resultCode != RESULT_OK || data == null) {
            goiFileResult("");
            return;
        }
        StringBuilder paths = new StringBuilder();
        android.content.ClipData clip = data.getClipData();
        if (clip != null) {
            for (int i = 0; i < clip.getItemCount(); i++) {
                appendPicked(paths, clip.getItemAt(i).getUri());
            }
        } else if (data.getData() != null) {
            appendPicked(paths, data.getData());
        }
        goiFileResult(paths.toString());
    }

    private void appendPicked(StringBuilder paths, android.net.Uri uri) {
        String path = copyPicked(uri);
        if (path == null) {
            return;
        }
        if (paths.length() > 0) {
            paths.append('\n');
        }
        paths.append(path);
    }

    // copyPicked copies a content URI into the app's cache. A design reads a
    // path, and a document URI is not one; the copy is what it gets.
    private String copyPicked(android.net.Uri uri) {
        String name = null;
        android.database.Cursor cursor = getContentResolver().query(uri, null, null, null, null);
        if (cursor != null) {
            int nameIndex = cursor.getColumnIndex(android.provider.OpenableColumns.DISPLAY_NAME);
            if (cursor.moveToFirst() && nameIndex >= 0) {
                name = cursor.getString(nameIndex);
            }
            cursor.close();
        }
        if (name == null || name.isEmpty()) {
            name = "picked";
        }
        name = name.replace('\n', ' ').replace('/', '_');
        java.io.File dir = new java.io.File(getCacheDir(), "goi-picked");
        if (!dir.exists() && !dir.mkdirs()) {
            return null;
        }
        java.io.File dst = new java.io.File(dir, System.currentTimeMillis() + "-" + name);
        try (java.io.InputStream in = getContentResolver().openInputStream(uri);
             java.io.OutputStream out = new java.io.FileOutputStream(dst)) {
            if (in == null) {
                return null;
            }
            byte[] buffer = new byte[8192];
            int n;
            while ((n = in.read(buffer)) > 0) {
                out.write(buffer, 0, n);
            }
        } catch (java.io.IOException e) {
            return null;
        }
        return dst.getAbsolutePath();
    }

    // createWebview puts one native page above the surface. File access lets a
    // goi:// design load its own CSS, scripts and images from the app's cache,
    // where Go extracted it.
    private void createWebview(int id) {
        FrameLayout content = findViewById(android.R.id.content);
        if (content == null) {
            return;
        }
        WebView view = new WebView(this);
        WebSettings settings = view.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(true);
        settings.setAllowFileAccessFromFileURLs(true);
        settings.setAllowUniversalAccessFromFileURLs(true);
        view.setBackgroundColor(0x00000000);
        view.addJavascriptInterface(new GoiWebviewBridge(id), "goiHost");
        // A page that opens a second window (target=_blank, window.open) loads
        // it in this view instead: goi has one rectangle for the page, and a
        // dropped window would look like a dead link.
        settings.setSupportMultipleWindows(false);
        view.setWebViewClient(new WebViewClient() {
            @Override
            public void onPageStarted(WebView v, String url, Bitmap favicon) {
                v.evaluateJavascript(GOI_WEBVIEW_BRIDGE, null);
            }

            @Override
            public void onPageFinished(WebView v, String url) {
                v.evaluateJavascript(GOI_WEBVIEW_BRIDGE, null);
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView v, android.webkit.WebResourceRequest request) {
                // http, https and file are the page's own browsing; anything
                // else (mailto:, tel:, a custom scheme) belongs to the app the
                // user has for it.
                Uri url = request.getUrl();
                String scheme = url.getScheme();
                if (scheme == null || scheme.equals("http") || scheme.equals("https")
                        || scheme.equals("file") || scheme.equals("data")
                        || scheme.equals("about") || scheme.equals("javascript")
                        || scheme.equals("goi")) {
                    return false;
                }
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, url));
                } catch (android.content.ActivityNotFoundException ignored) {
                    // No app for the scheme: the link does nothing, as before.
                }
                return true;
            }
        });
        // A page's own dialogs and pickers are part of the web: without a
        // chrome client, alert() does nothing, a file input cannot open the
        // picker, and a camera request is silently refused.
        view.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onJsAlert(WebView v, String url, String message, final android.webkit.JsResult result) {
                new AlertDialog.Builder(MainActivity.this)
                        .setMessage(message)
                        .setPositiveButton(android.R.string.ok, (d, w) -> result.confirm())
                        .setOnCancelListener(d -> result.cancel())
                        .show();
                return true;
            }

            @Override
            public boolean onJsConfirm(WebView v, String url, String message, final android.webkit.JsResult result) {
                new AlertDialog.Builder(MainActivity.this)
                        .setMessage(message)
                        .setPositiveButton(android.R.string.ok, (d, w) -> result.confirm())
                        .setNegativeButton(android.R.string.cancel, (d, w) -> result.cancel())
                        .setOnCancelListener(d -> result.cancel())
                        .show();
                return true;
            }

            @Override
            public boolean onJsPrompt(WebView v, String url, String message, String defaultValue,
                                      final android.webkit.JsPromptResult result) {
                final EditText input = new EditText(MainActivity.this);
                input.setText(defaultValue == null ? "" : defaultValue);
                new AlertDialog.Builder(MainActivity.this)
                        .setMessage(message)
                        .setView(input)
                        .setPositiveButton(android.R.string.ok,
                                (d, w) -> result.confirm(input.getText().toString()))
                        .setNegativeButton(android.R.string.cancel, (d, w) -> result.cancel())
                        .setOnCancelListener(d -> result.cancel())
                        .show();
                return true;
            }

            @Override
            public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> callback,
                                             FileChooserParams params) {
                if (goiFileChooser != null) {
                    goiFileChooser.onReceiveValue(null);
                }
                goiFileChooser = callback;
                Intent intent = new Intent(Intent.ACTION_GET_CONTENT);
                intent.addCategory(Intent.CATEGORY_OPENABLE);
                String[] types = params.getAcceptTypes();
                String mime = "*/*";
                if (types != null) {
                    for (String type : types) {
                        if (type != null && !type.isEmpty()) {
                            mime = type;
                            break;
                        }
                    }
                }
                intent.setType(mime);
                if (params.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE) {
                    intent.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
                }
                try {
                    startActivityForResult(Intent.createChooser(intent, null), GOI_WEBVIEW_FILE_REQUEST);
                } catch (android.content.ActivityNotFoundException e) {
                    goiFileChooser = null;
                    return false;
                }
                return true;
            }

            @Override
            public void onPermissionRequest(final PermissionRequest request) {
                // The page may only have what the app itself was granted; a
                // site's camera request is the app's permission dialog first.
                java.util.ArrayList<String> granted = new java.util.ArrayList<>();
                for (String resource : request.getResources()) {
                    if (PermissionRequest.RESOURCE_VIDEO_CAPTURE.equals(resource)
                            && checkSelfPermission("android.permission.CAMERA")
                            == android.content.pm.PackageManager.PERMISSION_GRANTED) {
                        granted.add(resource);
                    } else if (PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(resource)
                            && checkSelfPermission("android.permission.RECORD_AUDIO")
                            == android.content.pm.PackageManager.PERMISSION_GRANTED) {
                        granted.add(resource);
                    }
                }
                if (granted.isEmpty()) {
                    request.deny();
                } else {
                    request.grant(granted.toArray(new String[0]));
                }
            }
        });
        FrameLayout.LayoutParams params = new FrameLayout.LayoutParams(0, 0);
        content.addView(view, params);
        goiWebviews.put(id, view);
    }

    // applyWebviewCommand applies one kind\nid\nbase64 command from Go.
    private void applyWebviewCommand(String command) {
        int first = command.indexOf('\n');
        int second = command.indexOf('\n', first + 1);
        if (first < 0 || second < 0) {
            return;
        }
        String kind = command.substring(0, first);
        int id;
        try {
            id = Integer.parseInt(command.substring(first + 1, second));
        } catch (NumberFormatException e) {
            return;
        }
        String payload = new String(Base64.decode(command.substring(second + 1), Base64.DEFAULT),
                java.nio.charset.StandardCharsets.UTF_8);
        if (kind.equals("create")) {
            createWebview(id);
            return;
        }
        WebView view = goiWebviews.get(id);
        if (view == null) {
            return;
        }
        switch (kind) {
            case "rect": {
                String[] parts = payload.split("\n", -1);
                if (parts.length < 4) {
                    return;
                }
                float density = getResources().getDisplayMetrics().density;
                FrameLayout.LayoutParams params = (FrameLayout.LayoutParams) view.getLayoutParams();
                params.leftMargin = Math.round(Float.parseFloat(parts[0]) * density);
                params.topMargin = Math.round(Float.parseFloat(parts[1]) * density);
                params.width = Math.round(Float.parseFloat(parts[2]) * density);
                params.height = Math.round(Float.parseFloat(parts[3]) * density);
                view.setLayoutParams(params);
                break;
            }
            case "visible":
                view.setVisibility(payload.equals("1") ? View.VISIBLE : View.GONE);
                break;
            case "load":
                view.loadUrl(payload);
                break;
            case "html": {
                int cut = payload.indexOf('\n');
                String base = cut < 0 ? "" : payload.substring(0, cut);
                String html = cut < 0 ? payload : payload.substring(cut + 1);
                view.loadDataWithBaseURL(base.isEmpty() ? "about:blank" : base, html,
                        "text/html", "utf-8", null);
                break;
            }
            case "reload":
                view.reload();
                break;
            case "back":
                if (view.canGoBack()) {
                    view.goBack();
                }
                break;
            case "forward":
                if (view.canGoForward()) {
                    view.goForward();
                }
                break;
            case "eval":
                view.evaluateJavascript(payload, null);
                break;
            case "zoom":
                try {
                    view.setInitialScale(Math.round(Float.parseFloat(payload) * 100));
                } catch (NumberFormatException ignored) {
                }
                break;
            case "useragent":
                view.getSettings().setUserAgentString(payload);
                break;
            case "focus":
                view.requestFocus();
                break;
            case "destroy": {
                FrameLayout content = findViewById(android.R.id.content);
                if (content != null) {
                    content.removeView(view);
                }
                goiWebviews.remove(id);
                view.destroy();
                break;
            }
        }
    }

    // applyInputType gives the shown keyboard the shape the focused field asks
    // for. SDL sets the type when it shows the keyboard and not again, so
    // without this, moving from an e-mail field to a password one would keep the
    // e-mail keyboard. Its hidden text view keeps the type in a package-private
    // field, which reflection is the only way to reach; restartInput makes the
    // keyboard read the EditorInfo again, which is what switches its layout.
    private void applyInputType(int type) {
        if (type == 0 || mTextEdit == null || !mTextEdit.isShown()) {
            return;
        }
        try {
            java.lang.reflect.Field field = null;
            Class<?> cls = mTextEdit.getClass();
            while (cls != null && field == null) {
                try {
                    field = cls.getDeclaredField("input_type");
                } catch (NoSuchFieldException e) {
                    cls = cls.getSuperclass();
                }
            }
            if (field == null) {
                return;
            }
            field.setAccessible(true);
            if (field.getInt(mTextEdit) == type) {
                return;
            }
            field.setInt(mTextEdit, type);
            android.view.inputmethod.InputMethodManager imm =
                    (android.view.inputmethod.InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
            if (imm != null) {
                imm.restartInput(mTextEdit);
            }
        } catch (ReflectiveOperationException ignored) {
            // A future SDL that renamed the field leaves the keyboard as it was.
        }
    }

    // applyBarIcons asks the system for light or dark bar icons, following what
    // the design draws behind them.
    private void applyBarIcons(int bits) {
        if (bits < 0) {
            return;
        }
        boolean lightStatus = (bits & 1) != 0;
        boolean lightNav = (bits & 2) != 0;
        if (Build.VERSION.SDK_INT >= 30) {
            android.view.WindowInsetsController c = getWindow().getInsetsController();
            if (c == null) {
                return;
            }
            int mask = android.view.WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
                    | android.view.WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
            int appearance = 0;
            // The system's "light bars" flag means dark icons on a light backdrop.
            if (!lightStatus) {
                appearance |= android.view.WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS;
            }
            if (!lightNav) {
                appearance |= android.view.WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
            }
            c.setSystemBarsAppearance(appearance, mask);
            return;
        }
        int flags = 0;
        if (!lightStatus) {
            flags |= View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR;
        }
        if (!lightNav) {
            flags |= View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
        }
        getWindow().getDecorView().setSystemUiVisibility(flags);
    }

    // hideKeyboard makes the keyboard stay down after the app let go of its
    // field. SDL asks for it again on its own while the window resizes around
    // it, so the hide is repeated once the resize has settled.
    private void hideKeyboard() {
        android.view.inputmethod.InputMethodManager imm =
                (android.view.inputmethod.InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
        if (imm == null) {
            return;
        }
        final View view = getWindow().getDecorView();
        imm.hideSoftInputFromWindow(view.getWindowToken(), 0);
        view.postDelayed(() -> imm.hideSoftInputFromWindow(view.getWindowToken(), 0), 150);
    }

    // showSplash covers the surface with the launcher icon on the theme colour,
    // the way Android draws its own splash, and takes it down once the library
    // removes the marker it leaves behind: a frame has been presented by then.
    // The system splash is gone the moment this activity draws, so without the
    // overlay the window would show the bare surface in between. The deadline
    // keeps a broken app from staying on the splash forever.
    private void showSplash(ViewGroup content) {
        final File ready = new File(getFilesDir(), "goi-splash");
        try {
            if (!ready.exists()) {
                //noinspection ResultOfMethodCallIgnored
                ready.createNewFile();
            }
        } catch (IOException ignored) {
        }

        FrameLayout splash = new FrameLayout(this);
        splash.setBackgroundColor(getResources().getColor(R.color.goi_background, getTheme()));
        ImageView icon = new ImageView(this);
        icon.setImageResource(R.mipmap.ic_launcher);
        int size = Math.round(96 * getResources().getDisplayMetrics().density);
        splash.addView(icon, new FrameLayout.LayoutParams(size, size, Gravity.CENTER));
        content.addView(splash, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));

        final Handler handler = new Handler(Looper.getMainLooper());
        final long deadline = System.currentTimeMillis() + 10000;
        handler.postDelayed(new Runnable() {
            @Override
            public void run() {
                if (ready.exists() && System.currentTimeMillis() < deadline) {
                    handler.postDelayed(this, 16);
                    return;
                }
                content.removeView(splash);
            }
        }, 16);
    }

    // GoiA11yView exposes the semantic tree Go builds as virtual accessibility
    // nodes. It sits over the SDL surface and never takes a touch: its only job
    // is to answer a screen reader.
    private static class GoiA11yView extends View {
        private final Map<Integer, JSONObject> byId = new HashMap<>();
        private final Map<Integer, List<Integer>> children = new HashMap<>();
        private final List<Integer> top = new ArrayList<>();
        private final int[] origin = new int[2];

        GoiA11yView(android.content.Context context) {
            super(context);
            setBackgroundColor(android.graphics.Color.TRANSPARENT);
            setClickable(false);
            setFocusable(false);
            setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_YES);
        }

        void setTree(String json) {
            try {
                JSONArray arr = new JSONArray(json);
                byId.clear();
                children.clear();
                top.clear();
                for (int i = 0; i < arr.length(); i++) {
                    JSONObject o = arr.optJSONObject(i);
                    if (o == null) {
                        continue;
                    }
                    int id = o.optInt("id");
                    byId.put(id, o);
                    int parent = o.optInt("parent");
                    if (parent == 0) {
                        top.add(id);
                    } else {
                        List<Integer> list = children.get(parent);
                        if (list == null) {
                            list = new ArrayList<>();
                            children.put(parent, list);
                        }
                        list.add(id);
                    }
                }
            } catch (Exception ignored) {
                return;
            }
            sendAccessibilityEvent(AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
        }

        private Rect screenBounds(JSONObject o) {
            getLocationOnScreen(origin);
            int x = origin[0] + (int) o.optDouble("x");
            int y = origin[1] + (int) o.optDouble("y");
            return new Rect(x, y, x + (int) o.optDouble("w"), y + (int) o.optDouble("h"));
        }

        private static String roleClass(String role) {
            switch (role) {
                case "button": return "android.widget.Button";
                case "checkbox": return "android.widget.CheckBox";
                case "radio": return "android.widget.RadioButton";
                case "switch": return "android.widget.Switch";
                case "textbox": return "android.widget.EditText";
                case "combobox": return "android.widget.Spinner";
                case "tab":
                case "tablist": return "android.widget.TabWidget";
                case "list":
                case "listitem": return "android.widget.ListView";
                case "text":
                case "heading": return "android.widget.TextView";
                case "image": return "android.widget.ImageView";
                case "dialog": return "android.app.Dialog";
                case "progressbar": return "android.widget.ProgressBar";
                default: return "android.view.View";
            }
        }

        @Override
        public AccessibilityNodeProvider getAccessibilityNodeProvider() {
            return provider;
        }

        private final AccessibilityNodeProvider provider = new AccessibilityNodeProvider() {
            @Override
            public AccessibilityNodeInfo createAccessibilityNodeInfo(int virtualViewId) {
                if (virtualViewId == AccessibilityNodeProvider.HOST_VIEW_ID) {
                    AccessibilityNodeInfo info = AccessibilityNodeInfo.obtain(GoiA11yView.this);
                    info.setPackageName(getContext().getPackageName());
                    info.setClassName(GoiA11yView.class.getName());
                    info.setSource(GoiA11yView.this);
                    getLocationOnScreen(origin);
                    info.setBoundsInScreen(new Rect(origin[0], origin[1],
                            origin[0] + getWidth(), origin[1] + getHeight()));
                    for (int id : top) {
                        info.addChild(GoiA11yView.this, id);
                    }
                    info.setVisibleToUser(true);
                    return info;
                }
                JSONObject o = byId.get(virtualViewId);
                if (o == null) {
                    return null;
                }
                AccessibilityNodeInfo info = AccessibilityNodeInfo.obtain(
                        GoiA11yView.this, virtualViewId);
                info.setPackageName(getContext().getPackageName());
                info.setSource(GoiA11yView.this, virtualViewId);
                int parent = o.optInt("parent");
                if (parent == 0) {
                    info.setParent(GoiA11yView.this);
                } else {
                    info.setParent(GoiA11yView.this, parent);
                }
                info.setBoundsInScreen(screenBounds(o));
                info.setVisibleToUser(true);
                info.setEnabled(!o.optBoolean("disabled"));
                info.setFocusable(true);
                info.setClickable(o.optBoolean("clickable"));
                info.setSelected(o.optBoolean("selected"));
                String role = o.optString("role");
                boolean check = role.equals("checkbox") || role.equals("radio")
                        || role.equals("switch");
                if (check) {
                    info.setCheckable(true);
                    info.setChecked(o.optBoolean("checked"));
                }
                boolean editable = o.optBoolean("editable");
                info.setEditable(editable);
                info.setClassName(roleClass(role));
                String label = o.optString("label");
                String value = o.optString("value");
                if (!label.isEmpty()) {
                    info.setContentDescription(label);
                }
                if (!value.isEmpty()) {
                    info.setText(value);
                }
                if (role.equals("heading") && Build.VERSION.SDK_INT >= 28) {
                    info.setHeading(true);
                }
                if (o.optBoolean("clickable")) {
                    info.addAction(AccessibilityNodeInfo.ACTION_CLICK);
                }
                info.addAction(AccessibilityNodeInfo.ACTION_FOCUS);
                info.addAction(AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS);
                if (editable) {
                    info.addAction(AccessibilityNodeInfo.ACTION_SET_TEXT);
                }
                List<Integer> kids = children.get(virtualViewId);
                if (kids != null) {
                    for (int id : kids) {
                        info.addChild(GoiA11yView.this, id);
                    }
                }
                return info;
            }

            @Override
            public boolean performAction(int virtualViewId, int action, Bundle arguments) {
                if (virtualViewId == AccessibilityNodeProvider.HOST_VIEW_ID) {
                    return false;
                }
                if (action == AccessibilityNodeInfo.ACTION_CLICK) {
                    goiA11yAction(virtualViewId, "click", "");
                    return true;
                }
                if (action == AccessibilityNodeInfo.ACTION_FOCUS
                        || action == AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS) {
                    goiA11yAction(virtualViewId, "focus", "");
                    return true;
                }
                if (action == AccessibilityNodeInfo.ACTION_SET_TEXT) {
                    CharSequence value = arguments == null ? null
                            : arguments.getCharSequence(
                                    AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE);
                    goiA11yAction(virtualViewId, "setText", value == null ? "" : value.toString());
                    return true;
                }
                return false;
            }
        };
    }
}
`
	if push {
		src = strings.Replace(src, "/* GOI_PUSH_TOKEN_SYNC */", "GoiFirebaseMessagingService.requestToken(MainActivity.this);", 1)
	}
	if widget {
		src = strings.Replace(src, "/* GOI_WIDGET_SYNC */", `String widgetReq;
                while ((widgetReq = goiWidgetRequest()) != null) {
                    GoiWidgetProvider.applyUpdate(MainActivity.this, widgetReq);
                }`, 1)
	}
	return src
}
