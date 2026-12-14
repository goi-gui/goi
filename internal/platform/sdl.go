//go:build !js

package platform

// The SDL3 backend. It loads libSDL3 through purego, so the framework needs no
// C toolchain or SDL development files: the runtime library is the only
// requirement. Every port uses this one implementation.

import (
	"os"
	"sync"
	"sync/atomic"
	"unsafe"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

var sdlOnce sync.Once

func loadSDL() error {
	var err error
	sdlOnce.Do(func() {
		err = sdl.LoadLibrary(sdlLibraryPath())
	})
	return err
}

func sdlInit() error {
	if err := loadSDL(); err != nil {
		return err
	}
	if wantWaylandDriver(os.Getenv) {
		_ = sdl.SetHint(sdl.HINT_VIDEO_DRIVER, "wayland")
	}
	applyOrientationHint()
	// A phone blocks the app under the home screen by default, which also stops
	// the loop from ever seeing the background event. Polling instead lets the
	// framework pause its players and tell the app, at the price of a few wakes
	// per second while it is away.
	_ = sdl.SetHint(sdl.HINT_ANDROID_BLOCK_ON_PAUSE, "0")
	// Video starts later, after the design is known: a WebView imports GTK's
	// wl_display before SDL connects, and a design without one starts SDL's own.
	if err := sdl.Init(sdl.INIT_EVENTS); err != nil {
		return err
	}
	installLifecycleWatch()
	return nil
}

// SDL sends the background and foreground events to event watchers only: they
// are never queued, because an Android app blocks as soon as the background
// event is sent. The watcher records the state and the pump turns it into an
// input event.
var (
	lifecycleTarget atomic.Int32
	lifecycleSeen   atomic.Int32
	lifecycleFilter sdl.EventFilter
)

func installLifecycleWatch() {
	if lifecycleFilter != 0 {
		return
	}
	lifecycleFilter = sdl.NewEventFilter(func(e *sdl.Event) bool {
		switch e.Type {
		case sdl.EVENT_WILL_ENTER_BACKGROUND, sdl.EVENT_DID_ENTER_BACKGROUND:
			lifecycleTarget.Store(1)
		case sdl.EVENT_WILL_ENTER_FOREGROUND, sdl.EVENT_DID_ENTER_FOREGROUND:
			lifecycleTarget.Store(0)
		}
		return true
	})
	_ = sdl.AddEventWatch(lifecycleFilter)
}

// takeLifecycle reports the background change since the last call, if any.
func takeLifecycle() (rawEvent, bool) {
	want := lifecycleTarget.Load()
	if want == lifecycleSeen.Load() {
		return rawEvent{}, false
	}
	lifecycleSeen.Store(want)
	return rawEvent{kind: evLifecycle, paused: want == 1}, true
}

// videoStarted reports whether SDL's video subsystem is up. A WebView has to
// import GTK's wl_display before that, so a view added later cannot share it.
var videoStarted bool

func sdlStartVideo() error {
	if err := sdl.InitSubSystem(sdl.INIT_VIDEO); err != nil {
		return err
	}
	videoStarted = true
	return nil
}

func sdlQuit() {
	destroyAllTrays()
	closeAllSensors()
	closeAllCameras()
	sdlFreeCursors()
	sdl.Quit()
}

func sdlShowWindow(p unsafe.Pointer) {
	if p != nil {
		_ = (*sdl.Window)(p).Show()
	}
}

// sdlSyncWindow waits for the compositor's first configure, so the size read
// after creation is the one the window actually got.
func sdlSyncWindow(p unsafe.Pointer) {
	if p != nil {
		_ = (*sdl.Window)(p).Sync()
	}
}

func sdlCreateWindow(title string, w, h int, decorated bool) (unsafe.Pointer, error) {
	flags := sdl.WINDOW_RESIZABLE | sdl.WINDOW_HIGH_PIXEL_DENSITY | sdl.WindowFlags(sdlExtraWindowFlags())
	if !decorated {
		flags |= sdl.WINDOW_BORDERLESS
	}
	win, err := sdl.CreateWindow(title, w, h, flags)
	if err != nil {
		return nil, err
	}
	return unsafe.Pointer(win), nil
}

func sdlDestroyWindow(p unsafe.Pointer) {
	if p == nil {
		return
	}
	sdlFreeMetalView(p)
	(*sdl.Window)(p).Destroy()
}

func sdlWindowID(p unsafe.Pointer) uint32 {
	id, err := (*sdl.Window)(p).ID()
	if err != nil {
		return 0
	}
	return uint32(id)
}

func sdlVideoDriver() string { return sdl.GetCurrentVideoDriver() }

func sdlPollEvent() (rawEvent, bool) {
	var e sdl.Event
	for sdl.PollEvent(&e) {
		if ev, ok := translateSDLEvent(&e); ok {
			return ev, true
		}
	}
	return rawEvent{}, false
}

func sdlWaitEvent() (rawEvent, bool) {
	for {
		if ev, ok := takeLifecycle(); ok {
			return ev, true
		}
		var e sdl.Event
		if err := sdl.WaitEvent(&e); err != nil {
			return rawEvent{}, false
		}
		if ev, ok := translateSDLEvent(&e); ok {
			return ev, true
		}
	}
}

func sdlWaitEventTimeout(ms int) (rawEvent, bool) {
	for {
		if ev, ok := takeLifecycle(); ok {
			return ev, true
		}
		var e sdl.Event
		if !sdl.WaitEventTimeout(&e, int32(ms)) {
			return rawEvent{}, false
		}
		if ev, ok := translateSDLEvent(&e); ok {
			return ev, true
		}
	}
}

// translateSDLEvent turns one SDL event into the framework's rawEvent.
func translateSDLEvent(e *sdl.Event) (rawEvent, bool) {
	ev, ok := translateSDLEventBody(e)
	if ok {
		ev.window = eventWindowID(e)
	}
	return ev, ok
}

func eventWindowID(e *sdl.Event) uint32 {
	switch e.Type {
	case sdl.EVENT_WINDOW_CLOSE_REQUESTED, sdl.EVENT_WINDOW_PIXEL_SIZE_CHANGED,
		sdl.EVENT_WINDOW_MOVED, sdl.EVENT_WINDOW_RESIZED, sdl.EVENT_WINDOW_MAXIMIZED,
		sdl.EVENT_WINDOW_RESTORED, sdl.EVENT_WINDOW_MINIMIZED, sdl.EVENT_WINDOW_EXPOSED,
		sdl.EVENT_WINDOW_FOCUS_GAINED, sdl.EVENT_WINDOW_FOCUS_LOST, sdl.EVENT_WINDOW_MOUSE_LEAVE:
		return uint32(e.WindowEvent().WindowID)
	case sdl.EVENT_MOUSE_MOTION:
		return uint32(e.MouseMotionEvent().WindowID)
	case sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.EVENT_MOUSE_BUTTON_UP:
		return uint32(e.MouseButtonEvent().WindowID)
	case sdl.EVENT_MOUSE_WHEEL:
		return uint32(e.MouseWheelEvent().WindowID)
	case sdl.EVENT_KEY_DOWN:
		return uint32(e.KeyboardEvent().WindowID)
	case sdl.EVENT_TEXT_INPUT:
		return uint32(e.TextInputEvent().WindowID)
	case sdl.EVENT_TEXT_EDITING:
		return uint32(e.TextEditingEvent().WindowID)
	case sdl.EVENT_USER:
		return uint32(e.UserEvent().WindowID)
	case sdl.EVENT_DROP_BEGIN, sdl.EVENT_DROP_POSITION, sdl.EVENT_DROP_FILE,
		sdl.EVENT_DROP_TEXT, sdl.EVENT_DROP_COMPLETE:
		return uint32(e.DropEvent().WindowID)
	}
	return 0
}

func translateSDLEventBody(e *sdl.Event) (rawEvent, bool) {
	switch e.Type {
	case sdl.EVENT_QUIT:
		return rawEvent{kind: evQuit}, true
	case sdl.EVENT_WINDOW_CLOSE_REQUESTED:
		return rawEvent{kind: evClose}, true
	case sdl.EVENT_WINDOW_PIXEL_SIZE_CHANGED:
		w := e.WindowEvent()
		return rawEvent{kind: evResize, width: int(w.Data1), height: int(w.Data2)}, true
	case sdl.EVENT_WINDOW_MOVED, sdl.EVENT_WINDOW_RESIZED,
		sdl.EVENT_WINDOW_MAXIMIZED, sdl.EVENT_WINDOW_RESTORED, sdl.EVENT_WINDOW_MINIMIZED:
		return rawEvent{kind: evGeometry}, true
	case sdl.EVENT_WINDOW_EXPOSED:
		return rawEvent{kind: evExpose}, true
	case sdl.EVENT_WINDOW_FOCUS_GAINED:
		return rawEvent{kind: evFocusIn}, true
	case sdl.EVENT_WINDOW_FOCUS_LOST:
		return rawEvent{kind: evFocusOut}, true
	case sdl.EVENT_WINDOW_MOUSE_LEAVE:
		return rawEvent{kind: evMouseLeave}, true
	case sdl.EVENT_MOUSE_MOTION:
		m := e.MouseMotionEvent()
		return rawEvent{kind: evMotion, x: float64(m.X), y: float64(m.Y)}, true
	case sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.EVENT_MOUSE_BUTTON_UP:
		b := e.MouseButtonEvent()
		return rawEvent{kind: evButton, x: float64(b.X), y: float64(b.Y), button: int(b.Button) - 1, down: b.Down}, true
	case sdl.EVENT_MOUSE_WHEEL:
		w := e.MouseWheelEvent()
		return rawEvent{kind: evWheel, wheelX: float64(w.X), wheelY: float64(w.Y)}, true
	case sdl.EVENT_KEY_DOWN:
		k := e.KeyboardEvent()
		return rawEvent{kind: evKey, scancode: int(k.Scancode), mod: int(k.Mod)}, true
	case sdl.EVENT_TEXT_INPUT:
		return rawEvent{kind: evText, text: e.TextInputEvent().Text}, true
	case sdl.EVENT_TEXT_EDITING:
		t := e.TextEditingEvent()
		return rawEvent{kind: evEditing, text: t.Text, caret: int(t.Start)}, true
	case sdl.EVENT_USER:
		return rawEvent{kind: evUser}, true
	case sdl.EVENT_SYSTEM_THEME_CHANGED:
		return rawEvent{kind: evTheme}, true
	case sdl.EVENT_LOCALE_CHANGED:
		return rawEvent{kind: evLocale}, true
	case sdl.EVENT_PINCH_UPDATE:
		return rawEvent{kind: evPinch, scale: float64(pinchScale(e))}, true
	case sdl.EVENT_WILL_ENTER_BACKGROUND, sdl.EVENT_DID_ENTER_BACKGROUND:
		return rawEvent{kind: evLifecycle, paused: true}, true
	case sdl.EVENT_WILL_ENTER_FOREGROUND, sdl.EVENT_DID_ENTER_FOREGROUND:
		return rawEvent{kind: evLifecycle, paused: false}, true
	case sdl.EVENT_DROP_BEGIN:
		return rawEvent{kind: evDropBegin}, true
	case sdl.EVENT_DROP_POSITION:
		d := e.DropEvent()
		return rawEvent{kind: evDropPosition, x: float64(d.X), y: float64(d.Y)}, true
	case sdl.EVENT_DROP_FILE:
		d := e.DropEvent()
		return rawEvent{kind: evDropFile, x: float64(d.X), y: float64(d.Y), text: d.Data}, true
	case sdl.EVENT_DROP_TEXT:
		d := e.DropEvent()
		return rawEvent{kind: evDropText, text: d.Data}, true
	case sdl.EVENT_DROP_COMPLETE:
		return rawEvent{kind: evDropComplete}, true
	}
	return rawEvent{}, false
}

// pinchScale reads SDL_PinchFingerEvent.scale. go-sdl3 declares the struct but
// has no accessor, so the field is read at its ABI offset: type, reserved,
// timestamp, then the float at byte 16.
func pinchScale(e *sdl.Event) float32 {
	return *(*float32)(unsafe.Add(unsafe.Pointer(e), 16))
}

// sdlStarted guards the calls that would fault before the library is loaded: a
// request can arrive from Java while an app is still starting.
var sdlStarted bool

func sdlPushUserEvent() {
	if !sdlStarted {
		return
	}
	var e sdl.Event
	e.Type = sdl.EVENT_USER
	_ = sdl.PushEvent(&e)
}

var puregoCursors [int(sdl.SYSTEM_CURSOR_COUNT)]*sdl.Cursor
var puregoCursorHidden bool

func sdlSetCursor(kind int) {
	if kind == int(sdl.SYSTEM_CURSOR_COUNT) {
		if !puregoCursorHidden {
			sdl.HideCursor()
			puregoCursorHidden = true
		}
		return
	}
	if puregoCursorHidden {
		sdl.ShowCursor()
		puregoCursorHidden = false
	}
	if kind < 0 || kind >= len(puregoCursors) {
		return
	}
	if puregoCursors[kind] == nil {
		c, err := sdl.CreateSystemCursor(sdl.SystemCursor(kind))
		if err != nil {
			return
		}
		puregoCursors[kind] = c
	}
	sdl.SetCursor(puregoCursors[kind])
}

func sdlFreeCursors() {
	for i, c := range puregoCursors {
		if c != nil {
			c.Destroy()
			puregoCursors[i] = nil
		}
	}
	if puregoCursorHidden {
		sdl.ShowCursor()
		puregoCursorHidden = false
	}
}

func sdlWindowSizePixels(p unsafe.Pointer) (int, int) {
	w, h, err := (*sdl.Window)(p).SizeInPixels()
	if err != nil {
		return 0, 0
	}
	return int(w), int(h)
}

func sdlWindowSize(p unsafe.Pointer) (int, int) {
	w, h, err := (*sdl.Window)(p).Size()
	if err != nil {
		return 0, 0
	}
	return int(w), int(h)
}

func sdlWindowScale(p unsafe.Pointer) float32 {
	w := (*sdl.Window)(p)
	s, err := w.PixelDensity()
	if err != nil || s <= 0 {
		s = 1
	}
	// Android reports the window size in pixels, so its pixel density is 1 and
	// the display's content scale is the only density SDL has there.
	if s == 1 {
		if d, err := w.DisplayScale(); err == nil && d > 1 {
			s = d
		}
	}
	return s
}

// sdlTrapBackButton makes SDL report Android's back button as a key event, so
// the framework's own handler sees it instead of the activity finishing.
func sdlTrapBackButton() {
	_ = sdl.SetHint(sdl.HINT_ANDROID_TRAP_BACK_BUTTON, "1")
}

func sdlWindowPixelDensity(p unsafe.Pointer) float32 {
	s, err := (*sdl.Window)(p).PixelDensity()
	if err != nil || s <= 0 {
		return 1
	}
	return s
}

func sdlWindowFlags(p unsafe.Pointer) uint64 { return uint64((*sdl.Window)(p).Flags()) }

func sdlSetTitle(p unsafe.Pointer, title string) { _ = (*sdl.Window)(p).SetTitle(title) }

func sdlMinimize(p unsafe.Pointer) { _ = (*sdl.Window)(p).Minimize() }
func sdlMaximize(p unsafe.Pointer) { _ = (*sdl.Window)(p).Maximize() }
func sdlRestore(p unsafe.Pointer)  { _ = (*sdl.Window)(p).Restore() }

func sdlSetResizable(p unsafe.Pointer, on bool) { _ = (*sdl.Window)(p).SetResizable(on) }

func sdlSetWindowSize(p unsafe.Pointer, w, h int) {
	_ = (*sdl.Window)(p).SetSize(int32(w), int32(h))
}

func sdlSetWindowPosition(p unsafe.Pointer, x, y int) {
	_ = (*sdl.Window)(p).SetPosition(int32(x), int32(y))
}

func sdlWindowPosition(p unsafe.Pointer) (x, y int, ok bool) {
	px, py, err := (*sdl.Window)(p).Position()
	if err != nil {
		return 0, 0, false
	}
	return int(px), int(py), true
}

func sdlWindowSizeLogical(p unsafe.Pointer) (w, h int, ok bool) {
	sw, sh, err := (*sdl.Window)(p).Size()
	if err != nil || sw <= 0 || sh <= 0 {
		return 0, 0, false
	}
	return int(sw), int(sh), true
}

// sdlDisplayAreas returns each display's usable desktop rectangle, primary
// first, so a restored window can be kept on a screen that still exists.
func sdlDisplayAreas() []ScreenRect {
	primary := sdl.GetPrimaryDisplay()
	ids, _ := sdl.GetDisplays()
	order := make([]sdl.DisplayID, 0, len(ids)+1)
	if primary != 0 {
		order = append(order, primary)
	}
	for _, id := range ids {
		if id != primary {
			order = append(order, id)
		}
	}
	out := make([]ScreenRect, 0, len(order))
	for _, id := range order {
		r, err := id.UsableBounds()
		if err != nil || r == nil {
			r, err = id.Bounds()
		}
		if err != nil || r == nil || r.W <= 0 || r.H <= 0 {
			continue
		}
		out = append(out, ScreenRect{X: int(r.X), Y: int(r.Y), W: int(r.W), H: int(r.H)})
	}
	return out
}

func sdlSetSizeLimits(p unsafe.Pointer, minW, minH, maxW, maxH int) {
	win := (*sdl.Window)(p)
	// A zero is "no limit" in goi, but SDL treats 0 as a real minimum or
	// maximum and resizes the window to 1x1 when it is asked for one on a
	// Wayland window. Skip an unset side; a set maximum uses a huge value for
	// the other axis instead of a zero.
	if minW > 0 || minH > 0 {
		_ = win.SetMinimumSize(int32(minW), int32(minH))
	}
	if maxW > 0 || maxH > 0 {
		if maxW <= 0 {
			maxW = 1 << 20
		}
		if maxH <= 0 {
			maxH = 1 << 20
		}
		_ = win.SetMaximumSize(int32(maxW), int32(maxH))
	}
}

func sdlSetFullscreen(p unsafe.Pointer, on bool) { _ = (*sdl.Window)(p).SetFullscreen(on) }

func sdlSystemLanguage() string {
	locales, err := sdl.GetPreferredLocales()
	if err != nil || len(locales) == 0 {
		return ""
	}
	return locales[0].Language
}

var (
	puregoHitTest sdl.HitTest
	hitTestFns    sync.Map // uintptr(window) -> func(x, y float64) HitTest
)

func sdlInstallHitTest(p unsafe.Pointer, fn func(float64, float64) HitTest) {
	if p == nil {
		return
	}
	key := uintptr(p)
	if fn == nil {
		hitTestFns.Delete(key)
	} else {
		hitTestFns.Store(key, fn)
	}
	win := (*sdl.Window)(p)
	if puregoHitTest == 0 {
		puregoHitTest = sdl.NewHitTest(func(w *sdl.Window, area *sdl.Point) sdl.HitTestResult {
			if v, ok := hitTestFns.Load(uintptr(unsafe.Pointer(w))); ok {
				return sdl.HitTestResult(v.(func(float64, float64) HitTest)(float64(area.X), float64(area.Y)))
			}
			return sdl.HITTEST_NORMAL
		})
	}
	_ = win.SetHitTest(puregoHitTest)
}

func sdlStartTextInput(p unsafe.Pointer) error { return (*sdl.Window)(p).StartTextInput() }

// sdlStartTextInputWithProps starts text input with the keyboard shape both SDL
// and Android read: SDL_StartTextInputWithProperties takes them as properties.
func sdlStartTextInputWithProps(p unsafe.Pointer, sdlType, android int64, multiline bool) error {
	props, err := sdl.CreateProperties()
	if err != nil {
		return err
	}
	defer props.Destroy()
	_ = props.SetNumberProperty("SDL.textinput.type", sdlType)
	_ = props.SetNumberProperty("SDL.textinput.android.inputtype", android)
	if multiline {
		_ = props.SetBooleanProperty("SDL.textinput.multiline", true)
	}
	return (*sdl.Window)(p).StartTextInputWithProperties(props)
}
func sdlStopTextInput(p unsafe.Pointer) { _ = (*sdl.Window)(p).StopTextInput() }

func sdlSetTextInputArea(p unsafe.Pointer, x, y, w, h int) {
	_ = (*sdl.Window)(p).SetTextInputArea(&sdl.Rect{X: int32(x), Y: int32(y), W: int32(w), H: int32(h)}, 0)
}

func sdlModState() int { return int(sdl.GetModState()) }

func sdlSystemTheme() int {
	switch sdl.GetSystemTheme() {
	case sdl.SYSTEM_THEME_LIGHT:
		return 1
	case sdl.SYSTEM_THEME_DARK:
		return 2
	}
	return 0
}

func sdlClipboard() string {
	// The clipboard can be reached without a window (a test, or a copy before
	// the first frame), so the library may not be loaded yet. A machine without
	// SDL gets an empty clipboard instead of a nil function call.
	if loadSDL() != nil {
		return ""
	}
	s, err := sdl.GetClipboardText()
	if err != nil {
		return ""
	}
	return s
}

func sdlSetClipboard(s string) {
	if loadSDL() != nil {
		return
	}
	_ = sdl.SetClipboardText(s)
}

func sdlWaylandHandles(p unsafe.Pointer) (display, surface unsafe.Pointer) {
	props, err := (*sdl.Window)(p).Properties()
	if err != nil {
		return nil, nil
	}
	return unsafe.Pointer(props.PointerProperty(sdl.PROP_WINDOW_WAYLAND_DISPLAY_POINTER)),
		unsafe.Pointer(props.PointerProperty(sdl.PROP_WINDOW_WAYLAND_SURFACE_POINTER))
}

func sdlX11Handles(p unsafe.Pointer) (display unsafe.Pointer, window uintptr) {
	props, err := (*sdl.Window)(p).Properties()
	if err != nil {
		return nil, 0
	}
	return unsafe.Pointer(props.PointerProperty(sdl.PROP_WINDOW_X11_DISPLAY_POINTER)),
		uintptr(props.NumberProperty(sdl.PROP_WINDOW_X11_WINDOW_NUMBER, 0))
}

func sdlAndroidWindow(p unsafe.Pointer) unsafe.Pointer {
	props, err := (*sdl.Window)(p).Properties()
	if err != nil {
		return nil
	}
	return props.PointerProperty(sdl.PROP_WINDOW_ANDROID_WINDOW_POINTER)
}

func sdlWin32Handles(p unsafe.Pointer) (instance, hwnd unsafe.Pointer) {
	props, err := (*sdl.Window)(p).Properties()
	if err != nil {
		return nil, nil
	}
	return unsafe.Pointer(props.PointerProperty(sdl.PROP_WINDOW_WIN32_INSTANCE_POINTER)),
		unsafe.Pointer(props.PointerProperty(sdl.PROP_WINDOW_WIN32_HWND_POINTER))
}

// The window flags the rest of the platform compares against.
const (
	flagHidden     = uint64(sdl.WINDOW_HIDDEN)
	flagMinimized  = uint64(sdl.WINDOW_MINIMIZED)
	flagMaximized  = uint64(sdl.WINDOW_MAXIMIZED)
	flagFullscreen = uint64(sdl.WINDOW_FULLSCREEN)
)

// Key modifiers and scancodes, named the way the input layer expects.
const (
	sdlKmodShift = int(sdl.KMOD_SHIFT)
	sdlKmodCtrl  = int(sdl.KMOD_CTRL)
	sdlKmodAlt   = int(sdl.KMOD_ALT)
	sdlKmodGui   = int(sdl.KMOD_GUI)

	scancodeA         = int(sdl.SCANCODE_A)
	scancodeB         = int(sdl.SCANCODE_B)
	scancodeC         = int(sdl.SCANCODE_C)
	scancodeD         = int(sdl.SCANCODE_D)
	scancodeE         = int(sdl.SCANCODE_E)
	scancodeF         = int(sdl.SCANCODE_F)
	scancodeG         = int(sdl.SCANCODE_G)
	scancodeH         = int(sdl.SCANCODE_H)
	scancodeI         = int(sdl.SCANCODE_I)
	scancodeJ         = int(sdl.SCANCODE_J)
	scancodeK         = int(sdl.SCANCODE_K)
	scancodeL         = int(sdl.SCANCODE_L)
	scancodeM         = int(sdl.SCANCODE_M)
	scancodeN         = int(sdl.SCANCODE_N)
	scancodeO         = int(sdl.SCANCODE_O)
	scancodeP         = int(sdl.SCANCODE_P)
	scancodeQ         = int(sdl.SCANCODE_Q)
	scancodeR         = int(sdl.SCANCODE_R)
	scancodeS         = int(sdl.SCANCODE_S)
	scancodeT         = int(sdl.SCANCODE_T)
	scancodeU         = int(sdl.SCANCODE_U)
	scancodeV         = int(sdl.SCANCODE_V)
	scancodeW         = int(sdl.SCANCODE_W)
	scancodeX         = int(sdl.SCANCODE_X)
	scancodeY         = int(sdl.SCANCODE_Y)
	scancodeZ         = int(sdl.SCANCODE_Z)
	scancodeBackspace = int(sdl.SCANCODE_BACKSPACE)
	scancodeDelete    = int(sdl.SCANCODE_DELETE)
	scancodeDown      = int(sdl.SCANCODE_DOWN)
	scancodeEnd       = int(sdl.SCANCODE_END)
	scancodeEscape    = int(sdl.SCANCODE_ESCAPE)
	scancodeHome      = int(sdl.SCANCODE_HOME)
	scancodeKPEnter   = int(sdl.SCANCODE_KP_ENTER)
	scancodeLeft      = int(sdl.SCANCODE_LEFT)
	scancodeReturn    = int(sdl.SCANCODE_RETURN)
	scancodeRight     = int(sdl.SCANCODE_RIGHT)
	scancodeSpace     = int(sdl.SCANCODE_SPACE)
	scancodeTab       = int(sdl.SCANCODE_TAB)
	scancodeBack      = int(sdl.SCANCODE_AC_BACK)
	scancodeUp        = int(sdl.SCANCODE_UP)
)
