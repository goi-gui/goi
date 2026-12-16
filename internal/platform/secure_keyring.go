//go:build (linux && !android) || (darwin && !ios) || windows

package platform

import (
	"errors"

	"github.com/zalando/go-keyring"
)

// SecureSet stores value under service/key in the OS keyring.
func SecureSet(service, key, value string) error {
	return keyring.Set(service, key, value)
}

// SecureGet reads the value keyed by service/key.
func SecureGet(service, key string) (string, error) {
	value, err := keyring.Get(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrSecureNotFound
	}
	return value, err
}

// SecureDelete removes the value keyed by service/key. A key that is not there
// is already the state the caller wants.
func SecureDelete(service, key string) error {
	err := keyring.Delete(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// BiometricsAvailable reports whether the desktop has a standard biometric
// prompt. It does not; an app can offer a password instead.
func BiometricsAvailable() bool { return false }

// Authenticate is unavailable on the desktop.
func Authenticate(string) (bool, error) { return false, ErrBiometricUnsupported }
