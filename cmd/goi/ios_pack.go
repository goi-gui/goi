//go:build !js && !wasip1

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// packIOSProject builds a simulator .app or, with a signing identity and a
// connected device, a device .ipa. The simulator path is fully functional
// without an Apple Developer account; signing errors on the device path name
// what Xcode needs.
func packIOSProject(dir string, opts packOptions, stdout, stderr io.Writer) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("packaging for iOS needs macOS with Xcode")
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return "", err
	}
	if cfg.Name == "" {
		return "", errors.New("goi.yaml has no name; add name: myapp")
	}
	version := strings.TrimSpace(opts.Version)
	if version != "" {
		cfg.Version = version
	}
	if version == "" {
		version = iosMarketingVersion(cfg)
	}
	tools, err := detectIOSTools()
	if err != nil {
		return "", err
	}
	platform := iosPlatformSimulator
	if strings.EqualFold(opts.Arch, "device") || strings.EqualFold(opts.OS, "ios-device") {
		platform = iosPlatformDevice
	}
	flags, err := resolveFlags(dir, cfg.Assets, cfg.BuildFlags)
	if err != nil {
		return "", err
	}
	project, err := ensureIOSProject(dir, cfg)
	if err != nil {
		return "", err
	}
	if err := ensureIOSResources(dir, cfg, project); err != nil {
		return "", err
	}
	if err := buildIOSGoArchive(dir, cfg, flags, tools, platform, false, stdout, stderr); err != nil {
		return "", err
	}
	if err := installIOSFramework(dir, cfg, tools, platform, stdout); err != nil {
		return "", err
	}
	if err := buildIOSApp(dir, cfg, tools, platform, project, stdout, stderr); err != nil {
		return "", err
	}
	app := project.appPath(platform)
	if platform == iosPlatformSimulator {
		outDir := filepath.Join(dir, "dist", "ios-arm64")
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return "", err
		}
		out := filepath.Join(outDir, cfg.Name+".app")
		_ = os.RemoveAll(out)
		if err := copyDir(app, out); err != nil {
			return "", err
		}
		return out, nil
	}
	// A device archive needs signing. This path is kept behind explicit arch
	// selection because a physical device is required to verify the result.
	outDir := filepath.Join(dir, "dist", "ios-arm64")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	archive := filepath.Join(project.Dir, "build", cfg.Name+".xcarchive")
	args := []string{
		"-project", filepath.Join(project.Dir, "Goi.xcodeproj"),
		"-target", project.Target,
		"-configuration", "Release",
		"-sdk", "iphoneos",
		"-archivePath", archive,
		"archive",
	}
	if project.Config.Team != "" {
		args = append(args, "DEVELOPMENT_TEAM="+project.Config.Team)
	}
	cmd := exec.Command("xcodebuild", args...)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("xcodebuild archive: %w (device .ipa needs an Apple Developer team and a provisioning profile)", err)
	}
	exportDir := filepath.Join(project.Dir, "build", "export")
	_ = os.RemoveAll(exportDir)
	plist := filepath.Join(project.Dir, "build", "ExportOptions.plist")
	if err := os.WriteFile(plist, []byte(iosExportOptions(project.BundleID, project.Config.Team)), 0o644); err != nil {
		return "", err
	}
	export := exec.Command("xcodebuild", "-exportArchive", "-archivePath", archive,
		"-exportPath", exportDir, "-exportOptionsPlist", plist)
	export.Dir = dir
	export.Stdout = stdout
	export.Stderr = stderr
	if err := export.Run(); err != nil {
		return "", fmt.Errorf("xcodebuild export .ipa: %w", err)
	}
	entries, err := os.ReadDir(exportDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".ipa") {
			out := filepath.Join(outDir, cfg.Name+"-"+version+".ipa")
			_ = os.Remove(out)
			return out, copyFile(filepath.Join(exportDir, e.Name()), out, 0o644)
		}
	}
	return "", errors.New("xcodebuild produced no .ipa")
}

// iosExportOptions is the plist xcodebuild -exportArchive reads. Method
// development is what a local device install needs.
func iosExportOptions(bundleID, team string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>method</key>
	<string>development</string>
	<key>signingStyle</key>
	<string>automatic</string>
	<key>stripSwiftSymbols</key>
	<true/>
	<key>compileBitcode</key>
	<false/>
</dict>
</plist>
`
}
