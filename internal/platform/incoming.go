package platform

import "sync"

// openURL and sharedText are what the activity was opened with: a link that
// names the app's scheme, or the text another app shared. Each is taken once,
// so an app that reads it in Bind gets it exactly once per launch.
var (
	incomingMu sync.Mutex
	openURL    string
	sharedText string
)

// QueueIncoming stores a link or shared text the Android activity received.
func QueueIncoming(url, text string) {
	incomingMu.Lock()
	if url != "" {
		openURL = url
	}
	if text != "" {
		sharedText = text
	}
	incomingMu.Unlock()
	PostEmptyEvent()
}

// TakeOpenURL returns the link the app was opened with, once.
func TakeOpenURL() string {
	incomingMu.Lock()
	defer incomingMu.Unlock()
	url := openURL
	openURL = ""
	return url
}

// TakeSharedText returns the text another app shared into this one, once.
func TakeSharedText() string {
	incomingMu.Lock()
	defer incomingMu.Unlock()
	text := sharedText
	sharedText = ""
	return text
}
