package platform

import "errors"

// Secure storage is a per-app keyring: the platform keeps the value encrypted
// and hands it back to this app. On Android the key lives in the Keystore and
// the ciphertext in the app's private preferences; on the desktop the OS
// keyring holds it. A backend that cannot do this reports
// ErrSecureUnsupported instead of falling back to plaintext.

var (
	// ErrSecureNotFound is returned when the key has no stored value.
	ErrSecureNotFound = errors.New("goi: secure value not found")
	// ErrSecureUnsupported is returned on a platform without a secure store.
	ErrSecureUnsupported = errors.New("goi: secure storage is not available on this platform")
	// ErrBiometricUnsupported is returned when the platform has no biometric
	// prompt, or the device has none enrolled.
	ErrBiometricUnsupported = errors.New("goi: biometric authentication is not available")
)
