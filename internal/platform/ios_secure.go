//go:build ios

package platform

// SecureSet stores a value in the iOS keychain. The item is available after
// the first unlock and stays on this device only.
func SecureSet(service, key, value string) error {
	status := iosKeychainSet(service, key, value)
	if status != 0 {
		return ErrSecureUnsupported
	}
	return nil
}

// SecureGet reads a keychain value, returning ErrSecureNotFound when absent.
func SecureGet(service, key string) (string, error) {
	value, ok := iosKeychainGet(service, key)
	if !ok {
		return "", ErrSecureNotFound
	}
	return value, nil
}

// SecureDelete removes a keychain item. A missing item is not an error.
func SecureDelete(service, key string) error {
	_ = iosKeychainDelete(service, key)
	return nil
}

// BiometricsAvailable reports whether Face ID / Touch ID can be evaluated.
func BiometricsAvailable() bool { return iosBiometricAvailable() }

// Authenticate asks for Face ID / Touch ID confirmation.
func Authenticate(reason string) (bool, error) {
	switch iosAuthenticate(reason, 60) {
	case 1:
		return true, nil
	case 0:
		return false, nil
	default:
		return false, ErrBiometricUnsupported
	}
}
