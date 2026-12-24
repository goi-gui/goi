//go:build js

package ui

import (
	"errors"
	"path"
	"strings"
	"syscall/js"
)

// downloadBytes starts a browser download for data under name. A page cannot
// choose a directory or write a path, so the file lands in the user's downloads
// with the path's base name.
func downloadBytes(name string, data []byte, mime string) error {
	g := js.Global()
	doc := g.Get("document")
	if !doc.Truthy() {
		return errors.New("ui: save needs a browser document")
	}
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, "\\", "/")))
	if name == "" || name == "." || name == "/" {
		return errors.New("ui: save needs a file name")
	}
	u8 := g.Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(u8, data)
	opts := g.Get("Object").New()
	if mime != "" {
		opts.Set("type", mime)
	}
	blob := g.Get("Blob").New([]any{u8}, opts)
	url := g.Get("URL").Call("createObjectURL", blob)
	a := doc.Call("createElement", "a")
	a.Set("href", url)
	a.Set("download", name)
	doc.Get("body").Call("appendChild", a)
	a.Call("click")
	a.Call("remove")
	g.Get("URL").Call("revokeObjectURL", url)
	return nil
}
