//go:build !js && (webview || all) && !linux && !windows && !darwin && !android && !ios

package platform

// InitWebview needs no toolkit when this platform has no native web view.
func InitWebview() error { return nil }

// NewWebview reports that this platform has no native web view.
func NewWebview(parent *Window, onMessage func(string), onFocus func()) (Webview, error) {
	return nil, ErrWebviewUnsupported
}

// PumpWebviews has no toolkit loop to advance.
func PumpWebviews() bool { return false }

// SetWebviewFocus is a no-op: this platform lets the engine take focus itself.
func SetWebviewFocus(bool) {}

// WebviewsLoading is false: this platform does not poll its engine.
func WebviewsLoading() bool { return false }

// TakeWebviewCommand is empty without the webview build tag: no native view
// exists to command.
func TakeWebviewCommand() string { return "" }

// QueueWebviewMessage drops a page message without the webview build tag.
func QueueWebviewMessage(int, string) {}
