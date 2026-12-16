//go:build darwin && !ios

package update

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// installStaged replaces a standalone executable or an .app bundle. Bundle
// updates expect staged to be a zip containing one top-level .app directory,
// verify its code signature with codesign, and swap the bundle atomically.
func installStaged(exe, staged string) error {
	if appRoot, ok := appBundleRoot(exe); ok {
		parent := filepath.Dir(appRoot)
		tmpDir, err := os.MkdirTemp(parent, ".goi-bundle-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmpDir)
		newApp, err := extractAppBundleZip(staged, tmpDir)
		if err != nil {
			return err
		}
		if err := verifyBundleSignature(newApp); err != nil {
			return err
		}
		oldApp := appRoot + ".goi-old"
		_ = os.RemoveAll(oldApp)
		if err := os.Rename(appRoot, oldApp); err != nil {
			return fmt.Errorf("update: move old bundle aside: %w", err)
		}
		if err := os.Rename(newApp, appRoot); err != nil {
			_ = os.Rename(oldApp, appRoot)
			return fmt.Errorf("update: install new bundle: %w", err)
		}
		_ = os.RemoveAll(oldApp)
		_ = os.Remove(staged)
		return nil
	}
	if err := os.Chmod(staged, 0o755); err != nil {
		return err
	}
	return os.Rename(staged, exe)
}

// verifyBundleSignature runs codesign --verify when codesign is available;
// release builds should be Developer ID signed and notarized before upload.
func verifyBundleSignature(app string) error {
	path, err := exec.LookPath("codesign")
	if err != nil {
		return nil
	}
	cmd := exec.Command(path, "--verify", "--deep", "--strict", app)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("update: bundle signature verification failed: %v: %s", err, string(out))
	}
	return nil
}
