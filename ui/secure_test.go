package ui

import (
	"errors"
	"runtime"
	"testing"
)

// TestSecureStoreValidation keeps invalid calls from reaching the platform
// keyring, where an empty service would name nothing.
func TestSecureStoreValidation(t *testing.T) {
	empty := NewSecureStore("")
	if err := empty.Set("token", "x"); err == nil {
		t.Fatal("an empty service was accepted")
	}
	if _, err := empty.Get("token"); err == nil {
		t.Fatal("an empty service was accepted")
	}
	if err := empty.Delete("token"); err == nil {
		t.Fatal("an empty service was accepted")
	}

	store := NewSecureStore("goi.test")
	if err := store.Set("", "x"); err == nil {
		t.Fatal("an empty key was accepted")
	}
	if _, err := store.Get(""); err == nil {
		t.Fatal("an empty key was accepted")
	}
}

// TestAuthenticateUnavailableOnDesktop: the desktop has no standard prompt; a
// phone reports its own answer through Authenticate.
func TestAuthenticateUnavailableOnDesktop(t *testing.T) {
	if runtime.GOOS == "android" {
		t.Skip("Android has a prompt")
	}
	if BiometricsAvailable() {
		t.Fatal("the desktop reported a biometric prompt")
	}
	if _, err := Authenticate("test"); !errors.Is(err, ErrBiometricUnsupported) {
		t.Fatalf("Authenticate error = %v", err)
	}
}
