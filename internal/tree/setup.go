package tree

import (
	"fmt"

	"github.com/goi-gui/goi/internal/syntax"
)

// SetupScope is the evaluated setup block of one design file.
// The interface lives here so the tree stays independent of the interpreter.
type SetupScope interface {
	Value(name string) (any, bool)
	HasFunc(name string) bool
	Call(name string, args []any) (any, bool, error)
	Inline(lit *syntax.FuncLit, captures []any, props map[string]any) (any, error)
}

// callScope maps a compile-time caller scope id to the runtime instance of the
// nearest ancestor built from it. A fragment used inside a loop gets a per-row
// instance id, so a caller reference from a nested fragment or a prop callback
// has to resolve to that row's copy, not the import site's first build.
func (t *Tree) callScope(b *NodeBase, static string) string {
	if static == "" || b == nil {
		return static
	}
	for n := b; n != nil; n = n.parent {
		if n.AST != nil && n.AST.Scope == static {
			return n.inst
		}
	}
	return static
}

// setupScope returns the setup block of src, or nil when the file has none.
func (t *Tree) setupScope(src, scope string) SetupScope {
	if t == nil || t.setup == nil {
		return nil
	}
	return t.setup(src, scope)
}

// setupValue resolves a setup variable. A struct keeps its shape so a later
// field access can read it; scalars use the same normalization as store data.
func (t *Tree) setupValue(src, scope, name string) (any, bool) {
	if t != nil && t.setupHas != nil {
		if value, _ := t.setupHas(src, name); !value {
			return nil, false
		}
	}
	sc := t.setupScope(src, scope)
	if sc == nil {
		return nil, false
	}
	v, ok := sc.Value(name)
	if !ok {
		return nil, false
	}
	if n, ok := normalizeData(v); ok {
		return n, true
	}
	return v, true
}

// setupHasFunc reports whether a bare call names a setup function, so the
// evaluator does not evaluate its arguments a second time for a builtin.
func (t *Tree) setupHasFunc(src, scope, name string) bool {
	if t != nil && t.setupHas != nil {
		if _, function := t.setupHas(src, name); !function {
			return false
		}
	}
	sc := t.setupScope(src, scope)
	return sc != nil && sc.HasFunc(name)
}

// setupCall invokes a setup function. found is false when the name is not a
// function, so the expression engine can try its builtins.
func (t *Tree) setupCall(src, scope, name string, args []any) (any, bool) {
	sc := t.setupScope(src, scope)
	if sc == nil {
		return nil, false
	}
	v, found, err := sc.Call(name, args)
	if !found {
		return nil, false
	}
	if err != nil {
		t.storeErr(err)
		return nil, true
	}
	if n, ok := normalizeData(v); ok {
		return n, true
	}
	return v, true
}

// CallStoreHandler invokes a Go store handler and returns its value, which is
// how a setup function reaches a handler such as getFileName().
func (t *Tree) CallStoreHandler(name string, args []any) (any, error) {
	if t == nil || t.handlers == nil {
		return nil, fmt.Errorf("goi: no store handler registry to call %q on", name)
	}
	return t.handlers.CallValue(name, args)
}

func nodeScope(b *NodeBase) string {
	if b == nil {
		return ""
	}
	if b.inst != "" {
		return b.inst
	}
	if b.AST == nil {
		return ""
	}
	return b.AST.Scope
}

func nodeSource(b *NodeBase) string {
	if b == nil || b.AST == nil {
		return ""
	}
	return b.AST.Src
}

// InstanceProps resolves the props a fragment instance passed, in the caller's
// context. A prop may name a loop variable or a store value, so it is read
// when setup asks rather than once at build.
func (t *Tree) InstanceProps(scope string) map[string]any {
	if t == nil || scope == "" {
		return nil
	}
	return t.propsOf(t.instances[scope])
}

// propsOf resolves the props one fragment instance passed, in that instance's
// own scope: a loop row reads its own values, not the row that happened to be
// built last.
func (t *Tree) propsOf(b *NodeBase) map[string]any {
	if t == nil || b == nil || len(b.instanceProps) == 0 {
		return nil
	}
	scope := nodeScope(b)
	out := make(map[string]any, len(b.instanceProps))
	for name, ip := range b.instanceProps {
		// The values were written in the caller's file, so a caller reference
		// resolves against the caller's own fragment instance.
		caller := t.callScope(b, ip.Scope)
		// An inline function is compiled in the caller's file and scope, then
		// handed over as the callback the fragment's props block declared.
		if lit, ok := ip.Value.(*syntax.FuncLit); ok {
			fn, err := t.inlineFunc(b, lit, caller)
			if err != nil {
				out[name] = HandlerRef{Call: func([]any) (any, error) { return nil, err }}
				continue
			}
			out[name] = HandlerRef{Call: fn.call}
			continue
		}
		// A handler prop is a handler reference, not a value; hand setup a
		// callable so `props.onOpen(…)` works there too.
		if r, ok := ip.Value.(*syntax.Ref); ok && r.ID == "store" && len(r.Path) == 1 {
			if fld := t.storeField(r.Prop + "." + r.Path[0]); fld != nil && fld.Type.Kind == syntax.TypeFunc {
				handler := r.Prop + "." + r.Path[0]
				out[name] = HandlerRef{Call: func(args []any) (any, error) {
					return t.CallStoreHandler(handler, args)
				}}
				continue
			}
		}
		// A bare loop value is usually a row shape, which the expression
		// engine does not normalize; read it raw so the generated setter can
		// turn it into the prop's declared type.
		if id, ok := ip.Value.(*syntax.Ident); ok {
			if v, ok := scopeRawVar(b.scope, id.Val); ok {
				out[name] = v
				continue
			}
		}
		if id, ok := ip.Value.(*syntax.Ident); ok && t.setupHasFunc(ip.Src, caller, id.Val) {
			fn, src, scope := id.Val, ip.Src, caller
			out[name] = HandlerRef{Call: func(args []any) (any, error) {
				v, found := t.setupCall(src, scope, fn, args)
				if !found {
					return nil, fmt.Errorf("setup has no function %q", fn)
				}
				return v, nil
			}}
			continue
		}
		c := evalCtx{tree: t, sc: b.scope, src: ip.Src, scopeID: scope}
		// A bridge list is read raw, so setup can turn its struct rows into the
		// shape types the way it does for a store field.
		if v, ok := c.rawValue(ip.Value); ok {
			out[name] = v
		}
	}
	return out
}

// inlineProps finds the props of the fragment instance whose file is src, so
// an inline handler from that file reads its own row's values instead of the
// last built instance's.
func (t *Tree) inlineProps(b *NodeBase, src string) map[string]any {
	if t == nil || b == nil || src == "" {
		return nil
	}
	for n := b; n != nil; n = n.parent {
		if n.AST != nil && n.AST.Src == src && len(n.instanceProps) > 0 {
			return t.propsOf(n)
		}
	}
	return nil
}

// syncScopeVisibility reports every fragment instance whose shown state
// changed, so a hidden instance can unmount and a shown one mount.
func (t *Tree) syncScopeVisibility() {
	if t == nil || t.visibility == nil {
		return
	}
	for scope, b := range t.scopeRoots {
		visible := visibleNode(b)
		if prev, ok := t.scopeVisible[scope]; ok && prev == visible {
			continue
		}
		t.scopeVisible[scope] = visible
		if b.AST != nil {
			t.visibility(b.AST.Src, scope, visible)
		}
	}
}

// visibleNode reports whether b and every ancestor are shown.
func visibleNode(b *NodeBase) bool {
	for ; b != nil; b = b.parent {
		if !b.Visible() {
			return false
		}
	}
	return true
}
