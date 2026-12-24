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

	"github.com/spf13/cobra"
)

// installOptions is everything goi install reads from the command line.
type installOptions struct {
	Device    string
	IOSDevice string
}

func newInstallCmd(goRun runFunc) *cobra.Command {
	opts := installOptions{}
	cmd := &cobra.Command{
		Use:   "install",
		Short: "build and install the app for the current user",
		Long: "Build the app here and install it for the current user, without an installer prompt:\n\n" +
			"  linux    ~/.local/bin/<name>, SDL3, a desktop entry and an icon\n" +
			"  darwin   ~/Applications/<name>.app\n" +
			"  windows  the per-user installer, run silently\n" +
			"  android  a debug APK on the connected phone over adb (-d android)\n" +
			"  ios      the app on the iOS Simulator (-d ios, macOS with Xcode)\n\n" +
			"Nothing is launched after installing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return installProject(".", opts, goRun, execPackTool, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	f := cmd.Flags()
	f.StringVarP(&opts.Device, "device", "d", "", "install on a device instead of here (android, ios)")
	f.StringVar(&opts.IOSDevice, "ios-device", "", "iOS Simulator name or UDID (default first iPhone)")
	return cmd
}

// installProject builds and installs for the host, or for a phone with -d.
func installProject(dir string, opts installOptions, goRun runFunc, runTool packExecFunc, stdout, stderr io.Writer) error {
	switch opts.Device {
	case "":
	case "android":
		return installAndroidProject(dir, stdout, stderr)
	case "ios", "iossim", "iossimulator":
		return installIOSProject(dir, opts.IOSDevice, stdout, stderr)
	default:
		return fmt.Errorf("goi install -d %s: only android and ios are supported", opts.Device)
	}
	switch runtime.GOOS {
	case "linux":
		return installLinux(dir, goRun, stdout, stderr)
	case "darwin":
		return installDarwin(dir, goRun, runTool, stdout, stderr)
	case "windows":
		return installWindows(dir, goRun, runTool, stdout, stderr)
	default:
		return fmt.Errorf("goi install is not supported on %s", runtime.GOOS)
	}
}

// installDirs are the XDG directories a per-user install writes.
type installDirs struct {
	Bin          string
	Lib          string
	Applications string
	Icons        string
}

func userInstallDirs() (installDirs, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return installDirs{}, err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	return installDirs{
		Bin:          filepath.Join(home, ".local", "bin"),
		Lib:          filepath.Join(home, ".local", "lib"),
		Applications: filepath.Join(data, "applications"),
		Icons:        filepath.Join(data, "icons", "hicolor", "256x256", "apps"),
	}, nil
}

// installLinux builds the binary and installs it below ~/.local. SDL3 sits
// next to the binary, where the runtime loader looks for it, and ~/.local/bin
// holds a symlink to it.
func installLinux(dir string, goRun runFunc, stdout, stderr io.Writer) error {
	cfg, err := loadConfig(dir)
	if err != nil {
		return err
	}
	if err := checkPackIdentity(cfg); err != nil {
		return err
	}
	icon, err := resolvePackIcon(dir, cfg, "", stderr)
	if err != nil {
		return err
	}
	sdl, err := resolvePackSDL(packOptions{OS: "linux", Arch: runtime.GOARCH}, stdout)
	if err != nil {
		return err
	}
	binary, err := buildProject(dir, "linux", runtime.GOARCH, goRun, stdout, stderr)
	if err != nil {
		return err
	}
	return installLinuxFiles(cfg, binary, icon, sdl, stdout, stderr)
}

func installLinuxFiles(cfg config, binary, icon, sdl string, stdout, stderr io.Writer) error {
	dirs, err := userInstallDirs()
	if err != nil {
		return err
	}
	appDir := filepath.Join(dirs.Lib, cfg.Name)
	link := filepath.Join(dirs.Bin, cfg.Name)
	if err := replaceFile(binary, filepath.Join(appDir, cfg.Name), 0o755); err != nil {
		return err
	}
	if sdl != "" {
		real, err := filepath.EvalSymlinks(sdl)
		if err != nil {
			return err
		}
		if err := replaceFile(real, filepath.Join(appDir, "libSDL3.so.0"), 0o644); err != nil {
			return err
		}
		if err := writeSDLLicense(filepath.Join(appDir, "SDL3-LICENSE.txt")); err != nil {
			return err
		}
	}
	if err := replaceSymlink(filepath.Join(appDir, cfg.Name), link); err != nil {
		return err
	}
	if err := replaceFile(icon, filepath.Join(dirs.Icons, cfg.ID+".png"), 0o644); err != nil {
		return err
	}
	desktop := linuxDesktopEntry(cfg, link)
	if err := os.MkdirAll(dirs.Applications, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dirs.Applications, "."+cfg.ID+".desktop.tmp")
	if err := os.WriteFile(tmp, []byte(desktop), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dirs.Applications, cfg.ID+".desktop")); err != nil {
		os.Remove(tmp)
		return err
	}
	refreshDesktopCaches(dirs)
	if !pathHasDir(dirs.Bin) {
		fmt.Fprintf(stderr, "goi: warning: %s is not in PATH; add it to run %s by name\n", dirs.Bin, cfg.Name)
	}
	fmt.Fprintf(stdout, "goi: installed %s to %s\n", cfg.Name, link)
	return nil
}

// linuxDesktopEntry is the menu entry the desktop environment reads.
func linuxDesktopEntry(cfg config, exec string) string {
	return fmt.Sprintf("[Desktop Entry]\nType=Application\nName=%s\nExec=%s\nIcon=%s\nTerminal=false\nCategories=Utility;\n",
		cfg.Name, desktopExec(exec), cfg.ID)
}

// desktopExec quotes a path for the Exec key: the spec reserves backslash,
// quote, backtick and dollar even inside double quotes.
func desktopExec(path string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", "\\$")
	return `"` + r.Replace(path) + `"`
}

// replaceFile copies src to dst through a temp file, so an interrupted install
// leaves no half-written file, and sets perm before the rename.
func replaceFile(src, dst string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+"-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	f.Close()
	if err := copyFile(src, tmp, perm); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// replaceSymlink points link at target, replacing whatever was there.
func replaceSymlink(target, link string) error {
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	tmp := link + ".tmp"
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, link); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// refreshDesktopCaches updates the menu and icon caches when the desktop's
// tools are present; a missing tool is normal on minimal systems.
func refreshDesktopCaches(dirs installDirs) {
	if p, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command(p, dirs.Applications).Run()
	}
	if p, err := exec.LookPath("gtk-update-icon-cache"); err == nil {
		hicolor := filepath.Dir(filepath.Dir(dirs.Icons))
		_ = exec.Command(p, "-q", "-t", hicolor).Run()
	}
}

func pathHasDir(dir string) bool {
	want := filepath.Clean(dir)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p != "" && filepath.Clean(p) == want {
			return true
		}
	}
	return false
}

func installDarwin(dir string, goRun runFunc, runTool packExecFunc, stdout, stderr io.Writer) error {
	out, err := packProject(dir, packOptions{OS: "darwin", Arch: runtime.GOARCH}, goRun, runTool, stdout, stderr)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return err
	}
	return installDarwinBundle(cfg, out, stdout)
}

func installDarwinBundle(cfg config, app string, stdout io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dst := filepath.Join(home, "Applications", cfg.Name+".app")
	if err := syncDir(app, dst); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "goi: installed %s to %s\n", cfg.Name, dst)
	return nil
}

func installWindows(dir string, goRun runFunc, runTool packExecFunc, stdout, stderr io.Writer) error {
	setup, err := packProject(dir, packOptions{OS: "windows", Arch: runtime.GOARCH}, goRun, runTool, stdout, stderr)
	if err != nil {
		return err
	}
	return installWindowsPackage(setup, runTool, stdout, stderr)
}

// installWindowsPackage runs the per-user NSIS installer silently; its script
// already installs below %LOCALAPPDATA% and registers the shortcuts.
func installWindowsPackage(setup string, runTool packExecFunc, stdout, stderr io.Writer) error {
	if err := runTool(setup, []string{"/S"}, os.Environ(), stdout, stderr); err != nil {
		return fmt.Errorf("installer: %w", err)
	}
	fmt.Fprintln(stdout, "goi: installer finished")
	return nil
}

// installAndroidProject builds a production-style debug-signed APK for the
// connected phone's ABI and installs it; it does not launch or watch.
func installAndroidProject(dir string, stdout, stderr io.Writer) error {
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
	flags, err := resolveFlags(dir, cfg.Assets, cfg.BuildFlags)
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
	if err := buildAndroidLibraryWith(dir, cfg, flags, tools, target, false, true, stdout, stderr); err != nil {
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
	fmt.Fprintf(stdout, "goi: installed %s on %s\n", cfg.Name, device.Model)
	return nil
}

// installIOSProject builds the simulator app and installs it; the physical
// device path needs signing and stays with goi pack.
func installIOSProject(dir, simDevice string, stdout, stderr io.Writer) error {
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
		return errors.New("goi install -d ios needs macOS with Xcode")
	}
	tools, err := detectIOSTools()
	if err != nil {
		return err
	}
	flags, err := resolveFlags(dir, cfg.Assets, cfg.BuildFlags)
	if err != nil {
		return err
	}
	sim, err := chooseIOSSimulator(simDevice)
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
	if err := buildIOSGoArchive(dir, cfg, flags, tools, iosPlatformSimulator, false, stdout, stderr); err != nil {
		return err
	}
	if err := installIOSFramework(dir, cfg, tools, iosPlatformSimulator, stdout); err != nil {
		return err
	}
	if err := buildIOSApp(dir, cfg, tools, iosPlatformSimulator, project, stdout, stderr); err != nil {
		return err
	}
	if err := installIOSSimulatorApp(sim, project.appPath(iosPlatformSimulator)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "goi: installed %s on %s\n", cfg.Name, sim.Name)
	return nil
}
