package tree

import "fmt"

// RootRouter is the outermost Router in the tree: the window's one Router. A
// nested Router has a parent Router and is not a root. A window that declares
// more than one root Router is rejected at load.
func (t *Tree) RootRouter() *Router {
	if t == nil {
		return nil
	}
	var root *Router
	t.Walk(func(n Node) {
		if root != nil {
			return
		}
		if r, ok := n.(*Router); ok && r.parentRouter() == nil {
			root = r
		}
	})
	return root
}

// RootRouters returns every Router with no Router above it. A valid window has
// at most one; the check runs when the design loads and in the checker.
func (t *Tree) RootRouters() []*Router {
	if t == nil {
		return nil
	}
	out := make([]*Router, 0, 1)
	t.Walk(func(n Node) {
		if r, ok := n.(*Router); ok && r.parentRouter() == nil {
			out = append(out, r)
		}
	})
	return out
}

// CallRouterMethod runs one action from the window's `router` handle, such as
// router.push("/users"). The setup interpreter reaches it from an event.
func (t *Tree) CallRouterMethod(method string, args []any) {
	if t == nil {
		return
	}
	r := t.RootRouter()
	if r == nil {
		t.storeErr(fmt.Errorf("goi: this window has no Router"))
		return
	}
	t.callRouterMethod(r, method, args)
}

// callRouterMethod is the shared body for the root handle and an id handle, so
// a nested Router can be driven by its id too.
func (t *Tree) callRouterMethod(r *Router, method string, args []any) {
	if r == nil {
		return
	}
	arg := func() (string, bool) {
		if len(args) != 1 {
			t.storeErr(fmt.Errorf("goi: router.%s takes one path", method))
			return "", false
		}
		path, ok := args[0].(string)
		if !ok {
			t.storeErr(fmt.Errorf("goi: router.%s takes a string path", method))
			return "", false
		}
		return path, true
	}
	switch method {
	case "push":
		if path, ok := arg(); ok {
			r.Push(path)
		}
	case "replace":
		if path, ok := arg(); ok {
			r.Replace(path)
		}
	case "reset":
		if path, ok := arg(); ok {
			r.Reset(path)
		}
	case "openURL":
		if path, ok := arg(); ok {
			r.OpenURL(path)
		}
	case "back":
		if len(args) != 0 {
			t.storeErr(fmt.Errorf("goi: router.back takes no arguments"))
			return
		}
		r.Back()
	case "forward":
		if len(args) != 0 {
			t.storeErr(fmt.Errorf("goi: router.forward takes no arguments"))
			return
		}
		r.Forward()
	default:
		t.storeErr(fmt.Errorf("goi: Router has no method %q", method))
	}
}
