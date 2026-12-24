//go:build !js && !wasip1

package main

import (
	"errors"
	"os"
	"path/filepath"
)

// writeFileIfChanged writes content only when path is missing or differs, so a
// repeated build does not rewrite unchanged generated files.
func writeFileIfChanged(path, content string, perm os.FileMode) error {
	b, err := os.ReadFile(path)
	if err == nil && string(b) == content {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), perm)
}
