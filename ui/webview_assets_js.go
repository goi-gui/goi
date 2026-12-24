//go:build js

package ui

import (
	"errors"
	"io/fs"
	"path"
	"syscall/js"
)

// webviewAssetURL turns a goi:// embedded asset into a blob URL holding the
// file's bytes. Relative assets inside a page cannot be resolved from a blob,
// so a design served this way should name absolute URLs or inline its assets.
func (a *App) webviewAssetURL(rel string) (string, error) {
	if a.assets == nil {
		return "", errors.New("web view: goi:// needs an embedded design")
	}
	clean := cleanName(rel)
	if clean == "" || clean == "." {
		return "", errors.New("web view: empty goi:// path")
	}
	b, err := fs.ReadFile(a.assets, clean)
	if err != nil {
		return "", err
	}
	g := js.Global()
	u8 := g.Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(u8, b)
	mime, ok := mimeForPattern(path.Ext(clean))
	if !ok {
		mime = "application/octet-stream"
	}
	opts := g.Get("Object").New()
	opts.Set("type", mime)
	blob := g.Get("Blob").New([]any{u8}, opts)
	return g.Get("URL").Call("createObjectURL", blob).String(), nil
}
