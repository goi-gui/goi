//go:build !js && !wasip1

package main

import (
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func iosTestConfig() config {
	return config{
		Name:       "Counter",
		ID:         "com.example.counter",
		Assets:     "assets",
		Entrypoint: "cmd",
		Version:    "2.1.0",
		IOS: iosConfig{
			DeploymentTarget: "16.0",
			Team:             "TEAM123",
			Orientation:      "portrait",
			Scheme:           "counter",
			Permissions: []iosPermission{
				{Name: "camera", Text: "Take photos"},
				{Name: "microphone"},
				{Name: "NSFaceIDUsageDescription", Text: "Unlock"},
			},
			BackgroundModes:   []string{"audio", "remote-notification"},
			Push:              true,
			AssociatedDomains: []string{"example.com"},
			KeychainGroups:    []string{"group.com.example.shared"},
			Entitlements:      map[string]any{"com.apple.security.application-groups": []string{"group.com.example"}},
			BundleVersion:     7,
		},
	}
}

func TestEffectiveIOSDefaults(t *testing.T) {
	got := effectiveIOS(config{ID: "com.example.auth"})
	if got.DeploymentTarget != "15.0" {
		t.Errorf("deployment target = %q, want 15.0", got.DeploymentTarget)
	}
	if got.Scheme != "auth" {
		t.Errorf("scheme = %q, want auth from the id", got.Scheme)
	}
	if got.BundleVersion != 1 {
		t.Errorf("bundle version = %d, want 1", got.BundleVersion)
	}
}

func TestIOSBundleID(t *testing.T) {
	cases := map[string]string{
		"com.example.counter": "com.example.counter",
		"com.my app":          "com.my-app",
		".weird..":            "weird",
		"":                    "com.example.app",
	}
	for in, want := range cases {
		cfg := config{ID: in, Name: "App"}
		if got := iosBundleID(cfg); got != want {
			t.Errorf("iosBundleID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIOSInfoPlist(t *testing.T) {
	cfg := iosTestConfig()
	project := iosProject{BundleID: cfg.ID, AppName: cfg.Name, Config: effectiveIOS(cfg)}
	plist, err := iosInfoPlist(cfg, project)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<key>CFBundleIdentifier</key>", "$(PRODUCT_BUNDLE_IDENTIFIER)",
		"<key>CFBundleDisplayName</key>", "<string>Counter</string>",
		"<key>CFBundleURLTypes</key>", "<string>counter</string>",
		"<key>NSCameraUsageDescription</key>", "<string>Take photos</string>",
		"<key>NSMicrophoneUsageDescription</key>", "<string>This app uses the microphone",
		"<key>NSFaceIDUsageDescription</key>", "<string>Unlock</string>",
		"<key>UIBackgroundModes</key>", "<string>remote-notification</string>",
		"<key>UISupportedInterfaceOrientations</key>", "UIInterfaceOrientationPortrait",
		"<key>UILaunchStoryboardName</key>", "<string>LaunchScreen</string>",
		"<key>UIApplicationSupportsIndirectInputEvents</key>",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("Info.plist missing %q", want)
		}
	}
	if strings.Contains(plist, "UIInterfaceOrientationLandscapeLeft</string>") {
		t.Error("portrait orientation leaked landscape")
	}
}

func TestIOSInfoPlistRejectsBadConfig(t *testing.T) {
	base := config{Name: "App", ID: "com.example.app"}
	bad := base
	bad.IOS.Orientation = "sideways"
	if _, err := iosInfoPlist(bad, iosProject{BundleID: bad.ID, AppName: bad.Name, Config: effectiveIOS(bad)}); err == nil {
		t.Error("bad orientation accepted")
	}
	bad = base
	bad.IOS.Permissions = []iosPermission{{Name: "telepathy"}}
	if _, err := iosInfoPlist(bad, iosProject{BundleID: bad.ID, AppName: bad.Name, Config: effectiveIOS(bad)}); err == nil {
		t.Error("unknown permission accepted")
	}
	bad = base
	bad.IOS.BackgroundModes = []string{"magic"}
	if _, err := iosInfoPlist(bad, iosProject{BundleID: bad.ID, AppName: bad.Name, Config: effectiveIOS(bad)}); err == nil {
		t.Error("unknown background mode accepted")
	}
}

func TestIOSEntitlements(t *testing.T) {
	cfg := iosTestConfig()
	project := iosProject{BundleID: cfg.ID, AppName: cfg.Name, Config: effectiveIOS(cfg)}
	ent, err := iosEntitlements(cfg, project)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<key>aps-environment</key>", "<string>development</string>",
		"<key>com.apple.developer.associated-domains</key>",
		"<string>applinks:example.com</string>",
		"<string>webcredentials:example.com</string>",
		"<key>keychain-access-groups</key>", "$(AppIdentifierPrefix)group.com.example.shared",
		"<key>com.apple.security.application-groups</key>",
	} {
		if !strings.Contains(ent, want) {
			t.Errorf("entitlements missing %q", want)
		}
	}
	empty, err := iosEntitlements(config{ID: "com.example.app"}, iosProject{BundleID: "com.example.app", Config: effectiveIOS(config{ID: "com.example.app"})})
	if err != nil || !strings.Contains(empty, "<dict/>") {
		t.Errorf("empty entitlements = %v %q", err, empty)
	}
}

func TestIOSYAMLConfig(t *testing.T) {
	dir := t.TempDir()
	yaml := `name: Phone
id: com.example.phone
assets: assets
entrypoint: cmd
version: "3.0.0"
ios:
  deploymentTarget: "16.0"
  team: DEVTEAM
  orientation: landscape
  scheme: phone
  push: true
  backgroundModes: [audio, fetch]
  permissions:
    - camera
    - name: photos
      text: Pick an image
    - NSCalendarUsageDescription
  entitlements:
    com.apple.developer.healthkit: true
`
	if err := os.WriteFile(filepath.Join(dir, "goi.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IOS.DeploymentTarget != "16.0" || cfg.IOS.Team != "DEVTEAM" || cfg.IOS.Orientation != "landscape" || !cfg.IOS.Push {
		t.Fatalf("ios config = %+v", cfg.IOS)
	}
	if len(cfg.IOS.Permissions) != 3 || cfg.IOS.Permissions[0].Name != "camera" || cfg.IOS.Permissions[1].Text != "Pick an image" {
		t.Fatalf("permissions = %+v", cfg.IOS.Permissions)
	}
	if cfg.IOS.Permissions[2].Name != "NSCalendarUsageDescription" {
		t.Errorf("full usage key = %+v", cfg.IOS.Permissions[2])
	}
	if v, ok := cfg.IOS.Entitlements["com.apple.developer.healthkit"].(bool); !ok || !v {
		t.Errorf("custom entitlement = %#v", cfg.IOS.Entitlements)
	}
}

func TestEnsureIOSProjectWritesFiles(t *testing.T) {
	dir := t.TempDir()
	cfg := iosTestConfig()
	project, err := ensureIOSProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"Goi.xcodeproj/project.pbxproj",
		"Sources/main.m",
		"Info.plist",
		"Goi.entitlements",
		"Resources/LaunchScreen.storyboard",
		"Resources/PrivacyInfo.xcprivacy",
		"Resources/Assets.xcassets/AppIcon.appiconset/AppIcon-1024.png",
		"Resources/Assets.xcassets/AppIcon.appiconset/Contents.json",
	} {
		if _, err := os.Stat(filepath.Join(project.Dir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("missing %s: %v", rel, err)
		}
	}
	pbx, err := os.ReadFile(filepath.Join(project.Dir, "Goi.xcodeproj", "project.pbxproj"))
	if err != nil {
		t.Fatal(err)
	}
	p := string(pbx)
	for _, want := range []string{
		"isa = PBXProject;", "name = App;", "productType = \"com.apple.product-type.application\";",
		"main.m in Sources", "SDL3.framework in Embed Frameworks",
		"-framework CoreBluetooth", "-framework SDL3", "-lgoi",
		"PRODUCT_BUNDLE_IDENTIFIER = com.example.counter;",
		"IPHONEOS_DEPLOYMENT_TARGET = 16.0;",
		"MARKETING_VERSION = 2.1.0;", "CURRENT_PROJECT_VERSION = 7;",
		"DEVELOPMENT_TEAM = TEAM123;",
		"INFOPLIST_FILE = Info.plist;",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("pbxproj missing %q", want)
		}
	}
	// A second call leaves a user-edited project alone.
	mainFile := filepath.Join(project.Dir, "Sources", "main.m")
	if err := os.WriteFile(mainFile, []byte("// edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureIOSProject(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(mainFile); string(b) != "// edited" {
		t.Error("existing ios/ project was overwritten")
	}
}

func TestIOSPBXProjectDeterministic(t *testing.T) {
	cfg := iosTestConfig()
	project := iosProject{Dir: "/tmp/x/ios", Target: "App", BundleID: cfg.ID, AppName: cfg.Name, Config: effectiveIOS(cfg)}
	a := iosPBXProject(cfg, project)
	b := iosPBXProject(cfg, project)
	if a != b {
		t.Error("pbxproj generation is not deterministic")
	}
}

func TestWriteIOSIcon(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "icon.png")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 40, B: 80, A: 255})
		}
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out := filepath.Join(dir, "AppIcon-1024.png")
	if err := writeIOSIcon(dir, config{Icon: src}, out); err != nil {
		t.Fatal(err)
	}
	got, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	decoded, err := png.Decode(got)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 1024 || decoded.Bounds().Dy() != 1024 {
		t.Fatalf("icon size = %v, want 1024x1024", decoded.Bounds())
	}
}

func TestIOSEntrySource(t *testing.T) {
	dev := iosEntrySource(true)
	if !strings.Contains(dev, "//go:build ios") || !strings.Contains(dev, "//export goiStart") ||
		!strings.Contains(dev, "GOI_DEV_ASSETS") || !strings.Contains(dev, "main()") {
		t.Errorf("dev entry missing pieces:\n%s", dev)
	}
	release := iosEntrySource(false)
	if strings.Contains(release, "GOI_DEV_ASSETS") {
		t.Error("release entry must not register dev assets")
	}
}

func TestIOSCCScript(t *testing.T) {
	path, err := iosCCScript(iosPlatformSimulator, "15.0")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "iphonesimulator") || !strings.Contains(string(b), "-mios-simulator-version-min=15.0") {
		t.Errorf("simulator cc script = %s", b)
	}
	path, err = iosCCScript(iosPlatformDevice, "16.0")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if !strings.Contains(string(b), "iphoneos") || !strings.Contains(string(b), "-miphoneos-version-min=16.0") {
		t.Errorf("device cc script = %s", b)
	}
}

func TestIOSExportOptions(t *testing.T) {
	plist := iosExportOptions("com.example.app", "TEAM")
	if !strings.Contains(plist, "<string>development</string>") || !strings.Contains(plist, "<key>method</key>") {
		t.Errorf("export options = %s", plist)
	}
}

func TestBuildRejectsIOS(t *testing.T) {
	if _, err := buildProject(t.TempDir(), "ios", "arm64", nil, io.Discard, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "goi pack --os ios") {
		t.Fatalf("build for ios = %v, want a pointer to goi pack", err)
	}
}

func TestIOSPermissionKeys(t *testing.T) {
	cases := map[string]struct {
		key  string
		text bool
	}{
		"camera":                              {"NSCameraUsageDescription", true},
		"microphone":                          {"NSMicrophoneUsageDescription", true},
		"photos":                              {"NSPhotoLibraryUsageDescription", true},
		"photosAdd":                           {"NSPhotoLibraryAddUsageDescription", true},
		"location":                            {"NSLocationWhenInUseUsageDescription", true},
		"locationAlways":                      {"NSLocationAlwaysAndWhenInUseUsageDescription", true},
		"contacts":                            {"NSContactsUsageDescription", true},
		"calendar":                            {"NSCalendarUsageDescription", true},
		"reminders":                           {"NSRemindersUsageDescription", true},
		"motion":                              {"NSMotionUsageDescription", true},
		"bluetooth":                           {"NSBluetoothAlwaysUsageDescription", true},
		"faceid":                              {"NSFaceIDUsageDescription", true},
		"notifications":                       {"", false},
		"NSLocationWhenInUseUsageDescription": {"NSLocationWhenInUseUsageDescription", false},
	}
	for in, want := range cases {
		key, text, err := iosPermissionKey(in)
		if err != nil {
			t.Errorf("iosPermissionKey(%q) error: %v", in, err)
			continue
		}
		if key != want.key || (text != "") != want.text {
			t.Errorf("iosPermissionKey(%q) = %q, %q", in, key, text)
		}
	}
	if _, _, err := iosPermissionKey("telepathy"); err == nil {
		t.Error("unknown permission accepted")
	}
}

func TestIOSInfoPlistRejectsMissingText(t *testing.T) {
	cfg := config{Name: "App", ID: "com.example.app", IOS: iosConfig{
		Permissions: []iosPermission{{Name: "NSFaceIDUsageDescription"}},
	}}
	if _, err := iosInfoPlist(cfg, iosProject{BundleID: cfg.ID, AppName: cfg.Name, Config: effectiveIOS(cfg)}); err == nil {
		t.Error("full usage key without text accepted")
	}
}

func TestRefreshIOSGeneratedRespectsMarker(t *testing.T) {
	dir := t.TempDir()
	cfg := iosTestConfig()
	project, err := ensureIOSProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.IOS.Orientation = "landscape"
	cfg.IOS.Permissions = append(cfg.IOS.Permissions, iosPermission{Name: "location"})
	updated, err := ensureIOSProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	plistBytes, err := os.ReadFile(filepath.Join(updated.Dir, "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plistBytes), "UIInterfaceOrientationLandscapeLeft") ||
		!strings.Contains(string(plistBytes), "NSLocationWhenInUseUsageDescription") {
		t.Error("Info.plist was not refreshed from goi.yaml")
	}
	// Removing the marker opts out of regeneration.
	edited := strings.Replace(string(plistBytes), iosGeneratedMarker, "", 1) + "<!-- user edit -->"
	if err := os.WriteFile(filepath.Join(updated.Dir, "Info.plist"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.IOS.Orientation = "portrait"
	if _, err := ensureIOSProject(dir, cfg); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(project.Dir, "Info.plist"))
	if !strings.Contains(string(after), "<!-- user edit -->") {
		t.Error("hand-edited Info.plist was overwritten")
	}
}

func TestIOSCompileSmoke(t *testing.T) {
	if testing.Short() {
		t.Skip("ios compile smoke builds cgo packages")
	}
	if _, err := detectIOSTools(); err != nil {
		t.Skip("Xcode not installed:", err)
	}
	cc, err := iosCCScript(iosPlatformSimulator, iosMinVersion)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-tags", "all", "./ui", "./internal/platform")
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"CGO_ENABLED=1", "GOOS=ios", "GOARCH=arm64", "CC="+cc,
		"CGO_CFLAGS=-mios-simulator-version-min="+iosMinVersion)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("GOOS=ios build failed: %v\n%s", err, out)
	}
}
