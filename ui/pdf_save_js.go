//go:build js

package ui

import (
	"bytes"
	"errors"
	"io"
)

// savePDFFile builds the PDF and downloads it: a page has no path to write to,
// so the file goes to the user's downloads named after path's base name.
func savePDFFile(path string, write func(io.Writer) error) error {
	if path == "" {
		return errors.New("ui: save needs a file name")
	}
	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		return err
	}
	return downloadBytes(path, buf.Bytes(), "application/pdf")
}
