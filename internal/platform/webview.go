package platform

import "errors"

// clipWebviewRect intersects a full view box with its visible window clip.
func clipWebviewRect(x, y, w, h, cx, cy, cw, ch float64) (float64, float64, float64, float64) {
	if cw <= 0 || ch <= 0 {
		return x, y, w, h
	}
	x0, y0 := x, y
	if cx > x0 {
		x0 = cx
	}
	if cy > y0 {
		y0 = cy
	}
	x1, y1 := x+w, y+h
	if cx+cw < x1 {
		x1 = cx + cw
	}
	if cy+ch < y1 {
		y1 = cy + ch
	}
	if x1 <= x0 || y1 <= y0 {
		return x, y, 0, 0
	}
	return x0, y0, x1 - x0, y1 - y0
}

// ErrWebviewUnsupported is returned when this build or platform has no native
// web view. The WebView element still parses and paints its placeholder.
var ErrWebviewUnsupported = errors.New("platform: native web view is not supported in this build")

// ErrWebviewUnavailable is returned when the platform web view runtime (the
// WebKitGTK libraries) is missing.
var ErrWebviewUnavailable = errors.New("platform: WebKitGTK is not installed")

// PointerKind is one pointer event forwarded from the SDL window to a view.
type PointerKind int

// Pointer events.
const (
	PointerMove PointerKind = iota
	PointerDown
	PointerUp
	PointerScroll
)

// Webview is one native browser view attached to the window. All methods run on
// the UI goroutine; the platform queues them itself where it has its own loop.
type Webview interface {
	// SetBounds places the view's full layout box. The clip is the visible
	// window-space intersection; platforms that can crop natively keep the
	// full content size, while the rest clamp to the intersection.
	SetBounds(x, y, w, h, clipX, clipY, clipW, clipH float64)
	SetVisible(bool)
	Load(src string)
	LoadHTML(html, base string)
	Reload()
	GoBack() bool
	GoForward() bool
	Eval(js string)
	SetZoom(float64)
	SetUserAgent(string)
	SetDevtools(bool)
	ForwardKey(k Key, mods Mods)
	ForwardText(r rune)
	// shift is the modifier state of the event, so a shift-click extends a
	// selection in the page the way it does in a browser.
	ForwardPointer(kind PointerKind, x, y float64, button int, dx, dy float64, shift bool)
	Focus()
	Destroy()
}
