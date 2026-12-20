// Package hotreload watches .goi source directories and reports when a file
// changes.
//
// A design is usually split across files, so the watcher covers a set of
// directories rather than one file: any write anywhere in them means "reload
// the whole design".
package hotreload

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Reloader watches directories and calls onChange after a short debounce.
// onChange runs on the watcher goroutine; callers must hand the work to the UI
// goroutine.
type Reloader struct {
	debounce time.Duration
	onChange func(path string) // the file that triggered the reload
	w        *fsnotify.Watcher
	dirs     map[string]bool

	mu        sync.Mutex
	timer     *time.Timer
	gen       uint64
	closed    bool
	callbacks sync.WaitGroup
}

// Watch starts watching dirs. Only .goi and .json files trigger a reload: the
// first is a design change, the second an i18n catalog edit. Directories that
// do not exist are skipped, so a design that has not created a part directory
// or an i18n folder yet still loads.
func Watch(dirs []string, onChange func(path string)) (*Reloader, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	r := &Reloader{debounce: 80 * time.Millisecond, onChange: onChange, w: w, dirs: map[string]bool{}}
	for _, dir := range dirs {
		dir = filepath.Clean(dir)
		if dir == "" || r.dirs[dir] {
			continue
		}
		if err := w.Add(dir); err != nil {
			// A missing directory is not fatal: the design may not use one.
			continue
		}
		r.dirs[dir] = true
	}
	if len(r.dirs) == 0 {
		w.Close()
		return nil, nil
	}
	go r.loop()
	return r, nil
}

// Dirs returns the watched directories.
func (r *Reloader) Dirs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.dirs))
	for d := range r.dirs {
		out = append(out, d)
	}
	return out
}

// Close stops watching. Safe to call more than once.
func (r *Reloader) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.closed = true
	r.gen++
	if r.timer != nil {
		r.timer.Stop()
	}
	r.mu.Unlock()
	r.w.Close()
	r.callbacks.Wait()
}

func (r *Reloader) loop() {
	for {
		select {
		case ev, ok := <-r.w.Events:
			if !ok {
				return
			}
			if ev.Op&(fsnotify.Create|fsnotify.Rename) != 0 {
				if info, err := os.Stat(ev.Name); err == nil && info.IsDir() {
					r.addTree(ev.Name)
					continue
				}
			}
			if !r.relevant(ev) {
				continue
			}
			r.schedule(ev.Name)
		case _, ok := <-r.w.Errors:
			if !ok {
				return
			}
		}
	}
}

// addTree watches a directory created under an already watched one and any
// subdirectories it already holds. Files that came with it are reported too,
// since the watcher was not yet listening when they were written.
func (r *Reloader) addTree(root string) {
	var files []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			switch ext := filepath.Ext(path); {
			case ext == ".goi" || ext == ".json":
				files = append(files, path)
			}
			return nil
		}
		dir := filepath.Clean(path)
		r.mu.Lock()
		if r.closed || r.dirs[dir] {
			r.mu.Unlock()
			return nil
		}
		err = r.w.Add(dir)
		if err == nil {
			r.dirs[dir] = true
		}
		r.mu.Unlock()
		return nil
	})
	for _, f := range files {
		r.schedule(f)
	}
}

// relevant filters editor noise: only .goi and .json files that were written,
// created or renamed in.
func (r *Reloader) relevant(ev fsnotify.Event) bool {
	switch filepath.Ext(ev.Name) {
	case ".goi", ".json":
	default:
		return false
	}
	if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) == 0 {
		return false
	}
	// The event may come from a subdirectory the watcher has not added yet.
	dir := filepath.Dir(filepath.Clean(ev.Name))
	r.mu.Lock()
	watched := r.dirs[dir]
	r.mu.Unlock()
	return watched
}

// schedule debounces bursts of writes (editors often emit several).
func (r *Reloader) schedule(path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.gen++
	gen := r.gen
	if r.timer != nil {
		r.timer.Stop()
	}
	r.timer = time.AfterFunc(r.debounce, func() { r.fire(path, gen) })
}

func (r *Reloader) fire(path string, gen uint64) {
	r.mu.Lock()
	if r.closed || r.gen != gen {
		r.mu.Unlock()
		return
	}
	r.callbacks.Add(1)
	fn := r.onChange
	r.mu.Unlock()
	defer r.callbacks.Done()
	if fn != nil {
		fn(path)
	}
}
