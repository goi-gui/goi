//go:build !windows && !darwin && !js && !wasip1

package update

import "os"

func installStaged(exe, staged string) error {
	if err := os.Chmod(staged, 0o755); err != nil {
		return err
	}
	if err := os.Rename(staged, exe); err != nil {
		return err
	}
	return nil
}
