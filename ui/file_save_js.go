//go:build js

package ui

import "path/filepath"

func saveFileBytes(path string, data []byte) error {
	mime, _ := mimeForPattern(filepath.Ext(path))
	return downloadBytes(path, data, mime)
}
