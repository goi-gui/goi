//go:build !js

package ui

import "github.com/goi-gui/goi/internal/platform"

// PushSupported reports whether this platform can register for remote push
// notifications. Desktop builds have no native provider wired; Android returns
// true when FCM is configured in goi.yaml.
func PushSupported() bool { return platform.NativePushSupported() }

// PushSubscribe registers a browser PWA for Web Push. On a built page it asks
// for notification permission, waits for the service worker, subscribes with
// the VAPID public key, and hands done the subscription JSON so the app can send
// it to its server. On desktop and Android it calls done with
// ErrPushUnsupported; done may run before PushSubscribe returns.
func PushSubscribe(vapidPublicKey string, done func(subscription string, err error)) {
	if done != nil {
		done("", ErrPushUnsupported)
	}
}

// PushUnsubscribe removes the page's Web Push subscription. On platforms
// without push it reports ErrPushUnsupported.
func PushUnsubscribe(done func(err error)) {
	if done != nil {
		done(ErrPushUnsupported)
	}
}

// CurrentPushSubscription reports the page's active Web Push subscription JSON.
// On platforms without browser Web Push it reports ErrPushUnsupported.
func CurrentPushSubscription(done func(subscription string, err error)) {
	if done != nil {
		done("", ErrPushUnsupported)
	}
}

// startWebPush is browser-only.
func (*App) startWebPush() {}

// OnPushSubscription is a no-op outside browser Web Push.
func OnPushSubscription(func(string)) {}
