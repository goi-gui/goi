//go:build js

package ui

import (
	"errors"
	"fmt"
	"strings"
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
			finish("", errors.New("ui: push: browser returned no subscription"))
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
			finish("", errors.New("ui: push: browser returned an empty subscription"))
			return
		}
		finish(text, nil)
	}
	subscribed = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			finishSub(args[0])
		} else {
			finish("", errors.New("ui: push: browser returned no subscription"))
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

var pushSubFn func(string)

// OnPushSubscription registers a callback for browser Web Push subscription
// changes (for example after the push service rotates an endpoint). The
// callback receives the new subscription JSON and should update the app server.
// It runs on the UI goroutine.
func OnPushSubscription(fn func(subscription string)) {
	pushHandlerMu.Lock()
	pushSubFn = fn
	pushHandlerMu.Unlock()
}

// handleWebPushRoute handles a notification click route coming from the page's
// service worker or launch query on the UI goroutine.
func (a *App) handleWebPushRoute(route string) {
	route = strings.TrimSpace(route)
	if route == "" {
		return
	}
	_, _, clickFn := takePushHandlers()
	if clickFn != nil {
		clickFn(route)
		return
	}
	if r := a.pushRouter(); r != nil {
		r.OpenURL(route)
		a.markDirty(0)
	}
}

// startWebPush wires notification-click and subscription-change messages from
// the service worker to the UI goroutine, and reads a launch route passed in
// the page query after a notification opened a fresh window.
func (a *App) startWebPush() {
	if a == nil {
		return
	}
	g := js.Global()
	click := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || args[0].Type() != js.TypeString {
			return nil
		}
		route := args[0].String()
		a.Post(func() { a.handleWebPushRoute(route) })
		return nil
	})
	g.Set("__goiPushClick", click)
	sub := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		var json string
		if args[0].Type() == js.TypeString {
			json = args[0].String()
		} else {
			json = g.Get("JSON").Call("stringify", args[0]).String()
		}
		a.Post(func() {
			pushHandlerMu.Lock()
			fn := pushSubFn
			pushHandlerMu.Unlock()
			if fn != nil {
				fn(json)
			}
		})
		return nil
	})
	g.Set("__goiPushSubscription", sub)
	// A notification click that opened a new window carries the route in
	// goi_push_route; strip it from the address bar and deliver it once.
	loc := g.Get("location")
	if loc.Truthy() {
		u := g.Get("URL").New(loc.Get("href").String())
		if route := u.Get("searchParams").Call("get", "goi_push_route"); route.Type() == js.TypeString && route.String() != "" {
			u.Get("searchParams").Call("delete", "goi_push_route")
			if h := g.Get("history"); h.Truthy() {
				h.Call("replaceState", nil, "", u.Call("toString"))
			}
			r := route.String()
			a.Post(func() { a.handleWebPushRoute(r) })
		}
	}
}

// CurrentPushSubscription reads the page's existing Web Push subscription
// without asking for permission. done receives "" and nil when the page has no
// subscription.
func CurrentPushSubscription(done func(subscription string, err error)) {
	if done == nil {
		return
	}
	if !PushSupported() {
		done("", ErrPushUnsupported)
		return
	}
	g := js.Global()
	sw := g.Get("navigator").Get("serviceWorker")
	var fail, gotReg, useReg, gotSub js.Func
	finished := false
	cleanup := func() {
		for _, f := range []*js.Func{&fail, &gotReg, &useReg, &gotSub} {
			if f.Truthy() {
				f.Release()
			}
		}
	}
	finish := func(sub string, err error) {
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
	gotSub = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish("", nil)
			return nil
		}
		sub := args[0]
		text := g.Get("JSON").Call("stringify", sub).String()
		if (text == "" || text == "{}") && sub.Get("toJSON").Type() == js.TypeFunction {
			text = g.Get("JSON").Call("stringify", sub.Call("toJSON")).String()
		}
		if text == "" || text == "{}" {
			finish("", nil)
			return nil
		}
		finish(text, nil)
		return nil
	})
	useReg = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish("", nil)
			return nil
		}
		promise := args[0].Get("pushManager").Call("getSubscription")
		promise.Call("then", gotSub).Call("catch", fail)
		return nil
	})
	gotReg = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || !args[0].Truthy() {
			finish("", nil)
			return nil
		}
		promise := sw.Get("ready")
		promise.Call("then", useReg).Call("catch", fail)
		return nil
	})
	reg := sw.Call("getRegistration")
	if !reg.Truthy() || !reg.Get("then").Truthy() {
		finish("", ErrPushUnsupported)
		return
	}
	reg.Call("then", gotReg).Call("catch", fail)
}
