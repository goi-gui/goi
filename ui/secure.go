package ui

import (
	"errors"

	"github.com/goi-gui/goi/internal/platform"
)

var (
	// ErrSecureNotFound is returned when the key has no stored value.
	ErrSecureNotFound = platform.ErrSecureNotFound
	// ErrSecureUnsupported is returned on a platform without a secure store.
	ErrSecureUnsupported = platform.ErrSecureUnsupported
	// ErrBiometricUnsupported is returned when the platform has no biometric
	// prompt, or nothing is enrolled.
	ErrBiometricUnsupported = platform.ErrBiometricUnsupported
)

// SecureStore keeps a few secrets in the operating system's secure storage:
// Android Keystore with private preferences, macOS Keychain, Windows Credential
// Manager and the Linux Secret Service. Values are encrypted at rest; the app
// can read them without a prompt unless it asks for one with Authenticate.
//
// A service names the app, usually its id. The store is safe to keep and pass
// around; service and key must be non-empty.
//
// Set, Get and Delete may block while the OS keyring answers. On Android the
// activity poll carries the request, so the wait can include a poll interval;
// on a phone a biometric prompt can keep it open until the user answers. Call
// them from a goroutine when the UI must keep painting.
type SecureStore struct {
	service string
}

// NewSecureStore returns a store for service, usually the app id.
func NewSecureStore(service string) *SecureStore {
	return &SecureStore{service: service}
}

// Set stores value under key, replacing an older value.
func (s *SecureStore) Set(key, value string) error {
	if err := s.check(key); err != nil {
		return err
	}
	return platform.SecureSet(s.service, key, value)
}

// Get returns the value stored under key, or ErrSecureNotFound.
func (s *SecureStore) Get(key string) (string, error) {
	if err := s.check(key); err != nil {
		return "", err
	}
	return platform.SecureGet(s.service, key)
}

// Delete removes the value under key. A missing key is not an error.
func (s *SecureStore) Delete(key string) error {
	if err := s.check(key); err != nil {
		return err
	}
	return platform.SecureDelete(s.service, key)
}

func (s *SecureStore) check(key string) error {
	if s == nil || s.service == "" {
		return errors.New("ui: a SecureStore needs a service name, usually the app id")
	}
	if key == "" {
		return errors.New("ui: a secure key cannot be empty")
	}
	return nil
}

// BiometricsAvailable reports whether the platform has a system biometric
// prompt: true on Android, false on the desktop. A phone with nothing enrolled
// still reports true here; Authenticate then returns ErrBiometricUnsupported.
func BiometricsAvailable() bool { return platform.BiometricsAvailable() }

// Authenticate asks the platform for a biometric confirmation, such as Face
// Unlock or a fingerprint. It blocks until the prompt closes: true when the user
// confirmed, false when they canceled, and ErrBiometricUnsupported when the
// platform or the device cannot ask. On Android it shows the system
// BiometricPrompt.
//
// The store is encrypted at rest but its key is not bound to this prompt, so a
// caller that needs the secret behind biometrics calls Authenticate first and
// only reads on success.
func Authenticate(reason string) (bool, error) {
	return platform.Authenticate(reason)
}
