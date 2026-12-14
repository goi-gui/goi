//go:build !android && !linux && !darwin && !windows

package platform

// SecureSet reports that this platform has no secure store.
func SecureSet(service, key, value string) error { return ErrSecureUnsupported }

// SecureGet reports that this platform has no secure store.
func SecureGet(service, key string) (string, error) { return "", ErrSecureUnsupported }

// SecureDelete reports that this platform has no secure store.
func SecureDelete(service, key string) error { return ErrSecureUnsupported }

// BiometricsAvailable reports that this platform has no biometric prompt.
func BiometricsAvailable() bool { return false }

// Authenticate is unavailable here.
func Authenticate(string) (bool, error) { return false, ErrBiometricUnsupported }
