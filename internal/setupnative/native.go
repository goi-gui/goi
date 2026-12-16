// Package setupnative is the no-Yaegi setup runtime used by release builds
// when goi build compiled every setup and inline program into Go packages.
package setupnative

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"strings"

	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
	"github.com/goi-gui/goi/setupgen"
)

type nativeProgram struct {
	src        string
	factory    setupgen.Factory
	bridge     *setupgen.Bridge
	funcs      map[string]bool
	values     map[string]bool
	inline     map[string]int
	data       func(string) (any, bool)
	version    func() uint64
	call       func(string, []any) (any, error)
	set        func(string, any)
	node       func(string, string, []any)
	window     func(string, []any)
	router     func(string, []any)
	curProps   any
	curStore   any
	curState   any
	curEffects *effects
	mounting   bool
}

type Registry struct {
	tr              *tree.Tree
	programs        map[string]*nativeProgram
	scopes          map[string]tree.SetupScope
	hookSrc         map[string]bool
	order           []tree.SetupScope
	before          map[tree.SetupScope]bool
	queued          map[tree.SetupScope]bool
	mounted         map[tree.SetupScope]bool
	visible         map[tree.SetupScope]bool
	visibilityKnown bool
	started         bool
	stopped         bool
	post            func(func())
	report          func(error)
	err             error
}

func setupHooks(code string) bool {
	if strings.TrimSpace(code) == "" {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, 0)
	if err != nil || f == nil {
		return false
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		switch fn.Name.Name {
		case "onBeforeMount", "onMount", "onUnmount":
			return true
		}
	}
	return false
}

func valueNames(code string) map[string]bool {
	out := map[string]bool{}
	if strings.TrimSpace(code) == "" {
		return out
	}
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, parser.SkipObjectResolution)
	if err != nil || f == nil {
		return out
	}
	for _, d := range f.Decls {
		gen, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		if gen.Tok != token.VAR && gen.Tok != token.CONST && gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			switch x := spec.(type) {
			case *ast.ValueSpec:
				for _, name := range x.Names {
					out[name.Name] = true
				}
			case *ast.TypeSpec:
				out[x.Name.Name] = true
			}
		}
	}
	return out
}

func functionNames(code string) map[string]bool {
	out := map[string]bool{}
	if strings.TrimSpace(code) == "" {
		return out
	}
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, 0)
	if err != nil || f == nil {
		return out
	}
	var decls []*ast.GenDecl
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			if x.Recv != nil {
				continue
			}
			switch x.Name.Name {
			case "onBeforeMount", "onMount", "onUnmount":
				continue
			}
			out[x.Name.Name] = true
		case *ast.GenDecl:
			if x.Tok == token.VAR {
				decls = append(decls, x)
			}
		}
	}
	// A setup variable may hold a function; the generated rawCall switch has
	// a case for it too, so the expression engine must see it as a function.
	for pass := 0; pass < 2; pass++ {
		for _, d := range decls {
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				funcValue := false
				if _, ok := vs.Type.(*ast.FuncType); ok {
					funcValue = true
				}
				for _, v := range vs.Values {
					switch id := v.(type) {
					case *ast.FuncLit:
						funcValue = true
					case *ast.Ident:
						if out[id.Name] {
							funcValue = true
						}
					}
				}
				if funcValue {
					for _, name := range vs.Names {
						out[name.Name] = true
					}
				}
			}
		}
	}
	return out
}

// NewFile builds the native setup registry of a loaded design. Every setup or
// inline source must have a compiled native factory registered in init by goi
// build's generated package.
func NewFile(f *syntax.File) (*Registry, error) {
	r := &Registry{
		programs: map[string]*nativeProgram{},
		scopes:   map[string]tree.SetupScope{},
		hookSrc:  map[string]bool{},
		before:   map[tree.SetupScope]bool{},
		queued:   map[tree.SetupScope]bool{},
		mounted:  map[tree.SetupScope]bool{},
		visible:  map[tree.SetupScope]bool{},
	}
	if f == nil {
		return r, nil
	}
	bySrc := map[string][]*syntax.FuncLit{}
	for _, lit := range syntax.FuncLits(f) {
		bySrc[lit.Src] = append(bySrc[lit.Src], lit)
	}
	type sourceSetup struct {
		code    string
		src     string
		inlines []*syntax.FuncLit
	}
	seen := map[string]bool{}
	var sources []sourceSetup
	for _, st := range f.Setups {
		if seen[st.Src] {
			return nil, fmt.Errorf("%s: setup may appear only once per file", st.Src)
		}
		seen[st.Src] = true
		sources = append(sources, sourceSetup{code: st.Code, src: st.Src, inlines: bySrc[st.Src]})
	}
	for src, lits := range bySrc {
		if seen[src] {
			continue
		}
		sources = append(sources, sourceSetup{src: src, inlines: lits})
	}
	for _, ss := range sources {
		fac, ok := setupgen.LookupCompiled(ss.src)
		if !ok || fac.New == nil || fac.Bridge == nil {
			return nil, fmt.Errorf("goi: setup for %s was not compiled into this release build", ss.src)
		}
		p := &nativeProgram{
			src:     ss.src,
			factory: fac,
			bridge:  fac.Bridge,
			funcs:   functionNames(ss.code),
			values:  valueNames(ss.code),
			inline:  map[string]int{},
		}
		for i, lit := range ss.inlines {
			p.inline[syntax.FuncLitKey(lit)] = i
		}
		p.bridge.Attach(setupgen.Runtime{
			Data:       p.storeData,
			Call:       func(name string, args []any) (any, error) { return p.handlerCall(name, args) },
			Set:        p.setStore,
			Version:    p.dataVersion,
			Effect:     p.effect,
			Props:      func() any { return p.curProps },
			Store:      func() any { return p.curStore },
			Enter:      func(props, store any) { p.curProps, p.curStore = props, store },
			State:      func() any { return p.curState },
			EnterState: func(state any) { p.curState = state },
			NodeCall: func(id, method string, args []any) {
				if p.node != nil {
					p.node(id, method, args)
				}
			},
			WindowCall: func(method string, args []any) {
				if p.window != nil {
					p.window(method, args)
				}
			},
			RouterCall: func(method string, args []any) {
				if p.router != nil {
					p.router(method, args)
				}
			},
		})
		r.programs[ss.src] = p
		if setupHooks(ss.code) {
			r.hookSrc[ss.src] = true
		}
	}
	return r, nil
}

func scopeKey(src, scope string) string { return src + "\x00" + scope }

func (p *nativeProgram) storeData(name string) (any, bool) {
	if p == nil || p.data == nil {
		return nil, false
	}
	v, ok := p.data(name)
	if !ok {
		return nil, false
	}
	return setupgen.NormalizeData(v), true
}

func (p *nativeProgram) handlerCall(name string, args []any) (any, error) {
	if p == nil || p.call == nil {
		return nil, fmt.Errorf("setup store is not bound to a window yet")
	}
	v, err := p.call(name, args)
	return setupgen.NormalizeData(v), err
}

func (p *nativeProgram) dataVersion() uint64 {
	if p == nil || p.version == nil {
		return 0
	}
	return p.version()
}

func (p *nativeProgram) setStore(name string, v any) {
	if p != nil && p.set != nil {
		p.set(name, v)
	}
}

func (p *nativeProgram) effect(fn func(), deps ...any) {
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

type programInstance struct {
	p           *nativeProgram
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
	effects     *effects
}

func (p *nativeProgram) newInstance(get func() map[string]any) *programInstance {
	if p == nil || p.factory.New == nil {
		return nil
	}
	raw := p.factory.New(get)
	if raw == nil {
		return nil
	}
	state := reflect.ValueOf(raw)
	if state.Kind() == reflect.Interface {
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
		inline:      state.FieldByName("Inline"),
		effects:     &effects{},
	}
}

func (p *programInstance) sync() {
	if p == nil {
		return
	}
	if p.syncProps.IsValid() && !p.syncProps.IsNil() {
		p.syncProps.Call(nil)
	}
	if p.syncStore.IsValid() && !p.syncStore.IsNil() {
		p.syncStore.Call(nil)
	}
}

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

func (p *programInstance) tickEffects() error {
	if p == nil {
		return nil
	}
	restore := p.enter()
	defer restore()
	p.sync()
	return p.effects.tick()
}

func (p *programInstance) clearEffects() {
	if p != nil {
		p.effects.clear()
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

func inlinePropMap(props map[string]any) map[string]any {
	if len(props) == 0 {
		return nil
	}
	out := make(map[string]any, len(props))
	for name, v := range props {
		out[name] = setupgen.NormalizeData(v)
	}
	return out
}

func (p *programInstance) Inline(lit *syntax.FuncLit, captures []any, props map[string]any) (any, error) {
	if p == nil || p.p == nil || lit == nil {
		return nil, fmt.Errorf("setup inline function is not available")
	}
	idx, ok := p.p.inline[syntax.FuncLitKey(lit)]
	if !ok {
		return nil, fmt.Errorf("%s: inline function was not compiled", lit.Src)
	}
	if !p.inline.IsValid() {
		return nil, fmt.Errorf("%s: setup has no inline factory", p.p.src)
	}
	p.sync()
	pm := inlinePropMap(props)
	out := p.inline.Call([]reflect.Value{reflect.ValueOf(idx), reflect.ValueOf(captures), reflect.ValueOf(pm)})
	if len(out) != 2 {
		return nil, fmt.Errorf("%s: inline factory returned no result", p.p.src)
	}
	if !out[1].IsNil() {
		return nil, out[1].Interface().(error)
	}
	if !out[0].IsValid() || !out[0].CanInterface() {
		return nil, fmt.Errorf("%s: inline function is empty", p.p.src)
	}
	fn := out[0]
	if fn.Kind() == reflect.Func && ((p.propsFn.IsValid() && !p.propsFn.IsNil()) || (p.storeFn.IsValid() && !p.storeFn.IsNil())) {
		inner := fn
		fn = reflect.MakeFunc(inner.Type(), func(args []reflect.Value) []reflect.Value {
			p.sync()
			restore := p.enter()
			defer restore()
			return inner.Call(args)
		})
	}
	return fn.Interface(), nil
}

func (p *programInstance) field(name string) reflect.Value {
	switch name {
	case "onBeforeMount":
		return p.beforeMount
	case "onMount":
		return p.mount
	case "onUnmount":
		return p.unmount
	}
	return reflect.Value{}
}

func (p *programInstance) hasHook(name string) bool {
	f := p.field(name)
	return f.IsValid() && !f.IsNil()
}

func (p *programInstance) callHook(name string) error {
	f := p.field(name)
	if !f.IsValid() || f.IsNil() {
		return nil
	}
	restore := p.enter()
	defer restore()
	p.sync()
	if name == "onMount" {
		p.p.mounting = true
		defer func() { p.p.mounting = false }()
	}
	var callErr error
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				callErr = fmt.Errorf("setup %s: %v", name, rec)
			}
		}()
		f.Call(nil)
	}()
	return callErr
}

func (r *Registry) propGetter(scope string) func() map[string]any {
	return func() map[string]any {
		if r == nil || r.tr == nil {
			return nil
		}
		m := r.tr.InstanceProps(scope)
		if m == nil {
			return nil
		}
		out := make(map[string]any, len(m))
		for name, v := range m {
			if _, ok := v.(interface{ CallHandler([]any) (any, error) }); ok {
				out[name] = v
				continue
			}
			out[name] = setupgen.NormalizeData(v)
		}
		return out
	}
}

func (r *Registry) For(src, scope string) tree.SetupScope {
	if r == nil {
		return nil
	}
	key := scopeKey(src, scope)
	if sc := r.scopes[key]; sc != nil {
		return sc
	}
	p := r.programs[src]
	if p == nil {
		return nil
	}
	inst := p.newInstance(r.propGetter(scope))
	if inst == nil {
		return nil
	}
	r.scopes[key] = inst
	if scope == "" {
		r.visible[inst] = true
	}
	r.track(inst)
	return inst
}

func (r *Registry) Release(src, scope string) {
	if r == nil || scope == "" {
		return
	}
	key := scopeKey(src, scope)
	sc := r.scopes[key]
	if sc == nil {
		return
	}
	delete(r.scopes, key)
	delete(r.visible, sc)
	if r.mounted[sc] {
		delete(r.mounted, sc)
		r.hook(sc, "onUnmount")
		r.clearEffects(sc)
	}
	delete(r.before, sc)
	delete(r.queued, sc)
	for i, o := range r.order {
		if o == sc {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
}

func (r *Registry) Has(src, name string) (bool, bool) {
	if r == nil {
		return false, false
	}
	if p := r.programs[src]; p != nil {
		return p.values[name], p.funcs[name]
	}
	return false, false
}

func (r *Registry) Err() error {
	if r == nil {
		return nil
	}
	return r.err
}

func (r *Registry) Bind(tr *tree.Tree) {
	if r == nil || tr == nil {
		return
	}
	r.tr = tr
	for _, p := range r.programs {
		p.data = tr.Data
		p.version = tr.DataVersion
		p.call = tr.CallStoreHandler
		p.set = tr.SetStoreValue
		p.node = tr.CallNodeMethod
		p.window = tr.CallWindowMethod
		p.router = tr.CallRouterMethod
	}
	for _, sc := range r.order {
		r.beforeMount(sc)
	}
}

type effector interface {
	tickEffects() error
	clearEffects()
}

type lifecycle interface {
	hasHook(name string) bool
	callHook(name string) error
}

func (r *Registry) Note(src, scope string) {
	if r == nil || !r.hookSrc[src] {
		return
	}
	r.For(src, scope)
}

func (r *Registry) SetVisible(src, scope string, visible bool) {
	if r == nil || scope == "" {
		return
	}
	r.visibilityKnown = true
	key := scopeKey(src, scope)
	sc := r.scopes[key]
	if visible {
		if sc == nil {
			sc = r.For(src, scope)
		}
		if sc == nil {
			return
		}
		r.visible[sc] = true
		r.beforeMount(sc)
		if r.started {
			r.schedule(sc)
		}
		return
	}
	if sc == nil {
		return
	}
	r.visible[sc] = false
	delete(r.queued, sc)
	if r.mounted[sc] {
		delete(r.mounted, sc)
		r.hook(sc, "onUnmount")
		r.clearEffects(sc)
	}
	delete(r.before, sc)
}

func (r *Registry) Start(post func(func()), report func(error)) {
	if r == nil || r.started {
		return
	}
	r.started = true
	r.post = post
	r.report = report
	for _, sc := range r.order {
		if r.visibilityKnown && !r.visible[sc] {
			continue
		}
		r.schedule(sc)
	}
}

func (r *Registry) Unmount() {
	if r == nil || r.stopped {
		return
	}
	r.stopped = true
	for i := len(r.order) - 1; i >= 0; i-- {
		sc := r.order[i]
		if !r.mounted[sc] {
			continue
		}
		delete(r.mounted, sc)
		r.hook(sc, "onUnmount")
		r.clearEffects(sc)
	}
	r.post = nil
}

func (r *Registry) Pump() error {
	if r == nil || r.stopped {
		return nil
	}
	for _, sc := range r.order {
		if !r.mounted[sc] {
			continue
		}
		if e, ok := sc.(effector); ok {
			if err := e.tickEffects(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Registry) clearEffects(sc tree.SetupScope) {
	if e, ok := sc.(effector); ok {
		e.clearEffects()
	}
}

func (r *Registry) track(sc tree.SetupScope) {
	if sc == nil {
		return
	}
	r.order = append(r.order, sc)
	if r.tr != nil {
		r.beforeMount(sc)
	}
	if r.started {
		r.schedule(sc)
	}
}

func (r *Registry) beforeMount(sc tree.SetupScope) {
	if sc == nil || r.before[sc] {
		return
	}
	if r.visibilityKnown && !r.visible[sc] {
		return
	}
	r.before[sc] = true
	r.hook(sc, "onBeforeMount")
}

func (r *Registry) schedule(sc tree.SetupScope) {
	if sc == nil || !r.started || r.stopped || r.mounted[sc] || r.queued[sc] {
		return
	}
	if r.visibilityKnown && !r.visible[sc] {
		return
	}
	r.queued[sc] = true
	run := func() {
		delete(r.queued, sc)
		if r.stopped || r.mounted[sc] {
			return
		}
		if r.visibilityKnown && !r.visible[sc] {
			return
		}
		r.mounted[sc] = true
		r.hook(sc, "onMount")
	}
	if r.post != nil {
		r.post(run)
		return
	}
	run()
}

func (r *Registry) hook(sc tree.SetupScope, name string) {
	h, ok := sc.(lifecycle)
	if !ok || !h.hasHook(name) {
		return
	}
	if err := h.callHook(name); err != nil && r.report != nil {
		r.report(err)
	}
}

type effectDep struct {
	ptr  reflect.Value
	last any
}

type effectEntry struct {
	fn   func()
	deps []*effectDep
}

type effects struct {
	list    []*effectEntry
	running bool
}

const effectRounds = 8

func (e *effects) register(fn func(), deps ...any) error {
	if fn == nil {
		return fmt.Errorf("effect needs a function")
	}
	if len(deps) == 0 {
		return fmt.Errorf("effect needs at least one dependency, written as &name")
	}
	entry := &effectEntry{fn: fn}
	for _, d := range deps {
		v := reflect.ValueOf(d)
		if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
			return fmt.Errorf("effect dependencies are addresses: write &name")
		}
		entry.deps = append(entry.deps, &effectDep{ptr: v, last: v.Elem().Interface()})
	}
	e.list = append(e.list, entry)
	return nil
}

func (e *effects) tick() error {
	if e == nil || e.running || len(e.list) == 0 {
		return nil
	}
	e.running = true
	defer func() { e.running = false }()
	var firstErr error
	for round := 0; round < effectRounds; round++ {
		changed := false
		for _, entry := range e.list {
			hit := false
			for _, d := range entry.deps {
				cur := d.ptr.Elem().Interface()
				if reflect.DeepEqual(cur, d.last) {
					continue
				}
				d.last = cur
				hit = true
			}
			if !hit {
				continue
			}
			changed = true
			if err := e.call(entry); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if !changed {
			return firstErr
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return fmt.Errorf("goi: an effect keeps changing the value it depends on (stopped after %d rounds)", effectRounds)
}

func (e *effects) call(entry *effectEntry) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("setup effect: %v", rec)
		}
	}()
	entry.fn()
	return nil
}

func (e *effects) clear() {
	if e != nil {
		e.list = nil
	}
}
