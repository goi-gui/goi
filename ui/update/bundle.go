package update

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// appBundleRoot returns the .app directory containing exe when exe is inside
// Foo.app/Contents/MacOS/. It is path-based so it can be tested anywhere.
func appBundleRoot(exe string) (string, bool) {
	clean := filepath.Clean(exe)
	slash := filepath.ToSlash(clean)
	absolute := strings.HasPrefix(slash, "/")
	parts := strings.Split(strings.TrimPrefix(slash, "/"), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.HasSuffix(parts[i], ".app") {
			root := strings.Join(parts[:i+1], "/")
			if absolute {
				root = "/" + root
			}
			return filepath.FromSlash(root), true
		}
	}
	return "", false
}

// extractAppBundleZip extracts an update zip into destDir after validating
// every entry (no path traversal, no absolute paths) and returns the path of
// the top-level .app bundle inside it.
func extractAppBundleZip(zipPath, destDir string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("update: open bundle zip: %w", err)
	}
	defer zr.Close()
	destAbs, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	var appName string
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if name == "" {
			continue
		}
		if filepath.IsAbs(name) || strings.HasPrefix(name, "..") || strings.Contains(name, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("update: unsafe bundle path %q", f.Name)
		}
		clean := filepath.Clean(name)
		if clean == "." {
			continue
		}
		if appName == "" {
			top := strings.Split(filepath.ToSlash(clean), "/")[0]
			if strings.HasSuffix(top, ".app") {
				appName = top
			}
		}
		target := filepath.Join(destAbs, clean)
		if !strings.HasPrefix(target+string(filepath.Separator), destAbs+string(filepath.Separator)) && target != destAbs {
			return "", fmt.Errorf("update: bundle entry escapes destination %q", f.Name)
		}
		mode := f.Mode()
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		if mode&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			link, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return "", err
			}
			linkPath := strings.TrimSpace(string(link))
			if filepath.IsAbs(linkPath) || strings.Contains(filepath.ToSlash(linkPath), "..") {
				return "", fmt.Errorf("update: unsafe bundle symlink %q", f.Name)
			}
			if err := os.Symlink(linkPath, target); err != nil {
				return "", err
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm()|0o600)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, err = io.Copy(out, io.LimitReader(rc, int64(maxDownloadSize)+1))
		cerr := out.Close()
		rc.Close()
		if err != nil {
			return "", err
		}
		if cerr != nil {
			return "", cerr
		}
	}
	if appName == "" {
		return "", errors.New("update: bundle zip has no top-level .app directory")
	}
	return filepath.Join(destAbs, appName), nil
}
