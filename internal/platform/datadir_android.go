package platform

import (
	"errors"
	"os"
	"strings"
)

// AppDataDir is the app's private files directory: the one place on a phone
// that survives an update, needs no permission, and no other app can read. The
// package name comes from /proc/self/cmdline, because an Android app cannot
// read the environment.
func AppDataDir() (string, error) {
	b, err := os.ReadFile("/proc/self/cmdline")
	if err != nil {
		return "", err
	}
	pkg := strings.Trim(string(b), "\x00")
	if pkg == "" || strings.ContainsAny(pkg, "/ ") {
		return "", errors.New("platform: the package name is not readable")
	}
	return "/data/user/0/" + pkg + "/files", nil
}

// AppCacheDir is the app's private cache directory, which Android may clear
// when storage runs low.
func AppCacheDir() (string, error) {
	dir, err := AppDataDir()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(dir, "/files") + "/cache", nil
}
