//go:build !js

package ui

import "os"

func saveFileBytes(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}
