package platform

import (
	"fmt"
	"path"
	"strings"
	"sync"
	"sync/atomic"
)

// Dropped file bytes. A browser has no filesystem path for a file dragged from
// the desktop, so the platform stores the bytes under a picked-file src that
// the ui layer reads with everything else picked this session.
var (
	droppedMu    sync.Mutex
	droppedFiles = map[string][]byte{}
	droppedSeq   atomic.Uint64
)

// PutDroppedFile stores data under a fresh src of the form
// goi://picked/drop-N/name.
func PutDroppedFile(name string, data []byte) string {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if base == "" || base == "." || base == "/" {
		base = "file"
	}
	src := fmt.Sprintf("goi://picked/drop-%d/%s", droppedSeq.Add(1), base)
	droppedMu.Lock()
	droppedFiles[src] = data
	droppedMu.Unlock()
	return src
}

// DroppedFile returns the bytes behind a src PutDroppedFile made.
func DroppedFile(src string) ([]byte, bool) {
	droppedMu.Lock()
	b, ok := droppedFiles[src]
	droppedMu.Unlock()
	return b, ok
}
