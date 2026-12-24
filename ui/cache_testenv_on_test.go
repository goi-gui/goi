//go:build (all || net) && !js

package ui

import "os"

// isolateTestCache keeps remote image tests from writing into the developer's
// real OS cache directory.
func isolateTestCache() func() {
	oldRoot := remoteCacheRoot
	dir, err := os.MkdirTemp("", "goi-cache-test-")
	if err != nil {
		return func() {}
	}
	remoteCacheRoot = func() (string, error) { return dir, nil }
	return func() {
		remoteCacheRoot = oldRoot
		_ = os.RemoveAll(dir)
	}
}
