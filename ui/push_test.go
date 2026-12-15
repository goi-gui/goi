package ui

import (
	"encoding/base64"
	"errors"
	"testing"
)

func TestDecodeVAPID(t *testing.T) {
	raw := make([]byte, 65)
	raw[0] = 0x04
	for i := 1; i < len(raw); i++ {
		raw[i] = byte(i)
	}
	for _, key := range []string{
		base64.RawURLEncoding.EncodeToString(raw),
		base64.URLEncoding.EncodeToString(raw),
		"  " + base64.RawURLEncoding.EncodeToString(raw) + "\n",
	} {
		got, err := decodeVAPID(key)
		if err != nil {
			t.Errorf("decodeVAPID(%q): %v", key, err)
			continue
		}
		if len(got) != 65 || got[0] != 0x04 {
			t.Errorf("decoded key = %d bytes starting %#x", len(got), got[0])
		}
	}
	for _, bad := range []string{"", "not base64!", base64.RawURLEncoding.EncodeToString(raw[:64]), base64.RawURLEncoding.EncodeToString(append([]byte{0x05}, raw[1:]...))} {
		if _, err := decodeVAPID(bad); err == nil {
			t.Errorf("decodeVAPID(%q) succeeded", bad)
		}
	}
}

func TestPushUnsupportedOffBrowser(t *testing.T) {
	if PushSupported() {
		t.Skip("browser build")
	}
	var gotErr error
	calls := 0
	PushSubscribe("key", func(sub string, err error) {
		calls++
		if sub != "" {
			t.Errorf("subscription = %q, want empty", sub)
		}
		gotErr = err
	})
	if calls != 1 || !errors.Is(gotErr, ErrPushUnsupported) {
		t.Fatalf("PushSubscribe = calls %d, err %v", calls, gotErr)
	}
	gotErr = nil
	PushUnsubscribe(func(err error) { gotErr = err })
	if !errors.Is(gotErr, ErrPushUnsupported) {
		t.Fatalf("PushUnsubscribe = %v", gotErr)
	}
	PushSubscribe("key", nil)
	PushUnsubscribe(nil)
	gotErr = nil
	CurrentPushSubscription(func(sub string, err error) {
		if sub != "" {
			t.Errorf("subscription = %q, want empty", sub)
		}
		gotErr = err
	})
	if !errors.Is(gotErr, ErrPushUnsupported) {
		t.Fatalf("CurrentPushSubscription = %v", gotErr)
	}
	CurrentPushSubscription(nil)
}
