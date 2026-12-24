//go:build !js && !wasip1

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// iosMinVersion is SDL3's minimum and Xcode 27's oldest supported deployment
// target. A project can raise it with ios.deploymentTarget.
const iosMinVersion = "15.0"

// iosTools is what an iOS build finds on a Mac: Xcode's command line tools,
// the iOS device and simulator SDKs and the simulator runtime.
type iosTools struct {
	xcodebuild string
	xcrun      string
	simctl     string
	deviceSDK  string
	simSDK     string
	version    string
}

// iosRunOptions selects what goi run -d ios drives. Simulator is the default;
// Device is reserved for a plugged-in phone and requires signing.
type iosRunOptions struct {
	Device    string
	DeviceRun bool
}

// detectIOSTools finds Xcode and the SDKs goi needs. The error names the one
// missing piece so doctor and run can show it directly.
func detectIOSTools() (iosTools, error) {
	if runtime.GOOS != "darwin" {
		return iosTools{}, errors.New("ios builds need macOS with Xcode")
	}
	t := iosTools{}
	run := func(name string, args ...string) (string, error) {
		out, err := exec.Command(name, args...).Output()
		return strings.TrimSpace(string(out)), err
	}
	version, err := run("xcodebuild", "-version")
	if err != nil {
		return t, errors.New("xcodebuild not found: install Xcode and run sudo xcode-select --switch /Applications/Xcode.app/Contents/Developer")
	}
	t.version = strings.ReplaceAll(version, "\n", " ")
	t.xcodebuild, _ = exec.LookPath("xcodebuild")
	t.xcrun, _ = exec.LookPath("xcrun")
	if t.xcrun == "" {
		return t, errors.New("xcrun: install Xcode's command line tools")
	}
	t.simctl, err = run("xcrun", "--find", "simctl")
	if err != nil {
		return t, errors.New("xcrun simctl: install the iOS Simulator runtime (xcodebuild -downloadPlatform iOS)")
	}
	t.deviceSDK, err = run("xcrun", "--sdk", "iphoneos", "--show-sdk-path")
	if err != nil || !isDir(t.deviceSDK) {
		return t, errors.New("the iOS SDK (iphoneos): open Xcode once so it installs its components")
	}
	t.simSDK, err = run("xcrun", "--sdk", "iphonesimulator", "--show-sdk-path")
	if err != nil || !isDir(t.simSDK) {
		return t, errors.New("the iOS Simulator SDK (iphonesimulator): install it from Xcode Settings > Components")
	}
	return t, nil
}

// iosSimulator is one available simulator device from simctl.
type iosSimulator struct {
	UDID  string
	Name  string
	State string
}

// listIOSToolsSimulators asks simctl for the available devices. The JSON is
// grouped by runtime identifier, which is the order simctl prints them in.
func listIOSToolsSimulators() ([]iosSimulator, error) {
	out, err := exec.Command("xcrun", "simctl", "list", "devices", "available", "-j").Output()
	if err != nil {
		return nil, fmt.Errorf("xcrun simctl list: %w", err)
	}
	var raw struct {
		Devices map[string][]struct {
			UDID        string `json:"udid"`
			Name        string `json:"name"`
			State       string `json:"state"`
			IsAvailable bool   `json:"isAvailable"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("xcrun simctl list: %w", err)
	}
	var list []iosSimulator
	// Sorted runtime keys keep the choice deterministic.
	keys := make([]string, 0, len(raw.Devices))
	for k := range raw.Devices {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	for _, k := range keys {
		for _, d := range raw.Devices[k] {
			if !d.IsAvailable || d.UDID == "" {
				continue
			}
			list = append(list, iosSimulator{UDID: d.UDID, Name: d.Name, State: d.State})
		}
	}
	return list, nil
}

// chooseIOSSimulator picks the simulator goi run drives: a requested name or
// UDID, else a booted iPhone, else the newest available iPhone, else any iPad.
func chooseIOSSimulator(device string) (iosSimulator, error) {
	list, err := listIOSToolsSimulators()
	if err != nil {
		return iosSimulator{}, err
	}
	if len(list) == 0 {
		return iosSimulator{}, errors.New("no iOS Simulator devices are installed; add one in Xcode > Window > Devices and Simulators, or run xcodebuild -downloadPlatform iOS")
	}
	if device != "" {
		for _, d := range list {
			if d.UDID == device || strings.EqualFold(d.Name, device) || strings.EqualFold(strings.ReplaceAll(d.Name, " ", "-"), device) {
				return d, nil
			}
		}
		return iosSimulator{}, fmt.Errorf("no iOS Simulator named %q; available: %s", device, iosSimulatorNames(list))
	}
	for _, d := range list {
		if d.State == "Booted" && strings.HasPrefix(d.Name, "iPhone") {
			return d, nil
		}
	}
	for _, d := range list {
		if strings.HasPrefix(d.Name, "iPhone") {
			return d, nil
		}
	}
	return list[0], nil
}

func iosSimulatorNames(list []iosSimulator) string {
	names := make([]string, 0, len(list))
	for _, d := range list {
		names = append(names, d.Name)
	}
	return strings.Join(names, ", ")
}

// iosBundleID turns goi.yaml's id into a bundle identifier Xcode accepts.
func iosBundleID(cfg config) string {
	id := strings.TrimSpace(cfg.ID)
	if id == "" {
		id = "com.example." + strings.ToLower(strings.TrimSpace(cfg.Name))
	}
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	id = strings.Trim(b.String(), ".")
	if id == "" {
		id = "com.example.app"
	}
	return id
}

// runIOSProject is goi run -d ios. It builds the Go archive and the Xcode
// project, installs the app on a simulator, streams its output and watches the
// project: a design edit reloads in place, a Go edit rebuilds and relaunches.
func runIOSProject(dir string, opts iosRunOptions, stdout, stderr io.Writer) error {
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
	if runtime.GOOS != "darwin" {
		return errors.New("goi run -d ios needs macOS with Xcode")
	}
	tools, err := detectIOSTools()
	if err != nil {
		return err
	}
	flags, err := resolveFlags(dir, cfg.Assets, cfg.RunFlags)
	if err != nil {
		return err
	}
	if opts.DeviceRun {
		return errors.New("goi run -d ios --ios-device device needs a physical iPhone signed into Xcode; the simulator is the default when no ios-device is chosen")
	}
	sim, err := chooseIOSSimulator(opts.Device)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "goi: simulator %s (%s)\n", sim.Name, sim.UDID)
	project, err := ensureIOSProject(dir, cfg)
	if err != nil {
		return err
	}
	if err := ensureIOSResources(dir, cfg, project); err != nil {
		return err
	}

	var launched *exec.Cmd
	var launchMu = make(chan struct{}, 1)
	launchMu <- struct{}{}
	stopApp := func() {
		<-launchMu
		if launched != nil && launched.Process != nil {
			_ = exec.Command("xcrun", "simctl", "terminate", sim.UDID, project.BundleID).Run()
			_ = launched.Process.Kill()
			_, _ = launched.Process.Wait()
			launched = nil
		}
		launchMu <- struct{}{}
	}
	defer stopApp()

	build := func() error {
		if err := buildIOSGoArchive(dir, cfg, flags, tools, iosPlatformSimulator, true, stdout, stderr); err != nil {
			return err
		}
		if err := installIOSFramework(dir, cfg, tools, iosPlatformSimulator, stdout); err != nil {
			return err
		}
		return buildIOSApp(dir, cfg, tools, iosPlatformSimulator, project, stdout, stderr)
	}
	install := func() error {
		return installIOSSimulatorApp(sim, project.appPath(iosPlatformSimulator))
	}
	launch := func() error {
		stopApp()
		<-launchMu
		assetsAbs, err := filepath.Abs(resolvePath(dir, cfg.Assets))
		if err != nil {
			launchMu <- struct{}{}
			return err
		}
		cmd := exec.Command("xcrun", "simctl", "launch", "--console-pty", sim.UDID, project.BundleID)
		env := append(os.Environ(),
			"SIMCTL_CHILD_GOI_DEBUG=TRUE",
			"SIMCTL_CHILD_GOI_DEV_ASSETS="+assetsAbs,
			"SIMCTL_CHILD_GOI_DEV_LOG=1",
		)
		cmd.Env = env
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Start(); err != nil {
			launchMu <- struct{}{}
			return fmt.Errorf("launch %s: %w", project.BundleID, err)
		}
		launched = cmd
		launchMu <- struct{}{}
		go func(c *exec.Cmd) {
			_ = c.Wait()
		}(cmd)
		return nil
	}

	if err := build(); err != nil {
		return err
	}
	if err := install(); err != nil {
		return err
	}
	if err := launch(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "goi: watching for changes; Ctrl-C to stop")

	err = watchIOSProject(dir, cfg, stdout, stderr, func(goChanged bool) error {
		if !goChanged {
			return nil
		}
		fmt.Fprintln(stdout, "goi: Go changed, rebuilding")
		if err := build(); err != nil {
			return err
		}
		if err := install(); err != nil {
			return err
		}
		return launch()
	})
	stopApp()
	return err
}

// installIOSSimulatorApp boots sim when it is not running and installs app.
func installIOSSimulatorApp(sim iosSimulator, app string) error {
	if sim.State != "Booted" {
		if out, err := exec.Command("xcrun", "simctl", "boot", sim.UDID).CombinedOutput(); err != nil {
			msg := strings.TrimSpace(string(out))
			if !strings.Contains(msg, "already booted") {
				return fmt.Errorf("boot simulator %s: %w: %s", sim.Name, err, msg)
			}
		}
		_ = exec.Command("xcrun", "simctl", "bootstatus", sim.UDID, "-b").Run()
	}
	if out, err := exec.Command("xcrun", "simctl", "install", sim.UDID, app).CombinedOutput(); err != nil {
		return fmt.Errorf("install on %s: %w: %s", sim.Name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// watchIOSProject calls changed when files change. It uses the same snapshot
// and debounce as the Android watcher; the app's own fsnotify reload handles
// design edits in place when it can watch the assets directory.
func watchIOSProject(dir string, cfg config, stdout, stderr io.Writer, changed func(goChanged bool) error) error {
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
		goChanged, _ := androidDiff(seen, next)
		seen = next
		if !goChanged {
			continue
		}
		if err := changed(goChanged); err != nil {
			fmt.Fprintf(stderr, "goi: %v\n", err)
		}
	}
}
