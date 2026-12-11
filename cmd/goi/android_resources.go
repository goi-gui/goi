//go:build !js && !wasip1

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// androidDensitySizes are the launcher icon sizes Android asks for, one per
// density bucket, in device pixels.
var androidDensitySizes = map[string]int{
	"mdpi":    48,
	"hdpi":    72,
	"xhdpi":   96,
	"xxhdpi":  144,
	"xxxhdpi": 192,
}

// ensureAndroidResources fills in what a phone needs from the design rather than
// the Go code: the launcher icon and a window background that matches the
// scheme, so the moment between the system splash and the first WebGPU frame is
// the app's own colour instead of black. Everything here is written only when
// missing, so a project that tuned its resources keeps them.
func ensureAndroidResources(dir string, cfg config, project androidProject) error {
	res := filepath.Join(project.dir, "app", "src", "main", "res")
	if err := writeAndroidIcons(dir, cfg, res); err != nil {
		return err
	}
	files := androidResourceFiles()
	for name, content := range files {
		full := filepath.Join(res, filepath.FromSlash(name))
		if isFile(full) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return patchAndroidManifest(filepath.Join(project.dir, "app", "src", "main", "AndroidManifest.xml"))
}

// writeAndroidIcons writes one PNG per density from the design's icon. A project
// without one gets the goi mark that goi init writes, so an app never falls back
// to the Android robot.
func writeAndroidIcons(dir string, cfg config, res string) error {
	icon := ""
	if p, err := resolvePackIcon(dir, cfg, "", io.Discard); err == nil {
		icon = p
	}
	var img image.Image
	if icon != "" {
		f, err := os.Open(icon)
		if err != nil {
			return err
		}
		decoded, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", icon, err)
		}
		img = decoded
	} else {
		decoded, _, err := image.Decode(bytes.NewReader(initIconPNG))
		if err != nil {
			return err
		}
		img = decoded
	}
	for density, size := range androidDensitySizes {
		path := filepath.Join(res, "mipmap-"+density, "ic_launcher.png")
		if isFile(path) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		dst := image.NewRGBA(image.Rect(0, 0, size, size))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Over, nil)
		out, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := png.Encode(out, dst); err != nil {
			out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
	}
	return nil
}

// androidResourceFiles are the colours and styles the generated theme needs.
// The background is the framework's own surface role in both schemes, so the
// window looks like the app before the app has drawn anything.
func androidResourceFiles() map[string]string {
	colors := func(surface string) string {
		return `<?xml version="1.0" encoding="utf-8"?>
<resources>
    <!-- The framework's surface role: the window is this colour until the first
         frame, in the scheme Android reports. -->
    <color name="goi_background">` + surface + `</color>
</resources>
`
	}
	styles := func(parent string) string {
		return `<?xml version="1.0" encoding="utf-8"?>
<resources>
    <style name="GoiThemeBase" parent="` + parent + `">
        <item name="android:windowBackground">@color/goi_background</item>
        <item name="android:colorBackground">@color/goi_background</item>
        <item name="android:statusBarColor">@android:color/transparent</item>
        <item name="android:navigationBarColor">@android:color/transparent</item>
        <item name="android:windowDrawsSystemBarBackgrounds">true</item>
    </style>
    <style name="GoiTheme" parent="GoiThemeBase" />
</resources>
`
	}
	return map[string]string{
		// goi's default M3 schemes: light surface #FEF7FF, dark #141218.
		"values/colors.xml":       colors("#FEF7FF"),
		"values-night/colors.xml": colors("#141218"),
		"values/styles.xml":       styles("@android:style/Theme.Material.Light.NoActionBar"),
		"values-night/styles.xml": styles("@android:style/Theme.Material.NoActionBar"),
		// Android 12 puts the launcher icon on the splash screen; the theme it
		// hands over to is the one above.
		"values-v31/styles.xml": `<?xml version="1.0" encoding="utf-8"?>
<resources>
    <style name="GoiTheme" parent="GoiThemeBase">
        <item name="android:windowSplashScreenBackground">@color/goi_background</item>
        <item name="android:windowSplashScreenAnimatedIcon">@mipmap/ic_launcher</item>
    </style>
</resources>
`,
	}
}

// patchAndroidManifest points the generated activity at the GoiTheme and gives
// the app its icon. A manifest that already says something else is left alone.
func patchAndroidManifest(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(b)
	patched := strings.ReplaceAll(text,
		`android:theme="@android:style/Theme.NoTitleBar.Fullscreen"`,
		`android:theme="@style/GoiTheme"`)
	if !strings.Contains(patched, "android:icon=") {
		patched = strings.Replace(patched, "<application",
			"<application\n        android:icon=\"@mipmap/ic_launcher\"\n        android:roundIcon=\"@mipmap/ic_launcher\"", 1)
	}
	if patched == text {
		return nil
	}
	return os.WriteFile(path, []byte(patched), 0o644)
}
