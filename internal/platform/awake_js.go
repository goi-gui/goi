package platform

import (
	"sync"
	"syscall/js"
)

// The Screen Wake Lock API keeps the display on while the page is visible. A
// lock is released by the browser when the tab hides, so it is requested again
// on return when the app still wants it.
var (
	awakeLockMu sync.Mutex
	awakeWanted bool
	awakeLock   js.Value
	awakeVisFn  js.Func
)

func applyAwake(on bool) {
	nav := js.Global().Get("navigator")
	if nav.Type() != js.TypeObject {
		return
	}
	wl := nav.Get("wakeLock")
	if wl.Type() != js.TypeObject || wl.Get("request").Type() != js.TypeFunction {
		return
	}
	doc := js.Global().Get("document")
	visible := doc.Type() != js.TypeObject || !doc.Get("hidden").Bool()

	awakeLockMu.Lock()
	awakeWanted = on
	var release js.Value
	if !on {
		release = awakeLock
		awakeLock = js.Undefined()
	} else if awakeLock.Truthy() {
		awakeLockMu.Unlock()
		return
	}
	awakeLockMu.Unlock()

	if !on {
		if release.Truthy() {
			tryJS(func() { ignorePromise(release.Call("release")) })
		}
		return
	}
	if !visible {
		return
	}
	promise := wl.Call("request", "screen")
	if promise.Type() != js.TypeObject || promise.Get("then").Type() != js.TypeFunction {
		return
	}
	var okFn, failFn js.Func
	settled := false
	cleanup := func() {
		if settled {
			return
		}
		settled = true
		okFn.Release()
		failFn.Release()
	}
	okFn = js.FuncOf(func(_ js.Value, args []js.Value) any {
		cleanup()
		if len(args) == 0 || !args[0].Truthy() {
			return nil
		}
		lock := args[0]
		awakeLockMu.Lock()
		wanted := awakeWanted
		if wanted {
			awakeLock = lock
		}
		awakeLockMu.Unlock()
		if !wanted {
			tryJS(func() { ignorePromise(lock.Call("release")) })
		}
		return nil
	})
	failFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		cleanup()
		return nil
	})
	promise.Call("then", okFn, failFn)
}

func init() {
	doc := js.Global().Get("document")
	if doc.Type() != js.TypeObject {
		return
	}
	awakeVisFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		if doc.Get("hidden").Bool() {
			// The browser releases the sentinel when the tab hides; forget it
			// so returning asks for a fresh one.
			awakeLockMu.Lock()
			awakeLock = js.Undefined()
			awakeLockMu.Unlock()
			return nil
		}
		awakeLockMu.Lock()
		wanted := awakeWanted
		awakeLockMu.Unlock()
		if wanted {
			applyAwake(true)
		}
		return nil
	})
	doc.Call("addEventListener", "visibilitychange", awakeVisFn)
}
