package ui

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/goi-gui/goi/internal/platform"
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

// PushMessage is an incoming native push message. Route is the optional
// in-app route (or URL) carried by the payload.
type PushMessage = platform.PushMessage

var (
	pushHandlerMu sync.Mutex
	pushTokenFn   func(string)
	pushMsgFn     func(PushMessage)
	pushClickFn   func(string)
)

// PushToken returns the latest native push token (Android FCM), or "" on a
// platform without native push or before the first token arrives. The token
// also arrives through OnPushToken.
func PushToken() string { return platform.CurrentPushToken() }

// OnPushToken registers a callback for the FCM registration token. It is called
// on the UI goroutine, immediately with the current token when one already
// exists, and again whenever the token changes. Pass nil to clear it.
func OnPushToken(fn func(string)) {
	pushHandlerMu.Lock()
	pushTokenFn = fn
	pushHandlerMu.Unlock()
	if fn != nil {
		if token := platform.CurrentPushToken(); token != "" {
			fn(token)
		}
	}
}

// OnPush registers a callback for incoming native push messages. It runs on the
// UI goroutine; messages received while the app is paused are delivered when it
// resumes. Pass nil to clear it.
func OnPush(fn func(PushMessage)) {
	pushHandlerMu.Lock()
	pushMsgFn = fn
	pushHandlerMu.Unlock()
}

// OnPushClick registers a callback for notification clicks carrying a route or
// URL. It runs on the UI goroutine. When no callback is registered, the route
// is opened by the window's Router. Pass nil to clear it.
func OnPushClick(fn func(string)) {
	pushHandlerMu.Lock()
	pushClickFn = fn
	pushHandlerMu.Unlock()
}

// EnableNativePush marks FCM as enabled; the generated Android entry calls it.
func EnableNativePush() { platform.EnableNativePush() }

// AndroidPushEnabled returns 1 when FCM is enabled for this build, 0 otherwise.
// The generated Android entry hands it to Java so the first launch can ask for
// notification permission.
func AndroidPushEnabled() int {
	if platform.NativePushSupported() {
		return 1
	}
	return 0
}

// DeliverPush queues a push message for OnPush on the UI goroutine. Native
// providers and a desktop SSE/WebSocket relay use it to feed the same push
// callbacks; it is safe from any goroutine and wakes the event loop.
func DeliverPush(msg PushMessage) { platform.QueuePushMessage(msg) }

// DeliverPushClick queues a notification click route for OnPushClick or the
// window Router. It is safe from any goroutine.
func DeliverPushClick(route string) { platform.QueuePushClick(route) }

// QueueNativePushToken receives an FCM token from the generated entry.
func QueueNativePushToken(token string) { platform.QueuePushToken(token) }

// QueueNativePushMessage receives an FCM message JSON from the generated entry.
func QueueNativePushMessage(raw string) { platform.QueuePushMessageJSON(raw) }

// QueueNativePushClick receives a notification click route from the generated
// entry.
func QueueNativePushClick(route string) { platform.QueuePushClick(route) }

func takePushHandlers() (token func(string), msg func(PushMessage), click func(string)) {
	pushHandlerMu.Lock()
	defer pushHandlerMu.Unlock()
	return pushTokenFn, pushMsgFn, pushClickFn
}

// dispatchPush drains native push events on the UI goroutine. It returns true
// when a click route needs a frame to show its new route.
func (a *App) dispatchPush() bool {
	tokenFn, msgFn, clickFn := takePushHandlers()
	if token, ok := platform.TakePushToken(); ok && tokenFn != nil {
		tokenFn(token)
	}
	for {
		msg, ok := platform.TakePushMessage()
		if !ok {
			break
		}
		if msgFn != nil {
			msgFn(msg)
		}
	}
	changed := false
	for {
		route, ok := platform.TakePushClick()
		if !ok {
			break
		}
		if clickFn != nil {
			clickFn(route)
		} else if r := a.pushRouter(); r != nil {
			r.OpenURL(route)
			changed = true
		}
	}
	return changed
}

func (a *App) pushRouter() *Router {
	if a == nil {
		return nil
	}
	root := a.rootOrSelf()
	if root == nil || root.win == nil {
		return nil
	}
	return root.win.Router()
}
