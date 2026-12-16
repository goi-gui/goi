package platform

import (
	"encoding/json"
	"strings"
	"sync"
)

// PushMessage is one incoming native push notification.
type PushMessage struct {
	Title string            `json:"title"`
	Body  string            `json:"body"`
	Route string            `json:"route,omitempty"`
	Data  map[string]string `json:"data,omitempty"`
}

var (
	pushMu       sync.Mutex
	nativePush   bool
	pushToken    string
	pushFresh    bool
	pushMessages []PushMessage
	pushClicks   []string
)

// EnableNativePush marks the generated Android project as having FCM wired.
// The generated entry calls it when android.googleServices is configured.
func EnableNativePush() {
	pushMu.Lock()
	nativePush = true
	pushMu.Unlock()
	if enableNativePush != nil {
		enableNativePush()
	}
}

// enableNativePush starts APNs registration on platforms that register
// directly instead of waiting for an Android activity poll.
var enableNativePush func()

// NativePushSupported reports whether FCM was enabled for this Android build.
func NativePushSupported() bool {
	pushMu.Lock()
	defer pushMu.Unlock()
	return nativePush
}

// QueuePushToken records a new FCM registration token and wakes the loop.
func QueuePushToken(token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	pushMu.Lock()
	pushToken = token
	pushFresh = true
	pushMu.Unlock()
	PostEmptyEvent()
}

// CurrentPushToken returns the latest native push token, or "".
func CurrentPushToken() string {
	pushMu.Lock()
	defer pushMu.Unlock()
	return pushToken
}

// TakePushToken returns the token once when it changed since the last call.
func TakePushToken() (string, bool) {
	pushMu.Lock()
	defer pushMu.Unlock()
	if !pushFresh {
		return "", false
	}
	pushFresh = false
	return pushToken, true
}

// QueuePushMessageJSON parses and queues a message the Android FCM service
// forwarded. Route falls back to data.route/data.url when the top-level route
// is absent.
func QueuePushMessageJSON(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	var msg PushMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		return
	}
	if msg.Route == "" && msg.Data != nil {
		if v := msg.Data["route"]; v != "" {
			msg.Route = v
		} else if v := msg.Data["url"]; v != "" {
			msg.Route = v
		}
	}
	QueuePushMessage(msg)
}

// QueuePushMessage queues a push message for delivery on the UI goroutine. It
// is safe to call from any goroutine and wakes the event loop.
func QueuePushMessage(msg PushMessage) {
	if msg.Route == "" && msg.Data != nil {
		if v := msg.Data["route"]; v != "" {
			msg.Route = v
		} else if v := msg.Data["url"]; v != "" {
			msg.Route = v
		}
	}
	pushMu.Lock()
	pushMessages = append(pushMessages, msg)
	pushMu.Unlock()
	PostEmptyEvent()
}

// TakePushMessage pops the oldest queued native push message.
func TakePushMessage() (PushMessage, bool) {
	pushMu.Lock()
	defer pushMu.Unlock()
	if len(pushMessages) == 0 {
		return PushMessage{}, false
	}
	msg := pushMessages[0]
	pushMessages = pushMessages[1:]
	return msg, true
}

// QueuePushClick records a notification click route and wakes the loop.
func QueuePushClick(route string) {
	route = strings.TrimSpace(route)
	if route == "" {
		return
	}
	pushMu.Lock()
	pushClicks = append(pushClicks, route)
	pushMu.Unlock()
	PostEmptyEvent()
}

// TakePushClick pops the oldest notification click route.
func TakePushClick() (string, bool) {
	pushMu.Lock()
	defer pushMu.Unlock()
	if len(pushClicks) == 0 {
		return "", false
	}
	route := pushClicks[0]
	pushClicks = pushClicks[1:]
	return route, true
}
