//go:build ios && (webview || all)

package platform

import (
	"sync"
	"unsafe"
)

type iosWebview struct {
	ptr     unsafe.Pointer
	onMsg   func(string)
	onFocus func()
	visible bool
	bounds  [4]float64
}

var (
	iosWebviewMu   sync.Mutex
	iosWebviews    = map[int]*iosWebview{}
	iosWebviewNext int
	iosWebviewMsgs []iosWebviewMsg
)

type iosWebviewMsg struct {
	id  int
	msg string
}

// InitWebview has nothing to load: WKWebView ships with UIKit.
func InitWebview() error { return nil }

// NewWebview creates a WKWebView as a subview of the SDL window's root view.
func NewWebview(parent *Window, onMessage func(string), onFocus func()) (Webview, error) {
	win := iosUIWindow(parent)
	if win == nil {
		return nil, ErrWebviewUnsupported
	}
	iosWebviewMu.Lock()
	iosWebviewNext++
	id := iosWebviewNext
	iosWebviewMu.Unlock()
	ptr := iosWebviewCreate(win, id)
	if ptr == nil {
		return nil, ErrWebviewUnsupported
	}
	w := &iosWebview{ptr: ptr, onMsg: onMessage, onFocus: onFocus, visible: false}
	iosWebviewMu.Lock()
	iosWebviews[id] = w
	iosWebviewMu.Unlock()
	return w, nil
}

// iosWebviewDeliver records a message posted from the page's JS bridge.
func iosWebviewDeliver(id int, msg string) {
	iosWebviewMu.Lock()
	iosWebviewMsgs = append(iosWebviewMsgs, iosWebviewMsg{id: id, msg: msg})
	iosWebviewMu.Unlock()
	PostEmptyEvent()
}

// PumpWebviews delivers page messages on the UI goroutine.
func PumpWebviews() bool {
	iosWebviewMu.Lock()
	msgs := iosWebviewMsgs
	iosWebviewMsgs = nil
	byID := make(map[int]*iosWebview, len(iosWebviews))
	for id, w := range iosWebviews {
		byID[id] = w
	}
	iosWebviewMu.Unlock()
	for _, m := range msgs {
		if w := byID[m.id]; w != nil && w.onMsg != nil {
			w.onMsg(m.msg)
		}
	}
	return false
}

// SetWebviewFocus lets WKWebView keep its own first responder state.
func SetWebviewFocus(bool) {}

// WebviewsLoading is false because WKWebView renders independently.
func WebviewsLoading() bool { return false }

func (w *iosWebview) SetBounds(x, y, width, height, clipX, clipY, clipW, clipH float64) {
	w.bounds = [4]float64{x, y, width, height}
	x, y, width, height = clipWebviewRect(x, y, width, height, clipX, clipY, clipW, clipH)
	iosWebviewSetBounds(w.ptr, x, y, width, height)
}
func (w *iosWebview) SetVisible(visible bool) {
	if w.visible == visible {
		return
	}
	w.visible = visible
	iosWebviewSetVisible(w.ptr, visible)
}
func (w *iosWebview) Load(src string)            { iosWebviewLoadURL(w.ptr, src) }
func (w *iosWebview) LoadHTML(html, base string) { iosWebviewLoadHTML(w.ptr, html, base) }
func (w *iosWebview) Reload()                    { iosWebviewReload(w.ptr) }
func (w *iosWebview) GoBack() bool               { return iosWebviewGoBack(w.ptr) }
func (w *iosWebview) GoForward() bool            { return iosWebviewGoForward(w.ptr) }
func (w *iosWebview) Eval(js string)             { iosWebviewEval(w.ptr, js) }
func (w *iosWebview) SetZoom(z float64)          { iosWebviewSetZoom(w.ptr, z) }
func (w *iosWebview) SetUserAgent(ua string)     { iosWebviewSetUserAgent(w.ptr, ua) }
func (w *iosWebview) SetDevtools(bool)           {}
func (w *iosWebview) ForwardKey(Key, Mods)       {}
func (w *iosWebview) ForwardText(rune)           {}
func (w *iosWebview) ForwardPointer(PointerKind, float64, float64, int, float64, float64, bool) {
}
func (w *iosWebview) Focus() { iosWebviewFocus(w.ptr) }
func (w *iosWebview) Destroy() {
	iosWebviewMu.Lock()
	for id, v := range iosWebviews {
		if v == w {
			delete(iosWebviews, id)
			break
		}
	}
	iosWebviewMu.Unlock()
	iosWebviewDestroy(w.ptr)
	w.ptr = nil
}

// Keep unsafe referenced for platforms where the bridge takes raw pointers.
var _ unsafe.Pointer
