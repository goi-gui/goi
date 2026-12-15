//go:build !js

package ui

// PushSupported reports whether this platform can register for remote push
// notifications. Desktop builds and Android have no push provider wired yet,
// so this is false outside a browser PWA build.
func PushSupported() bool { return false }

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
