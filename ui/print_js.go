//go:build js

package ui

import (
	"errors"
	"syscall/js"
)

// PrintSupported reports that the browser can download the PDF for printing.
func PrintSupported() bool { return true }

// Print builds a PDF from the window and starts a download named after
// opt.Title (or document.pdf). The user can open it in any PDF viewer and
// print it; browsers do not expose a universal print-dialog API for a PDF blob.
func (w *Window) Print(opt PDFOptions) error {
	if w == nil || w.app == nil {
		return errors.New("ui: print needs a window")
	}
	data, err := w.pdfBytes(opt)
	if err != nil {
		return err
	}
	g := js.Global()
	doc := g.Get("document")
	if !doc.Truthy() {
		return ErrPrintUnsupported
	}
	u8 := g.Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(u8, data)
	blob := g.Get("Blob").New([]any{u8}, map[string]any{"type": "application/pdf"})
	url := g.Get("URL").Call("createObjectURL", blob)
	a := doc.Call("createElement", "a")
	a.Set("href", url)
	a.Set("download", printName(opt))
	doc.Get("body").Call("appendChild", a)
	a.Call("click")
	a.Call("remove")
	g.Get("URL").Call("revokeObjectURL", url)
	return nil
}
