//go:build js

package platform

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"syscall/js"
)

// InitWebview has nothing to prepare in a page.
func InitWebview() error { return nil }

// StartVideo is a no-op: the browser provides the canvas.
func StartVideo() error { return nil }

// The browser web view is an iframe laid over the canvas and cropped by a
// wrapper, so a clipped or scrolled view shows the same part of the page the
// design laid out. Cross-origin pages keep the browser's own sandbox rules.
type jsWebview struct {
	parent *Window
	wrap   js.Value
	frame  js.Value

	msgFn   js.Func
	focusFn js.Func

	x, y, fw, fh   float64
	cx, cy, cw, ch float64

	src, html, base string
	visible         bool
	focusPending    bool
	destroyed       bool
}

var (
	jsWebviewMu    sync.Mutex
	jsWebviewQueue []func()
)

func enqueueJSWebview(fn func()) {
	if fn == nil {
		return
	}
	jsWebviewMu.Lock()
	jsWebviewQueue = append(jsWebviewQueue, fn)
	jsWebviewMu.Unlock()
	PostEmptyEvent()
}

// PumpWebviews delivers page messages and focus changes on the UI goroutine,
// the same place the native backends deliver them.
func PumpWebviews() bool {
	for {
		jsWebviewMu.Lock()
		if len(jsWebviewQueue) == 0 {
			jsWebviewMu.Unlock()
			return false
		}
		fn := jsWebviewQueue[0]
		jsWebviewQueue = jsWebviewQueue[1:]
		jsWebviewMu.Unlock()
		fn()
	}
}

// SetWebviewFocus is a no-op: the iframe owns its keyboard focus.
func SetWebviewFocus(bool) {}

// WebviewsLoading is false: the browser loads its own iframe.
func WebviewsLoading() bool { return false }

// NewWebview creates an iframe over the canvas. Inline HTML and same-origin
// pages work; a cross-origin page that refuses framing shows the browser's
// block, the same as any other embedded page.
func NewWebview(parent *Window, onMessage func(string), onFocus func()) (Webview, error) {
	if parent == nil || parent.canvas.IsUndefined() || parent.canvas.IsNull() {
		return nil, ErrWebviewUnsupported
	}
	doc := js.Global().Get("document")
	if doc.Type() != js.TypeObject {
		return nil, ErrWebviewUnsupported
	}
	wrap := doc.Call("createElement", "div")
	ws := wrap.Get("style")
	ws.Set("position", "fixed")
	ws.Set("overflow", "hidden")
	ws.Set("zIndex", "1")
	ws.Set("display", "none")
	ws.Set("pointerEvents", "auto")
	frame := doc.Call("createElement", "iframe")
	fs := frame.Get("style")
	fs.Set("position", "absolute")
	fs.Set("border", "0")
	fs.Set("background", "#fff")
	wrap.Call("appendChild", frame)
	doc.Get("body").Call("appendChild", wrap)

	w := &jsWebview{parent: parent, wrap: wrap, frame: frame}
	w.msgFn = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		e := args[0]
		src := e.Get("source")
		if src.IsUndefined() || src.IsNull() || !src.Equal(frame.Get("contentWindow")) {
			return nil
		}
		data := e.Get("data")
		if data.Type() != js.TypeString {
			return nil
		}
		text := data.String()
		enqueueJSWebview(func() {
			if !w.destroyed && onMessage != nil {
				onMessage(text)
			}
		})
		return nil
	})
	js.Global().Call("addEventListener", "message", w.msgFn)
	w.focusFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		enqueueJSWebview(func() {
			if !w.destroyed && onFocus != nil {
				onFocus()
			}
		})
		return nil
	})
	frame.Call("addEventListener", "focus", w.focusFn)
	return w, nil
}

func (w *jsWebview) SetBounds(x, y, width, height, clipX, clipY, clipW, clipH float64) {
	if w == nil || w.destroyed {
		return
	}
	w.x, w.y, w.fw, w.fh = x, y, width, height
	w.cx, w.cy, w.cw, w.ch = clipX, clipY, clipW, clipH
	if w.cw <= 0 || w.ch <= 0 {
		w.cx, w.cy = x, y
		w.cw, w.ch = width, height
	}
	w.layout()
}

func (w *jsWebview) layout() {
	if w.destroyed || w.fw <= 0 || w.fh <= 0 || w.cw <= 0 || w.ch <= 0 {
		return
	}
	rect := w.parent.canvas.Call("getBoundingClientRect")
	left := rect.Get("left").Float() + w.cx
	top := rect.Get("top").Float() + w.cy
	ws := w.wrap.Get("style")
	ws.Set("left", px(left))
	ws.Set("top", px(top))
	ws.Set("width", px(w.cw))
	ws.Set("height", px(w.ch))
	fs := w.frame.Get("style")
	fs.Set("left", px(w.x-w.cx))
	fs.Set("top", px(w.y-w.cy))
	fs.Set("width", px(w.fw))
	fs.Set("height", px(w.fh))
}

func px(v float64) string { return fmt.Sprintf("%.2fpx", v) }

func (w *jsWebview) SetVisible(v bool) {
	if w == nil || w.destroyed {
		return
	}
	w.visible = v
	if v {
		w.wrap.Get("style").Set("display", "block")
		w.layout()
		if w.focusPending {
			w.focusPending = false
			w.frame.Call("focus")
		}
		return
	}
	w.wrap.Get("style").Set("display", "none")
}

func (w *jsWebview) Load(src string) {
	if w == nil || w.destroyed {
		return
	}
	w.src, w.html, w.base = src, "", ""
	w.frame.Call("removeAttribute", "srcdoc")
	w.frame.Set("src", src)
}

func (w *jsWebview) LoadHTML(html, base string) {
	if w == nil || w.destroyed {
		return
	}
	w.src, w.html, w.base = "", html, base
	w.frame.Call("removeAttribute", "src")
	w.frame.Set("srcdoc", wrapWebviewHTML(html, base))
}

func escapeAttr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return strings.ReplaceAll(s, "<", "&lt;")
}

const webviewBridge = `<script>(function(){function goiPost(m){try{parent.postMessage(String(m),"*");}catch(e){}}window.goi=window.goi||{};window.goi.postMessage=goiPost;window.webkit=window.webkit||{};window.webkit.messageHandlers=window.webkit.messageHandlers||{};window.webkit.messageHandlers.goi={postMessage:goiPost};})();</script>`

func wrapWebviewHTML(html, base string) string {
	insert := webviewBridge
	if base != "" {
		insert = `<base href="` + escapeAttr(base) + `">` + insert
	}
	lower := strings.ToLower(html)
	if i := strings.Index(lower, "<head"); i >= 0 {
		if j := strings.IndexByte(html[i:], '>'); j >= 0 {
			pos := i + j + 1
			return html[:pos] + insert + html[pos:]
		}
	}
	if strings.Contains(lower, "<html") || strings.Contains(lower, "<!doctype") {
		return insert + html
	}
	return `<!doctype html><html><head><meta charset="utf-8">` + insert + `</head><body>` + html + `</body></html>`
}

func tryJS(fn func()) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	fn()
	return true
}

func (w *jsWebview) Reload() {
	if w == nil || w.destroyed {
		return
	}
	if w.html != "" {
		w.LoadHTML(w.html, w.base)
		return
	}
	if w.src != "" {
		w.Load(w.src)
	}
}

func (w *jsWebview) GoBack() bool {
	if w == nil || w.destroyed {
		return false
	}
	var ok bool
	tryJS(func() {
		h := w.frame.Get("contentWindow").Get("history")
		h.Call("back")
		ok = true
	})
	return ok
}

func (w *jsWebview) GoForward() bool {
	if w == nil || w.destroyed {
		return false
	}
	var ok bool
	tryJS(func() {
		h := w.frame.Get("contentWindow").Get("history")
		h.Call("forward")
		ok = true
	})
	return ok
}

func (w *jsWebview) Eval(jsCode string) {
	if w == nil || w.destroyed {
		return
	}
	tryJS(func() {
		w.frame.Get("contentWindow").Call("eval", jsCode)
	})
}

func (w *jsWebview) SetZoom(z float64) {
	if w == nil || w.destroyed || z <= 0 {
		return
	}
	w.frame.Get("style").Set("zoom", strconv.FormatFloat(z, 'f', -1, 64))
}

func (w *jsWebview) SetUserAgent(string) {}
func (w *jsWebview) SetDevtools(bool)    {}

func (w *jsWebview) ForwardKey(Key, Mods) {}
func (w *jsWebview) ForwardText(rune)     {}
func (w *jsWebview) ForwardPointer(PointerKind, float64, float64, int, float64, float64, bool) {
}

func (w *jsWebview) Focus() {
	if w == nil || w.destroyed {
		return
	}
	if !w.visible {
		w.focusPending = true
		return
	}
	w.frame.Call("focus")
}

func (w *jsWebview) Destroy() {
	if w == nil || w.destroyed {
		return
	}
	w.destroyed = true
	if w.msgFn.Truthy() {
		js.Global().Call("removeEventListener", "message", w.msgFn)
		w.msgFn.Release()
	}
	if w.focusFn.Truthy() {
		w.frame.Call("removeEventListener", "focus", w.focusFn)
		w.focusFn.Release()
	}
	w.wrap.Call("remove")
}
