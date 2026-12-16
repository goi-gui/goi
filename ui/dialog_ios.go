package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/goi-gui/goi/internal/platform"
)

// ErrDialogCanceled is what a dialog returns when the user dismisses it. Test
// with errors.Is so a wrapped error still matches.
var ErrDialogCanceled = errors.New("ui: the dialog was canceled")

var errIOSFolder = errors.New("ui: a folder picker is not available on iOS")

// DialogsAvailable reports whether the document picker can work here.
func DialogsAvailable() bool { return platform.FilePickerSupported() }

// iosMime joins every extension a filter names into the comma-separated MIME
// list the UIKit document picker accepts.
func iosMime(filters []FileFilter) string {
	var out []string
	seen := map[string]bool{}
	for _, f := range filters {
		for _, pattern := range f.Patterns {
			if m, ok := mimeForPattern(pattern); ok && !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	if len(out) == 0 {
		return "*/*"
	}
	joined := ""
	for i, m := range out {
		if i > 0 {
			joined += ","
		}
		joined += m
	}
	return joined
}

// OpenFile shows the system document picker and returns a local copy of the
// chosen file. A dismissed picker returns ErrDialogCanceled.
func OpenFile(opts ...DialogOption) (string, error) {
	o := newDialogOptions(opts)
	paths, canceled := platform.PickFiles(iosMime(o.filters), false)
	if canceled || len(paths) == 0 {
		return "", ErrDialogCanceled
	}
	return paths[0], nil
}

// OpenFiles is OpenFile with multiple selection.
func OpenFiles(opts ...DialogOption) ([]string, error) {
	o := newDialogOptions(opts)
	paths, canceled := platform.PickFiles(iosMime(o.filters), true)
	if canceled || len(paths) == 0 {
		return nil, ErrDialogCanceled
	}
	return paths, nil
}

// SaveFile on iOS saves through SaveBytes: the system gives the app a
// document destination, not a path to write later, so the path-returning call
// is not offered.
func SaveFile(opts ...DialogOption) (string, error) {
	return "", errors.New("ui: SaveFile returns no path on iOS; use SaveBytes instead")
}

// SaveBytes writes data to a file the user picks in the export sheet.
func SaveBytes(name string, data []byte) error {
	if name == "" {
		return errors.New("ui: saving needs a file name")
	}
	file, err := os.CreateTemp("", "goi-save-*"+filepath.Ext(name))
	if err != nil {
		return fmt.Errorf("ui: save: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("ui: save: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("ui: save: %w", err)
	}
	mime, _ := mimeForPattern(filepath.Ext(name))
	if !platform.SaveTempFile(name, mime, path) {
		return ErrDialogCanceled
	}
	return nil
}

// OpenFolder is not available on iOS.
func OpenFolder(opts ...DialogOption) (string, error) { return "", errIOSFolder }

// TakeFileRequest is Android's poll entry; iOS presents the picker directly.
func TakeFileRequest() string { return "" }

// CompleteFiles delivers picked paths from a generated entry.
func CompleteFiles(paths []string) { platform.CompleteFiles(paths) }

// TakeSaveRequest is Android's poll entry; iOS presents the export sheet
// directly.
func TakeSaveRequest() string { return "" }

// CompleteSave delivers the save answer from a generated entry.
func CompleteSave(saved bool) { platform.CompleteSave(saved) }
