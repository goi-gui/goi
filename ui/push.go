package ui

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// Push notification errors and helpers shared by every build.
var (
	// ErrPushUnsupported is returned when the current platform or page cannot
	// register for push notifications. Only built browser PWAs are wired today.
	ErrPushUnsupported = errors.New("ui: push notifications are not available on this platform")
	// ErrPushPermission is returned when the user refuses notification permission.
	ErrPushPermission = errors.New("ui: push notification permission was not granted")
)

// decodeVAPID decodes a VAPID public key from base64url (with or without
// padding). Web Push requires the uncompressed P-256 point, 65 bytes starting
// with 0x04.
func decodeVAPID(key string) ([]byte, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, fmt.Errorf("ui: push needs a VAPID public key")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(key, "="))
	if err != nil {
		return nil, fmt.Errorf("ui: push VAPID public key: %w", err)
	}
	if len(raw) != 65 || raw[0] != 0x04 {
		return nil, fmt.Errorf("ui: push VAPID public key must be a 65-byte uncompressed P-256 key")
	}
	return raw, nil
}
