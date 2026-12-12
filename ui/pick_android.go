package ui

import (
	"fmt"
	"os"
)

// chooseFiles runs the phone picker off the UI goroutine and reads what it
// returns into Go memory, the shape the browser and the desktop use. The picker
// is modal on the activity but this goroutine is the one that waits, so the
// design keeps painting until the system dialog covers it.
func (a *App) chooseFiles(fn func([]string), opts []DialogOption) {
	go func() {
		fail := func(err error) { a.Post(func() { a.reportError(err) }) }
		paths, err := OpenFiles(opts...)
		if err != nil {
			if err != ErrDialogCanceled {
				fail(err)
			}
			return
		}
		files := make([]string, 0, len(paths))
		for i, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				fail(fmt.Errorf("ui: read %s: %w", p, err))
				continue
			}
			files = append(files, a.putPicked(i, p, b))
		}
		a.Post(func() { fn(files) })
	}()
}
