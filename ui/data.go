package ui

import (
	"os"

	"github.com/goi-gui/goi/internal/platform"
)

// DataDir returns the app's private directory for files that outlive a run: a
// settings file, a cache the app manages, a document the user saved. The
// directory is created on first call.
//
// On a phone it is the app's files directory, which no other app can read and
// which survives an update. On a desktop it is a directory named after the
// executable inside the user's config directory. An app that cannot have one
// gets "" and has to keep its files elsewhere.
func DataDir() string {
	dir, err := platform.AppDataDir()
	if err != nil || dir == "" {
		return ""
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	return dir
}
