//go:build !js && !wasip1

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// iosPlatform is which SDK target a build uses: the simulator or a device.
type iosPlatform string

const (
	iosPlatformSimulator iosPlatform = "simulator"
	iosPlatformDevice    iosPlatform = "device"
)

func (p iosPlatform) sdk() string {
	if p == iosPlatformDevice {
		return "iphoneos"
	}
	return "iphonesimulator"
}

func (p iosPlatform) supportedPlatforms() string {
	if p == iosPlatformDevice {
		return "iphoneos"
	}
	return "iphonesimulator"
}

// iosProject is the generated Xcode project next to the goi project.
type iosProject struct {
	Dir      string // <project>/ios
	Target   string // Xcode target and product base name
	BundleID string
	AppName  string
	Config   iosConfig
}

func (p iosProject) appPath(platform iosPlatform) string {
	return filepath.Join(p.Dir, "build", "Products", p.Target+".app")
}

// ensureIOSProject writes the Xcode project the first time an iOS build runs.
// An existing ios/ directory belongs to the project and is left alone; missing
// resource files are filled in by ensureIOSResources.
func ensureIOSProject(dir string, cfg config) (iosProject, error) {
	// Pure project generation also runs in tests on any host; run/pack check
	// for macOS and Xcode before calling it.
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		name = "App"
	}
	bundle := iosBundleID(cfg)
	absDir, err := filepath.Abs(filepath.Join(dir, "ios"))
	if err != nil {
		return iosProject{}, err
	}
	project := iosProject{
		Dir:      absDir,
		Target:   "App",
		BundleID: bundle,
		AppName:  name,
		Config:   effectiveIOS(cfg),
	}
	if isFile(filepath.Join(project.Dir, "Goi.xcodeproj", "project.pbxproj")) {
		if err := refreshIOSGenerated(cfg, project); err != nil {
			return project, err
		}
		if err := ensureIOSResources(dir, cfg, project); err != nil {
			return project, err
		}
		return project, nil
	}
	files, err := iosProjectFiles(cfg, project)
	if err != nil {
		return project, err
	}
	for rel, content := range files {
		full := filepath.Join(project.Dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return project, err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return project, err
		}
	}
	if err := ensureIOSResources(dir, cfg, project); err != nil {
		return project, err
	}
	return project, nil
}

// ensureIOSResources fills in the icon and folders an existing project needs
// without touching files the project already has.
func ensureIOSResources(dir string, cfg config, project iosProject) error {
	for _, d := range []string{
		filepath.Join(project.Dir, "Frameworks"),
		filepath.Join(project.Dir, "build"),
		filepath.Join(project.Dir, "Sources"),
		filepath.Join(project.Dir, "Resources", "Assets.xcassets", "AppIcon.appiconset"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	iconPath := filepath.Join(project.Dir, "Resources", "Assets.xcassets", "AppIcon.appiconset", "AppIcon-1024.png")
	if !isFile(iconPath) {
		if err := writeIOSIcon(dir, cfg, iconPath); err != nil {
			return err
		}
	}
	if !isFile(filepath.Join(project.Dir, "Resources", "Assets.xcassets", "Contents.json")) {
		contents := "{\n  \"info\" : {\n    \"author\" : \"xcode\",\n    \"version\" : 1\n  }\n}\n"
		if err := os.WriteFile(filepath.Join(project.Dir, "Resources", "Assets.xcassets", "Contents.json"), []byte(contents), 0o644); err != nil {
			return err
		}
	}
	iconSet := `{
  "images" : [
    {
      "filename" : "AppIcon-1024.png",
      "idiom" : "universal",
      "platform" : "ios",
      "size" : "1024x1024"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  }
}
`
	if !isFile(filepath.Join(project.Dir, "Resources", "Assets.xcassets", "AppIcon.appiconset", "Contents.json")) {
		if err := os.WriteFile(filepath.Join(project.Dir, "Resources", "Assets.xcassets", "AppIcon.appiconset", "Contents.json"), []byte(iconSet), 0o644); err != nil {
			return err
		}
	}
	if !isFile(filepath.Join(project.Dir, "Sources", "main.m")) {
		if err := os.WriteFile(filepath.Join(project.Dir, "Sources", "main.m"), []byte(iosMainSource), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// writeIOSIcon scales the project's icon (or goi's fallback) to the 1024x1024
// single-size app icon Xcode 14 and newer store.
func writeIOSIcon(dir string, cfg config, out string) error {
	icon := ""
	if p, err := resolvePackIcon(dir, cfg, "", io.Discard); err == nil {
		icon = p
	}
	var src image.Image
	if icon != "" {
		f, err := os.Open(icon)
		if err != nil {
			return err
		}
		decoded, _, derr := image.Decode(f)
		f.Close()
		if derr != nil {
			return fmt.Errorf("%s: %w", icon, derr)
		}
		src = decoded
	} else {
		decoded, _, err := image.Decode(bytes.NewReader(initIconPNG))
		if err != nil {
			return err
		}
		src = decoded
	}
	dst := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := png.Encode(f, dst); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// iosProjectFiles is everything goi writes when it creates ios/.
func iosProjectFiles(cfg config, project iosProject) (map[string]string, error) {
	cfg.ID = project.BundleID
	cfg.IOS = project.Config
	plist, err := iosInfoPlist(cfg, project)
	if err != nil {
		return nil, err
	}
	ent, err := iosEntitlements(cfg, project)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"Goi.xcodeproj/project.pbxproj":           iosPBXProject(cfg, project),
		"Sources/main.m":                          iosMainSource,
		"Info.plist":                              plist,
		"Goi.entitlements":                        ent,
		"Resources/LaunchScreen.storyboard":       iosLaunchStoryboard,
		"Resources/PrivacyInfo.xcprivacy":         iosPrivacyManifest,
		"Resources/Assets.xcassets/Contents.json": "{\n  \"info\" : {\n    \"author\" : \"xcode\",\n    \"version\" : 1\n  }\n}\n",
	}, nil
}

const iosMainSource = `// Generated by goi. The app's Go main runs from goiStart; SDL_RunApp owns the
// UIKit lifecycle and calls SDL_main once the scene is connected.

#import <UIKit/UIKit.h>
#import "libgoi.h"

extern int SDL_RunApp(int argc, char *argv[], int (*mainFunction)(int, char *[]), void *reserved);
extern void goi_ios_install_launch_watch(void);

static int goi_sdl_main(int argc, char *argv[]) {
    (void)argc;
    (void)argv;
    return (int)goiStart();
}

int main(int argc, char *argv[]) {
    @autoreleasepool {
        goi_ios_install_launch_watch();
        return SDL_RunApp(argc, argv, goi_sdl_main, NULL);
    }
}
`

// iosGeneratedMarker is the comment goi puts in files it regenerates from
// goi.yaml. A file whose marker was removed is treated as hand-edited.
const iosGeneratedMarker = "<!-- Generated by goi from goi.yaml. Remove this comment to keep manual edits. -->"

// refreshIOSGenerated rewrites Info.plist and Goi.entitlements from goi.yaml
// when the project still carries goi's marker, so adding a permission to
// goi.yaml takes effect without deleting the project. Hand-edited files stay.
func refreshIOSGenerated(cfg config, project iosProject) error {
	cfg.ID = project.BundleID
	cfg.IOS = project.Config
	plist, err := iosInfoPlist(cfg, project)
	if err != nil {
		return err
	}
	ent, err := iosEntitlements(cfg, project)
	if err != nil {
		return err
	}
	for name, content := range map[string]string{
		"Info.plist":       plist,
		"Goi.entitlements": ent,
	} {
		path := filepath.Join(project.Dir, name)
		b, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !strings.Contains(string(b), iosGeneratedMarker) {
			continue
		}
		if err := writeFileIfChanged(path, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

const iosLaunchStoryboard = `<?xml version="1.0" encoding="UTF-8"?>
<document type="com.apple.InterfaceBuilder3.CocoaTouch.Storyboard.XIB" version="3.0" toolsVersion="23094" targetRuntime="iOS.CocoaTouch" propertyAccessControl="none" useAutolayout="YES" launchScreen="YES" useTraitCollections="YES" useSafeAreas="YES" colorMatched="YES" initialViewController="01J-lp-oVM">
    <device id="retina6_12" orientation="portrait" appearance="light"/>
    <dependencies>
        <deployment identifier="iOS"/>
        <plugIn identifier="com.apple.InterfaceBuilder.IBCocoaTouchPlugin" version="23084"/>
        <capability name="Safe area layout guides" minToolsVersion="9.0"/>
        <capability name="documents saved in the Xcode 8 format" minToolsVersion="8.0"/>
    </dependencies>
    <scenes>
        <scene sceneID="EHf-IW-A2E">
            <objects>
                <viewController id="01J-lp-oVM" sceneMemberID="viewController">
                    <view key="view" contentMode="scaleToFill" id="Ze5-6b-2t3">
                        <rect key="frame" x="0.0" y="0.0" width="393" height="852"/>
                        <autoresizingMask key="autoresizingMask" widthSizable="YES" heightSizable="YES"/>
                        <viewLayoutGuide key="safeArea" id="6Tk-OE-BBY"/>
                        <color key="backgroundColor" red="0.070588235294117646" green="0.070588235294117646" blue="0.078431372549019606" alpha="1" colorSpace="custom" customColorSpace="sRGB"/>
                    </view>
                </viewController>
                <placeholder placeholderIdentifier="IBFirstResponder" id="iYj-Kq-Ea1" userLabel="First Responder" sceneMemberID="firstResponder"/>
            </objects>
            <point key="canvasLocation" x="53" y="375"/>
        </scene>
    </scenes>
</document>
`

const iosPrivacyManifest = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>NSPrivacyTracking</key>
	<false/>
	<key>NSPrivacyTrackingDomains</key>
	<array/>
	<key>NSPrivacyCollectedDataTypes</key>
	<array/>
	<key>NSPrivacyAccessedAPITypes</key>
	<array>
		<dict>
			<key>NSPrivacyAccessedAPIType</key>
			<string>NSPrivacyAccessedAPICategoryUserDefaults</string>
			<key>NSPrivacyAccessedAPITypeReasons</key>
			<array>
				<string>CA92.1</string>
			</array>
		</dict>
		<dict>
			<key>NSPrivacyAccessedAPIType</key>
			<string>NSPrivacyAccessedAPICategoryFileTimestamp</string>
			<key>NSPrivacyAccessedAPITypeReasons</key>
			<array>
				<string>C617.1</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
`

// iosPermissionDefaults are the Info.plist keys a short permission name maps
// to, with a default explanation for each.
var iosPermissionDefaults = map[string]struct {
	Key  string
	Text string
}{
	"camera":            {"NSCameraUsageDescription", "This app uses the camera to take photos and scan codes."},
	"microphone":        {"NSMicrophoneUsageDescription", "This app uses the microphone to record audio."},
	"photos":            {"NSPhotoLibraryUsageDescription", "This app accesses your photo library to choose images."},
	"photolibrary":      {"NSPhotoLibraryUsageDescription", "This app accesses your photo library to choose images."},
	"photosadd":         {"NSPhotoLibraryAddUsageDescription", "This app saves images to your photo library."},
	"location":          {"NSLocationWhenInUseUsageDescription", "This app uses your location while it is open."},
	"locationwheninuse": {"NSLocationWhenInUseUsageDescription", "This app uses your location while it is open."},
	"locationalways":    {"NSLocationAlwaysAndWhenInUseUsageDescription", "This app uses your location to provide nearby content."},
	"contacts":          {"NSContactsUsageDescription", "This app accesses your contacts when you choose to share them."},
	"calendar":          {"NSCalendarUsageDescription", "This app accesses your calendar to show and add events."},
	"reminders":         {"NSRemindersUsageDescription", "This app accesses your reminders to show and add them."},
	"motion":            {"NSMotionUsageDescription", "This app uses motion sensors to respond to device movement."},
	"bluetooth":         {"NSBluetoothAlwaysUsageDescription", "This app uses Bluetooth to connect to nearby devices."},
	"faceid":            {"NSFaceIDUsageDescription", "This app uses Face ID to protect your data."},
	"tracking":          {"NSUserTrackingUsageDescription", "This app uses tracking to personalize content."},
	"siri":              {"NSSiriUsageDescription", "This app uses Siri to respond to your requests."},
	"speech":            {"NSSpeechRecognitionUsageDescription", "This app uses speech recognition to turn your voice into text."},
	"notifications":     {"", ""},
}

// iosPermissionKey resolves a permission's short name or Info.plist key.
func iosPermissionKey(name string) (key, text string, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", errors.New("ios.permissions: empty permission name")
	}
	if def, ok := iosPermissionDefaults[strings.ToLower(name)]; ok {
		return def.Key, def.Text, nil
	}
	if strings.HasPrefix(name, "NS") && strings.HasSuffix(name, "UsageDescription") {
		return name, "", nil
	}
	return "", "", fmt.Errorf("ios.permissions: %q is not a known permission; use camera, microphone, photos, location, contacts, calendar, reminders, motion, bluetooth, faceid, notifications or an NS...UsageDescription key", name)
}

// iosInfoPlist builds the app's Info.plist from goi.yaml.
func iosInfoPlist(cfg config, project iosProject) (string, error) {
	ios := project.Config
	orientations := []string{"UIInterfaceOrientationPortrait", "UIInterfaceOrientationLandscapeLeft", "UIInterfaceOrientationLandscapeRight"}
	switch strings.ToLower(strings.TrimSpace(ios.Orientation)) {
	case "":
	case "portrait":
		orientations = []string{"UIInterfaceOrientationPortrait"}
	case "landscape":
		orientations = []string{"UIInterfaceOrientationLandscapeLeft", "UIInterfaceOrientationLandscapeRight"}
	case "portraitupsidedown", "portrait-up-side-down":
		orientations = []string{"UIInterfaceOrientationPortrait", "UIInterfaceOrientationPortraitUpsideDown"}
	case "all":
		orientations = []string{"UIInterfaceOrientationPortrait", "UIInterfaceOrientationPortraitUpsideDown", "UIInterfaceOrientationLandscapeLeft", "UIInterfaceOrientationLandscapeRight"}
	default:
		return "", fmt.Errorf("ios.orientation: %q is not supported; use portrait, landscape, portraitUpsideDown or all", ios.Orientation)
	}
	phoneOrientations := orientations
	// iPhone does not support portrait upside down by default; keep only the
	// orientations Apple accepts.
	phone := make([]string, 0, len(phoneOrientations))
	for _, o := range phoneOrientations {
		if o == "UIInterfaceOrientationPortraitUpsideDown" {
			continue
		}
		phone = append(phone, o)
	}
	if len(phone) == 0 {
		phone = []string{"UIInterfaceOrientationPortrait"}
	}
	usage := map[string]string{}
	for _, p := range ios.Permissions {
		name := p.Name
		if name == "" {
			name = p.Short
		}
		key, def, err := iosPermissionKey(name)
		if err != nil {
			return "", err
		}
		if key == "" {
			continue
		}
		text := strings.TrimSpace(p.Text)
		if text == "" {
			text = def
		}
		if text == "" {
			return "", fmt.Errorf("ios.permissions: %s needs an explanation text", key)
		}
		usage[key] = text
	}
	var bg []string
	for _, mode := range ios.BackgroundModes {
		mode = strings.TrimSpace(mode)
		switch mode {
		case "audio", "location", "fetch", "processing", "remote-notification", "bluetooth-central", "bluetooth-peripheral", "external-accessory", "newsstand-content":
			bg = append(bg, mode)
		case "":
		default:
			return "", fmt.Errorf("ios.backgroundModes: %q is not an iOS background mode", mode)
		}
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!-- Generated by goi from goi.yaml. Remove this comment to keep manual edits. -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	write := func(k, v string) {
		b.WriteString("\t<key>" + xmlText(k) + "</key>\n\t<string>" + xmlText(v) + "</string>\n")
	}
	write("CFBundleDevelopmentRegion", "en")
	write("CFBundleDisplayName", project.AppName)
	write("CFBundleExecutable", "$(EXECUTABLE_NAME)")
	write("CFBundleIdentifier", "$(PRODUCT_BUNDLE_IDENTIFIER)")
	write("CFBundleInfoDictionaryVersion", "6.0")
	write("CFBundleName", project.AppName)
	write("CFBundlePackageType", "APPL")
	write("CFBundleShortVersionString", "$(MARKETING_VERSION)")
	write("CFBundleVersion", "$(CURRENT_PROJECT_VERSION)")
	if ios.Scheme != "" {
		b.WriteString("\t<key>CFBundleURLTypes</key>\n\t<array>\n\t\t<dict>\n\t\t\t<key>CFBundleTypeRole</key>\n\t\t\t<string>Editor</string>\n\t\t\t<key>CFBundleURLSchemes</key>\n\t\t\t<array>\n\t\t\t\t<string>" + xmlText(ios.Scheme) + "</string>\n\t\t\t</array>\n\t\t</dict>\n\t</array>\n")
	}
	if len(bg) > 0 {
		b.WriteString("\t<key>UIBackgroundModes</key>\n\t<array>\n")
		for _, m := range bg {
			b.WriteString("\t\t<string>" + xmlText(m) + "</string>\n")
		}
		b.WriteString("\t</array>\n")
	}
	keys := make([]string, 0, len(usage))
	for k := range usage {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		write(k, usage[k])
	}
	b.WriteString("\t<key>LSRequiresIPhoneOS</key>\n\t<true/>\n")
	b.WriteString("\t<key>UIApplicationSupportsIndirectInputEvents</key>\n\t<true/>\n")
	b.WriteString("\t<key>BGTaskSchedulerPermittedIdentifiers</key>\n\t<array>\n\t\t<string>" + xmlText(project.BundleID) + ".refresh</string>\n\t</array>\n")
	b.WriteString("\t<key>UILaunchStoryboardName</key>\n\t<string>LaunchScreen</string>\n")
	b.WriteString("\t<key>UIRequiredDeviceCapabilities</key>\n\t<array>\n\t\t<string>arm64</string>\n\t</array>\n")
	b.WriteString("\t<key>UIApplicationSceneManifest</key>\n\t<dict>\n\t\t<key>UIApplicationSupportsMultipleScenes</key>\n\t\t<false/>\n\t\t<key>UISceneConfigurations</key>\n\t\t<dict>\n\t\t\t<key>UIWindowSceneSessionRoleApplication</key>\n\t\t\t<array>\n\t\t\t\t<dict>\n\t\t\t\t\t<key>UISceneConfigurationName</key>\n\t\t\t\t\t<string>Default Configuration</string>\n\t\t\t\t\t<key>UISceneDelegateClassName</key>\n\t\t\t\t\t<string>SDLUIKitSceneDelegate</string>\n\t\t\t\t</dict>\n\t\t\t</array>\n\t\t</dict>\n\t</dict>\n")
	write("UIStatusBarStyle", "UIStatusBarStyleLightContent")
	b.WriteString("\t<key>UIViewControllerBasedStatusBarAppearance</key>\n\t<true/>\n")
	writeList := func(key string, values []string) {
		b.WriteString("\t<key>" + key + "</key>\n\t<array>\n")
		for _, v := range values {
			b.WriteString("\t\t<string>" + xmlText(v) + "</string>\n")
		}
		b.WriteString("\t</array>\n")
	}
	writeList("UISupportedInterfaceOrientations", phone)
	writeList("UISupportedInterfaceOrientations~ipad", orientations)
	b.WriteString("\t<key>ITSAppUsesNonExemptEncryption</key>\n\t<false/>\n")
	b.WriteString("</dict>\n</plist>\n")
	return b.String(), nil
}

// iosEntitlements builds Goi.entitlements from goi.yaml's ios block.
func iosEntitlements(cfg config, project iosProject) (string, error) {
	ios := project.Config
	values := map[string]any{}
	if ios.Push {
		values["aps-environment"] = "development"
	}
	if len(ios.AssociatedDomains) > 0 {
		var domains []string
		for _, d := range ios.AssociatedDomains {
			d = strings.TrimSpace(d)
			if d == "" {
				continue
			}
			if strings.Contains(d, ":") {
				domains = append(domains, d)
				continue
			}
			domains = append(domains, "applinks:"+d, "webcredentials:"+d)
		}
		values["com.apple.developer.associated-domains"] = domains
	}
	if len(ios.KeychainGroups) > 0 {
		groups := []string{"$(AppIdentifierPrefix)" + project.BundleID}
		for _, g := range ios.KeychainGroups {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}
			groups = append(groups, "$(AppIdentifierPrefix)"+g)
		}
		values["keychain-access-groups"] = groups
	}
	for k, v := range ios.Entitlements {
		values[k] = v
	}
	if len(values) == 0 {
		// An empty plist is still a valid file for CODE_SIGN_ENTITLEMENTS.
		return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- Generated by goi from goi.yaml. Remove this comment to keep manual edits. -->\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\">\n<dict/>\n</plist>\n", nil
	}
	var b bytes.Buffer
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- Generated by goi from goi.yaml. Remove this comment to keep manual edits. -->\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\">\n")
	if err := writePlistValue(&b, values, 0); err != nil {
		return "", err
	}
	b.WriteString("</plist>\n")
	return b.String(), nil
}

// writePlistValue writes one plist value with tabs for indentation.
func writePlistValue(b *bytes.Buffer, v any, depth int) error {
	indent := strings.Repeat("\t", depth)
	switch x := v.(type) {
	case string:
		b.WriteString(indent + "<string>" + xmlText(x) + "</string>\n")
	case bool:
		if x {
			b.WriteString(indent + "<true/>\n")
		} else {
			b.WriteString(indent + "<false/>\n")
		}
	case int:
		b.WriteString(fmt.Sprintf("%s<integer>%d</integer>\n", indent, x))
	case int64:
		b.WriteString(fmt.Sprintf("%s<integer>%d</integer>\n", indent, x))
	case float64:
		b.WriteString(fmt.Sprintf("%s<real>%g</real>\n", indent, x))
	case []string:
		if len(x) == 0 {
			b.WriteString(indent + "<array/>\n")
			return nil
		}
		b.WriteString(indent + "<array>\n")
		for _, item := range x {
			if err := writePlistValue(b, item, depth+1); err != nil {
				return err
			}
		}
		b.WriteString(indent + "</array>\n")
	case []any:
		if len(x) == 0 {
			b.WriteString(indent + "<array/>\n")
			return nil
		}
		b.WriteString(indent + "<array>\n")
		for _, item := range x {
			if err := writePlistValue(b, item, depth+1); err != nil {
				return err
			}
		}
		b.WriteString(indent + "</array>\n")
	case map[string]any:
		if len(x) == 0 {
			b.WriteString(indent + "<dict/>\n")
			return nil
		}
		b.WriteString(indent + "<dict>\n")
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString(indent + "\t<key>" + xmlText(k) + "</key>\n")
			if err := writePlistValue(b, x[k], depth+1); err != nil {
				return err
			}
		}
		b.WriteString(indent + "</dict>\n")
	default:
		return fmt.Errorf("plist: unsupported value type %T for %v", v, v)
	}
	return nil
}

func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// iosPBXProject builds a single-target Xcode project that links libgoi.a and
// SDL3.framework, compiles main.m, embeds SDL3 and bundles the resources.
func iosPBXProject(cfg config, project iosProject) string {
	file := func(name string) string {
		sum := sha256.Sum256([]byte("file:" + name))
		return strings.ToUpper(hex.EncodeToString(sum[:12]))
	}
	build := func(name string) string {
		sum := sha256.Sum256([]byte("build:" + name))
		return strings.ToUpper(hex.EncodeToString(sum[:12]))
	}
	phase := func(name string) string {
		sum := sha256.Sum256([]byte("phase:" + name))
		return strings.ToUpper(hex.EncodeToString(sum[:12]))
	}
	config := func(name string) string {
		sum := sha256.Sum256([]byte("config:" + name))
		return strings.ToUpper(hex.EncodeToString(sum[:12]))
	}
	list := func(name string) string {
		sum := sha256.Sum256([]byte("list:" + name))
		return strings.ToUpper(hex.EncodeToString(sum[:12]))
	}

	fMain := file("main.m")
	fInfo := file("Info.plist")
	fEnt := file("Goi.entitlements")
	fSDL := file("SDL3.framework")
	fLib := file("libgoi.a")
	fAssets := file("Assets.xcassets")
	fLaunch := file("LaunchScreen.storyboard")
	fPrivacy := file("PrivacyInfo.xcprivacy")
	fProduct := file("App.app")
	fSources := file("Sources")
	fResources := file("Resources")
	fFrameworks := file("Frameworks")
	fBuildDir := file("build")
	fProducts := file("Products")
	fMainGroup := file("mainGroup")
	fProject := file("project")
	fTarget := file("target")
	fSourcesPhase := phase("sources")
	fFrameworksPhase := phase("frameworks")
	fResourcesPhase := phase("resources")
	fEmbedPhase := phase("embed")
	fProjectDebug := config("project/debug")
	fProjectRelease := config("project/release")
	fTargetDebug := config("target/debug")
	fTargetRelease := config("target/release")
	fProjectList := list("project")
	fTargetList := list("target")

	bMain := build("main.m")
	bSDL := build("SDL3.framework")
	bLib := build("libgoi.a")
	bAssets := build("Assets.xcassets")
	bLaunch := build("LaunchScreen.storyboard")
	bPrivacy := build("PrivacyInfo.xcprivacy")
	bEmbed := build("embed SDL3.framework")

	team := ""
	if strings.TrimSpace(project.Config.Team) != "" {
		team = "\t\t\t\tDEVELOPMENT_TEAM = " + project.Config.Team + ";\n"
	}
	version := strings.TrimSpace(cfg.Version)
	if version == "" {
		version = "1.0"
	}
	buildNumber := project.Config.BundleVersion

	var b strings.Builder
	fmt.Fprintf(&b, `// !$*UTF8*$!
{
	archiveVersion = 1;
	classes = {
	};
	objectVersion = 56;
	objects = {

/* Begin PBXBuildFile section */
		%s /* main.m in Sources */ = {isa = PBXBuildFile; fileRef = %s /* main.m */; };
		%s /* SDL3.framework in Frameworks */ = {isa = PBXBuildFile; fileRef = %s /* SDL3.framework */; };
		%s /* libgoi.a in Frameworks */ = {isa = PBXBuildFile; fileRef = %s /* libgoi.a */; };
		%s /* Assets.xcassets in Resources */ = {isa = PBXBuildFile; fileRef = %s /* Assets.xcassets */; };
		%s /* LaunchScreen.storyboard in Resources */ = {isa = PBXBuildFile; fileRef = %s /* LaunchScreen.storyboard */; };
		%s /* PrivacyInfo.xcprivacy in Resources */ = {isa = PBXBuildFile; fileRef = %s /* PrivacyInfo.xcprivacy */; };
		%s /* SDL3.framework in Embed Frameworks */ = {isa = PBXBuildFile; fileRef = %s /* SDL3.framework */; settings = {ATTRIBUTES = (CodeSignOnCopy, RemoveHeadersOnCopy, ); }; };
/* End PBXBuildFile section */

/* Begin PBXCopyFilesBuildPhase section */
		%s /* Embed Frameworks */ = {
			isa = PBXCopyFilesBuildPhase;
			buildActionMask = 2147483647;
			dstPath = "";
			dstSubfolderSpec = 10;
			files = (
				%s /* SDL3.framework in Embed Frameworks */,
			);
			name = "Embed Frameworks";
			runOnlyForDeploymentPostprocessing = 0;
		};
/* End PBXCopyFilesBuildPhase section */

/* Begin PBXFileReference section */
		%s /* App.app */ = {isa = PBXFileReference; explicitFileType = wrapper.application; includeInIndex = 0; path = App.app; sourceTree = BUILT_PRODUCTS_DIR; };
		%s /* main.m */ = {isa = PBXFileReference; lastKnownFileType = sourcecode.c.objc; path = main.m; sourceTree = "<group>"; };
		%s /* Info.plist */ = {isa = PBXFileReference; lastKnownFileType = text.plist.xml; path = Info.plist; sourceTree = "<group>"; };
		%s /* Goi.entitlements */ = {isa = PBXFileReference; lastKnownFileType = text.plist.entitlements; path = Goi.entitlements; sourceTree = "<group>"; };
		%s /* SDL3.framework */ = {isa = PBXFileReference; lastKnownFileType = wrapper.framework; path = SDL3.framework; sourceTree = "<group>"; };
		%s /* libgoi.a */ = {isa = PBXFileReference; explicitFileType = archive.ar; path = libgoi.a; sourceTree = "<group>"; };
		%s /* Assets.xcassets */ = {isa = PBXFileReference; lastKnownFileType = folder.assetcatalog; path = Assets.xcassets; sourceTree = "<group>"; };
		%s /* LaunchScreen.storyboard */ = {isa = PBXFileReference; lastKnownFileType = file.storyboard; path = LaunchScreen.storyboard; sourceTree = "<group>"; };
		%s /* PrivacyInfo.xcprivacy */ = {isa = PBXFileReference; lastKnownFileType = text.xml; path = PrivacyInfo.xcprivacy; sourceTree = "<group>"; };
/* End PBXFileReference section */

/* Begin PBXFrameworksBuildPhase section */
		%s /* Frameworks */ = {
			isa = PBXFrameworksBuildPhase;
			buildActionMask = 2147483647;
			files = (
				%s /* SDL3.framework in Frameworks */,
				%s /* libgoi.a in Frameworks */,
			);
			runOnlyForDeploymentPostprocessing = 0;
		};
/* End PBXFrameworksBuildPhase section */

/* Begin PBXGroup section */
		%s = {
			isa = PBXGroup;
			children = (
				%s /* Sources */,
				%s /* Resources */,
				%s /* Frameworks */,
				%s /* build */,
				%s /* Info.plist */,
				%s /* Goi.entitlements */,
				%s /* Products */,
			);
			sourceTree = "<group>";
		};
		%s /* Sources */ = {
			isa = PBXGroup;
			children = (
				%s /* main.m */,
			);
			path = Sources;
			sourceTree = "<group>";
		};
		%s /* Resources */ = {
			isa = PBXGroup;
			children = (
				%s /* Assets.xcassets */,
				%s /* LaunchScreen.storyboard */,
				%s /* PrivacyInfo.xcprivacy */,
			);
			path = Resources;
			sourceTree = "<group>";
		};
		%s /* Frameworks */ = {
			isa = PBXGroup;
			children = (
				%s /* SDL3.framework */,
			);
			path = Frameworks;
			sourceTree = "<group>";
		};
		%s /* build */ = {
			isa = PBXGroup;
			children = (
				%s /* libgoi.a */,
			);
			path = build;
			sourceTree = "<group>";
		};
		%s /* Products */ = {
			isa = PBXGroup;
			children = (
				%s /* App.app */,
			);
			name = Products;
			sourceTree = "<group>";
		};
/* End PBXGroup section */

/* Begin PBXNativeTarget section */
		%s /* App */ = {
			isa = PBXNativeTarget;
			buildConfigurationList = %s /* Build configuration list for PBXNativeTarget "App" */;
			buildPhases = (
				%s /* Sources */,
				%s /* Frameworks */,
				%s /* Resources */,
				%s /* Embed Frameworks */,
			);
			buildRules = (
			);
			dependencies = (
			);
			name = App;
			productName = App;
			productReference = %s /* App.app */;
			productType = "com.apple.product-type.application";
		};
/* End PBXNativeTarget section */

/* Begin PBXProject section */
		%s /* Project object */ = {
			isa = PBXProject;
			attributes = {
				BuildIndependentTargetsInParallel = 1;
				LastUpgradeCheck = 2700;
				TargetAttributes = {
					%s = {
						CreatedOnToolsVersion = 27.3;
					};
				};
			};
			buildConfigurationList = %s /* Build configuration list for PBXProject "Goi" */;
			compatibilityVersion = "Xcode 14.0";
			developmentRegion = en;
			hasScannedForEncodings = 0;
			knownRegions = (
				en,
				Base,
			);
			mainGroup = %s;
			productRefGroup = %s /* Products */;
			projectDirPath = "";
			projectRoot = "";
			targets = (
				%s /* App */,
			);
		};
/* End PBXProject section */

/* Begin PBXResourcesBuildPhase section */
		%s /* Resources */ = {
			isa = PBXResourcesBuildPhase;
			buildActionMask = 2147483647;
			files = (
				%s /* Assets.xcassets in Resources */,
				%s /* LaunchScreen.storyboard in Resources */,
				%s /* PrivacyInfo.xcprivacy in Resources */,
			);
			runOnlyForDeploymentPostprocessing = 0;
		};
/* End PBXResourcesBuildPhase section */

/* Begin PBXSourcesBuildPhase section */
		%s /* Sources */ = {
			isa = PBXSourcesBuildPhase;
			buildActionMask = 2147483647;
			files = (
				%s /* main.m in Sources */,
			);
			runOnlyForDeploymentPostprocessing = 0;
		};
/* End PBXSourcesBuildPhase section */

/* Begin XCBuildConfiguration section */
		%s /* Debug */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				ALWAYS_SEARCH_USER_PATHS = NO;
				CLANG_ENABLE_MODULES = YES;
				CLANG_ENABLE_OBJC_ARC = YES;
				IPHONEOS_DEPLOYMENT_TARGET = %s;
				SDKROOT = iphoneos;
				TARGETED_DEVICE_FAMILY = "1,2";
			};
			name = Debug;
		};
		%s /* Release */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				ALWAYS_SEARCH_USER_PATHS = NO;
				CLANG_ENABLE_MODULES = YES;
				CLANG_ENABLE_OBJC_ARC = YES;
				IPHONEOS_DEPLOYMENT_TARGET = %s;
				SDKROOT = iphoneos;
				TARGETED_DEVICE_FAMILY = "1,2";
			};
			name = Release;
		};
		%s /* Debug */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				ASSETCATALOG_COMPILER_APPICON_NAME = AppIcon;
				CODE_SIGN_ENTITLEMENTS = Goi.entitlements;
				CODE_SIGN_STYLE = Automatic;
				CURRENT_PROJECT_VERSION = %d;
%s				FRAMEWORK_SEARCH_PATHS = "$(inherited) $(PROJECT_DIR)/Frameworks";
				GENERATE_INFOPLIST_FILE = NO;
				HEADER_SEARCH_PATHS = "$(inherited) $(PROJECT_DIR)/build";
				INFOPLIST_FILE = Info.plist;
				LD_RUNPATH_SEARCH_PATHS = "$(inherited) @executable_path/Frameworks";
				LIBRARY_SEARCH_PATHS = "$(inherited) $(PROJECT_DIR)/build";
				MARKETING_VERSION = %s;
				OTHER_LDFLAGS = "$(inherited) -lgoi -framework SDL3 -framework UIKit -framework Foundation -framework Security -framework Metal -framework QuartzCore -framework CoreGraphics -framework CoreText -framework CoreMotion -framework CoreLocation -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework Accelerate -framework Photos -framework WebKit -framework UserNotifications -framework LocalAuthentication -framework CoreHaptics -framework MediaPlayer -framework BackgroundTasks -framework CoreBluetooth -framework Contacts -framework EventKit -framework UniformTypeIdentifiers -framework CoreServices -lresolv";
				PRODUCT_BUNDLE_IDENTIFIER = %s;
				PRODUCT_NAME = "$(TARGET_NAME)";
				SWIFT_VERSION = 5.0;
			};
			name = Debug;
		};
		%s /* Release */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				ASSETCATALOG_COMPILER_APPICON_NAME = AppIcon;
				CODE_SIGN_ENTITLEMENTS = Goi.entitlements;
				CODE_SIGN_STYLE = Automatic;
				CURRENT_PROJECT_VERSION = %d;
%s				FRAMEWORK_SEARCH_PATHS = "$(inherited) $(PROJECT_DIR)/Frameworks";
				GENERATE_INFOPLIST_FILE = NO;
				HEADER_SEARCH_PATHS = "$(inherited) $(PROJECT_DIR)/build";
				INFOPLIST_FILE = Info.plist;
				LD_RUNPATH_SEARCH_PATHS = "$(inherited) @executable_path/Frameworks";
				LIBRARY_SEARCH_PATHS = "$(inherited) $(PROJECT_DIR)/build";
				MARKETING_VERSION = %s;
				OTHER_LDFLAGS = "$(inherited) -lgoi -framework SDL3 -framework UIKit -framework Foundation -framework Security -framework Metal -framework QuartzCore -framework CoreGraphics -framework CoreText -framework CoreMotion -framework CoreLocation -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework Accelerate -framework Photos -framework WebKit -framework UserNotifications -framework LocalAuthentication -framework CoreHaptics -framework MediaPlayer -framework BackgroundTasks -framework CoreBluetooth -framework Contacts -framework EventKit -framework UniformTypeIdentifiers -framework CoreServices -lresolv";
				PRODUCT_BUNDLE_IDENTIFIER = %s;
				PRODUCT_NAME = "$(TARGET_NAME)";
				SWIFT_VERSION = 5.0;
			};
			name = Release;
		};
/* End XCBuildConfiguration section */

/* Begin XCConfigurationList section */
		%s /* Build configuration list for PBXProject "Goi" */ = {
			isa = XCConfigurationList;
			buildConfigurations = (
				%s /* Debug */,
				%s /* Release */,
			);
			defaultConfigurationIsVisible = 0;
			defaultConfigurationName = Release;
		};
		%s /* Build configuration list for PBXNativeTarget "App" */ = {
			isa = XCConfigurationList;
			buildConfigurations = (
				%s /* Debug */,
				%s /* Release */,
			);
			defaultConfigurationIsVisible = 0;
			defaultConfigurationName = Release;
		};
/* End XCConfigurationList section */
	};
	rootObject = %s /* Project object */;
}
`,
		bMain, fMain, bSDL, fSDL, bLib, fLib, bAssets, fAssets, bLaunch, fLaunch, bPrivacy, fPrivacy, bEmbed, fSDL,
		fEmbedPhase, bEmbed,
		fProduct, fMain, fInfo, fEnt, fSDL, fLib, fAssets, fLaunch, fPrivacy,
		fFrameworksPhase, bSDL, bLib,
		fMainGroup, fSources, fResources, fFrameworks, fBuildDir, fInfo, fEnt, fProducts,
		fSources, fMain,
		fResources, fAssets, fLaunch, fPrivacy,
		fFrameworks, fSDL,
		fBuildDir, fLib,
		fProducts, fProduct,
		fTarget, fTargetList, fSourcesPhase, fFrameworksPhase, fResourcesPhase, fEmbedPhase, fProduct,
		fProject, fTarget, fProjectList, fMainGroup, fProducts, fTarget,
		fResourcesPhase, bAssets, bLaunch, bPrivacy,
		fSourcesPhase, bMain,
		fProjectDebug, project.Config.DeploymentTarget,
		fProjectRelease, project.Config.DeploymentTarget,
		fTargetDebug, buildNumber, team, version, project.BundleID,
		fTargetRelease, buildNumber, team, version, project.BundleID,
		fProjectList, fProjectDebug, fProjectRelease,
		fTargetList, fTargetDebug, fTargetRelease,
		fProject,
	)
	return b.String()
}

// iosCCScript writes a small compiler wrapper for one SDK and version and
// returns its path. Go's cgo passes the script to clang; xcrun adds the SDK
// sysroot and the architecture flags.
func iosCCScript(platform iosPlatform, minVersion string) (string, error) {
	dir := filepath.Join(toolCacheDir(), "ios-toolchain")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := "cc-" + string(platform) + "-" + strings.ReplaceAll(minVersion, ".", "_")
	path := filepath.Join(dir, name)
	sdk := platform.sdk()
	minFlag := "-miphoneos-version-min="
	if platform == iosPlatformSimulator {
		minFlag = "-mios-simulator-version-min="
	}
	script := fmt.Sprintf(`#!/bin/sh
SDK="$(xcrun --sdk %s --show-sdk-path)"
exec xcrun --sdk %s clang -arch arm64 %s%s -isysroot "$SDK" "$@"
`, sdk, sdk, minFlag, minVersion)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		return "", err
	}
	return path, nil
}

// buildIOSGoArchive compiles the app's Go entrypoint into ios/build/libgoi.a
// and leaves the generated header next to it. The temporary embed and entry
// files are removed when it returns.
func buildIOSGoArchive(dir string, cfg config, flags resolvedFlags, tools iosTools, platform iosPlatform, dev bool, stdout, stderr io.Writer) error {
	projectDir := filepath.Join(dir, "ios")
	if err := os.MkdirAll(filepath.Join(projectDir, "build"), 0o755); err != nil {
		return err
	}
	cleanupEmbed, err := prepareEmbed(dir, cfg.Entrypoint, cfg.Assets, !dev)
	if err != nil {
		return err
	}
	defer cleanupEmbed()
	designCount := 0
	compiledSetup := false
	if !dev {
		cleanupDesigns, count, skipped, err := prepareDesignCodegenDetailed(dir, cfg.Entrypoint, cfg.Assets)
		if err != nil {
			return err
		}
		defer cleanupDesigns()
		designCount = count
		if len(skipped) > 0 {
			return fmt.Errorf("goi: setup cannot be compiled natively: %s", strings.Join(skipped, "; "))
		}
		compiledSetup = true
	}
	entry, err := prepareIOSEntry(dir, cfg, dev)
	if err != nil {
		return err
	}
	defer entry()

	tags := append([]string{}, flags.Tags...)
	if dev {
		tags = appendBuildTag(tags, "goi_dev")
	}
	if designCount > 0 {
		tags = appendBuildTag(tags, "goi_compiled")
		if compiledSetup {
			tags = appendBuildTag(tags, "goi_compiled_setup")
		}
	}
	tags = append(tags, "ios")
	out := filepath.Join(projectDir, "build", "libgoi.a")
	cc, err := iosCCScript(platform, effectiveIOS(cfg).DeploymentTarget)
	if err != nil {
		return err
	}
	args := []string{"build", "-tags", strings.Join(tags, ","), "-buildmode=c-archive", "-o", out, "./" + filepath.ToSlash(cfg.Entrypoint)}
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	env := envWith(os.Environ(), "CGO_ENABLED", "1")
	env = envWith(env, "GOOS", "ios")
	env = envWith(env, "GOARCH", "arm64")
	env = envWith(env, "CC", cc)
	cmd.Env = env
	var errBuf bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = io.MultiWriter(stderr, &errBuf)
	if err := cmd.Run(); err != nil {
		if strings.Contains(errBuf.String(), "goi_ios_gen.go") {
			return fmt.Errorf("%w\ngoi run -d ios needs a goi CLI that matches this module; update it with `goi setup`", err)
		}
		return err
	}
	return nil
}

// prepareIOSEntry writes cmd/goi_ios_gen.go with the C entry SDL_RunApp calls.
// It returns a cleanup that removes the generated file.
func prepareIOSEntry(dir string, cfg config, dev bool) (func(), error) {
	noop := func() {}
	pkgDir := resolvePath(dir, cfg.Entrypoint)
	file := filepath.Join(pkgDir, "goi_ios_gen.go")
	if _, err := os.Stat(file); err == nil {
		return noop, fmt.Errorf("%s already exists", file)
	}
	source := iosEntrySourceWithPush(dev, cfg.IOS.Push)
	if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
		return noop, err
	}
	return func() { os.Remove(file) }, nil
}

// iosEntrySource is the generated entry. goiStart runs on the main thread from
// SDL_RunApp's SDL_main callback, registers a pushed design when one is set and
// then runs the app's own main.
func iosEntrySource(dev bool) string { return iosEntrySourceWithPush(dev, false) }

func iosEntrySourceWithPush(dev, push bool) string {
	imports := ""
	devSetup := ""
	if dev || push {
		imports = `import (
	"os"

	"github.com/goi-gui/goi/ui"
)

`
	}
	if dev {
		devSetup += `	if dir := os.Getenv("GOI_DEV_ASSETS"); dir != "" {
		ui.RegisterAssets(ui.DirAssets(dir))
	}
	if os.Getenv("GOI_DEBUG") == "" {
		os.Setenv("GOI_DEBUG", "TRUE")
	}
`
	}
	if push {
		devSetup += `	ui.EnableNativePush()
`
	}
	if !dev && !push {
		// Keep the import block absent when nothing uses it.
		imports = ""
	}
	return fmt.Sprintf(`// Code generated by goi run -d ios. DO NOT EDIT.

//go:build ios

package main

/*
#include <stdlib.h>
*/
import "C"

%s//export goiStart
func goiStart() C.int {
%s	main()
	return 0
}
`, imports, devSetup)
}

// sdlIOSFramework downloads SDL3's source once, builds SDL3.framework for the
// requested SDK with Xcode and caches the framework under goi's tool cache.
func sdlIOSFramework(platform iosPlatform, stdout io.Writer) (string, error) {
	cacheDir := filepath.Join(toolCacheDir(), "sdl3-"+sdl3Version, "ios-"+string(platform))
	built := filepath.Join(cacheDir, "SDL3.framework")
	if isFile(filepath.Join(built, "SDL3")) && isFile(filepath.Join(built, "Info.plist")) {
		return built, nil
	}
	src, err := sdlIOSSource(stdout)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(filepath.Join(toolCacheDir(), "sdl3-"+sdl3Version), "ios-build-*")
	if err != nil {
		if mkErr := os.MkdirAll(filepath.Join(toolCacheDir(), "sdl3-"+sdl3Version), 0o755); mkErr != nil {
			return "", mkErr
		}
		work, err = os.MkdirTemp(filepath.Join(toolCacheDir(), "sdl3-"+sdl3Version), "ios-build-*")
		if err != nil {
			return "", err
		}
	}
	defer os.RemoveAll(work)
	fmt.Fprintf(stdout, "goi: building SDL3 %s for iOS %s\n", sdl3Version, platform)
	args := []string{
		"-project", filepath.Join(src, "Xcode", "SDL", "SDL.xcodeproj"),
		"-target", "SDL3",
		"-configuration", "Release",
		"-sdk", platform.sdk(),
		"-arch", "arm64",
		"SUPPORTED_PLATFORMS=" + platform.supportedPlatforms(),
		"IPHONEOS_DEPLOYMENT_TARGET=" + iosMinVersion,
		"CONFIGURATION_BUILD_DIR=" + filepath.Join(work, "out"),
		"SYMROOT=" + filepath.Join(work, "sym"),
		"build",
	}
	cmd := exec.Command("xcodebuild", args...)
	cmd.Dir = src
	var buf bytes.Buffer
	cmd.Stdout = io.MultiWriter(stdout, &buf)
	cmd.Stderr = io.MultiWriter(stdout, &buf)
	if err := cmd.Run(); err != nil {
		tail := tailLines(buf.String(), 20)
		if strings.Contains(buf.String(), "MetalToolchain") {
			return "", fmt.Errorf("building SDL3 for iOS needs Xcode's Metal toolchain: run xcodebuild -downloadComponent MetalToolchain\n%s", tail)
		}
		return "", fmt.Errorf("building SDL3 for iOS: %w\n%s", err, tail)
	}
	builtSrc := filepath.Join(work, "out", "SDL3.framework")
	if !isDir(builtSrc) {
		return "", fmt.Errorf("xcodebuild did not produce %s", builtSrc)
	}
	if err := os.MkdirAll(filepath.Dir(cacheDir), 0o755); err != nil {
		return "", err
	}
	tmp := built + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := copyDir(builtSrc, tmp); err != nil {
		return "", err
	}
	_ = os.RemoveAll(built)
	if err := os.Rename(tmp, built); err != nil {
		return "", err
	}
	return built, nil
}

// sdlIOSSource downloads and extracts the pinned SDL3 source tarball once.
func sdlIOSSource(stdout io.Writer) (string, error) {
	root := filepath.Join(toolCacheDir(), "sdl3-"+sdl3Version)
	src := filepath.Join(root, "SDL3-"+sdl3Version)
	if isFile(filepath.Join(src, "Xcode", "SDL", "SDL.xcodeproj", "project.pbxproj")) {
		return src, nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(root, "src-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "SDL3-"+sdl3Version+".tar.gz")
	url := sdl3Base + "SDL3-" + sdl3Version + ".tar.gz"
	fmt.Fprintf(stdout, "goi: downloading SDL3 %s source for iOS\n", sdl3Version)
	if err := downloadFile(url, archive, sdlIOSSourceSHA256); err != nil {
		return "", fmt.Errorf("download SDL3 source: %w", err)
	}
	if err := extractTarGz(archive, work); err != nil {
		return "", err
	}
	extracted := filepath.Join(work, "SDL3-"+sdl3Version)
	if !isDir(extracted) {
		return "", errors.New("sdl3 archive did not contain SDL3-" + sdl3Version)
	}
	_ = os.RemoveAll(src)
	if err := os.Rename(extracted, src); err != nil {
		if err := copyDir(extracted, src); err != nil {
			return "", err
		}
	}
	return src, nil
}

// sdlIOSSourceSHA256 pins the SDL3 source tarball published with the same
// release goi's desktop SDL assets use.
const sdlIOSSourceSHA256 = "f3bb06f55bed9557227a700af2ea62e49497ebdf58037732a731a5fb3ef8581f"

// syncDir copies a directory tree into dst, updating only files whose content
// or mode changed and removing entries that are no longer in src. Keeping the
// existing tree avoids rewriting the whole app bundle on every pack.
func syncDir(src, dst string) error {
	seen := map[string]bool{}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		seen[rel] = true
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm())
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if got, err := os.Readlink(target); err == nil && got == link {
				return nil
			}
			_ = os.Remove(target)
			return os.Symlink(link, target)
		default:
			if sameFileContent(path, target) {
				if current, err := os.Stat(target); err == nil && current.Mode().Perm() == info.Mode().Perm() {
					return nil
				}
				return os.Chmod(target, info.Mode().Perm())
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return copyFile(path, target, info.Mode().Perm())
		}
	})
	if err != nil {
		return err
	}
	var stale []string
	err = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(dst, path)
		if err != nil {
			return err
		}
		if rel != "." && !seen[rel] {
			stale = append(stale, path)
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(stale) - 1; i >= 0; i-- {
		if err := os.RemoveAll(stale[i]); err != nil {
			return err
		}
	}
	return nil
}

// sameFileContent reports whether both paths are regular files with the same
// bytes.
func sameFileContent(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	ia, err := fa.Stat()
	if err != nil {
		return false
	}
	ib, err := fb.Stat()
	if err != nil || !ia.Mode().IsRegular() || !ib.Mode().IsRegular() || ia.Size() != ib.Size() {
		return false
	}
	ba := make([]byte, 32*1024)
	bb := make([]byte, 32*1024)
	for {
		na, erra := io.ReadFull(fa, ba)
		nb, errb := io.ReadFull(fb, bb)
		if erra != nil && erra != io.EOF && erra != io.ErrUnexpectedEOF {
			return false
		}
		if errb != nil && errb != io.EOF && errb != io.ErrUnexpectedEOF {
			return false
		}
		if na != nb || string(ba[:na]) != string(bb[:nb]) {
			return false
		}
		if erra != nil || errb != nil {
			return erra != nil && errb != nil
		}
	}
}

// copyDir copies a directory tree, keeping permissions and symlinks.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm())
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(link, target)
		default:
			return copyFile(path, target, info.Mode().Perm())
		}
	})
}

// installIOSFramework builds (once) and copies SDL3.framework into ios/Frameworks.
func installIOSFramework(dir string, cfg config, tools iosTools, platform iosPlatform, stdout io.Writer) error {
	fw, err := sdlIOSFramework(platform, stdout)
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, "ios", "Frameworks", "SDL3.framework")
	if isFile(filepath.Join(dst, "SDL3")) && isFile(filepath.Join(dst, "Info.plist")) {
		return nil
	}
	_ = os.RemoveAll(dst)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return copyDir(fw, dst)
}

// buildIOSApp runs xcodebuild for the generated project.
func buildIOSApp(dir string, cfg config, tools iosTools, platform iosPlatform, project iosProject, stdout, stderr io.Writer) error {
	configuration := "Debug"
	if platform == iosPlatformDevice {
		configuration = "Release"
	}
	buildDir := filepath.Join(project.Dir, "build")
	args := []string{
		"-project", filepath.Join(project.Dir, "Goi.xcodeproj"),
		"-target", project.Target,
		"-configuration", configuration,
		"-sdk", platform.sdk(),
		"-arch", "arm64",
		"CONFIGURATION_BUILD_DIR=" + filepath.Join(buildDir, "Products"),
		"SYMROOT=" + filepath.Join(buildDir, "Sym"),
		"OBJROOT=" + filepath.Join(buildDir, "Obj"),
		"IPHONEOS_DEPLOYMENT_TARGET=" + project.Config.DeploymentTarget,
		"MARKETING_VERSION=" + iosMarketingVersion(cfg),
		"CURRENT_PROJECT_VERSION=" + fmt.Sprintf("%d", project.Config.BundleVersion),
		"build",
	}
	if platform == iosPlatformSimulator {
		// An ad-hoc signature is what gives the simulator app a keychain
		// identity; an unsigned bundle gets errSecMissingEntitlement (-34018).
		args = append(args, "CODE_SIGN_IDENTITY=-", "CODE_SIGNING_REQUIRED=YES", "CODE_SIGNING_ALLOWED=YES")
	} else {
		if project.Config.Team != "" {
			args = append(args, "DEVELOPMENT_TEAM="+project.Config.Team)
		}
	}
	cmd := exec.Command("xcodebuild", args...)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = io.MultiWriter(stdout, &buf)
	cmd.Stderr = io.MultiWriter(stderr, &buf)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("xcodebuild: %w\n%s", err, tailLines(buf.String(), 30))
	}
	return nil
}

func iosMarketingVersion(cfg config) string {
	v := strings.TrimSpace(cfg.Version)
	if v == "" {
		return "1.0"
	}
	return v
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
