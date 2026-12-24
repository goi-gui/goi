package tree

import (
	"errors"
	"fmt"
)

// Router is the window's Router, or nil when the design has none. A window may
// declare one Router; the checker and the loader reject a second.
func (t *Tree) Router() *Router {
	if t == nil {
		return nil
	}
	var found *Router
	t.Walk(func(n Node) {
		if found != nil {
			return
		}
		if r, ok := n.(*Router); ok {
			found = r
		}
	})
	return found
}

// Routers returns every Router in the tree. A valid window has at most one.
func (t *Tree) Routers() []*Router {
	if t == nil {
		return nil
	}
	out := make([]*Router, 0, 1)
	t.Walk(func(n Node) {
		if r, ok := n.(*Router); ok {
			out = append(out, r)
		}
	})
	return out
}

// CallRouterMethod runs one action or read from the window's `router` handle,
// such as router.push("/users") or router.param("id"), and returns the read's
// value. The setup interpreter reaches it from an event.
func (t *Tree) CallRouterMethod(method string, args []any) string {
	if t == nil {
		return ""
	}
	r := t.Router()
	if r == nil {
		t.storeErr(errors.New("goi: this window has no Router"))
		return ""
	}
	return t.callRouterMethod(r, method, args)
}

// callRouterMethod is the body the setup handle and a direct event share.
func (t *Tree) callRouterMethod(r *Router, method string, args []any) string {
	if r == nil {
		return ""
	}
	arg := func(what string) (string, bool) {
		if len(args) != 1 {
			t.storeErr(fmt.Errorf("goi: router.%s takes one %s", method, what))
			return "", false
		}
		value, ok := args[0].(string)
		if !ok {
			t.storeErr(fmt.Errorf("goi: router.%s takes a string %s", method, what))
			return "", false
		}
		return value, true
	}
	switch method {
	case "push":
		if path, ok := arg("path"); ok {
			r.Push(path)
		}
	case "replace":
		if path, ok := arg("path"); ok {
			r.Replace(path)
		}
	case "reset":
		if path, ok := arg("path"); ok {
			r.Reset(path)
		}
	case "replaceAll":
		if path, ok := arg("path"); ok {
			r.ReplaceAll(path)
		}
	case "openURL":
		if path, ok := arg("path"); ok {
			r.OpenURL(path)
		}
	case "param":
		if name, ok := arg("name"); ok {
			return r.Param(name)
		}
	case "query":
		if name, ok := arg("name"); ok {
			return r.Query(name)
		}
	case "back":
		if len(args) != 0 {
			t.storeErr(errors.New("goi: router.back takes no arguments"))
			return ""
		}
		r.Back()
	case "forward":
		if len(args) != 0 {
			t.storeErr(errors.New("goi: router.forward takes no arguments"))
			return ""
		}
		r.Forward()
	default:
		t.storeErr(fmt.Errorf("goi: Router has no method %q", method))
	}
	return ""
}
