//go:build !js

package ui

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// webviewAssetURL turns a goi:// embedded asset into a file URL. The design
// container is extracted once, because WebKit resolves the page's relative CSS,
// scripts and images from the directory it was loaded from.
//
// shortcut: the first goi:// load copies the whole container, so a design with
// large media pays that once; serve the media through a plain URL if it hurts.
func (a *App) webviewAssetURL(rel string) (string, error) {
	if a.assets == nil {
		return "", errors.New("web view: goi:// needs an embedded design")
	}
	if a.webviewDir == "" {
		dir, err := os.MkdirTemp("", "goi-webview-")
		if err != nil {
			return "", err
		}
		err = fs.WalkDir(a.assets, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return os.MkdirAll(filepath.Join(dir, filepath.FromSlash(path)), 0o755)
			}
			in, err := a.assets.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.Create(filepath.Join(dir, filepath.FromSlash(path)))
			if err != nil {
				return err
			}
			defer out.Close()
			_, err = io.Copy(out, in)
			return err
		})
		if err != nil {
			os.RemoveAll(dir)
			return "", err
		}
		a.webviewDir = dir
	}
	target := filepath.Join(a.webviewDir, filepath.FromSlash(rel))
	// A design may name ../ in a goi:// path; the page stays inside the
	// extracted design, never the rest of the disk.
	if inside, err := filepath.Rel(a.webviewDir, target); err != nil || inside == ".." ||
		strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("web view: %s is outside the design", rel)
	}
	if _, err := os.Stat(target); err != nil {
		return "", fmt.Errorf("web view: %s: %w", rel, err)
	}
	return fileURL(target), nil
}

// fileURL builds a file URL that escapes the path and uses the three-slash
// form Windows needs (file:///C:/...).
func fileURL(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}
