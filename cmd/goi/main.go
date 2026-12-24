//go:build !js && !wasip1

// Command goi starts, runs, builds and checks goi projects.
//
//	goi init --name myapp --id com.example.myapp --module example.com/myapp
//	goi run
//	goi serve
//	goi build
//	goi pack
//	goi install
//
// init prompts for the values a flag did not give, then writes a module, a
// cmd/main.go, a goi.yaml and an assets/ui/Main.goi holding the hello example:
// the goi logo above a greeting. run
// runs the entrypoint package with hot reload on, reading the build flags from
// goi.yaml. serve builds the browser target and streams design edits into the
// open page. build writes dist/<os>-<arch>/<name> from that package with hot
// reload off. All three always add nofakecgo and set CGO_ENABLED=0.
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
	"unicode"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const mainSource = `package main

import (
	"fmt"
	"os"

	"github.com/goi-gui/goi/ui"
)

func main() {
	app, err := ui.NewApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer app.Close()

	window, err := app.LoadWindow("ui/Main.goi")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	err = window.Bind(func(w *ui.Window) error {
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	err = app.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`

const designSource = `Window {
	title:  "Hello"
	width:  640
	height: 400
	theme:  app.systemMode

	Column {
		width:          100%
		height:         100%
		crossAxisAlign: center
		mainAxisAlign:  center
		gap:            20

		SVG {
			src:    "goi://images/goi.svg"
			width:  100
			height: 100
		}

		Text {
			text: "Hello, World!"
		}
	}
}
`

// logoSVG is the mark the generated hello window shows, the same one the hello
// example uses.
const logoSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512" role="img" aria-label="GOI logo">
  <title>GOI</title>
  <rect x="24" y="24" width="464" height="464" rx="104" fill="#F5EFE1"/>
  <rect x="72" y="72" width="108" height="368" rx="20" fill="#1C1B2F"/>
  <rect x="196" y="72" width="244" height="104" rx="20" fill="#1C1B2F"/>
  <rect x="196" y="192" width="132" height="108" rx="20" fill="#00ADD8"/>
  <rect x="344" y="192" width="96" height="248" rx="20" fill="#00ADD8"/>
  <rect x="196" y="316" width="132" height="124" rx="20" fill="#1C1B2F"/>
</svg>
`

// initOptions are the values goi init needs. A flag fills one; whatever is
// empty is asked for in the terminal.
type initOptions struct {
	Name   string
	ID     string
	Module string
	Assets string
	// Git initializes a repository; the prompt defaults it to No.
	Git bool
	// Overwrite allows the scaffold to replace files and skips the directory
	// prompt when -w is given.
	Overwrite bool
	// AskGit and AskOverwrite are set by the command for the values a flag did
	// not settle; tests can leave them false.
	AskGit       bool
	AskOverwrite bool
}

// configSource writes goi.yaml. The name and id lead because they name the app;
// buildFlags, assets and entrypoint follow the settings they belong to.
func configSource(o initOptions) string {
	return "# Application name, id and icon, used by goi build and packaging.\n" +
		"name: " + yamlScalar(o.Name) + "\n" +
		"id: " + yamlScalar(o.ID) + "\n" +
		"icon: " + yamlScalar(filepath.ToSlash(filepath.Join(o.Assets, "icon.png"))) + "\n\n" +
		"# Build tags passed to goi run. nofakecgo and CGO_ENABLED=0 are always\n" +
		"# used; all turns on every optional feature.\n" +
		"runFlags: [all]\n\n" +
		"# Build tags passed to goi build; auto adds only what the design uses.\n" +
		"buildFlags: [auto]\n\n" +
		"# Where LoadWindow finds the design files and their assets.\n" +
		"assets: " + yamlScalar(o.Assets) + "\n\n" +
		"# Directory goi run and goi build execute.\n" +
		"entrypoint: cmd\n"
}

// yamlScalar is one value the way yaml.Marshal writes it, without the newline,
// so a name with a colon or a quote cannot break the generated file.
func yamlScalar(s string) string {
	b, _ := yaml.Marshal(s)
	return strings.TrimSuffix(string(b), "\n")
}

// config is goi.yaml. name, buildFlags and entrypoint are read by the commands;
// id and icon are for packaging, assets for LoadWindow.
type config struct {
	Name       string   `yaml:"name"`
	ID         string   `yaml:"id"`
	Icon       string   `yaml:"icon"`
	Entrypoint string   `yaml:"entrypoint"`
	Assets     string   `yaml:"assets"`
	RunFlags   []string `yaml:"runFlags"`
	BuildFlags []string `yaml:"buildFlags"`
	// Version is the release version a phone package carries: the Android
	// versionName and the file name goi pack writes.
	Version string    `yaml:"version"`
	Android android   `yaml:"android"`
	IOS     iosConfig `yaml:"ios"`
}

// iosConfig is the iOS side of a project: what the generated Xcode project
// asks the system for and which team signs a device build.
type iosConfig struct {
	// DeploymentTarget is the minimum iOS version, 15.0 by default. Xcode 27
	// refuses anything older.
	DeploymentTarget string `yaml:"deploymentTarget"`
	// Team is the Apple Developer team id used by Xcode's automatic signing.
	// Empty lets Xcode pick the personal team for a device run.
	Team string `yaml:"team"`
	// Orientation pins the app's supported orientations: portrait, landscape,
	// portraitUpsideDown or all. Empty allows every orientation on iPad and
	// portrait/landscape on iPhone.
	Orientation string `yaml:"orientation"`
	// Scheme is the URL scheme the app answers links on, without ://. Empty
	// uses the last part of the app id, like Android.
	Scheme string `yaml:"scheme"`
	// Permissions are Info.plist usage keys, either short names ("camera",
	// "microphone", "photos", "location", "notifications", "contacts",
	// "calendar", "motion") or full keys such as NSCameraUsageDescription.
	Permissions []iosPermission `yaml:"permissions"`
	// BackgroundModes maps to UIBackgroundModes: audio, location, fetch,
	// processing, remote-notification and bluetooth-central are accepted.
	BackgroundModes []string `yaml:"backgroundModes"`
	// Push enables APNs registration and the aps-environment entitlement.
	Push bool `yaml:"push"`
	// Entitlements adds raw entitlements to the generated plist file.
	Entitlements map[string]any `yaml:"entitlements"`
	// AssociatedDomains lists web credentials / universal-link domains.
	AssociatedDomains []string `yaml:"associatedDomains"`
	// KeychainGroups lists keychain access group suffixes added to the
	// keychain-access-groups entitlement.
	KeychainGroups []string `yaml:"keychainGroups"`
	// BundleVersion is CFBundleVersion; zero falls back to 1.
	BundleVersion int `yaml:"bundleVersion"`
}

// iosPermission is one usage description. A bare string is shorthand for a
// short name with goi's default explanation.
type iosPermission struct {
	Name  string `yaml:"name"`
	Text  string `yaml:"text"`
	Short string `yaml:"-"`
}

func (p *iosPermission) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		p.Short = strings.TrimSpace(value.Value)
		p.Name = p.Short
		return nil
	}
	var raw struct {
		Name string `yaml:"name"`
		Text string `yaml:"text"`
	}
	if err := value.Decode(&raw); err != nil {
		return err
	}
	p.Name, p.Text = strings.TrimSpace(raw.Name), strings.TrimSpace(raw.Text)
	return nil
}

// effectiveIOS fills the defaults a generated project relies on.
func effectiveIOS(cfg config) iosConfig {
	c := cfg.IOS
	if strings.TrimSpace(c.DeploymentTarget) == "" {
		c.DeploymentTarget = "15.0"
	}
	if strings.TrimSpace(c.Scheme) == "" {
		if i := strings.LastIndex(cfg.ID, "."); i >= 0 && i+1 < len(cfg.ID) {
			c.Scheme = cfg.ID[i+1:]
		}
	}
	if c.BundleVersion <= 0 {
		c.BundleVersion = 1
	}
	return c
}

// android is the phone side of a project: what the generated Android project
// asks the system for.
type android struct {
	// Permissions are Android permissions, either as the short name a manifest
	// uses in prose ("internet", "camera") or as the full
	// "android.permission.CAMERA".
	Permissions []string `yaml:"permissions"`
	// VersionCode is the integer Android and the Play Store compare: it has to
	// grow with every uploaded release. Zero falls back to 1 with a warning.
	VersionCode int `yaml:"versionCode"`
	// Keystore and KeyAlias are the release signing identity. The passwords are
	// read from GOI_ANDROID_KEYSTORE_PASSWORD and GOI_ANDROID_KEY_PASSWORD, so
	// they never land in goi.yaml.
	Keystore string `yaml:"keystore"`
	KeyAlias string `yaml:"keyAlias"`
	// Orientation pins the activity to one orientation, such as portrait or
	// landscape. Empty follows the phone's own setting.
	Orientation string `yaml:"orientation"`
	// Scheme is the URL scheme the app answers links on, without ://. Empty
	// uses the last part of the app id, so com.example.auth answers auth://.
	Scheme string `yaml:"scheme"`
	// Shortcuts are launcher long-press shortcuts (up to five). Each opens the
	// activity with its URL; ui.TakeOpenURL reads it in Bind or onNewIntent.
	Shortcuts []androidShortcut `yaml:"shortcuts"`
	// Widget adds a small home-screen widget that launches the app.
	Widget bool `yaml:"widget"`
	// WidgetLabel and WidgetText override the widget's two lines; empty uses
	// the app name and "Tap to open".
	WidgetLabel string `yaml:"widgetLabel"`
	WidgetText  string `yaml:"widgetText"`
	// GoogleServices is the path to google-services.json for Firebase Cloud
	// Messaging. Setting it (or push: fcm) enables FCM generation.
	GoogleServices string `yaml:"googleServices"`
	// Push selects a native push provider. The only supported value is "fcm";
	// empty with GoogleServices set also enables FCM.
	Push string `yaml:"push"`
}

// androidShortcut is one launcher shortcut entry in goi.yaml.
type androidShortcut struct {
	ID          string `yaml:"id"`
	Label       string `yaml:"label"`
	Description string `yaml:"description"`
	URL         string `yaml:"url"`
}

// commandRunner runs one go command in dir. It is a value so tests can record
// the invocation instead of spawning a compiler.
type commandRunner func(dir string, args []string) error

func main() {
	if err := newRootCmd(execGo, execRun).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "goi:", err)
		os.Exit(1)
	}
}

// newRootCmd builds the command tree. The go runners are parameters so tests
// can record the invocations instead of spawning a compiler.
func newRootCmd(goCmd commandRunner, goRun runFunc) *cobra.Command {
	root := &cobra.Command{
		Use:           "goi",
		Short:         "start, run, build and check goi projects",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	root.AddCommand(newInitCmd(goCmd), newRunCmd(goRun), newServeCmd(goRun), newBuildCmd(goRun), newPackCmd(goRun), newInstallCmd(goRun), newSetupCmd(goRun), newUpdateCmd(goRun), newDoctorCmd(), newVersionCmd())
	return root
}

func newInitCmd(goCmd commandRunner) *cobra.Command {
	opts := initOptions{Assets: "assets"}
	cmd := &cobra.Command{
		Use:   "init",
		Short: "create a project in the current directory",
		Long:  "Create a project in the current directory. A missing name, id or module is asked for in the terminal; a non-empty directory asks before its files are replaced.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			// A fully flagged init is scriptable: the git question belongs to
			// the interactive flow, where another value is asked anyway.
			opts.AskGit = !cmd.Flags().Changed("git") &&
				(opts.Name == "" || opts.ID == "" || opts.Module == "")
			opts.AskOverwrite = !opts.Overwrite && !dirEmpty(dir)
			resolved, err := promptInit(opts)
			if err != nil {
				return err
			}
			if opts.AskOverwrite && !resolved.Overwrite {
				fmt.Fprintln(cmd.OutOrStdout(), "goi: init canceled")
				return nil
			}
			if err := initProject(dir, resolved, goCmd); err != nil {
				return err
			}
			if err := goCmd(dir, []string{"mod", "tidy"}); err != nil {
				// The files are usable; a missing dependency can be fetched later.
				fmt.Fprintln(cmd.ErrOrStderr(), "goi: project created, but go mod tidy failed; run it yourself:", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "goi: created cmd/main.go, goi.yaml, .gitignore, %s/ui/Main.goi and %s/images/goi.svg\n", resolved.Assets, resolved.Assets)
			fmt.Fprintln(cmd.OutOrStdout(), "next: goi run")
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Name, "name", "", "application name, also the executable name")
	f.StringVar(&opts.ID, "id", "", "reverse-DNS application id")
	f.StringVar(&opts.Module, "module", "", "Go module path for go mod init")
	f.StringVar(&opts.Assets, "assets", "assets", "directory holding the ui files and their assets")
	f.BoolVarP(&opts.Git, "git", "g", false, "initialize a git repository")
	f.BoolVarP(&opts.Overwrite, "overwrite", "w", false, "overwrite files in a non-empty directory")
	return cmd
}

func newRunCmd(goRun runFunc) *cobra.Command {
	var device string
	var iosDevice string
	cmd := &cobra.Command{
		Use:   "run",
		Short: "run the entrypoint package with hot reload",
		Long: "Run the entrypoint package here, or with -d android or -d ios on a phone. A phone run builds the\n" +
			"app, installs it, and then keeps it in step with the project: a design edit is pushed to the device and\n" +
			"reloaded there, a Go edit is rebuilt and installed again. ios defaults to the simulator.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if device != "" {
				switch device {
				case "android":
					return runAndroidProject(".", cmd.OutOrStdout(), cmd.ErrOrStderr())
				case "ios", "iossim", "iossimulator":
					opts := iosRunOptions{Device: iosDevice}
					if strings.EqualFold(iosDevice, "device") {
						opts.Device, opts.DeviceRun = "", true
					}
					return runIOSProject(".", opts, cmd.OutOrStdout(), cmd.ErrOrStderr())
				default:
					return fmt.Errorf("goi run -d %s: only android and ios are supported", device)
				}
			}
			return runProject(".", goRun, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVarP(&device, "device", "d", "", "run on a device instead of here (android, ios)")
	cmd.Flags().StringVar(&iosDevice, "ios-device", "", "iOS Simulator name or UDID (default first iPhone), or \"device\" for a connected iPhone")
	return cmd
}

func newBuildCmd(goRun runFunc) *cobra.Command {
	var targetOS, targetArch string
	cmd := &cobra.Command{
		Use:   "build",
		Short: "build dist/<os>-<arch>/<name> without hot reload",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := buildProject(".", targetOS, targetArch, goRun, cmd.OutOrStdout(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "goi: built", out)
			return nil
		},
	}
	cmd.Flags().StringVar(&targetOS, "os", runtime.GOOS, "target operating system (GOOS)")
	cmd.Flags().StringVar(&targetArch, "arch", runtime.GOARCH, "target architecture (GOARCH)")
	return cmd
}

// promptInit asks for the values the flags left empty, one question per page in
// the order overwrite, name, id, module, git. Nothing is asked when all values
// are already set, which keeps goi init scriptable.
func promptInit(opts initOptions) (initOptions, error) {
	var groups []*huh.Group
	// Declining the overwrite ends init, so the later pages are skipped. The
	// answer is read after the first page submits, which is when each hide
	// function runs.
	canceled := func() bool { return opts.AskOverwrite && !opts.Overwrite }
	page := func(field huh.Field) *huh.Group {
		return huh.NewGroup(field).WithHideFunc(canceled)
	}
	if opts.AskOverwrite {
		groups = append(groups, huh.NewGroup(huh.NewConfirm().
			Title("Directory is not empty. Overwrite the project files?").
			Affirmative("Yes").
			Negative("No").
			Value(&opts.Overwrite)))
	}
	if opts.Name == "" {
		groups = append(groups, page(huh.NewInput().
			Title("Application name").
			Description("Used as the executable name by goi build.").
			Placeholder("myapp").
			Validate(required).
			Value(&opts.Name)))
	}
	if opts.ID == "" {
		groups = append(groups, page(huh.NewInput().
			Title("Application id").
			Description("Reverse-DNS id, e.g. com.example.myapp.").
			Placeholder("com.example.myapp").
			Validate(required).
			Value(&opts.ID)))
	}
	if opts.Module == "" {
		groups = append(groups, page(huh.NewInput().
			Title("Go module").
			Description("The module path passed to go mod init.").
			Placeholder("github.com/you/myapp").
			Validate(required).
			Value(&opts.Module)))
	}
	if opts.AskGit {
		groups = append(groups, page(huh.NewConfirm().
			Title("Initialize a git repository?").
			Affirmative("Yes").
			Negative("No").
			Value(&opts.Git)))
	}
	if len(groups) == 0 {
		return opts, nil
	}
	if err := huh.NewForm(groups...).Run(); err != nil {
		return opts, err
	}
	return opts, nil
}

func required(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("required")
	}
	return nil
}

// initProject writes the scaffold and initializes the Go module. It refuses to
// overwrite a file it would create, so a second init cannot eat an app.
func initProject(dir string, opts initOptions, goRun commandRunner) error {
	opts.Name = strings.TrimSpace(opts.Name)
	opts.ID = strings.TrimSpace(opts.ID)
	opts.Module = strings.TrimSpace(opts.Module)
	opts.Assets = strings.TrimSpace(opts.Assets)
	if opts.Name == "" || opts.ID == "" || opts.Module == "" {
		return errors.New("init needs a name, id and module")
	}
	if opts.Assets == "" {
		opts.Assets = "assets"
	}
	if !opts.Overwrite {
		for _, name := range []string{"go.mod", filepath.Join("cmd", "main.go"), "goi.yaml", filepath.Join(opts.Assets, "ui", "Main.goi"), filepath.Join(opts.Assets, "images", "goi.svg"), filepath.Join(opts.Assets, "icon.png")} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return fmt.Errorf("%s already exists", name)
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	// An existing go.mod belongs to the project being overwritten; running go
	// mod init again would fail, and tidy will still use it.
	_, modErr := os.Stat(filepath.Join(dir, "go.mod"))
	if errors.Is(modErr, os.ErrNotExist) {
		if err := goRun(dir, []string{"mod", "init", opts.Module}); err != nil {
			return err
		}
	} else if modErr != nil {
		return modErr
	}
	if err := os.MkdirAll(filepath.Join(dir, "cmd"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, opts.Assets, "ui"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, opts.Assets, "images"), 0o755); err != nil {
		return err
	}
	for name, body := range map[string]string{
		filepath.Join("cmd", "main.go"): mainSource,
		"goi.yaml":                      configSource(opts),
		filepath.Join(opts.Assets, "ui", "Main.goi"):    designSource,
		filepath.Join(opts.Assets, "images", "goi.svg"): logoSVG,
		filepath.Join(opts.Assets, "icon.png"):          string(initIconPNG),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	if err := ensureGitignore(dir); err != nil {
		return err
	}
	if opts.Git {
		if err := gitInit(dir); err != nil {
			return fmt.Errorf("git init: %w", err)
		}
	}
	return nil
}

// dirEmpty reports whether the directory has no entries at all.
func dirEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err != nil || len(entries) == 0
}

// ensureGitignore writes the build output and generated-file patterns into
// .gitignore without dropping entries the app already had.
func ensureGitignore(dir string) error {
	path := filepath.Join(dir, ".gitignore")
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	wanted := []string{
		"dist/",
		"goi_gen_setup/",
		"goi_embed_gen.go",
		"goi_design_gen.go",
		"goi_setup_gen.go",
		"goi_android_gen.go",
		"goi_ios_gen.go",
	}
	have := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		have[strings.TrimSpace(line)] = true
	}
	var add []string
	for _, entry := range wanted {
		if have[entry] {
			continue
		}
		if entry == "dist/" && (have["dist"] || have["/dist"] || have["/dist/"]) {
			continue
		}
		add = append(add, entry)
	}
	if len(add) == 0 {
		return nil
	}
	text := string(b)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += strings.Join(add, "\n") + "\n"
	return os.WriteFile(path, []byte(text), 0o644)
}

// gitInit is a variable so a test can record the call without a git binary.
var gitInit = func(dir string) error {
	cmd := exec.Command("git", "init")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// runFunc runs go with a project's working directory and environment. It is a
// value so tests can inspect the invocation without spawning a compiler.
type runFunc func(dir string, args []string, stdout, stderr io.Writer, env []string) error

// runProject loads goi.yaml from the project and runs cmd with the feature tags
// it lists.
func runProject(dir string, goRun runFunc, stdout, stderr io.Writer) error {
	cfg, err := loadConfig(dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, cfg.Entrypoint, "main.go")); err != nil {
		return fmt.Errorf("no %s/main.go in %s; run goi init first", cfg.Entrypoint, dir)
	}
	flags, err := resolveFlags(dir, cfg.Assets, cfg.RunFlags)
	if err != nil {
		return err
	}
	logTags(stdout, "run", flags)
	if flags.Auto {
		return runAutoProject(dir, cfg, flags, stdout, stderr)
	}
	return goRun(dir, runArgs(cfg, flags), stdout, stderr, runEnv())
}

// runArgs is the go run invocation for a resolved flag set.
func runArgs(cfg config, flags resolvedFlags) []string {
	args := []string{"run"}
	if tags := appendBuildTag(buildTags(flags.Tags), "goi_dev"); len(tags) > 0 {
		args = append(args, "-tags", strings.Join(tags, ","))
	}
	return append(args, "./"+filepath.ToSlash(cfg.Entrypoint))
}

// runEnv is the environment for goi run: the caller's, with CGO_ENABLED=0 and
// logfmt output, and GOI_DEBUG=TRUE unless the caller chose a value.
func runEnv() []string {
	env := envWith(os.Environ(), "CGO_ENABLED", "0")
	if _, ok := os.LookupEnv("GOI_DEBUG"); !ok {
		env = append(env, "GOI_DEBUG=TRUE")
	}
	return envWith(env, "LOGGER_OUTPUT_FORMAT", "logfmt")
}

// buildProject builds the entrypoint package for targetOS/targetArch into
// dist/<os>-<arch>/<name>. The design is copied into the package and embedded,
// so the binary is self-contained and does not watch files.
func buildProject(dir, targetOS, targetArch string, goRun runFunc, stdout, stderr io.Writer) (string, error) {
	return buildProjectWith(dir, targetOS, targetArch, goRun, stdout, stderr, true, true, false)
}

// buildProjectForServe builds without writing the production PWA sidecars: the
// dev server serves its own page and hot-reload stream and must not clobber them.
func buildProjectForServe(dir, targetOS, targetArch string, goRun runFunc, stdout, stderr io.Writer) (string, error) {
	return buildProjectWith(dir, targetOS, targetArch, goRun, stdout, stderr, false, false, true)
}

func buildProjectWith(dir, targetOS, targetArch string, goRun runFunc, stdout, stderr io.Writer, webExport, compileDesigns, dev bool) (string, error) {
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	if targetOS == "android" {
		return "", errors.New("an Android app is an APK; use goi pack --os android for a release build, or goi run -d android to run it on a phone")
	}
	if targetOS == "ios" {
		return "", errors.New("an iOS app is an .app/.ipa; use goi pack --os ios for a release build, or goi run -d ios to run it in the simulator")
	}
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, cfg.Entrypoint, "main.go")); err != nil {
		return "", fmt.Errorf("no %s/main.go in %s; run goi init first", cfg.Entrypoint, dir)
	}
	if cfg.Name == "" {
		return "", errors.New("goi.yaml has no name; add name: myapp")
	}
	if cfg.Name == "." || cfg.Name == ".." || strings.ContainsAny(cfg.Name, `/\`) {
		return "", fmt.Errorf("goi.yaml name %q is not a file name", cfg.Name)
	}
	flags, err := resolveFlags(dir, cfg.Assets, cfg.BuildFlags)
	if err != nil {
		return "", err
	}
	logTags(stdout, "build", flags)
	if err := prepareEmbed(dir, cfg.Entrypoint, cfg.Assets, compileDesigns); err != nil {
		return "", err
	}
	designCount := 0
	compiledSetup := false
	if compileDesigns {
		count, skipped, err := prepareDesignCodegenDetailed(dir, cfg.Entrypoint, cfg.Assets)
		if err != nil {
			return "", err
		}
		designCount = count
		if len(skipped) > 0 {
			return "", fmt.Errorf("goi: setup cannot be compiled natively: %s", strings.Join(skipped, "; "))
		}
		compiledSetup = true
	}
	out := buildOutput(dir, targetOS, targetArch, cfg.Name)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	pkg := "./" + filepath.ToSlash(cfg.Entrypoint)
	tags := appendBuildTag(buildTags(flags.Tags), "goi_embed")
	if dev {
		tags = appendBuildTag(tags, "goi_dev")
	}
	if designCount > 0 {
		tags = appendBuildTag(tags, "goi_compiled")
		if compiledSetup {
			tags = appendBuildTag(tags, "goi_compiled_setup")
		}
	}
	args := []string{"build", "-tags", strings.Join(tags, ","),
		"-trimpath", "-ldflags", buildLDFlags(targetOS), "-o", out, pkg}
	env := envWith(os.Environ(), "CGO_ENABLED", "0")
	env = envWith(env, "GOOS", targetOS)
	env = envWith(env, "GOARCH", targetArch)
	if err := goRun(dir, args, stdout, stderr, env); err != nil {
		return "", err
	}
	if webExport && targetOS == "js" && targetArch == "wasm" {
		if err := generateWebExport(dir, cfg, out); err != nil {
			return "", err
		}
	}
	return out, nil
}

// buildLDFlags strips the binary and keeps a Windows build from opening a
// console window.
func buildLDFlags(targetOS string) string {
	if targetOS == "windows" {
		return "-s -w -H windowsgui"
	}
	return "-s -w"
}

// buildOutput is dist/<os>-<arch>/<name>, with .exe only on Windows and .wasm
// for a browser target.
func buildOutput(dir, targetOS, targetArch, name string) string {
	switch {
	case targetOS == "windows" && !strings.HasSuffix(name, ".exe"):
		name += ".exe"
	case targetOS == "js" && targetArch == "wasm" && !strings.HasSuffix(name, ".wasm"):
		name += ".wasm"
	}
	return filepath.Join(dir, "dist", targetOS+"-"+targetArch, name)
}

func loadConfig(dir string) (config, error) {
	b, err := os.ReadFile(filepath.Join(dir, "goi.yaml"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return config{}, fmt.Errorf("no goi.yaml in %s; run goi init first", dir)
		}
		return config{}, err
	}
	var c config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return config{}, fmt.Errorf("goi.yaml: %w", err)
	}
	// all is the default: a project starts with every optional feature, and
	// `buildFlags: []` is how it opts down to the core build.
	if c.RunFlags == nil {
		c.RunFlags = []string{"all"}
	}
	if c.BuildFlags == nil {
		c.BuildFlags = []string{"all"}
	}
	if c.Entrypoint == "" {
		c.Entrypoint = "cmd"
	}
	if c.Assets == "" {
		c.Assets = "assets"
	}
	return c, nil
}

// buildTags always includes nofakecgo, then every build flag, dropping empty
// values and duplicates. Commas and spaces inside one entry are split, so
// `buildFlags: ["emoji svg"]` works as well as a YAML list.
func buildTags(flags []string) []string {
	tags := []string{"nofakecgo"}
	seen := map[string]bool{"nofakecgo": true}
	for _, flag := range flags {
		for _, tag := range strings.FieldsFunc(flag, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	return tags
}

// envWith replaces key in env, so a duplicate CGO_ENABLED from the caller
// cannot win over the one goi needs.
func envWith(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		k, _, ok := strings.Cut(e, "=")
		if ok && strings.EqualFold(k, key) {
			continue
		}
		out = append(out, e)
	}
	return append(out, key+"="+value)
}

// execRun is the real go invocation for runProject and buildProject.
func execRun(dir string, args []string, stdout, stderr io.Writer, env []string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	return cmd.Run()
}

func execGo(dir string, args []string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
