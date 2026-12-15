//go:build !js

package ui

import "github.com/goi-gui/goi/internal/platform"

// PrintSupported reports whether this platform has a print path. On Linux,
// macOS and other Unix builds it checks for CUPS lp/lpr; Windows checks for
// PowerShell; Android is not wired yet.
func PrintSupported() bool { return platform.PrintSupported() }

// Print builds a PDF from the window and sends it to the platform printer.
// opt.Vector exports vector shapes and selectable text; otherwise the window is
// rasterized. Desktop Linux/macOS use lp or lpr (direct print to the default
// CUPS printer); Windows uses the default PDF viewer's Print verb. Call it on
// the UI goroutine, like Screenshot. If no print path is available it returns
// ErrPrintUnsupported and the caller can offer SavePDF instead.
func (w *Window) Print(opt PDFOptions) error {
	if w == nil || w.app == nil {
		return ErrPrintUnsupported
	}
	data, err := w.pdfBytes(opt)
	if err != nil {
		return err
	}
	return platform.PrintPDF(printName(opt), data)
}
