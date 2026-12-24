package setup

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/setupcompile"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
	"github.com/traefik/yaegi/interp"
)

// program is one setup file compiled once into the shared machine. Every
// fragment instance is a pair of closures over local variables, not another
// interpreter. The generated package has no variables: Yaegi keeps package
// globals in one frame per interpreter, so props and store stay in the
// factory's locals.
type program struct {
	m        *machine
	st       syntax.Setup
	code     string
	src      string
	pkg      string
	storePkg string
	imports  []gosetup.Import
	funcs    map[string]bool
	values   map[string]bool
	// writesStore is set when the body assigns a bridge field, so only those
	// files pay to compare and publish the values after a call.
	writesStore bool

	newFn      reflect.Value
	compiled   bool
	compileErr error
	// inline maps a source position to the factory index inside the generated
	// setup program.
	inline map[string]int
	// curProps/curStore hold the state of the instance whose interpreted call
	// is running, so a package-level setup method can read props/store without
	// a package global. curEffects is that instance's watch registrations.
	curProps   any
	curStore   any
	curState   any
	curEffects *effects
	// mounting is set while onMount runs: effect is only meaningful there,
	// because a handler that registers one would add a registration per call.
	mounting bool
}

type programInstance struct {
	p           *program
	value       reflect.Value
	call        reflect.Value
	beforeMount reflect.Value
	mount       reflect.Value
	unmount     reflect.Value
	syncProps   reflect.Value
	syncStore   reflect.Value
	propsFn     reflect.Value
	storeFn     reflect.Value
	stateFn     reflect.Value
	inline      reflect.Value
	// effects are this instance's effect registrations; onUnmount drops them.
	effects *effects
}

func newProgram(st syntax.Setup, stores []syntax.DataStore, shapes []syntax.DataShape, inlines []*syntax.FuncLit, ids []string, index int, m *machine) (*program, error) {
	storePkg := fmt.Sprintf("goisetup%d", index)
	body, imports := gosetup.PrepareImports(st.Code)
	imports = setupcompile.InlineImports(inlines, imports)
	src, err := setupcompile.ProgramSource(st, body, imports, stores, shapes, inlines, ids, storePkg)
	if err != nil {
		return nil, err
	}
	p := &program{
		m:        m,
		st:       st,
		code:     body,
		src:      src,
		imports:  imports,
		pkg:      fmt.Sprintf("goi%d", index),
		storePkg: storePkg,
	}
	p.funcs, _ = setupcompile.FunctionNames(st.Code)
	if fv, err := setupcompile.FunctionValues(body); err == nil {
		for fname := range fv {
			p.funcs[fname] = true
		}
	}
	p.values, _ = setupcompile.ValueNames(body)
	p.writesStore = setupcompile.StoreWrites(body)
	if len(inlines) > 0 {
		p.inline = make(map[string]int, len(inlines))
		for i, lit := range inlines {
			p.inline[syntax.FuncLitKey(lit)] = i
		}
	}
	return p, nil
}

// compile evaluates this file in the shared machine on first use. A design
// with a hundred fragments only pays for the ones the page actually shows.
func (p *program) compile() error {
	if p == nil {
		return nil
	}
	if p.compiled {
		return p.compileErr
	}
	p.compiled = true
	if err := useImports(p.m.i, p.imports, p.m.registered); err != nil {
		p.compileErr = evalError(p.st, err)
		return p.compileErr
	}
	if err := p.m.i.Use(interp.Exports{
		p.storePkg + "/" + p.storePkg: {
			"Data":        reflect.ValueOf(p.storeData),
			"Call":        reflect.ValueOf(p.handlerCall),
			"Set":         reflect.ValueOf(p.setStore),
			"Version":     reflect.ValueOf(p.dataVersion),
			"Equal":       reflect.ValueOf(func(a, b any) bool { return reflect.DeepEqual(a, b) }),
			"Effect":      reflect.ValueOf(p.effect),
			"Props":       reflect.ValueOf(func() any { return p.curProps }),
			"Store":       reflect.ValueOf(func() any { return p.curStore }),
			"Enter":       reflect.ValueOf(func(props, store any) { p.curProps, p.curStore = props, store }),
			"State":       reflect.ValueOf(func() any { return p.curState }),
			"EnterState":  reflect.ValueOf(func(state any) { p.curState = state }),
			"AsString":    reflect.ValueOf(asString),
			"AsBool":      reflect.ValueOf(asBool),
			"AsInt":       reflect.ValueOf(asInt),
			"AsFloat":     reflect.ValueOf(asFloat),
			"AsUint32":    reflect.ValueOf(asUint32),
			"Field":       reflect.ValueOf(rowField),
			"IsHandler":   reflect.ValueOf(isHandler),
			"CallHandler": reflect.ValueOf(callPropHandler),
			"NodeCall": reflect.ValueOf(func(id, method string, args []any) {
				if p.m.node != nil {
					p.m.node(id, method, args)
				}
			}),
			"WindowCall": reflect.ValueOf(func(method string, args []any) {
				if p.m.window != nil {
					p.m.window(method, args)
				}
			}),
			"RouterCall": reflect.ValueOf(func(method string, args []any) string {
				if p.m.router != nil {
					return p.m.router(method, args)
				}
				return ""
			}),
		},
	}); err != nil {
		p.compileErr = err
		return err
	}
	if _, err := p.m.i.Eval("package " + p.pkg + "\n" + p.src); err != nil {
		p.compileErr = evalError(p.st, err)
		return p.compileErr
	}
	v, err := p.m.i.Eval(p.pkg + ".goiNewSetup")
	if err != nil || !v.IsValid() || v.Kind() != reflect.Func {
		p.compileErr = fmt.Errorf("%s: setup made no instance factory", p.st.Src)
		return p.compileErr
	}
	p.newFn = v
	return nil
}

func (p *program) newInstance(get func() map[string]any) *programInstance {
	if p == nil {
		return nil
	}
	if !p.newFn.IsValid() {
		return nil
	}
	out := p.newFn.Call([]reflect.Value{reflect.ValueOf(get)})
	if len(out) != 1 || !out[0].IsValid() {
		return nil
	}
	state := out[0]
	if state.Kind() == reflect.Pointer {
		state = state.Elem()
	}
	if state.Kind() == reflect.Pointer {
		state = state.Elem()
	}
	v := state.FieldByName("Value")
	c := state.FieldByName("Call")
	if !v.IsValid() || !c.IsValid() {
		return nil
	}
	return &programInstance{
		p:           p,
		value:       v,
		call:        c,
		beforeMount: state.FieldByName("BeforeMount"),
		mount:       state.FieldByName("Mount"),
		unmount:     state.FieldByName("Unmount"),
		syncProps:   state.FieldByName("SyncProps"),
		syncStore:   state.FieldByName("SyncStore"),
		propsFn:     state.FieldByName("Props"),
		storeFn:     state.FieldByName("Store"),
		stateFn:     state.FieldByName("State"),
		effects:     &effects{},
		inline:      state.FieldByName("Inline"),
	}
}

func (p *program) storeData(name string) (any, bool) {
	if p == nil || p.m.data == nil {
		return nil, false
	}
	v, ok := p.m.data(name)
	if !ok {
		return nil, false
	}
	return storeDataValue(v), true
}

// handlerCall runs one store handler from interpreted setup code. The local
// closure in the factory flushes and syncs the instance's store around it.
func (p *program) handlerCall(name string, args ...any) (any, error) {
	if p == nil || p.m.call == nil {
		return nil, errors.New("setup store is not bound to a window yet")
	}
	v, err := p.m.call(name, args)
	return storeDataValue(v), err
}

// effect registers a watch for the instance whose hook is running. It is only
// meaningful inside onMount, and its dependencies are the addresses setup code
// passed; a panic here is reported by the hook that called it, with the hook's
// name on it.
func (p *program) effect(fn func(), deps ...any) {
	if p == nil || p.curEffects == nil {
		panic("goi: effect needs a setup instance")
	}
	if !p.mounting {
		panic("goi: effect must be called from onMount")
	}
	if err := p.curEffects.register(fn, deps...); err != nil {
		panic("goi: " + err.Error())
	}
}

// tickEffects runs this instance's effects for the frame. The bridge is
// refreshed first, or a dependency that is a &store field would be read from
// the copy the last interpreted call left behind.
func (p *programInstance) tickEffects() error {
	if p == nil {
		return nil
	}
	restore := p.enter()
	defer restore()
	p.sync()
	return p.effects.tick()
}

// clearEffects drops them when the instance unmounts.
func (p *programInstance) clearEffects() {
	if p == nil {
		return
	}
	p.effects.clear()
}

// setStore publishes a value the setup store assigned back to the tree.
func (p *program) setStore(name string, v any) {
	if p != nil && p.m.set != nil {
		p.m.set(name, v)
	}
}

// dataVersion is the tree's store version, so the factory refreshes only when
// a value changed.
func (p *program) dataVersion() uint64 {
	if p == nil || p.m.version == nil {
		return 0
	}
	return p.m.version()
}

// enter points the program's current state at this instance, so a package-level
// setup method sees the right props/store. The returned function restores the
// previous instance for a nested call.
func (p *programInstance) enter() func() {
	if p == nil || p.p == nil {
		return func() {}
	}
	oldProps, oldStore, oldState, oldEffects := p.p.curProps, p.p.curStore, p.p.curState, p.p.curEffects
	p.p.curEffects = p.effects
	if p.propsFn.IsValid() && !p.propsFn.IsNil() {
		if out := p.propsFn.Call(nil); len(out) == 1 && out[0].CanInterface() {
			p.p.curProps = out[0].Interface()
		}
	}
	if p.storeFn.IsValid() && !p.storeFn.IsNil() {
		if out := p.storeFn.Call(nil); len(out) == 1 && out[0].CanInterface() {
			p.p.curStore = out[0].Interface()
		}
	}
	if p.stateFn.IsValid() && !p.stateFn.IsNil() {
		if out := p.stateFn.Call(nil); len(out) == 1 && out[0].CanInterface() {
			p.p.curState = out[0].Interface()
		}
	}
	return func() {
		p.p.curProps, p.p.curStore, p.p.curState, p.p.curEffects = oldProps, oldStore, oldState, oldEffects
	}
}

// sync refreshes props and the bridge before one interpreted call.
func (p *programInstance) sync() {
	if p != nil && p.syncProps.IsValid() && !p.syncProps.IsNil() {
		p.syncProps.Call(nil)
	}
	if p != nil && p.syncStore.IsValid() && !p.syncStore.IsNil() {
		p.syncStore.Call(nil)
	}
}

func (p *programInstance) Value(name string) (any, bool) {
	if p == nil || !p.value.IsValid() || !p.p.values[name] {
		return nil, false
	}
	p.sync()
	out := p.value.Call([]reflect.Value{reflect.ValueOf(name)})
	if len(out) != 1 || !out[0].IsValid() || !out[0].CanInterface() {
		return nil, false
	}
	return out[0].Interface(), true
}

// Inline builds one inline function in this instance's setup state. The
// generated factory makes a fresh closure per call, so a loop row's captured
// variables stay its own.
func (p *programInstance) Inline(lit *syntax.FuncLit, captures []any, props map[string]any) (any, error) {
	if p == nil || p.p == nil || lit == nil {
		return nil, errors.New("setup inline function is not available")
	}
	idx, ok := p.p.inline[syntax.FuncLitKey(lit)]
	if !ok {
		return nil, fmt.Errorf("%s: inline function was not compiled", lit.Src)
	}
	if !p.inline.IsValid() {
		return nil, fmt.Errorf("%s: setup has no inline factory", p.p.st.Src)
	}
	p.sync()
	// The factory's props are shared by every instance of the file; an inline
	// handler from a loop row hands over its own values for this call.
	pm := inlinePropMap(props)
	out := p.inline.Call([]reflect.Value{reflect.ValueOf(idx), reflect.ValueOf(captures), reflect.ValueOf(pm)})
	if len(out) != 2 {
		return nil, fmt.Errorf("%s: inline factory returned no result", p.p.st.Src)
	}
	if !out[1].IsNil() {
		return nil, out[1].Interface().(error)
	}
	if !out[0].IsValid() || !out[0].CanInterface() {
		return nil, fmt.Errorf("%s: inline function is empty", p.p.st.Src)
	}
	fn := out[0]
	if fn.Kind() == reflect.Func && ((p.propsFn.IsValid() && !p.propsFn.IsNil()) || (p.storeFn.IsValid() && !p.storeFn.IsNil())) {
		inner := fn
		fn = reflect.MakeFunc(inner.Type(), func(args []reflect.Value) []reflect.Value {
			// The closure reads the factory's props and store locals, which are
			// filled once when the instance is built. A row's props can change
			// after that, so refresh them at fire time, the way Call does for a
			// setup function.
			p.sync()
			restore := p.enter()
			defer restore()
			return inner.Call(args)
		})
	}
	return fn.Interface(), nil
}

// inlinePropMap normalizes one inline call's props the way the instance getter
// does, so the generated setter sees the shapes it converts.
func inlinePropMap(props map[string]any) map[string]any {
	if len(props) == 0 {
		return nil
	}
	out := make(map[string]any, len(props))
	for name, v := range props {
		if _, ok := v.(tree.HandlerRef); ok {
			out[name] = v
			continue
		}
		out[name] = storeDataValue(v)
	}
	return out
}

func (p *programInstance) HasFunc(name string) bool {
	return p != nil && p.p != nil && p.p.funcs[name]
}

func (p *programInstance) Call(name string, args []any) (result any, found bool, err error) {
	if p == nil || !p.call.IsValid() || !p.p.funcs[name] {
		return nil, false, nil
	}
	restore := p.enter()
	defer restore()
	p.sync()
	if args == nil {
		args = []any{}
	}
	defer func() {
		if r := recover(); r != nil {
			result = nil
			found = true
			err = fmt.Errorf("setup %s: %v", name, r)
		}
	}()
	out := p.call.Call([]reflect.Value{reflect.ValueOf(name), reflect.ValueOf(args)})
	if len(out) != 2 {
		return nil, true, fmt.Errorf("setup %s returned no result pair", name)
	}
	if !out[1].IsNil() {
		return nil, true, out[1].Interface().(error)
	}
	if !out[0].IsValid() || !out[0].CanInterface() {
		return nil, true, nil
	}
	return out[0].Interface(), true, nil
}
