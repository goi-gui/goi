//go:build js

package platform

import "syscall/js"

// The browser reports its reduced-motion preference through a media query;
// follow it like the desktop reads the OS setting.
func init() {
	g := js.Global()
	if g.Get("matchMedia").Type() != js.TypeFunction {
		return
	}
	query := g.Call("matchMedia", "(prefers-reduced-motion: reduce)")
	if !query.Truthy() {
		return
	}
	SetReducedMotion(query.Get("matches").Bool())
	fn := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			SetReducedMotion(args[0].Get("matches").Bool())
		}
		return nil
	})
	motionListeners = append(motionListeners, fn)
	query.Call("addEventListener", "change", fn)
}

var motionListeners []js.Func
