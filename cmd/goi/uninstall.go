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

	"github.com/spf13/cobra"
)

// uninstallOptions is everything goi uninstall reads from the command line.
type uninstallOptions struct {
	Device    string
	IOSDevice string
}

func newUninstallCmd() *cobra.Command {
	opts := uninstallOptions{}
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "remove the app installed for the current user",
		Long: "Remove what goi install wrote for this project:\n\n" +
			"  linux    the ~/.local symlink, files, desktop entry and icon\n" +
			"  darwin   ~/Applications/<name>.app\n" +
			"  windows  the per-user uninstaller, run silently\n" +
			"  android  the app from the connected phone over adb (-d android)\n" +
			"  ios      the app from the iOS Simulator (-d ios, macOS with Xcode)\n\n" +
			"Run it from the project directory, because goi.yaml names what to remove.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return uninstallProject(".", opts, execPackTool, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	f := cmd.Flags()
	f.StringVarP(&opts.Device, "device", "d", "", "uninstall from a device instead of here (android, ios)")
	f.StringVar(&opts.IOSDevice, "ios-device", "", "iOS Simulator name or UDID (default first iPhone)")
	return cmd
}

func uninstallProject(dir string, opts uninstallOptions, runTool packExecFunc, stdout, stderr io.Writer) error {
	switch opts.Device {
	case "":
	case "android":
		return uninstallAndroidProject(dir, stdout, stderr)
	case "ios", "iossim", "iossimulator":
		return uninstallIOSProject(dir, opts.IOSDevice, stdout)
	default:
		return fmt.Errorf("goi uninstall -d %s: only android and ios are supported", opts.Device)
	}
	switch runtime.GOOS {
	case "linux":
		cfg, err := loadUninstallConfig(dir)
		if err != nil {
			return err
		}
		return uninstallLinuxFiles(cfg, stdout)
	case "darwin":
		cfg, err := loadUninstallConfig(dir)
		if err != nil {
			return err
		}
		return uninstallDarwinBundle(cfg, stdout)
	case "windows":
		cfg, err := loadUninstallConfig(dir)
		if err != nil {
			return err
		}
		return uninstallWindows(cfg, runTool, stdout, stderr)
	default:
		return fmt.Errorf("goi uninstall is not supported on %s", runtime.GOOS)
	}
}

// loadUninstallConfig validates the name and id before they become paths or
// package names to delete.
func loadUninstallConfig(dir string) (config, error) {
	cfg, err := loadConfig(dir)
	if err != nil {
		return config{}, err
	}
	if err := checkPackIdentity(cfg); err != nil {
		return config{}, err
	}
	return cfg, nil
}

func uninstallLinuxFiles(cfg config, stdout io.Writer) error {
	dirs, err := userInstallDirs()
	if err != nil {
		return err
	}
	paths := []string{
		filepath.Join(dirs.Bin, cfg.Name),
		filepath.Join(dirs.Lib, cfg.Name),
		filepath.Join(dirs.Applications, cfg.ID+".desktop"),
		filepath.Join(dirs.Icons, cfg.ID+".png"),
	}
	removed := false
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		if err := os.RemoveAll(p); err != nil {
			return err
		}
		removed = true
	}
	if !removed {
		fmt.Fprintf(stdout, "goi: %s is not installed\n", cfg.Name)
		return nil
	}
	refreshDesktopCaches(dirs)
	fmt.Fprintf(stdout, "goi: uninstalled %s\n", cfg.Name)
	return nil
}

func uninstallDarwinBundle(cfg config, stdout io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dst := filepath.Join(home, "Applications", cfg.Name+".app")
	if _, err := os.Stat(dst); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stdout, "goi: %s is not installed\n", cfg.Name)
			return nil
		}
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "goi: uninstalled %s\n", cfg.Name)
	return nil
}

func uninstallWindows(cfg config, runTool packExecFunc, stdout, stderr io.Writer) error {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		base = filepath.Join(home, "AppData", "Local")
	}
	uninstaller := filepath.Join(base, "Programs", cfg.Name, "uninstall.exe")
	if !isFile(uninstaller) {
		fmt.Fprintf(stdout, "goi: %s is not installed\n", cfg.Name)
		return nil
	}
	if err := runTool(uninstaller, []string{"/S"}, os.Environ(), stdout, stderr); err != nil {
		return fmt.Errorf("uninstaller: %w", err)
	}
	fmt.Fprintf(stdout, "goi: uninstalled %s\n", cfg.Name)
	return nil
}

func uninstallAndroidProject(dir string, stdout, stderr io.Writer) error {
	cfg, err := loadUninstallConfig(dir)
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
	if err := adbRun(stdout, tools, device, "uninstall", cfg.ID); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "goi: uninstalled %s from %s\n", cfg.Name, device.Model)
	return nil
}

func uninstallIOSProject(dir, simDevice string, stdout io.Writer) error {
	cfg, err := loadUninstallConfig(dir)
	if err != nil {
		return err
	}
	if runtime.GOOS != "darwin" {
		return errors.New("goi uninstall -d ios needs macOS with Xcode")
	}
	sim, err := chooseIOSSimulator(simDevice)
	if err != nil {
		return err
	}
	if out, err := exec.Command("xcrun", "simctl", "uninstall", sim.UDID, iosBundleID(cfg)).CombinedOutput(); err != nil {
		return fmt.Errorf("uninstall from %s: %w: %s", sim.Name, err, string(out))
	}
	fmt.Fprintf(stdout, "goi: uninstalled %s from %s\n", cfg.Name, sim.Name)
	return nil
}
