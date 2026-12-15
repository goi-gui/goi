package ui

import (
	"bytes"
	"fmt"
	"io"

	"github.com/goi-gui/goi/internal/platform"
)

// ErrPrintUnsupported is returned when the platform has no print path. On
// desktop it means no CUPS lp/lpr (or PowerShell on Windows) was found; on
// Android and wasm there is no native print bridge yet.
var ErrPrintUnsupported = platform.ErrPrintUnsupported

// PrintOptions? PDFOptions controls the generated document.
//
// pdfBytes builds the PDF bytes for Print from the window's current state.
func (w *Window) pdfBytes(opt PDFOptions) ([]byte, error) {
	if opt.Vector {
		list, d, lw, lh, _, err := w.captureDisplayList(CaptureOptions{})
		if err != nil {
			return nil, err
		}
		links := collectPDFLinks(w.tree, d.input)
		page := pdfVectorPage{ops: list.Ops, width: lw, height: lh, links: links}
		var buf bytes.Buffer
		if err := writeVectorPDFPages(&buf, []pdfVectorPage{page}, opt); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	img, err := w.Screenshot()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := WritePDFPages(&buf, []PDFPage{{Image: img}}, opt); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// printName chooses a safe document name for the temporary print file.
func printName(opt PDFOptions) string {
	name := opt.Title
	if name == "" {
		name = "document"
	}
	return fmt.Sprintf("%s.pdf", name)
}

var _ io.Writer
