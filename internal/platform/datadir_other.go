//go:build !android && !ios

package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// AppDataDir is a directory named after the executable inside the user's
// config directory. A desktop has no per-app sandbox, so the name is what keeps
// two goi apps apart.
func AppDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, appDirName()), nil
}

// AppCacheDir is the directory for files the OS may clear at any time, named
// after the executable inside the user's cache directory: XDG cache on Linux,
// Library/Caches on macOS and LocalAppData on Windows.
func AppCacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, appDirName()), nil
}

func appDirName() string {
	name := "goi"
	if exe, err := os.Executable(); err == nil {
		if n := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe)); n != "" {
			name = n
		}
	}
	return name
}
