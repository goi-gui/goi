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

var (
	errAndroidSave   = errors.New("ui: saving a file is not available on Android; share the content instead")
	errAndroidFolder = errors.New("ui: a folder picker is not available on Android")
)

// DialogsAvailable reports whether the file dialogs can work here. Picking a
// file can; saving one cannot, and SaveFile says so.
func DialogsAvailable() bool { return platform.FilePickerSupported() }

// OpenFile shows the system file picker and returns a local path to the chosen
// document. Android hands the app a content URI, so the activity copies the
// chosen file into the app's cache and this returns that path; the copy is the
// app's to read, not a place to write back. A dismissed picker returns
// ErrDialogCanceled.
//
// The call blocks until the picker closes, so from a UI handler the window does
// not repaint while it is open.
func OpenFile(opts ...DialogOption) (string, error) {
	o := newDialogOptions(opts)
	paths, canceled := platform.PickFiles(androidMime(o.filters), false)
	if canceled || len(paths) == 0 {
		return "", ErrDialogCanceled
	}
	return paths[0], nil
}

// OpenFiles is OpenFile with multiple selection.
func OpenFiles(opts ...DialogOption) ([]string, error) {
	o := newDialogOptions(opts)
	paths, canceled := platform.PickFiles(androidMime(o.filters), true)
	if canceled || len(paths) == 0 {
		return nil, ErrDialogCanceled
	}
	return paths, nil
}

// SaveFile has no Android equivalent that fits a path-returning call: the
// system's create-document dialog gives the app a URI, and the design writes the
// file after this returns. SaveBytes is the save that works here.
func SaveFile(opts ...DialogOption) (string, error) { return "", errAndroidSave }

// SaveBytes writes data to the document the user chooses in the system's
// create-document dialog. Android hands the app a document URI rather than a
// path, so this is the save that works on a phone: the app hands over the bytes
// and the activity writes them where the user pointed.
//
// The call blocks until the dialog closes, so from a UI handler the window does
// not repaint while it is open. A dismissed dialog returns ErrDialogCanceled.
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

// OpenFolder has no Android equivalent: a tree URI is not a path.
func OpenFolder(opts ...DialogOption) (string, error) { return "", errAndroidFolder }

// TakeFileRequest returns the picker request the activity should open, or "".
// The generated Android entry hands it to Java.
func TakeFileRequest() string { return platform.TakeFileRequest() }

// CompleteFiles delivers the picked paths to a blocked OpenFile. The generated
// Android entry calls it from Java.
func CompleteFiles(paths []string) { platform.CompleteFiles(paths) }

// TakeSaveRequest returns the save request the activity should open, or "". The
// generated Android entry hands it to Java.
func TakeSaveRequest() string { return platform.TakeSaveRequest() }

// CompleteSave delivers the user's answer to a blocked SaveBytes. The generated
// Android entry calls it from Java.
func CompleteSave(saved bool) { platform.CompleteSave(saved) }
