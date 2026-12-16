package platform

import (
	"sync"
	"time"
)

// The file picker is the third queue between Go and the activity: a request is
// left here for the poll, the system picker opens, and a native call carries the
// chosen paths back. The call blocks, like the desktop dialogs, because the
// picker is modal and the app is paused under it.

var (
	pickMu       sync.Mutex
	pendingMime  string
	pickPending  bool
	pickMultiple bool
	pickAck      chan pickResult
)

type pickResult struct {
	paths    []string
	canceled bool
}

// PickFiles asks the phone for files of one MIME type and returns local paths to
// them: Android hands out content URIs, so the activity copies each chosen
// document into the app's cache before answering. canceled is true when the user
// dismissed the picker or the activity went away under it.
func PickFiles(mime string, multiple bool) (paths []string, canceled bool) {
	if pickNative != nil {
		return pickNative(mime, multiple)
	}
	ch := make(chan pickResult, 1)
	pickMu.Lock()
	pendingMime = mime
	pickPending = true
	pickMultiple = multiple
	pickAck = ch
	pickMu.Unlock()
	select {
	case result := <-ch:
		return result.paths, result.canceled
	case <-time.After(5 * time.Minute):
		return nil, true
	}
}

// TakeFileRequest returns the pending picker request as "mime\n1" or
// "mime\n0", or "" when there is none.
func TakeFileRequest() string {
	pickMu.Lock()
	defer pickMu.Unlock()
	if !pickPending {
		return ""
	}
	pickPending = false
	mime := pendingMime
	if mime == "" {
		mime = "*/*"
	}
	if pickMultiple {
		return mime + "\n1"
	}
	return mime + "\n0"
}

// CompleteFiles delivers the chosen paths (empty when the user canceled) to a
// blocked PickFiles. An answer with nobody waiting is dropped.
func CompleteFiles(paths []string) {
	pickMu.Lock()
	ch := pickAck
	pickAck = nil
	pickMu.Unlock()
	if ch == nil {
		return
	}
	ch <- pickResult{paths: paths, canceled: len(paths) == 0}
}

// pickNative takes over the picker on platforms that present it directly
// instead of handing the request to a generated activity.
var pickNative func(mime string, multiple bool) ([]string, bool)

// FilePickerSupported reports whether the platform has a file picker to show.
func FilePickerSupported() bool { return supportedPicker }
