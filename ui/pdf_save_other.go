//go:build !js

package ui

import (
	"io"
	"os"
	"path/filepath"
)

// savePDFFile writes a PDF atomically: a temporary file in the destination
// directory is renamed only after the writer succeeds.
func savePDFFile(path string, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, ".goi-pdf-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	clean := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if err := write(tmp); err != nil {
		clean()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
