package ui

import (
	"fmt"
	"os"
)

// chooseFiles runs the iOS document picker off the UI goroutine and reads what
// it returns into Go memory, the shape the browser and desktop use. The picker
// is presented on the main queue while this goroutine waits, so the design
// keeps painting under the system sheet.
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
