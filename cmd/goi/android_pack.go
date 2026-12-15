//go:build !js && !wasip1

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// androidSigning is the identity a release build is signed with. A phone
// installs nothing unsigned, and the Play Store takes only an AAB signed with
// the upload key, so pack either finds one or says what is missing.
type androidSigning struct {
	store, alias, storePassword, keyPassword string
	// debug marks the debug keystore: installable, never publishable.
	debug bool
}

// packAndroidProject builds a release APK and AAB for the phone. The design is
// embedded, so the package runs without a computer; the development log and the
// adb design directory are not part of a release entry.
func packAndroidProject(dir string, opts packOptions, stdout, stderr io.Writer) (string, error) {
	cfg, err := loadConfig(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, cfg.Entrypoint, "main.go")); err != nil {
		return "", fmt.Errorf("no %s/main.go in %s; run goi init first", cfg.Entrypoint, dir)
	}
	if cfg.ID == "" {
		return "", errors.New("goi.yaml has no id; add id: com.example.myapp")
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = strings.TrimSpace(cfg.Version)
	}
	if version == "" {
		return "", errors.New("goi.yaml has no version; add version: 1.0.0 (the phone package carries it)")
	}
	if !validPackageVersion(version) {
		return "", fmt.Errorf("version %q is not a package version; use letters, digits, '.', '_', '+' or '-'", version)
	}
	if cfg.Android.VersionCode <= 0 {
		fmt.Fprintln(stderr, "goi: goi.yaml has no android.versionCode; the package gets versionCode 1, which the Play Store needs to grow with every upload")
	}
	// The version the Gradle project carries is the one the package reports, so
	// an explicit --version overrides what goi.yaml (or an old generation) wrote.
	cfg.Version = version

	flags, err := resolveFlags(dir, cfg.Assets, cfg.BuildFlags)
	if err != nil {
		return "", err
	}
	tools, err := detectAndroidTools()
	if err != nil {
		return "", err
	}
	signing, err := androidSigningFor(dir, cfg, opts.DebugSign)
	if err != nil {
		return "", err
	}
	target := defaultAndroidTarget()
	if abi := strings.TrimSpace(opts.AndroidABI); abi != "" {
		picked, ok := androidTargetByABI(abi)
		if !ok {
			return "", fmt.Errorf("--abi %q is not an Android ABI; use arm64-v8a or x86_64", abi)
		}
		target = picked
	}
	if err := requireX86_64Deps(dir, target); err != nil {
		return "", err
	}

	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		return "", err
	}
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		return "", err
	}
	if err := buildAndroidLibraryWith(dir, cfg, flags, tools, target, false, true, stdout, stderr); err != nil {
		return "", err
	}
	apk, bundle, err := androidAssembleRelease(project, tools, signing, stdout, stderr)
	if err != nil {
		return "", err
	}
	out := filepath.Join(buildOutput(dir, "android", target.Dir, cfg.Name) + "-" + version + ".apk")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if err := copyFile(apk, out, 0o644); err != nil {
		return "", err
	}
	fmt.Fprintln(stdout, "goi: packed", filepath.Base(out))
	if bundle != "" {
		bundleOut := filepath.Join(buildOutput(dir, "android", target.Dir, cfg.Name) + "-" + version + ".aab")
		if err := copyFile(bundle, bundleOut, 0o644); err != nil {
			return "", err
		}
		fmt.Fprintln(stdout, "goi: packed", filepath.Base(bundleOut))
	}
	if signing.debug {
		fmt.Fprintln(stderr, "goi: this build is signed with the debug keystore: fine to install, not to publish")
	}
	return out, nil
}

// androidSigningFor reads the release identity: goi.yaml names the keystore and
// alias, the passwords come from the environment so they stay out of the file.
// --debug-sign uses the debug keystore, which goi run -d android has already
// created for the machine.
func androidSigningFor(dir string, cfg config, debug bool) (androidSigning, error) {
	if debug {
		store := filepath.Join(homeDir(), ".android", "debug.keystore")
		if !isFile(store) {
			return androidSigning{}, fmt.Errorf("no debug keystore at %s; run goi run -d android once to create one", store)
		}
		return androidSigning{
			store:         store,
			alias:         "androiddebugkey",
			storePassword: "android",
			keyPassword:   "android",
			debug:         true,
		}, nil
	}
	store := strings.TrimSpace(os.Getenv("GOI_ANDROID_KEYSTORE"))
	if store == "" {
		store = strings.TrimSpace(cfg.Android.Keystore)
	}
	if store != "" {
		store = resolvePath(dir, store)
	}
	alias := strings.TrimSpace(os.Getenv("GOI_ANDROID_KEY_ALIAS"))
	if alias == "" {
		alias = strings.TrimSpace(cfg.Android.KeyAlias)
	}
	storePassword := os.Getenv("GOI_ANDROID_KEYSTORE_PASSWORD")
	keyPassword := os.Getenv("GOI_ANDROID_KEY_PASSWORD")
	if keyPassword == "" {
		// A PKCS12 keystore uses one password for the store and the key, which
		// is what keytool writes by default.
		keyPassword = storePassword
	}
	var missing []string
	if store == "" {
		missing = append(missing, "the keystore (android.keystore in goi.yaml or GOI_ANDROID_KEYSTORE)")
	} else if !isFile(store) {
		return androidSigning{}, fmt.Errorf("keystore %s does not exist", store)
	}
	if alias == "" {
		missing = append(missing, "the key alias (android.keyAlias or GOI_ANDROID_KEY_ALIAS)")
	}
	if storePassword == "" {
		missing = append(missing, "GOI_ANDROID_KEYSTORE_PASSWORD")
	}
	if len(missing) > 0 {
		return androidSigning{}, fmt.Errorf("goi pack --os android needs %s; use --debug-sign for an installable test build", strings.Join(missing, ", "))
	}
	return androidSigning{
		store:         store,
		alias:         alias,
		storePassword: storePassword,
		keyPassword:   keyPassword,
	}, nil
}

// androidAssembleRelease runs the two Gradle release tasks and returns the APK
// and, for a real signing identity, the app bundle the Play Store takes. A debug
// signing is only good for the phone, so it skips the bundle.
func androidAssembleRelease(project androidProject, tools androidTools, signing androidSigning, stdout, stderr io.Writer) (apk, bundle string, err error) {
	fmt.Fprintln(stdout, "goi: assembling the release APK")
	tasks := []string{":app:assembleRelease"}
	if !signing.debug {
		tasks = append(tasks, ":app:bundleRelease")
	}
	cmd := exec.Command(tools.gradle, append([]string{"-q", "-p", project.dir}, tasks...)...)
	cmd.Env = androidGradleEnv(tools, signing)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("gradle: %w", err)
	}
	apk = filepath.Join(project.dir, "app", "build", "outputs", "apk", "release", "app-release.apk")
	if !isFile(apk) {
		unsigned := filepath.Join(project.dir, "app", "build", "outputs", "apk", "release", "app-release-unsigned.apk")
		if isFile(unsigned) {
			return "", "", fmt.Errorf("the release APK is unsigned: app/build.gradle must apply goi-release.gradle, or name a signingConfig of its own")
		}
		return "", "", fmt.Errorf("gradle wrote no release APK to %s", apk)
	}
	if !signing.debug {
		bundle = filepath.Join(project.dir, "app", "build", "outputs", "bundle", "release", "app-release.aab")
		if !isFile(bundle) {
			return "", "", fmt.Errorf("gradle wrote no app bundle to %s", bundle)
		}
	}
	return apk, bundle, nil
}

// androidGradleEnv is the environment Gradle builds in: the toolchain paths and
// the signing identity the generated goi-release.gradle reads.
func androidGradleEnv(tools androidTools, signing androidSigning) []string {
	env := envWith(os.Environ(), "ANDROID_HOME", tools.sdk)
	env = envWith(env, "ANDROID_SDK_ROOT", tools.sdk)
	if tools.java != "" {
		env = envWith(env, "JAVA_HOME", tools.java)
	}
	env = envWith(env, "GOI_ANDROID_KEYSTORE", signing.store)
	env = envWith(env, "GOI_ANDROID_KEYSTORE_PASSWORD", signing.storePassword)
	env = envWith(env, "GOI_ANDROID_KEY_ALIAS", signing.alias)
	env = envWith(env, "GOI_ANDROID_KEY_PASSWORD", signing.keyPassword)
	return env
}

// ensureGeneratedGradle keeps the generated Gradle files current as the project
// and the goi version change: the version code and name, and the release hook
// that goi pack signs through. A file a user edited keeps its own content.
func ensureGeneratedGradle(project androidProject, cfg config) error {
	files := androidProjectFiles(cfg)
	for _, name := range []string{"build.gradle", "app/build.gradle", "app/goi-release.gradle"} {
		path := filepath.Join(project.dir, filepath.FromSlash(name))
		b, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && !strings.Contains(string(b), "Code generated by goi") {
			// goi wrote neither a hand-tuned file nor its own: leave it alone.
			continue
		}
		if string(b) == files[name] {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(files[name]), 0o644); err != nil {
			return err
		}
	}
	return nil
}
