//go:build js

package platform

import "syscall/js"

// ShareSupported reports whether the browser exposes the Web Share API.
func ShareSupported() bool {
	nav := js.Global().Get("navigator")
	return nav.Type() == js.TypeObject && nav.Get("share").Type() == js.TypeFunction
}

func init() {
	deliverShare = func(text string) {
		nav := js.Global().Get("navigator")
		if nav.Type() != js.TypeObject || nav.Get("share").Type() != js.TypeFunction {
			return
		}
		defer func() { _ = recover() }()
		promise := nav.Call("share", map[string]any{"text": text})
		if promise.Type() == js.TypeObject && promise.Get("catch").Type() == js.TypeFunction {
			var ignore js.Func
			ignore = js.FuncOf(func(_ js.Value, _ []js.Value) any {
				ignore.Release()
				return nil
			})
			promise.Call("catch", ignore)
		}
	}
}
