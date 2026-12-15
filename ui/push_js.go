//go:build js

package ui

import (
	"fmt"
	"syscall/js"
)

// PushSupported reports whether this page can use the Web Push APIs.
func PushSupported() bool {
	g := js.Global()
	if secure := g.Get("isSecureContext"); secure.Type() == js.TypeBoolean && !secure.Bool() {
		return false
	}
	nav := g.Get("navigator")
	if !nav.Truthy() {
		return false
	}
	for _, name := range []string{"serviceWorker"} {
		if !nav.Get(name).Truthy() {
			return false
		}
	}
	for _, name := range []string{"PushManager", "Notification"} {
		if !g.Get(name).Truthy() {
			return false
		}
	}
	return true
}

func jsErrorText(v js.Value) string {
	if v.Type() == js.TypeObject && v.Get("message").Truthy() {
		return v.Get("message").String()
	}
	if v.IsUndefined() || v.IsNull() {
		return "push request failed"
	}
	return v.String()
}

// PushSubscribe asks for notification permission and subscribes this page to
// Web Push with the app server's VAPID public key. The result is the browser's
// subscription JSON (endpoint, expirationTime and keys), sent to the app's
// server so it can deliver encrypted push messages through the browser's push
// service.
func PushSubscribe(vapidPublicKey string, done func(subscription string, err error)) {
	if done == nil {
		return
	}
	raw, err := decodeVAPID(vapidPublicKey)
	if err != nil {
		done("", err)
		return
	}
	if !PushSupported() {
		done("", ErrPushUnsupported)
		return
	}
	g := js.Global()
	u8 := g.Get("Uint8Array").New(len(raw))
	js.CopyBytesToJS(u8, raw)
	sw := g.Get("navigator").Get("serviceWorker")
	notif := g.Get("Notification")

	var fail, gotReg, useReg, permThen, gotSub, subscribed js.Func
	finished := false
	cleanup := func() {
		for _, f := range []*js.Func{&fail, &gotReg, &useReg, &permThen, &gotSub, &subscribed} {
			if f.Truthy() {
				f.Release()
			}
		}
	}
	var finish func(string, error)
	finish = func(sub string, err error) {
		if finished {
			return
		}
		finished = true
		cleanup()
		done(sub, err)
	}
	fail = js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := "push request failed"
		if len(args) > 0 {
			msg = jsErrorText(args[0])
		}
		finish("", fmt.Errorf("ui: push: %s", msg))
		return nil
	})

	finishSub := func(sub js.Value) {
		if !sub.Truthy() {
			finish("", fmt.Errorf("ui: push: browser returned no subscription"))
			return
		}
		text := g.Get("JSON").Call("stringify", sub).String()
		if text == "" || text == "{}" {
			// Older engines do not serialise PushSubscription directly; build the
			// same shape from toJSON when it is available.
			if fn := sub.Get("toJSON"); fn.Type() == js.TypeFunction {
				text = g.Get("JSON").Call("stringify", sub.Call("toJSON")).String()
			}
		}
		if text == "" || text == "{}" {
			finish("", fmt.Errorf("ui: push: browser returned an empty subscription"))
			return
		}
		finish(text, nil)
	}
	subscribed = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			finishSub(args[0])
		} else {
			finish("", fmt.Errorf("ui: push: browser returned no subscription"))
		}
		return nil
	})
	var regPushManager js.Value
	gotSub = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].Truthy() {
			finishSub(args[0])
			return nil
		}
		opts := g.Get("Object").New()
		opts.Set("userVisibleOnly", true)
		opts.Set("applicationServerKey", u8)
		promise := regPushManager.Call("subscribe", opts)
		promise.Call("then", subscribed).Call("catch", fail)
		return nil
	})
	permThen = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || args[0].String() != "granted" {
			finish("", ErrPushPermission)
			return nil
		}
		promise := regPushManager.Call("getSubscription")
		promise.Call("then", gotSub).Call("catch", fail)
		return nil
	})
	useReg = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish("", ErrPushUnsupported)
			return nil
		}
		regPushManager = args[0].Get("pushManager")
		permission := notif.Get("permission").String()
		if permission == "granted" {
			promise := regPushManager.Call("getSubscription")
			promise.Call("then", gotSub).Call("catch", fail)
			return nil
		}
		if permission == "denied" {
			finish("", ErrPushPermission)
			return nil
		}
		promise := notif.Call("requestPermission")
		if !promise.Truthy() || !promise.Get("then").Truthy() {
			finish("", ErrPushUnsupported)
			return nil
		}
		promise.Call("then", permThen).Call("catch", fail)
		return nil
	})
	gotReg = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish("", ErrPushUnsupported)
			return nil
		}
		ready := sw.Get("ready")
		ready.Call("then", useReg).Call("catch", fail)
		return nil
	})
	reg := sw.Call("getRegistration")
	if !reg.Truthy() || !reg.Get("then").Truthy() {
		finish("", ErrPushUnsupported)
		return
	}
	reg.Call("then", gotReg).Call("catch", fail)
}

// PushUnsubscribe cancels this page's push subscription, if any.
func PushUnsubscribe(done func(err error)) {
	if done == nil {
		return
	}
	if !PushSupported() {
		done(ErrPushUnsupported)
		return
	}
	g := js.Global()
	sw := g.Get("navigator").Get("serviceWorker")
	var fail, gotReg, useReg, gotSub, unsubscribed js.Func
	finished := false
	cleanup := func() {
		for _, f := range []*js.Func{&fail, &gotReg, &useReg, &gotSub, &unsubscribed} {
			if f.Truthy() {
				f.Release()
			}
		}
	}
	finish := func(err error) {
		if finished {
			return
		}
		finished = true
		cleanup()
		done(err)
	}
	fail = js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := "push request failed"
		if len(args) > 0 {
			msg = jsErrorText(args[0])
		}
		finish(fmt.Errorf("ui: push: %s", msg))
		return nil
	})
	unsubscribed = js.FuncOf(func(_ js.Value, args []js.Value) any {
		finish(nil)
		return nil
	})
	gotSub = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish(nil)
			return nil
		}
		promise := args[0].Call("unsubscribe")
		promise.Call("then", unsubscribed).Call("catch", fail)
		return nil
	})
	useReg = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish(nil)
			return nil
		}
		promise := args[0].Get("pushManager").Call("getSubscription")
		promise.Call("then", gotSub).Call("catch", fail)
		return nil
	})
	gotReg = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish(nil)
			return nil
		}
		ready := sw.Get("ready")
		ready.Call("then", useReg).Call("catch", fail)
		return nil
	})
	reg := sw.Call("getRegistration")
	if !reg.Truthy() || !reg.Get("then").Truthy() {
		finish(ErrPushUnsupported)
		return
	}
	reg.Call("then", gotReg).Call("catch", fail)
}
