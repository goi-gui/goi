//go:build webview || all

package platform

import (
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
)

// Android has no in-process engine: the activity owns an android.webkit.WebView
// above the SDL surface, and this side queues what it should do. A page message
// comes back through a native call into QueueWebviewMessage, and PumpWebviews
// delivers it on the UI goroutine. The view takes its own touches and its own
// keyboard, so the forwarding methods do nothing here.

var (
	webviewMu     sync.Mutex
	webviewNextID int
	webviewCmds   []string
	webviewMsgs   []webviewMessage
	webviewByID   = map[int]*androidWebview{}
)

type webviewMessage struct {
	id  int
	msg string
}

type androidWebview struct {
	id      int
	onMsg   func(string)
	onFocus func()
	visible bool
}

// InitWebview needs no toolkit on Android: the activity has the engine.
func InitWebview() error { return nil }

// NewWebview asks the activity for one native view and returns its handle.
func NewWebview(parent *Window, onMessage func(string), onFocus func()) (Webview, error) {
	webviewMu.Lock()
	webviewNextID++
	id := webviewNextID
	w := &androidWebview{id: id, onMsg: onMessage, onFocus: onFocus, visible: true}
	webviewByID[id] = w
	webviewMu.Unlock()
	queueWebviewCommand("create", id, "")
	return w, nil
}

// queueWebviewCommand appends one command: kind, id and a base64 payload, so a
// URL or a page's HTML crosses the line without escaping.
func queueWebviewCommand(kind string, id int, payload string) {
	cmd := fmt.Sprintf("%s\n%d\n%s", kind, id, base64.StdEncoding.EncodeToString([]byte(payload)))
	webviewMu.Lock()
	webviewCmds = append(webviewCmds, cmd)
	webviewMu.Unlock()
	PostEmptyEvent()
}

func (w *androidWebview) command(kind, payload string) { queueWebviewCommand(kind, w.id, payload) }

func (w *androidWebview) SetBounds(x, y, width, height, clipX, clipY, clipW, clipH float64) {
	x, y, width, height = clipWebviewRect(x, y, width, height, clipX, clipY, clipW, clipH)
	w.command("rect", fmt.Sprintf("%v\n%v\n%v\n%v", x, y, width, height))
}

func (w *androidWebview) SetVisible(visible bool) {
	if visible == w.visible {
		return
	}
	w.visible = visible
	flag := "0"
	if visible {
		flag = "1"
	}
	w.command("visible", flag)
}

func (w *androidWebview) Load(src string) { w.command("load", src) }
func (w *androidWebview) LoadHTML(html, base string) {
	w.command("html", base+"\n"+html)
}
func (w *androidWebview) Reload()                     { w.command("reload", "") }
func (w *androidWebview) GoBack() bool                { w.command("back", ""); return true }
func (w *androidWebview) GoForward() bool             { w.command("forward", ""); return true }
func (w *androidWebview) Eval(js string)              { w.command("eval", js) }
func (w *androidWebview) SetZoom(z float64)           { w.command("zoom", fmt.Sprintf("%v", z)) }
func (w *androidWebview) SetUserAgent(ua string)      { w.command("useragent", ua) }
func (w *androidWebview) SetDevtools(bool)            {}
func (w *androidWebview) ForwardKey(k Key, mods Mods) {}
func (w *androidWebview) ForwardText(r rune)          {}
func (w *androidWebview) ForwardPointer(PointerKind, float64, float64, int, float64, float64, bool) {
}
func (w *androidWebview) Focus() { w.command("focus", "") }
func (w *androidWebview) Destroy() {
	webviewMu.Lock()
	delete(webviewByID, w.id)
	webviewMu.Unlock()
	w.command("destroy", "")
}

// TakeWebviewCommand returns the next command for the activity, or "".
func TakeWebviewCommand() string {
	webviewMu.Lock()
	defer webviewMu.Unlock()
	if len(webviewCmds) == 0 {
		return ""
	}
	cmd := webviewCmds[0]
	webviewCmds = webviewCmds[1:]
	return cmd
}

// QueueWebviewMessage is what the activity calls when a page posts through its
// bridge. The message is delivered on the UI goroutine by PumpWebviews.
func QueueWebviewMessage(id int, msg string) {
	webviewMu.Lock()
	webviewMsgs = append(webviewMsgs, webviewMessage{id: id, msg: msg})
	webviewMu.Unlock()
	PostEmptyEvent()
}

// PumpWebviews delivers page messages and reports whether commands are waiting.
func PumpWebviews() bool {
	webviewMu.Lock()
	msgs := webviewMsgs
	webviewMsgs = nil
	pending := len(webviewCmds) > 0
	byID := make(map[int]*androidWebview, len(webviewByID))
	for id, w := range webviewByID {
		byID[id] = w
	}
	webviewMu.Unlock()
	for _, m := range msgs {
		if w, ok := byID[m.id]; ok && w.onMsg != nil {
			w.onMsg(m.msg)
		}
	}
	return pending
}

// SetWebviewFocus is a no-op: the native view owns its own focus.
func SetWebviewFocus(bool) {}

// WebviewsLoading is false: the native view runs its own renderer, so no goi
// frame has to wait for it.
func WebviewsLoading() bool { return false }

var _ = strings.TrimSpace
