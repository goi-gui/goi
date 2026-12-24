//go:build js

package platform

// The browser build: one canvas is the window, DOM events are the input, and
// WebGPU draws into it through the canvas the renderer takes from surface_js.go.
//
// There is no window manager, so the properties only a desktop has (minimize,
// resize edges, size limits) keep their state and draw nothing.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"
)

// Window is the canvas the app draws into.
type Window struct {
	canvas js.Value
	input  Input

	// width and height are logical pixels; scale is the device pixel ratio
	// between them and the canvas backing store.
	width, height int
	scale         float32
	// handle is the number the renderer asks the DOM for, set on the canvas as
	// data-raw-handle, so several apps on one page each find their own.
	handle uintptr

	closing   bool
	destroyed bool
	// ready marks the first presented frame, so the page is told once.
	ready bool

	// queue holds the callbacks a DOM event produced, drained by PollEvents so
	// a frame never runs in the middle of a DOM callback. A DOM callback is a
	// goroutine of its own, so the slice needs the lock.
	mu    sync.Mutex
	queue []func()
	// wake carries "there is work" to a waiting loop. A buffered channel with a
	// non-blocking send never blocks a DOM callback.
	wake chan struct{}

	// resizable, minimizable, maximizable and the size limits mirror the
	// design's window properties. The browser has no title bar to apply them
	// to, but a design that reads them back sees what it set.
	resizable, minimizable, maximizable bool
	minW, minH, maxW, maxH              int
	fullscreen, maximized, minimized    bool
	// fullscreenFromMax remembers that maximize went fullscreen on this page,
	// so restoring it leaves fullscreen too.
	fullscreenFromMax bool

	raf        js.Func
	stop       js.Func
	layouts    js.Func
	observer   js.Value
	themeQuery js.Value
	themeFn    js.Func
	// ime is the invisible textarea the browser's input method composes into.
	// A canvas cannot host a candidate window, so this element is what gives the
	// IME something to edit while the app still draws its own caret.
	ime js.Value
	// imeMode is the inputMode last put on the hidden textarea, so a focused
	// field with a different keyboard sets it once.
	imeMode string
	// touchOnly reports a touch-primary browser with no hover pointer, so the
	// compatibility mouse events it emits should not hold hover state.
	touchOnly bool
	imeFuncs  []js.Func
	composing bool
	// pending is the size the page asked for before the app installed its
	// input sink, delivered by SetInput. A canvas that starts at the page's
	// size rather than the design's would otherwise keep the wrong size.
	pendingW, pendingH int
}

// Clipboard cache. navigator.clipboard.readText is async, and the framework
// reads the clipboard synchronously on Ctrl+V, so the page's own copy and paste
// events keep this in step. Text copied in another tab is therefore not
// readable until the page has seen a paste once.
var clipboard string

// canvasHandles numbers the canvases this page hosts. The renderer names one by
// a number the DOM carries as data-raw-handle rather than by the page's own id,
// so two apps on one page each find their element instead of both taking the
// first.
var canvasHandles atomic.Uint64

func nextCanvasHandle() uintptr { return uintptr(canvasHandles.Add(1)) }

// Init is a no-op: the browser has no subsystem to start.
func Init() error { return nil }

// Terminate is a no-op.
func Terminate() {}

// New takes over the first canvas the page has not already claimed, or creates
// one when every canvas belongs to another app, and starts the frame pump. A
// page with several apps can order its canvases to match the order the apps
// load; no id has to be passed to the framework.
func New(title string, width, height int, decorated bool) (*Window, error) {
	// A design with no size on the page asks for the browser viewport rather
	// than a fixed default; the canvas CSS rule below may still override it.
	if width <= 0 {
		width = js.Global().Get("innerWidth").Int()
	}
	if height <= 0 {
		height = js.Global().Get("innerHeight").Int()
	}
	doc := js.Global().Get("document")
	var canvas js.Value
	all := doc.Call("querySelectorAll", "canvas")
	for i := 0; i < all.Length(); i++ {
		c := all.Index(i)
		if !c.Call("hasAttribute", "data-raw-handle").Bool() {
			canvas = c
			break
		}
	}
	if canvas.IsNull() || canvas.IsUndefined() {
		canvas = doc.Call("createElement", "canvas")
		doc.Get("body").Call("appendChild", canvas)
	}
	if gpu := js.Global().Get("navigator").Get("gpu"); gpu.IsUndefined() || gpu.IsNull() {
		// A page on a browser without WebGPU gets a sentence instead of a blank
		// canvas: the framework cannot draw, and saying so is what keeps the
		// failure from looking like the app's own bug.
		msg := doc.Call("createElement", "p")
		msg.Set("textContent", "This browser has no WebGPU, so the app cannot draw. Try a current Chrome, Edge or Firefox.")
		msg.Get("style").Set("font", "16px system-ui, sans-serif")
		msg.Get("style").Set("padding", "24px")
		msg.Get("style").Set("color", "#333")
		doc.Get("body").Call("appendChild", msg)
		return nil, errors.New("platform: this browser has no WebGPU")
	}

	p := &Window{
		canvas:      canvas,
		handle:      nextCanvasHandle(),
		width:       maxInt(width, 1),
		height:      maxInt(height, 1),
		scale:       1,
		resizable:   true,
		minimizable: true,
		maximizable: true,
		wake:        make(chan struct{}, 1),
	}
	canvas.Call("setAttribute", "data-raw-handle", strconv.FormatUint(uint64(p.handle), 10))
	// A canvas takes no keyboard focus unless it is focusable. Making it a tab
	// stop is what lets keys reach this app, and what tells a page with several
	// canvases which one the keyboard belongs to.
	if !canvas.Call("hasAttribute", "tabindex").Bool() {
		canvas.Set("tabIndex", 0)
	}
	// A page with several apps must not have its title taken by whichever one
	// started last, so only a page that has none gets the design's.
	if title != "" && doc.Get("title").String() == "" {
		doc.Set("title", title)
	}
	if dpr := js.Global().Get("devicePixelRatio"); dpr.Type() == js.TypeNumber && dpr.Float() > 0 {
		p.scale = float32(dpr.Float())
	}
	// The page's stylesheet decides the window size, so a full-window app only
	// needs `canvas { width: 100%; height: 100% }`. A page that says nothing
	// gets the design's size.
	rect := canvas.Call("getBoundingClientRect")
	if rect.Get("width").Float() >= 1 && rect.Get("height").Float() >= 1 {
		p.width = int(rect.Get("width").Float())
		p.height = int(rect.Get("height").Float())
	} else {
		style := canvas.Get("style")
		style.Set("width", fmt.Sprintf("%dpx", p.width))
		style.Set("height", fmt.Sprintf("%dpx", p.height))
	}
	p.touchOnly = js.Global().Call("matchMedia", "(hover: none)").Get("matches").Bool()
	p.applySize(p.width, p.height)
	p.createIME()
	p.listen()
	p.watchTheme()
	p.startFrames()
	return p, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// applySize sets the backing store to logical size times the pixel ratio and
// tells the app the framebuffer changed.
func (p *Window) applySize(w, h int) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	p.width, p.height = w, h
	p.canvas.Set("width", int(float64(w)*float64(p.scale)))
	p.canvas.Set("height", int(float64(h)*float64(p.scale)))
	fw, fh := p.FramebufferSize()
	if p.input == nil {
		p.pendingW, p.pendingH = fw, fh
		return
	}
	p.post(func(in Input) { in.Resize(fw, fh, p.scale) })
}

// post queues a callback for the next PollEvents, which is what keeps a frame
// from running inside a DOM handler.
func (p *Window) post(fn func(Input)) {
	p.mu.Lock()
	p.queue = append(p.queue, func() {
		if p.input != nil {
			fn(p.input)
		}
	})
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
	signalWait()
}

// listen registers the DOM handlers.
func (p *Window) listen() {
	c := p.canvas
	mouse := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		x, y := p.local(e)
		p.post(func(in Input) {
			in.PointerTouch(p.touchOnly)
			in.MouseMove(x, y)
		})
		return nil
	})
	c.Call("addEventListener", "mousemove", mouse)

	down := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		// A press on the app moves the keyboard here, so a page with several
		// canvases types into the one the pointer is on.
		c.Call("focus", map[string]any{"preventScroll": true})
		e.Call("preventDefault")
		x, y := p.local(e)
		button := e.Get("button").Int()
		shift := e.Get("shiftKey").Bool()
		p.post(func(in Input) {
			in.PointerTouch(p.touchOnly)
			in.MouseDown(x, y, button, shift)
		})
		return nil
	})
	c.Call("addEventListener", "mousedown", down)

	up := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		x, y := p.local(e)
		button := e.Get("button").Int()
		if button == 3 || button == 4 {
			e.Call("preventDefault")
		}
		p.post(func(in Input) {
			in.PointerTouch(p.touchOnly)
			in.MouseUp(x, y, button)
		})
		return nil
	})
	// A release outside the canvas still ends the drag, which is what a slider
	// pulled past the edge needs.
	js.Global().Call("addEventListener", "mouseup", up)

	leave := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		p.post(func(in Input) { in.MouseLeave() })
		return nil
	})
	c.Call("addEventListener", "mouseleave", leave)

	// The design draws its own ContextMenu on button 2, so the browser's menu
	// must not cover it.
	context := js.FuncOf(func(_ js.Value, args []js.Value) any {
		args[0].Call("preventDefault")
		return nil
	})
	c.Call("addEventListener", "contextmenu", context)

	// Files dragged from the desktop can be dropped on the canvas. The browser
	// exposes no path, so the bytes are stored under a picked-file src that
	// every reader understands.
	var dragActive bool
	dragenter := js.FuncOf(func(_ js.Value, args []js.Value) any {
		args[0].Call("preventDefault")
		if !dragActive {
			dragActive = true
			p.post(func(in Input) { in.DropBegin() })
		}
		x, y := p.local(args[0])
		p.post(func(in Input) { in.DropPosition(x, y) })
		return nil
	})
	c.Call("addEventListener", "dragenter", dragenter)
	dragover := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		x, y := p.local(e)
		p.post(func(in Input) { in.DropPosition(x, y) })
		return nil
	})
	c.Call("addEventListener", "dragover", dragover)
	dragleave := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		if e.Get("relatedTarget").IsNull() || e.Get("relatedTarget").IsUndefined() {
			dragActive = false
			p.post(func(in Input) { in.DropComplete() })
		}
		return nil
	})
	c.Call("addEventListener", "dragleave", dragleave)
	drop := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		dt := e.Get("dataTransfer")
		if dt.IsUndefined() || dt.IsNull() {
			return nil
		}
		files := dt.Get("files")
		n := files.Length()
		if n == 0 {
			return nil
		}
		x, y := p.local(e)
		srcs := make([]string, n)
		left := n
		for i := 0; i < n; i++ {
			i := i
			file := files.Index(i)
			var read js.Func
			read = js.FuncOf(func(_ js.Value, rargs []js.Value) any {
				read.Release()
				if len(rargs) > 0 {
					if buf := rargs[0]; !buf.IsUndefined() && !buf.IsNull() {
						data := make([]byte, buf.Get("byteLength").Int())
						js.CopyBytesToGo(data, buf)
						srcs[i] = PutDroppedFile(file.Get("name").String(), data)
					}
				}
				left--
				if left == 0 {
					dragActive = false
					p.post(func(in Input) {
						in.DropBegin()
						in.DropPosition(x, y)
						for _, src := range srcs {
							if src != "" {
								in.DropFile(src)
							}
						}
						in.DropComplete()
					})
				}
				return nil
			})
			file.Call("arrayBuffer").Call("then", read)
		}
		return nil
	})
	c.Call("addEventListener", "drop", drop)

	// A hidden tab is a phone app that went home: the framework pauses its
	// players there, and the app hears the same change.
	visibility := js.FuncOf(func(js.Value, []js.Value) any {
		hidden := js.Global().Get("document").Get("hidden").Bool()
		p.post(func(in Input) { in.Lifecycle(hidden) })
		return nil
	})
	doc := js.Global().Get("document")
	doc.Call("addEventListener", "visibilitychange", visibility)

	locale := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		p.post(func(in Input) { in.LocaleChanged() })
		return nil
	})
	js.Global().Call("addEventListener", "languagechange", locale)

	fullscreenChange := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		fe := doc.Get("fullscreenElement")
		on := fe.Truthy() && !fe.IsNull() && !fe.IsUndefined() && fe.Equal(c)
		if !on && p.fullscreenFromMax {
			p.fullscreenFromMax = false
			p.maximized = false
		}
		p.fullscreen = on
		p.post(func(in Input) { in.Expose() })
		return nil
	})
	doc.Call("addEventListener", "fullscreenchange", fullscreenChange)

	// The input method composes into the hidden textarea; what it produces is
	// the app's preedit and committed text, on the same path SDL's IME uses.
	if p.ime.Truthy() {
		start := js.FuncOf(func(_ js.Value, _ []js.Value) any {
			p.composing = true
			p.ime.Set("value", "")
			return nil
		})
		update := js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) == 0 {
				return nil
			}
			text := args[0].Get("data").String()
			p.post(func(in Input) { in.Preedit(text, len([]rune(text))) })
			return nil
		})
		end := js.FuncOf(func(_ js.Value, args []js.Value) any {
			p.composing = false
			p.ime.Set("value", "")
			if len(args) == 0 {
				return nil
			}
			text := args[0].Get("data").String()
			if text != "" {
				p.post(func(in Input) { in.CommitText(text) })
			}
			return nil
		})
		typed := js.FuncOf(func(_ js.Value, _ []js.Value) any {
			if p.composing {
				return nil
			}
			text := p.ime.Get("value").String()
			p.ime.Set("value", "")
			if text != "" {
				p.post(func(in Input) { in.CommitText(text) })
			}
			return nil
		})
		p.ime.Call("addEventListener", "compositionstart", start)
		p.ime.Call("addEventListener", "compositionupdate", update)
		p.ime.Call("addEventListener", "compositionend", end)
		p.ime.Call("addEventListener", "input", typed)
		p.imeFuncs = []js.Func{start, update, end, typed}
	}

	wheel := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		dx, dy := e.Get("deltaX").Float(), e.Get("deltaY").Float()
		mode := 0
		if m := e.Get("deltaMode"); m.Type() == js.TypeNumber {
			mode = m.Int()
		}
		sx, sy, pinch, isPinch := wheelInput(dx, dy, mode, float64(p.height), e.Get("ctrlKey").Bool())
		if isPinch {
			if pinch != 1 {
				p.post(func(in Input) { in.Pinch(pinch) })
			}
		} else {
			shift := e.Get("shiftKey").Bool()
			p.post(func(in Input) { in.Scroll(sx, sy, shift) })
		}
		e.Call("preventDefault")
		return nil
	})
	c.Call("addEventListener", "wheel", wheel, map[string]any{"passive": false})
	// Safari reports trackpad pinch as gesture events with a cumulative scale.
	gestureLast := 1.0
	gesture := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		e.Call("preventDefault")
		scale := e.Get("scale").Float()
		if e.Get("type").String() == "gesturestart" || scale <= 0 {
			gestureLast = 1
			return nil
		}
		if step := scale / gestureLast; step > 0 && step != 1 {
			p.post(func(in Input) { in.Pinch(step) })
		}
		gestureLast = scale
		return nil
	})
	c.Call("addEventListener", "gesturestart", gesture, map[string]any{"passive": false})
	c.Call("addEventListener", "gesturechange", gesture, map[string]any{"passive": false})

	keydown := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		// Only the app whose canvas, or whose hidden input, is focused hears a
		// key. Without that filter every app on a page would type at once.
		active := doc.Get("activeElement")
		imeActive := p.ime.Truthy() && active.Equal(p.ime)
		if !active.Equal(c) && !imeActive {
			return nil
		}
		// An IME owns the keyboard while it composes, and the composition
		// events above already carry the text.
		if e.Get("isComposing").Bool() {
			return nil
		}
		key, text, handled := decodeKey(e)
		mods := Mods{
			Shift: e.Get("shiftKey").Bool(),
			Ctrl:  e.Get("ctrlKey").Bool(),
			Alt:   e.Get("altKey").Bool(),
			Super: e.Get("metaKey").Bool(),
		}
		if key == KeySpace && imeActive {
			// Let the browser type the space into the hidden textarea; its
			// input event commits it like any other printable key.
			handled = false
		}
		if key == KeyV && (mods.Ctrl || mods.Super) {
			e.Call("preventDefault")
			p.postPasteKey(mods)
			return nil
		}
		if key != KeyNone {
			p.post(func(in Input) { in.Key(key, mods) })
		}
		if text != "" {
			p.post(func(in Input) { in.CommitText(text) })
		}
		if handled {
			e.Call("preventDefault")
		}
		return nil
	})
	js.Global().Call("addEventListener", "keydown", keydown)

	focus := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		p.post(func(in Input) { in.Focus(true) })
		return nil
	})
	blur := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		p.post(func(in Input) { in.Focus(false) })
		return nil
	})
	js.Global().Call("addEventListener", "focus", focus)
	js.Global().Call("addEventListener", "blur", blur)

	// A copy or cut in the page is the one clipboard read a browser allows
	// synchronously, so it is what keeps Ctrl+V inside the app working.
	copyFn := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		if sel := js.Global().Call("getSelection").String(); sel != "" {
			clipboard = sel
		}
		_ = e
		return nil
	})
	pasteFn := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		if data := e.Get("clipboardData"); !data.IsUndefined() && !data.IsNull() {
			if t := data.Call("getData", "text/plain"); t.Type() == js.TypeString {
				clipboard = t.String()
			}
		}
		return nil
	})
	js.Global().Get("document").Call("addEventListener", "copy", copyFn)
	js.Global().Get("document").Call("addEventListener", "cut", copyFn)
	js.Global().Get("document").Call("addEventListener", "paste", pasteFn)
	p.stop = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		c.Call("removeEventListener", "mousemove", mouse)
		c.Call("removeEventListener", "mousedown", down)
		c.Call("removeEventListener", "mouseleave", leave)
		c.Call("removeEventListener", "contextmenu", context)
		c.Call("removeEventListener", "dragenter", dragenter)
		c.Call("removeEventListener", "dragover", dragover)
		c.Call("removeEventListener", "dragleave", dragleave)
		c.Call("removeEventListener", "drop", drop)
		c.Call("removeEventListener", "wheel", wheel)
		c.Call("removeEventListener", "gesturestart", gesture)
		c.Call("removeEventListener", "gesturechange", gesture)
		js.Global().Call("removeEventListener", "mouseup", up)
		js.Global().Call("removeEventListener", "keydown", keydown)
		js.Global().Call("removeEventListener", "focus", focus)
		js.Global().Call("removeEventListener", "blur", blur)
		js.Global().Call("removeEventListener", "languagechange", locale)
		doc.Call("removeEventListener", "visibilitychange", visibility)
		doc.Call("removeEventListener", "fullscreenchange", fullscreenChange)
		doc.Call("removeEventListener", "copy", copyFn)
		doc.Call("removeEventListener", "cut", copyFn)
		doc.Call("removeEventListener", "paste", pasteFn)
		mouse.Release()
		down.Release()
		up.Release()
		leave.Release()
		context.Release()
		dragenter.Release()
		dragover.Release()
		dragleave.Release()
		drop.Release()
		wheel.Release()
		gesture.Release()
		keydown.Release()
		focus.Release()
		blur.Release()
		locale.Release()
		visibility.Release()
		fullscreenChange.Release()
		copyFn.Release()
		pasteFn.Release()
		for _, f := range p.imeFuncs {
			f.Release()
		}
		return nil
	})

	// A stylesheet can make the canvas follow the page, which is how a
	// full-window app is written; the observer turns that into a resize.
	if ctor := js.Global().Get("ResizeObserver"); ctor.Type() == js.TypeFunction {
		cb := js.FuncOf(func(_ js.Value, args []js.Value) any {
			entries := args[0]
			if entries.Length() == 0 {
				return nil
			}
			rect := entries.Index(0).Get("contentRect")
			w, h := int(rect.Get("width").Float()), int(rect.Get("height").Float())
			if w != p.width || h != p.height {
				p.applySize(w, h)
				p.post(func(in Input) { in.Expose() })
			}
			return nil
		})
		p.layouts = cb
		p.observer = ctor.New(cb)
		p.observer.Call("observe", c)
	}
}

// local turns a DOM event position into logical canvas pixels.
func (p *Window) local(e js.Value) (float64, float64) {
	rect := p.canvas.Call("getBoundingClientRect")
	x := e.Get("clientX").Float() - rect.Get("left").Float()
	y := e.Get("clientY").Float() - rect.Get("top").Float()
	return x, y
}

// decodeKey maps a DOM keydown to a framework key. Text is not produced here;
// an `input` event on the hidden textarea commits it.
func decodeKey(e js.Value) (Key, string, bool) {
	key := e.Get("key")
	if key.Type() != js.TypeString {
		return KeyNone, "", false
	}
	altGraph := false
	if gm := e.Get("getModifierState"); gm.Type() == js.TypeFunction {
		altGraph = e.Call("getModifierState", "AltGraph").Bool()
	}
	return keyForState(key.String(), e.Get("ctrlKey").Bool(), e.Get("metaKey").Bool(), e.Get("altKey").Bool(), altGraph)
}

// keyFor is the pure half of decodeKey with Ctrl only.
func keyFor(s string, ctrl bool) (Key, string, bool) {
	return keyForState(s, ctrl, false, false, false)
}

// keyForState maps a DOM key name and modifier state to a framework key.
// Ctrl+Alt letters and AltGraph are printable characters on many layouts, not
// shortcuts, so they are left for the browser to commit as text.
func keyForState(s string, ctrl, meta, alt, altGraph bool) (Key, string, bool) {
	switch s {
	case "Backspace":
		return KeyBackspace, "", true
	case "Delete":
		return KeyDelete, "", true
	case "ArrowLeft":
		return KeyLeft, "", true
	case "ArrowRight":
		return KeyRight, "", true
	case "Home":
		return KeyHome, "", true
	case "End":
		return KeyEnd, "", true
	case "Enter":
		return KeyEnter, "", true
	case "Tab":
		return KeyTab, "", true
	case " ":
		return KeySpace, "", true
	case "Escape":
		return KeyEscape, "", true
	case "ArrowUp":
		return KeyUp, "", true
	case "ArrowDown":
		return KeyDown, "", true
	}
	if len(s) == 1 && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
		c := s[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		shortcut := (ctrl || meta) && !altGraph && !(ctrl && alt && !meta)
		// A plain letter is also left to the browser so its input event types
		// the character (and dead keys/IME work); only a real shortcut consumes
		// the default.
		return KeyA + Key(c-'A'), "", shortcut
	}
	return KeyNone, "", false
}

// wheelInput converts one DOM wheel event into framework scroll units, or a
// pinch scale when Ctrl is held (which is how browsers report a trackpad pinch).
// deltaMode 1 is lines and 2 is pages, normalized to pixels first.
func wheelInput(dx, dy float64, deltaMode int, pageHeight float64, ctrl bool) (scrollX, scrollY, pinch float64, isPinch bool) {
	dx = normalizeWheelDelta(dx, deltaMode, pageHeight)
	dy = normalizeWheelDelta(dy, deltaMode, pageHeight)
	if ctrl {
		if dy == 0 {
			return 0, 0, 1, true
		}
		return 0, 0, math.Exp(-dy * 0.005), true
	}
	return dx / 100, -dy / 100, 0, false
}

func normalizeWheelDelta(delta float64, deltaMode int, pageHeight float64) float64 {
	switch deltaMode {
	case 1:
		return delta * 33
	case 2:
		if pageHeight > 0 {
			return delta * pageHeight
		}
		return delta * 800
	}
	return delta
}

// postPasteKey refreshes the clipboard cache from the browser's clipboard
// before delivering Ctrl+V, so text copied outside the app pastes correctly.
// When the API is missing or refused, the cached value is used as before.
func (p *Window) postPasteKey(mods Mods) {
	nav := js.Global().Get("navigator")
	clip := nav.Get("clipboard")
	if clip.IsUndefined() || clip.IsNull() || clip.Get("readText").Type() != js.TypeFunction {
		p.post(func(in Input) { in.Key(KeyV, mods) })
		return
	}
	settled := false
	var okFn, failFn js.Func
	release := func() {
		if settled {
			return
		}
		settled = true
		okFn.Release()
		failFn.Release()
	}
	okFn = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].Type() == js.TypeString {
			clipboard = args[0].String()
		}
		release()
		p.post(func(in Input) { in.Key(KeyV, mods) })
		return nil
	})
	failFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		release()
		p.post(func(in Input) { in.Key(KeyV, mods) })
		return nil
	})
	var promise js.Value
	if !tryJS(func() { promise = clip.Call("readText") }) ||
		!promise.Truthy() || promise.Get("then").Type() != js.TypeFunction {
		release()
		p.post(func(in Input) { in.Key(KeyV, mods) })
		return
	}
	promise.Call("then", okFn, failFn)
}

// startFrames drives the app from requestAnimationFrame: each display refresh
// posts an expose, which is what makes an animation run at the panel's rate.
func (p *Window) startFrames() {
	p.raf = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		if p.closing {
			return nil
		}
		// A hidden tab gets no animation frames; when it comes back the first
		// one repaints, so nothing is lost by stopping here.
		if doc := js.Global().Get("document"); !doc.Get("hidden").Bool() {
			p.post(func(in Input) { in.Expose() })
		}
		js.Global().Call("requestAnimationFrame", p.raf)
		return nil
	})
	js.Global().Call("requestAnimationFrame", p.raf)
}

// watchTheme follows the platform's light/dark preference.
func (p *Window) watchTheme() {
	query := js.Global().Call("matchMedia", "(prefers-color-scheme: dark)")
	fn := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		p.post(func(in Input) { in.ThemeChanged() })
		return nil
	})
	p.themeQuery = query
	p.themeFn = fn
	query.Call("addEventListener", "change", fn)
}

// SetInput installs the input sink and delivers the size the page settled on
// before the sink existed.
func (p *Window) SetInput(in Input) {
	p.input = in
	if p.pendingW > 0 && p.pendingH > 0 {
		w, h := p.pendingW, p.pendingH
		p.pendingW, p.pendingH = 0, 0
		in.Resize(w, h, p.scale)
	}
}

// SetHitTest is a no-op: the page, not the app, owns the window edges.
func (p *Window) SetHitTest(fn func(x, y float64) HitTest) {}

// PollEvents runs every callback the DOM produced since the last call.
func (p *Window) PollEvents() {
	for {
		p.mu.Lock()
		if len(p.queue) == 0 {
			p.mu.Unlock()
			return
		}
		fn := p.queue[0]
		p.queue = p.queue[1:]
		p.mu.Unlock()
		fn()
	}
}

// WaitEvents blocks until a DOM event or the next animation frame. Blocking on
// a channel is what lets the browser's event loop run while the app is idle.
func (p *Window) WaitEvents() {
	<-p.wake
	p.PollEvents()
}

// WaitEventsTimeout is WaitEvents with a deadline, so an idle app yields to the
// browser instead of spinning.
func (p *Window) WaitEventsTimeout(d time.Duration) bool {
	select {
	case <-p.wake:
		p.PollEvents()
		return true
	case <-time.After(d):
		p.PollEvents()
		return false
	}
}

// Ready tells the page that the first frame is on the canvas. It dispatches a
// "goi-ready" event on the canvas, which is what lets a page drop its loading
// screen; a page without a listener is unaffected.
func (w *Window) Ready() {
	if w == nil || w.ready || !w.canvas.Truthy() {
		return
	}
	w.ready = true
	event := js.Global().Get("CustomEvent").New("goi-ready", map[string]any{"bubbles": true})
	w.canvas.Call("dispatchEvent", event)
}

// SetCursor changes the pointer shape.
func (p *Window) SetCursor(c Cursor) {
	p.canvas.Get("style").Set("cursor", cursorCSS(c))
}

// cursorCSS maps the framework's names to CSS cursors.
func cursorCSS(c Cursor) string {
	switch c {
	case CursorText:
		return "text"
	case CursorWait:
		return "wait"
	case CursorCrosshair:
		return "crosshair"
	case CursorProgress:
		return "progress"
	case CursorResizeNWSE:
		return "nwse-resize"
	case CursorResizeNESW:
		return "nesw-resize"
	case CursorResizeEW:
		return "ew-resize"
	case CursorResizeNS:
		return "ns-resize"
	case CursorMove:
		return "move"
	case CursorNotAllowed:
		return "not-allowed"
	case CursorPointer:
		return "pointer"
	case CursorResizeNW:
		return "nw-resize"
	case CursorResizeN:
		return "n-resize"
	case CursorResizeNE:
		return "ne-resize"
	case CursorResizeE:
		return "e-resize"
	case CursorResizeSE:
		return "se-resize"
	case CursorResizeS:
		return "s-resize"
	case CursorResizeSW:
		return "sw-resize"
	case CursorResizeW:
		return "w-resize"
	case CursorNone:
		return "none"
	}
	return "default"
}

// SetTextInput moves the hidden textarea to the caret and focuses it, which is
// what lets the browser's input method compose; without a focused editable
// element there is nothing for a candidate window to attach to.
func (p *Window) SetTextInput(active bool, x, y, w, h float64, kind string) {
	if !p.ime.Truthy() {
		return
	}
	if !active {
		if p.composing {
			return
		}
		p.ime.Set("value", "")
		p.ime.Call("blur")
		return
	}
	// A mobile browser picks its soft keyboard from inputMode: email puts @ and
	// .com on the first row, numeric a keypad, tel the phone pad.
	if mode := textInputFor(kind).web; mode != p.imeMode {
		p.imeMode = mode
		p.ime.Set("inputMode", mode)
	}
	rect := p.canvas.Call("getBoundingClientRect")
	style := p.ime.Get("style")
	style.Set("left", fmt.Sprintf("%.1fpx", rect.Get("left").Float()+x))
	style.Set("top", fmt.Sprintf("%.1fpx", rect.Get("top").Float()+y+w*0.5))
	if doc := js.Global().Get("document"); doc.Get("activeElement").Equal(p.ime) {
		return
	}
	p.ime.Call("focus")
}

// createIME builds the invisible textarea. It is one pixel tall and fully
// transparent, so the candidate window follows the caret while the app's own
// caret is the one that shows.
func (p *Window) createIME() {
	doc := js.Global().Get("document")
	ta := doc.Call("createElement", "textarea")
	ta.Set("autocomplete", "off")
	ta.Set("autocorrect", "off")
	ta.Set("autocapitalize", "off")
	ta.Set("spellcheck", false)
	ta.Set("aria-hidden", "true")
	ta.Set("tabIndex", -1)
	style := ta.Get("style")
	style.Set("position", "fixed")
	style.Set("left", "0")
	style.Set("top", "0")
	style.Set("width", "1px")
	style.Set("height", "1px")
	style.Set("padding", "0")
	style.Set("border", "none")
	style.Set("outline", "none")
	style.Set("resize", "none")
	style.Set("opacity", "0")
	style.Set("overflow", "hidden")
	style.Set("zIndex", "-1")
	doc.Get("body").Call("appendChild", ta)
	p.ime = ta
}

// FramebufferSize returns the canvas backing store in device pixels.
func (p *Window) FramebufferSize() (int, int) {
	return maxInt(int(float64(p.width)*float64(p.scale)), 1),
		maxInt(int(float64(p.height)*float64(p.scale)), 1)
}

// LogicalSize returns the CSS size in logical pixels.
func (p *Window) LogicalSize() (float64, float64) {
	return float64(p.width), float64(p.height)
}

// TakeSurfaceChange reports whether the native surface was replaced. A browser
// canvas lives as long as the page, so it never is.
func (p *Window) TakeSurfaceChange() bool { return false }

// Scale returns the device pixel ratio.
func (p *Window) Scale() float32 { return p.scale }

// Visible reports whether the tab is shown.
func (p *Window) Visible() bool { return !js.Global().Get("document").Get("hidden").Bool() }

// ShouldClose reports whether the app asked to stop.
func (p *Window) ShouldClose() bool { return p.closing }

// Destroy removes the listeners and the frame pump. The canvas stays, so a page
// can show it again.
func (p *Window) Destroy() {
	if p.destroyed {
		return
	}
	p.destroyed = true
	p.closing = true
	if p.stop.Truthy() {
		p.stop.Invoke()
		p.stop.Release()
	}
	if p.themeQuery.Truthy() && p.themeFn.Truthy() {
		p.themeQuery.Call("removeEventListener", "change", p.themeFn)
	}
	if p.themeFn.Truthy() {
		p.themeFn.Release()
	}
	if p.observer.Truthy() {
		p.observer.Call("disconnect")
	}
	if p.layouts.Truthy() {
		p.layouts.Release()
	}
	if p.raf.Truthy() {
		js.Global().Call("cancelAnimationFrame", p.raf)
		p.raf.Release()
	}
	p.canvas.Call("removeAttribute", "data-raw-handle")
	p.input = nil
}

// PostEmptyEvent wakes a waiting loop.
func PostEmptyEvent() { signalWait() }

// SystemTheme returns the platform's light/dark preference.
func SystemTheme() Theme {
	if js.Global().Call("matchMedia", "(prefers-color-scheme: dark)").Get("matches").Bool() {
		return ThemeDark
	}
	return ThemeLight
}

// SetTitle updates the page title.
func (p *Window) SetTitle(title string) { js.Global().Get("document").Set("title", title) }

// Minimize is a no-op: a tab has nothing to minimize to.
func (p *Window) Minimize() {}

// SetMinimized keeps the state a design reads back.
func (p *Window) SetMinimized(on bool) { p.minimized = on }

// Minimized reports the state last asked for.
func (p *Window) Minimized() bool { return p.minimized }

// SetMinimizable keeps the property.
func (p *Window) SetMinimizable(on bool) { p.minimizable = on }

// Minimizable reports the property.
func (p *Window) Minimizable() bool { return p.minimizable }

// SetMaximized goes fullscreen, which is the closest a page has to maximizing.
func (p *Window) SetMaximized(on bool) {
	if on {
		p.maximized = true
		if !p.fullscreen {
			p.fullscreenFromMax = true
			p.SetFullscreen(true)
		}
		return
	}
	p.maximized = false
	if p.fullscreenFromMax {
		p.fullscreenFromMax = false
		p.SetFullscreen(false)
	}
}

// Maximized reports the state last asked for.
func (p *Window) Maximized() bool { return p.maximized }

// SetMaximizable keeps the property.
func (p *Window) SetMaximizable(on bool) { p.maximizable = on }

// Maximizable reports the property.
func (p *Window) Maximizable() bool { return p.maximizable }

// ToggleMaximize flips the maximized state.
func (p *Window) ToggleMaximize() { p.SetMaximized(!p.maximized) }

// SetResizable keeps the property: CSS owns the canvas size.
func (p *Window) SetResizable(on bool) { p.resizable = on }

// Resizable reports the property.
func (p *Window) Resizable() bool { return p.resizable }

// SetSizeLimits keeps the limits; a design reads them back and the layout uses
// them, but the page decides the real size.
func (p *Window) SetSizeLimits(minW, minH, maxW, maxH int) {
	p.minW, p.minH, p.maxW, p.maxH = minW, minH, maxW, maxH
}

// SetFullscreen asks the browser for fullscreen on the canvas.
func (p *Window) SetFullscreen(on bool) {
	if on {
		if p.fullscreen {
			return
		}
		p.fullscreen = true
		p.requestFullscreen()
		return
	}
	// A maximize request owns its fullscreen until maximize is turned off.
	if p.fullscreenFromMax || !p.fullscreen {
		return
	}
	p.fullscreen = false
	doc := js.Global().Get("document")
	if fe := doc.Get("fullscreenElement"); fe.Truthy() && !fe.IsNull() && !fe.IsUndefined() {
		tryJS(func() { ignorePromise(doc.Call("exitFullscreen")) })
	}
}

// ignorePromise keeps a rejected browser promise from surfacing as an
// unhandled rejection and releases its callback when it settles.
func ignorePromise(promise js.Value) {
	if promise.Type() != js.TypeObject || promise.Get("catch").Type() != js.TypeFunction {
		return
	}
	var fn js.Func
	fn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		fn.Release()
		return nil
	})
	promise.Call("catch", fn)
}

// requestFullscreen asks for canvas fullscreen and rolls the state back if the
// browser refuses (for example without a user gesture).
func (p *Window) requestFullscreen() {
	var res js.Value
	if !tryJS(func() { res = p.canvas.Call("requestFullscreen") }) {
		p.fullscreen = false
		if p.fullscreenFromMax {
			p.fullscreenFromMax = false
			p.maximized = false
		}
		return
	}
	if res.Type() != js.TypeObject || res.Get("then").Type() != js.TypeFunction {
		return
	}
	var ok, fail js.Func
	settled := false
	cleanup := func() {
		if settled {
			return
		}
		settled = true
		ok.Release()
		fail.Release()
	}
	ok = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		cleanup()
		return nil
	})
	fail = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		cleanup()
		if p.fullscreen {
			p.fullscreen = false
			if p.fullscreenFromMax {
				p.fullscreenFromMax = false
				p.maximized = false
			}
			p.post(func(in Input) { in.Expose() })
		}
		return nil
	})
	res.Call("then", ok, fail)
}

// Fullscreen reports the state last asked for.
func (p *Window) Fullscreen() bool { return p.fullscreen }

// SystemLanguage returns the browser's UI language.
func SystemLanguage() string {
	lang := js.Global().Get("navigator").Get("language")
	if lang.Type() != js.TypeString || lang.String() == "" {
		return "en"
	}
	return lang.String()
}

// Close asks the app to stop.
func (p *Window) Close() {
	p.closing = true
	select {
	case p.wake <- struct{}{}:
	default:
	}
	signalWait()
}

// Clipboard returns the text the page last copied or received.
func Clipboard() string { return clipboard }

// SetClipboard writes the text to the system clipboard and to the cache, so a
// paste right after a copy reads back even before the browser allows a read.
func SetClipboard(s string) {
	clipboard = s
	if c := js.Global().Get("navigator").Get("clipboard"); c.Truthy() {
		var res js.Value
		if tryJS(func() { res = c.Call("writeText", s) }) {
			ignorePromise(res)
		}
	}
}

// Geometry has no separate desktop window geometry in a browser; the viewport
// is the window.
func (p *Window) Geometry() (x, y, w, h int, maximized bool) { return 0, 0, 0, 0, false }

// RestoreGeometry is a no-op in a browser.
func (p *Window) RestoreGeometry(x, y, w, h int) {}

// DisplayAreas returns no desktop display rectangles in a browser.
func DisplayAreas() []ScreenRect { return nil }

// MultiWindowSupported is false: a page has one canvas window.
func MultiWindowSupported() bool { return false }
