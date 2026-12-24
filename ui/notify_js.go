//go:build js

package ui

import (
	"errors"
	"syscall/js"
)

// Notify shows a browser notification. A page asks for permission when it is
// still default, then posts the notification once the user grants it.
func Notify(title, body string) error {
	ctor := js.Global().Get("Notification")
	if ctor.IsUndefined() || ctor.IsNull() || ctor.Type() != js.TypeFunction {
		return errors.New("ui: this browser does not support notifications")
	}
	permission := ctor.Get("permission").String()
	switch permission {
	case "granted":
		showBrowserNotification(title, body)
		return nil
	case "denied":
		return errors.New("ui: notification permission was denied")
	}
	req := ctor.Call("requestPermission")
	if req.Type() != js.TypeObject || req.Get("then").Type() != js.TypeFunction {
		return errors.New("ui: notification permission is not granted")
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
		if len(args) > 0 && args[0].Type() == js.TypeString && args[0].String() == "granted" {
			showBrowserNotification(title, body)
		}
		return nil
	})
	failFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		cleanup()
		return nil
	})
	req.Call("then", okFn, failFn)
	return nil
}

// showBrowserNotification posts through the Notification constructor, falling
// back to the service worker on mobile browsers that only allow that path.
func showBrowserNotification(title, body string) {
	opts := map[string]any{"body": body}
	ok := func() (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()
		js.Global().Get("Notification").New(title, opts)
		return true
	}()
	if ok {
		return
	}
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return
	}
	sw := nav.Get("serviceWorker")
	if !sw.Truthy() {
		return
	}
	ready := sw.Get("ready")
	if !ready.Truthy() || ready.Get("then").Type() != js.TypeFunction {
		return
	}
	var thenFn js.Func
	thenFn = js.FuncOf(func(_ js.Value, args []js.Value) any {
		thenFn.Release()
		if len(args) > 0 && args[0].Truthy() {
			args[0].Call("showNotification", title, opts)
		}
		return nil
	})
	ready.Call("then", thenFn)
}
