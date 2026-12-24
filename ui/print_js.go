//go:build js

package ui

import "errors"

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
	if err := downloadBytes(printName(opt), data, "application/pdf"); err != nil {
		return ErrPrintUnsupported
	}
	return nil
}
