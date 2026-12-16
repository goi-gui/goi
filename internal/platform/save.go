package platform

import (
	"strings"
	"sync"
	"time"
)

// The save dialog is the picker's mirror: the app leaves a file it already
// wrote, the system's create-document dialog opens on the name and type, and the
// activity copies the file into the document the user chose. The call blocks,
// like the picker, because the dialog is modal and the app is paused under it.

var (
	saveMu      sync.Mutex
	savePending bool
	saveRequest string
	saveAck     chan bool
)

// SaveTempFile shows the phone's create-document dialog for name, filled with
// the bytes in path, and reports whether the user saved. The caller owns path.
func SaveTempFile(name, mime, path string) bool {
	if saveNative != nil {
		return saveNative(name, mime, path)
	}
	ch := make(chan bool, 1)
	// A newline separates the three parts, so a name with one would cut the
	// request in the wrong places.
	name = strings.ReplaceAll(name, "\n", " ")
	mime = strings.ReplaceAll(mime, "\n", " ")
	saveMu.Lock()
	saveRequest = name + "\n" + mime + "\n" + path
	savePending = true
	saveAck = ch
	saveMu.Unlock()
	select {
	case saved := <-ch:
		return saved
	case <-time.After(5 * time.Minute):
		return false
	}
}

// saveNative takes over the save dialog on platforms that present it directly.
var saveNative func(name, mime, path string) bool

// TakeSaveRequest returns the pending request as "name\nmime\npath", or "" when
// there is none.
func TakeSaveRequest() string {
	saveMu.Lock()
	defer saveMu.Unlock()
	if !savePending {
		return ""
	}
	savePending = false
	request := saveRequest
	saveRequest = ""
	return request
}

// CompleteSave delivers the user's answer to a blocked SaveTempFile. An answer
// with nobody waiting is dropped.
func CompleteSave(saved bool) {
	saveMu.Lock()
	ch := saveAck
	saveAck = nil
	saveMu.Unlock()
	if ch != nil {
		ch <- saved
	}
}
