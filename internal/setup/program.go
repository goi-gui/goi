package setup

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"reflect"
	"strings"

	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/schema"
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

// inlineImports adds the stdlib packages an inline body names, so a handler
// may write fmt.Println without repeating the setup block's import list.
func inlineImports(inlines []*syntax.FuncLit, imports []gosetup.Import) []gosetup.Import {
	seen := map[string]bool{}
	for _, im := range imports {
		seen[im.Path] = true
	}
	for _, lit := range inlines {
		if lit == nil || lit.Body == "" {
			continue
		}
		_, extra := gosetup.PrepareImports("func _() {\n" + lit.Body + "\n}")
		for _, im := range extra {
			if seen[im.Path] {
				continue
			}
			seen[im.Path] = true
			imports = append(imports, im)
		}
	}
	return imports
}

func newProgram(st syntax.Setup, stores []syntax.DataStore, shapes []syntax.DataShape, inlines []*syntax.FuncLit, ids []string, index int, m *machine) (*program, error) {
	storePkg := fmt.Sprintf("goisetup%d", index)
	body, imports := gosetup.PrepareImports(st.Code)
	imports = inlineImports(inlines, imports)
	src, err := programSource(st, body, imports, stores, shapes, inlines, ids, storePkg)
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
	p.funcs, _ = functionNames(st.Code)
	if fv, err := functionValues(body); err == nil {
		for fname := range fv {
			p.funcs[fname] = true
		}
	}
	p.values, _ = valueNames(body)
	p.writesStore = storeWrites(body)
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
			"RouterCall": reflect.ValueOf(func(method string, args []any) {
				if p.m.router != nil {
					p.m.router(method, args)
				}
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
		return nil, fmt.Errorf("setup store is not bound to a window yet")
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
		return nil, fmt.Errorf("setup inline function is not available")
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

// programSource turns top-level setup declarations into one closure factory.
// Package variables become locals of goiNewSetup, so every call captures its
// own state while the interpreter compiles the file once.
func programSource(st syntax.Setup, body string, imports []gosetup.Import, stores []syntax.DataStore, shapes []syntax.DataShape, inlines []*syntax.FuncLit, ids []string, storePkg string) (string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "_.go", "package setup\n"+body, parser.ParseComments)
	if err != nil {
		return "", err
	}
	var consts, types, varDecls []programDecl
	var typeNames []string
	var funcs, methods []*ast.FuncDecl
	hooks := map[string]*ast.FuncDecl{}
	var varNodes []*ast.GenDecl
	var values []string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil {
				methods = append(methods, d)
				continue
			}
			if gosetup.IsLifecycle(d.Name.Name) {
				if (d.Type.Params != nil && len(d.Type.Params.List) > 0) ||
					(d.Type.Results != nil && len(d.Type.Results.List) > 0) {
					return "", fmt.Errorf("setup %s must take no parameters and return nothing", d.Name.Name)
				}
				hooks[d.Name.Name] = d
				continue
			}
			if err := checkResults(d); err != nil {
				return "", err
			}
			funcs = append(funcs, d)
		case *ast.GenDecl:
			text, err := nodeText(fset, d)
			if err != nil {
				return "", err
			}
			block := programDecl{text: text, line: fset.Position(d.Pos()).Line}
			switch d.Tok {
			case token.CONST:
				consts = append(consts, block)
				for _, spec := range d.Specs {
					for _, name := range spec.(*ast.ValueSpec).Names {
						values = append(values, name.Name)
					}
				}
			case token.TYPE:
				types = append(types, block)
				for _, spec := range d.Specs {
					name := spec.(*ast.TypeSpec).Name.Name
					typeNames = append(typeNames, name)
				}
			case token.VAR:
				varNodes = append(varNodes, d)
				for _, rawSpec := range d.Specs {
					spec := rawSpec.(*ast.ValueSpec)
					text, err := nodeText(fset, spec)
					if err != nil {
						return "", err
					}
					var names []string
					for _, n := range spec.Names {
						names = append(names, n.Name)
						values = append(values, n.Name)
					}
					varDecls = append(varDecls, programDecl{
						text: "var " + text, line: fset.Position(spec.Pos()).Line,
						names: names, node: spec,
					})
				}
			}
		}
	}

	isFunc := map[string]bool{}
	taken := append([]string{}, values...)
	taken = append(taken, typeNames...)
	for _, fn := range funcs {
		taken = append(taken, fn.Name.Name)
		isFunc[fn.Name.Name] = true
	}
	funcVars := functionVarTypes(varNodes, funcs)
	for _, m := range methods {
		taken = append(taken, m.Name.Name)
	}
	for name := range hooks {
		taken = append(taken, name)
	}
	// A method lives at package level, where the factory's variables and
	// functions are not visible. A method that reads setup state routes
	// through a per-instance closure registered in the factory's method map.
	varNames := map[string]bool{}
	for _, d := range varNodes {
		for _, spec := range d.Specs {
			for _, name := range spec.(*ast.ValueSpec).Names {
				varNames[name.Name] = true
			}
		}
	}
	for _, fn := range funcs {
		varNames[fn.Name.Name] = true
	}
	for _, fv := range funcVars {
		varNames[fv.name] = true
	}
	methodKeys := map[*ast.FuncDecl]string{}
	for _, m := range methods {
		if methodReadsSetup(m, varNames) {
			methodKeys[m] = fmt.Sprintf("%d", len(methodKeys))
		}
	}
	takenSet := make(map[string]bool, len(taken))
	for _, name := range taken {
		takenSet[name] = true
	}
	for _, name := range taken {
		// The factory below uses these names for its own locals.
		switch name {
		case "goiSetup", "goiNewSetup", "goiBridge", "GoiNewSetup", "value", "call", "goiName", "goiArgs", "goiRest", "goiArg",
			"goiBeforeMount", "goiMount", "goiUnmount", "goiFlush", "goiSetProps", "goiSyncStore",
			"goiCurrentProps", "goiCurrentStore", "goiCurrentMethods", "goiMethods":
			return "", fmt.Errorf("setup name %s collides with the generated program", name)
		}
	}

	// A method that reads props or store needs the current instance. Those
	// names are factory locals, so rewrite the method body to ask the running
	// instance instead of relying on a package global.
	stateProps, stateStore := false, false
	for _, m := range methods {
		up, us := methodUsesState(m)
		if up {
			stateProps = true
		}
		if us {
			stateStore = true
		}
		if up || us {
			rewriteStateRefs(m.Body, up, us, methodLocals(m))
		}
	}
	var methodClosures []methodClosure
	for _, m := range methods {
		key, ok := methodKeys[m]
		if !ok {
			continue
		}
		text, err := wrapSetupMethod(fset, m, key)
		if err != nil {
			return "", err
		}
		methodClosures = append(methodClosures, methodClosure{key: key, text: text})
	}

	// The generated effect helper calls the bridge, so every setup package
	// imports it.
	needsGoisetup := true
	for _, fn := range funcs {
		if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
			needsGoisetup = true
		}
	}

	vis := storesVisible(stores, st.Src)
	parts := gosetup.ProgramParts(vis, shapes, st.Props, storePkg)
	var captureTypes []syntax.Type
	for _, lit := range inlines {
		for _, c := range lit.Captures {
			captureTypes = append(captureTypes, c.Type)
		}
	}
	knownTypes := make(map[string]bool, len(typeNames))
	for _, name := range typeNames {
		knownTypes[name] = true
	}
	convDecl, convExprs := gosetup.ConvAllKnown(shapes, captureTypes, knownTypes, storePkg)
	var b strings.Builder
	b.WriteString(gosetup.ImportBlock(imports))
	if parts.Pre != "" {
		b.WriteString(parts.Pre)
	}
	if needsGoisetup && !strings.Contains(parts.Pre, "`"+storePkg+"`") && !strings.Contains(parts.Pre, "\""+storePkg+"\"") {
		b.WriteString("import " + storePkg + " \"" + storePkg + "\"\n\n")
	}
	for _, decl := range consts {
		writeLine(&b, st, decl.line)
		b.WriteString(decl.text)
		b.WriteString("\n")
	}
	for _, decl := range types {
		writeLine(&b, st, decl.line)
		b.WriteString(decl.text)
		b.WriteString("\n")
	}
	for _, m := range methods {
		writeLine(&b, st, fset.Position(m.Pos()).Line)
		text, err := nodeText(fset, m)
		if err != nil {
			return "", err
		}
		b.WriteString(text)
		b.WriteString("\n")
	}
	b.WriteString(parts.Decl)
	b.WriteString("\n// effect watches the values setup code passed with & and runs fn when one of\n" +
		"// them changes. It belongs in onMount, where the instance it registers on\n" +
		"// exists.\n" +
		"func effect(fn func(), deps ...any) { " + storePkg + ".Effect(fn, deps...) }\n")
	b.WriteString(convDecl)
	b.WriteString("\n")
	if stateProps {
		fmt.Fprintf(&b, "func goiCurrentProps() *goiProps {\nv, ok := %s.Props().(*goiProps)\nif !ok { panic(\"goi: props is not available outside an instance\") }\nreturn v\n}\n\n", storePkg)
	}
	if stateStore {
		fmt.Fprintf(&b, "func goiCurrentStore() *goiStore {\nv, ok := %s.Store().(*goiStore)\nif !ok { panic(\"goi: store is not available outside an instance\") }\nreturn v\n}\n\n", storePkg)
	}
	if len(methodClosures) > 0 {
		fmt.Fprintf(&b, "func goiCurrentMethods() map[string]any {\nm, ok := %s.State().(map[string]any)\nif !ok { panic(\"goi: setup state is not available outside an instance\") }\nreturn m\n}\n\n", storePkg)
	}
	writeNodeProxies(&b, storePkg)
	b.WriteString("type goiSetup struct {\nValue func(string) any\nCall func(string, []any) (any, error)\n")
	if len(inlines) > 0 {
		b.WriteString("Inline func(int, []any, map[string]any) (any, error)\n")
	}
	b.WriteString("BeforeMount func()\nMount func()\nUnmount func()\nSyncProps func()\nSyncStore func()\nProps func() any\nStore func() any\nState func() any\n}\n\n")
	b.WriteString("func goiNewSetup(goiGet func() map[string]any) *goiSetup {\n")
	writeProxyVars(&b, takenSet, "\t")
	if len(st.Props) > 0 {
		b.WriteString("props := goiProps{}\n")
		b.WriteString("setProps := func(m map[string]any) {\n")
		b.WriteString(parts.PropSet)
		b.WriteString("}\n")
	}
	b.WriteString("syncProps := func() {}\n")
	if len(st.Props) > 0 {
		b.WriteString("syncProps = func() { setProps(goiGet()) }\n")
	}
	if len(vis) > 0 {
		b.WriteString("store := goiStore{}\n")
		b.WriteString("flush := func() map[string]any {\n")
		b.WriteString(parts.Flush)
		b.WriteString("}\n")
		b.WriteString("var synced uint64 = ^uint64(0)\n")
		b.WriteString("syncStore := func() {\n")
		b.WriteString("v := " + storePkg + ".Version()\n")
		b.WriteString("if v != synced { synced = v; (&store).goiSync() }\n")
		b.WriteString("}\n")
		b.WriteString("flushLocal := func() {\n")
		b.WriteString("m := flush()\n")
		b.WriteString("for k, v := range m { " + storePkg + ".Set(k, v) }\n")
		b.WriteString("}\n")
		b.WriteString("call := func(name string, args []any) (any, error) {\n")
		b.WriteString("flushLocal()\n")
		b.WriteString("v, err := " + storePkg + ".Call(name, args...)\n")
		b.WriteString("syncStore()\n")
		b.WriteString("return v, err\n")
		b.WriteString("}\n")
		b.WriteString(parts.Callbacks)
	} else {
		b.WriteString("syncStore := func() {}\n")
		b.WriteString("flush := func() map[string]any { return nil }\n")
	}
	if stateProps || stateStore {
		var args []string
		if stateProps {
			args = append(args, "&props")
		} else {
			args = append(args, "nil")
		}
		if stateStore {
			args = append(args, "&store")
		} else {
			args = append(args, "nil")
		}
		fmt.Fprintf(&b, "%s.Enter(%s)\n", storePkg, strings.Join(args, ", "))
	}
	b.WriteString("syncProps()\n")
	b.WriteString("syncStore()\n")
	if len(inlines) > 0 {
		for _, id := range ids {
			if !takenSet[id] && !generatedLocal(id) && isGoName(id) {
				fmt.Fprintf(&b, "%s := goiNode(%q)\n", id, id)
			}
		}
	}
	// Function variables are declared first, then var initializers and
	// function assignments run in dependency order. Package-level Go hoists
	// function declarations; local declarations need this explicit order.
	for _, fn := range funcs {
		sig, err := nodeText(fset, fn.Type)
		if err != nil {
			return "", err
		}
		writeLine(&b, st, fset.Position(fn.Pos()).Line)
		fmt.Fprintf(&b, "var %s %s\n", fn.Name.Name, sig)
	}
	decls := append([]programDecl(nil), varDecls...)
	for _, fn := range funcs {
		lit := &ast.FuncLit{Type: fn.Type, Body: fn.Body}
		text, err := nodeText(fset, lit)
		if err != nil {
			return "", err
		}
		decls = append(decls, programDecl{
			text:  fmt.Sprintf("%s = %s", fn.Name.Name, text),
			line:  fset.Position(fn.Pos()).Line,
			names: []string{fn.Name.Name},
			node:  lit,
		})
	}
	for _, decl := range sortVarDecls(decls) {
		writeLine(&b, st, decl.line)
		b.WriteString(decl.text)
		b.WriteString("\n")
	}
	if len(methodClosures) > 0 {
		b.WriteString("goiMethods := map[string]any{\n")
		for _, mc := range methodClosures {
			fmt.Fprintf(&b, "%q: %s,\n", mc.key, mc.text)
		}
		b.WriteString("}\n")
		fmt.Fprintf(&b, "%s.EnterState(goiMethods)\n", storePkg)
	}
	b.WriteString("var goiBeforeMount func()\nvar goiMount func()\nvar goiUnmount func()\n")
	for _, name := range []string{"onBeforeMount", "onMount", "onUnmount"} {
		fn := hooks[name]
		if fn == nil {
			continue
		}
		lit := &ast.FuncLit{Type: fn.Type, Body: fn.Body}
		text, err := nodeText(fset, lit)
		if err != nil {
			return "", err
		}
		writeLine(&b, st, fset.Position(fn.Pos()).Line)
		local := "goiMount"
		switch name {
		case "onBeforeMount":
			local = "goiBeforeMount"
		case "onUnmount":
			local = "goiUnmount"
		}
		fmt.Fprintf(&b, "%s = %s\n", local, text)
	}

	b.WriteString("value := func(goiName string) any {\nswitch goiName {\n")
	for _, name := range values {
		fmt.Fprintf(&b, "case %q:\nreturn %s\n", name, name)
	}
	b.WriteString("}\nreturn nil\n}\n")

	// A setup function call runs with the instance's store, so a handler it
	// calls sees the local store callbacks. `call` is the store handler
	// closure when the file has stores; reuse a distinct name for the setup
	// dispatch.
	b.WriteString("rawCall := func(goiName string, goiArgs []any) (any, error) {\nswitch goiName {\n")
	for _, fn := range funcs {
		call, err := callCase(fn, storePkg)
		if err != nil {
			return "", err
		}
		b.WriteString(call)
	}
	for _, fv := range funcVars {
		call, err := callCaseType(fv.name, fv.ft, storePkg)
		if err != nil {
			return "", err
		}
		b.WriteString(call)
	}
	b.WriteString("}\nreturn nil, nil\n}\n")
	b.WriteString("setupCall := rawCall\n")
	if len(vis) > 0 {
		b.WriteString("setupCall = func(goiName string, goiArgs []any) (any, error) {\n")
		b.WriteString("v, err := rawCall(goiName, goiArgs)\nflushLocal()\nreturn v, err\n}\n")
	}
	fields := "Value: value, Call: setupCall, "
	if len(st.Props) > 0 {
		fields += "Props: func() any { return &props }, "
	} else {
		fields += "Props: func() any { return nil }, "
	}
	if len(vis) > 0 {
		fields += "Store: func() any { return &store }, "
	} else {
		fields += "Store: func() any { return nil }, "
	}
	if len(methodClosures) > 0 {
		fields += "State: func() any { return goiMethods }, "
	} else {
		fields += "State: func() any { return nil }, "
	}
	if len(inlines) > 0 {
		b.WriteString("inline := func(goiIndex int, goiCap []any, goiPropsArg map[string]any) (any, error) {\n_ = goiCap\n_ = goiPropsArg\nswitch goiIndex {\n")
		// Each call passes only the captures of its own literal, so the index
		// into goiCap starts at zero per case. convExprs is one flat list
		// across the file, so it keeps its own counter.
		convIndex := 0
		for i, lit := range inlines {
			fmt.Fprintf(&b, "case %d:\n", i)
			for j, c := range lit.Captures {
				fmt.Fprintf(&b, "goiV := goiCap[%d]\n%s := %s\n_ = %s\n", j, c.Name, convExprs[convIndex], c.Name)
				convIndex++
			}
			sig := gosetup.FuncSignature(lit.Params, lit.Result, shapes)
			body := lit.Body
			if len(st.Props) > 0 {
				// A fragment's inline handler reads the props of its own row: the
				// factory's are shared, so the call updates them first.
				body = "if goiPropsArg != nil { setProps(goiPropsArg) }\n" + body
			}
			if len(vis) > 0 {
				body = "defer flushLocal()\n" + body
			}
			fmt.Fprintf(&b, "return %s {\n%s\n}, nil\n", sig, body)
		}
		b.WriteString("}\nreturn nil, nil\n}\n")
		fields += "Inline: inline, "
	}
	if len(vis) > 0 {
		b.WriteString("if goiBeforeMount != nil { raw := goiBeforeMount; goiBeforeMount = func() { raw(); flushLocal() } }\n")
		b.WriteString("if goiMount != nil { raw := goiMount; goiMount = func() { raw(); flushLocal() } }\n")
		b.WriteString("if goiUnmount != nil { raw := goiUnmount; goiUnmount = func() { raw(); flushLocal() } }\n")
	}
	b.WriteString("return &goiSetup{" + fields + "BeforeMount: goiBeforeMount, Mount: goiMount, Unmount: goiUnmount, SyncProps: syncProps, SyncStore: syncStore}\n}\n")

	out, err := format.Source([]byte(b.String()))
	if err != nil {
		return "", fmt.Errorf("generated setup program: %w", err)
	}
	return string(out), nil
}

// methodUsesState reports whether a setup method reads props or store. A local
// variable with one of those names shadows the generated state, so it is not a
// read of the instance.
func methodUsesState(m *ast.FuncDecl) (props, store bool) {
	if m == nil || m.Body == nil {
		return false, false
	}
	locals := methodLocals(m)
	sels := map[*ast.Ident]bool{}
	ast.Inspect(m.Body, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			sels[s.Sel] = true
		}
		return true
	})
	ast.Inspect(m.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || sels[id] || locals[id.Name] {
			return true
		}
		switch id.Name {
		case "props":
			props = true
		case "store":
			store = true
		}
		return true
	})
	return props, store
}

// methodLocals lists the names a method body declares, including parameters,
// results, receiver, short declarations and range variables. A name in this set
// shadows the package-level props or store inside the method.
func methodLocals(m *ast.FuncDecl) map[string]bool {
	out := map[string]bool{}
	addField := func(f *ast.FieldList) {
		if f == nil {
			return
		}
		for _, field := range f.List {
			for _, n := range field.Names {
				out[n.Name] = true
			}
		}
	}
	addField(m.Recv)
	addField(m.Type.Params)
	addField(m.Type.Results)
	ast.Inspect(m.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			addField(x.Type.Params)
			addField(x.Type.Results)
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				for _, lhs := range x.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						out[id.Name] = true
					}
				}
			}
		case *ast.ValueSpec:
			for _, name := range x.Names {
				out[name.Name] = true
			}
		case *ast.RangeStmt:
			if id, ok := x.Key.(*ast.Ident); ok {
				out[id.Name] = true
			}
			if id, ok := x.Value.(*ast.Ident); ok {
				out[id.Name] = true
			}
		case *ast.TypeSwitchStmt:
			if as, ok := x.Assign.(*ast.AssignStmt); ok {
				for _, lhs := range as.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						out[id.Name] = true
					}
				}
			}
		}
		return true
	})
	return out
}

// rewriteStateRefs turns `props.x` and `store.Auth.x` in a method body into the
// running instance's value. Setup methods live at package level, where the
// factory's locals are not visible.
func rewriteStateRefs(n ast.Node, props, store bool, locals map[string]bool) {
	ast.Inspect(n, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || locals[id.Name] {
			return true
		}
		var fn string
		switch {
		case id.Name == "props" && props:
			fn = "goiCurrentProps"
		case id.Name == "store" && store:
			fn = "goiCurrentStore"
		default:
			return true
		}
		sel.X = &ast.StarExpr{X: &ast.CallExpr{Fun: ast.NewIdent(fn)}}
		return true
	})
}

type methodClosure struct {
	key  string
	text string
}

// methodReadsSetup reports whether a method body names a setup variable or
// function, ignoring selector field names such as x.count.
func methodReadsSetup(m *ast.FuncDecl, names map[string]bool) bool {
	if m == nil || m.Body == nil {
		return false
	}
	sels := map[*ast.Ident]bool{}
	ast.Inspect(m.Body, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			sels[sel.Sel] = true
		}
		return true
	})
	found := false
	ast.Inspect(m.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if ok && !sels[id] && names[id.Name] {
			found = true
		}
		return !found
	})
	return found
}

// wrapSetupMethod turns a package-level setup method into a thin dispatcher
// and returns the closure body that captures the current instance's locals.
func wrapSetupMethod(fset *token.FileSet, m *ast.FuncDecl, key string) (string, error) {
	if m.Recv == nil || len(m.Recv.List) == 0 || m.Type == nil || m.Body == nil {
		return "", fmt.Errorf("setup method %s has no receiver", m.Name.Name)
	}
	// The wrapper and its closure need names to pass receiver and params even
	// when the source omitted them or used _.
	used := map[string]bool{}
	collectMethodNames(m, used)
	nextName := func(prefix string, index *int) *ast.Ident {
		for {
			name := fmt.Sprintf("%s%d", prefix, *index)
			*index++
			if !used[name] {
				used[name] = true
				return ast.NewIdent(name)
			}
		}
	}
	nameIndex := 0
	fill := func(field *ast.Field) {
		if len(field.Names) == 0 {
			field.Names = []*ast.Ident{nextName("goiParam", &nameIndex)}
			return
		}
		for i, id := range field.Names {
			if id.Name == "_" {
				field.Names[i] = nextName("goiParam", &nameIndex)
			}
		}
	}
	recvField := m.Recv.List[0]
	fill(recvField)
	if m.Type.Params != nil {
		for _, field := range m.Type.Params.List {
			fill(field)
		}
	}
	params := append([]*ast.Field{recvField}, m.Type.Params.List...)
	if m.Type.Params == nil {
		params = []*ast.Field{recvField}
	}
	assertType := &ast.FuncType{Params: &ast.FieldList{List: params}, Results: m.Type.Results}
	typeText, err := nodeText(fset, assertType)
	if err != nil {
		return "", err
	}
	lit := &ast.FuncLit{Type: &ast.FuncType{Params: &ast.FieldList{List: params}, Results: m.Type.Results}, Body: m.Body}
	closureText, err := nodeText(fset, lit)
	if err != nil {
		return "", err
	}
	_ = typeText
	// Rebuild the type expression from its printed source so printing the
	// wrapper does not share AST positions with the closure text.
	expr, err := parser.ParseExpr(typeText)
	if err != nil {
		return "", err
	}
	callMethods := &ast.CallExpr{Fun: ast.NewIdent("goiCurrentMethods")}
	indexed := &ast.IndexExpr{X: callMethods, Index: &ast.BasicLit{Kind: token.STRING, Value: fmt.Sprintf("%q", key)}}
	assertion := &ast.TypeAssertExpr{X: indexed, Type: expr}
	var args []ast.Expr
	args = append(args, ast.NewIdent(recvField.Names[0].Name))
	if m.Type.Params != nil {
		for _, field := range m.Type.Params.List {
			for _, name := range field.Names {
				args = append(args, ast.NewIdent(name.Name))
			}
		}
	}
	call := &ast.CallExpr{Fun: &ast.ParenExpr{X: assertion}, Args: args}
	if m.Type.Params != nil && len(m.Type.Params.List) > 0 {
		last := m.Type.Params.List[len(m.Type.Params.List)-1]
		if _, ok := last.Type.(*ast.Ellipsis); ok {
			call.Ellipsis = token.Pos(1)
		}
	}
	var stmt ast.Stmt
	if m.Type.Results != nil && len(m.Type.Results.List) > 0 {
		stmt = &ast.ReturnStmt{Results: []ast.Expr{call}}
	} else {
		stmt = &ast.ExprStmt{X: call}
	}
	m.Body = &ast.BlockStmt{List: []ast.Stmt{stmt}}
	return closureText, nil
}

func collectMethodNames(m *ast.FuncDecl, used map[string]bool) {
	add := func(f *ast.FieldList) {
		if f == nil {
			return
		}
		for _, field := range f.List {
			for _, id := range field.Names {
				if id.Name != "_" {
					used[id.Name] = true
				}
			}
		}
	}
	add(m.Recv)
	add(m.Type.Params)
	add(m.Type.Results)
}

type programDecl struct {
	text  string
	line  int
	names []string
	node  ast.Node
}

// sortVarDecls orders setup variable specs so closures see variables they
// reference declared earlier in the generated factory. Package-level Go does
// this automatically; local declarations follow source order instead.
func sortVarDecls(decls []programDecl) []programDecl {
	if len(decls) < 2 {
		return decls
	}
	byName := map[string]int{}
	for i, d := range decls {
		for _, n := range d.names {
			byName[n] = i
		}
	}
	state := make([]int, len(decls))
	out := make([]programDecl, 0, len(decls))
	var visit func(int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		d := decls[i]
		if d.node != nil {
			own := map[string]bool{}
			for _, n := range d.names {
				own[n] = true
			}
			ast.Inspect(d.node, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok || own[id.Name] {
					return true
				}
				if j, ok := byName[id.Name]; ok && j != i && state[j] == 0 {
					visit(j)
				}
				return true
			})
		}
		state[i] = 2
		out = append(out, d)
	}
	for i := range decls {
		if state[i] == 0 {
			visit(i)
		}
	}
	return out
}

// writeLine pins the next generated line to its line in the design file, so a
// Yaegi error names the setup block instead of the generated source.
func writeLine(b *strings.Builder, st syntax.Setup, parseLine int) {
	line := st.Line + parseLine - 2
	if line < 1 {
		line = 1
	}
	fmt.Fprintf(b, "//line %s:%d\n", st.Src, line)
}

type funcVarType struct {
	name string
	ft   *ast.FuncType
}

// functionVarTypes resolves setup variables that hold functions, including
// explicit func types, func literals and aliases of earlier functions. They
// receive generated call cases like declared setup functions.
func functionVarTypes(decls []*ast.GenDecl, funcs []*ast.FuncDecl) []funcVarType {
	known := map[string]*ast.FuncType{}
	for _, fn := range funcs {
		known[fn.Name.Name] = fn.Type
	}
	var out []funcVarType
	seen := map[string]bool{}
	for pass := 0; pass < 2; pass++ {
		for _, d := range decls {
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, n := range vs.Names {
					var ft *ast.FuncType
					if t, ok := vs.Type.(*ast.FuncType); ok {
						ft = t
					} else if len(vs.Values) == len(vs.Names) {
						switch x := vs.Values[i].(type) {
						case *ast.FuncLit:
							ft = x.Type
						case *ast.Ident:
							ft = known[x.Name]
						}
					}
					if ft == nil {
						continue
					}
					if !seen[n.Name] {
						seen[n.Name] = true
						out = append(out, funcVarType{name: n.Name, ft: ft})
					}
					known[n.Name] = ft
				}
			}
		}
	}
	return out
}

// functionValues lists setup variables that hold a function, so the
// interpreter path reports a call to one as a function call.
func functionValues(code string) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, 0)
	if err != nil {
		return nil, err
	}
	var decls []*ast.GenDecl
	var funcs []*ast.FuncDecl
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && !gosetup.IsLifecycle(d.Name.Name) {
				funcs = append(funcs, d)
			}
		case *ast.GenDecl:
			if d.Tok == token.VAR {
				decls = append(decls, d)
			}
		}
	}
	out := map[string]bool{}
	known := map[string]bool{}
	for _, fn := range funcs {
		known[fn.Name.Name] = true
	}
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
					switch x := v.(type) {
					case *ast.FuncLit:
						funcValue = true
					case *ast.Ident:
						if known[x.Name] {
							funcValue = true
						}
					}
				}
				if funcValue {
					for _, n := range vs.Names {
						out[n.Name] = true
						known[n.Name] = true
					}
				}
			}
		}
	}
	return out, nil
}

// storeWrites reports whether the body assigns a store field, directly or
// through ++ and +=. A file that only reads the store skips the flush work.
func storeWrites(code string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, 0)
	if err != nil {
		return false
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				if isStoreTarget(lhs) {
					found = true
				}
			}
		case *ast.IncDecStmt:
			if isStoreTarget(x.X) {
				found = true
			}
		case *ast.CallExpr:
			// A method on a store value, or a builtin such as delete, clear,
			// copy or sort.Slice, can mutate it without an assignment. A
			// read-only call only makes the flush compare unchanged values, so
			// it costs a little rather than losing the write.
			if isStoreTarget(x.Fun) {
				found = true
			}
			for _, a := range x.Args {
				if isStoreTarget(a) {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// isStoreTarget reports whether an assignment target starts at store, so a
// nested field or one row of a list counts too.
func isStoreTarget(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "store"
	case *ast.SelectorExpr:
		return isStoreTarget(x.X)
	case *ast.IndexExpr:
		return isStoreTarget(x.X)
	case *ast.StarExpr:
		return isStoreTarget(x.X)
	}
	return false
}

// valueNames lists the variables and constants a setup body declares. A bare
// word elsewhere in the design that is not one of them is a literal, not a
// setup expression.
func valueNames(code string) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, d := range f.Decls {
		gen, ok := d.(*ast.GenDecl)
		if !ok || (gen.Tok != token.VAR && gen.Tok != token.CONST) {
			continue
		}
		for _, spec := range gen.Specs {
			if vs, ok := spec.(*ast.ValueSpec); ok {
				for _, name := range vs.Names {
					out[name.Name] = true
				}
			}
		}
	}
	return out, nil
}

func functionNames(code string) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && !gosetup.IsLifecycle(fn.Name.Name) {
			out[fn.Name.Name] = true
		}
	}
	return out, nil
}

func nodeText(fset *token.FileSet, n ast.Node) (string, error) {
	var b bytes.Buffer
	if err := printer.Fprint(&b, fset, n); err != nil {
		return "", err
	}
	return b.String(), nil
}

func checkResults(fn *ast.FuncDecl) error {
	n, secondError := resultShapeType(fn.Type)
	switch {
	case n > 2:
		return fmt.Errorf("setup function %s returns more than one value and an optional error", fn.Name.Name)
	case n == 2 && !secondError:
		return fmt.Errorf("setup function %s returns two values; the second must be error", fn.Name.Name)
	}
	return nil
}

// resultShape counts a function's results and reports whether the second one
// is the error interface. A grouped declaration such as (a, b int) names two
// results even though the AST has one field.
func resultShapeType(typ *ast.FuncType) (n int, secondError bool) {
	if typ == nil || typ.Results == nil {
		return 0, false
	}
	var types []ast.Expr
	for _, field := range typ.Results.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		for i := 0; i < count; i++ {
			types = append(types, field.Type)
		}
	}
	n = len(types)
	if n == 2 {
		id, ok := types[1].(*ast.Ident)
		secondError = ok && id.Name == "error"
	}
	return n, secondError
}

func callCase(fn *ast.FuncDecl, storePkg string) (string, error) {
	return callCaseType(fn.Name.Name, fn.Type, storePkg)
}

func callCaseType(name string, typ *ast.FuncType, storePkg string) (string, error) {
	var params []*ast.Field
	if typ.Params != nil {
		params = typ.Params.List
	}
	var setup strings.Builder
	var args []string
	index := 0
	for i, field := range params {
		if ell, ok := field.Type.(*ast.Ellipsis); ok {
			if i != len(params)-1 {
				return "", fmt.Errorf("setup function %s has a variadic parameter before the end", name)
			}
			typ, ok := ell.Elt.(*ast.Ident)
			if !ok {
				return "", fmt.Errorf("setup function %s has a non-primitive variadic parameter", name)
			}
			conv, ok := argConversion(typ.Name, "goiArg", storePkg)
			if !ok {
				return "", fmt.Errorf("setup function %s has an unsupported variadic parameter %s", name, typ.Name)
			}
			fmt.Fprintf(&setup, "var goiRest []%s\nfor _, goiArg := range goiArgs[%d:] {\ngoiRest = append(goiRest, %s)\n}\n", typ.Name, index, conv)
			args = append(args, "goiRest...")
			continue
		}
		typ, ok := field.Type.(*ast.Ident)
		if !ok {
			return "", fmt.Errorf("setup function %s has a non-primitive parameter", name)
		}
		n := len(field.Names)
		if n == 0 {
			n = 1
		}
		// One declaration may name several parameters (`usage, capacity uint`),
		// and each takes the argument at its own position.
		for j := 0; j < n; j++ {
			conv, ok := argConversion(typ.Name, fmt.Sprintf("goiArgs[%d]", index), storePkg)
			if !ok {
				return "", fmt.Errorf("setup function %s has an unsupported parameter %s", name, typ.Name)
			}
			args = append(args, conv)
			index++
		}
	}
	call := name + "(" + strings.Join(args, ", ") + ")"
	var b strings.Builder
	fmt.Fprintf(&b, "case %q:\n", name)
	b.WriteString(setup.String())
	n, secondError := resultShapeType(typ)
	switch {
	case n == 0:
		fmt.Fprintf(&b, "%s\nreturn nil, nil\n", call)
	case n == 1 && isErrorType(typ.Results.List[0].Type):
		fmt.Fprintf(&b, "if goiErr := %s; goiErr != nil { return nil, goiErr }\nreturn nil, nil\n", call)
	case n == 1:
		fmt.Fprintf(&b, "return %s, nil\n", call)
	case n == 2 && secondError:
		fmt.Fprintf(&b, "goiV, goiErr := %s\nif goiErr != nil { return nil, goiErr }\nreturn goiV, nil\n", call)
	default:
		return "", fmt.Errorf("setup function %s returns an unsupported result list", name)
	}
	return b.String(), nil
}

func isErrorType(t ast.Expr) bool {
	id, ok := t.(*ast.Ident)
	return ok && id.Name == "error"
}

func argConversion(name, expr, storePkg string) (string, bool) {
	switch name {
	case "string":
		return storePkg + ".AsString(" + expr + ")", true
	case "bool":
		return storePkg + ".AsBool(" + expr + ")", true
	case "int":
		return storePkg + ".AsInt(" + expr + ")", true
	case "int8":
		return "int8(" + storePkg + ".AsInt(" + expr + "))", true
	case "int16":
		return "int16(" + storePkg + ".AsInt(" + expr + "))", true
	case "int32":
		return "int32(" + storePkg + ".AsInt(" + expr + "))", true
	case "int64":
		return "int64(" + storePkg + ".AsInt(" + expr + "))", true
	case "uint":
		return "uint(" + storePkg + ".AsInt(" + expr + "))", true
	case "uint8", "byte":
		return "byte(" + storePkg + ".AsInt(" + expr + "))", true
	case "uint16":
		return "uint16(" + storePkg + ".AsInt(" + expr + "))", true
	case "uint64":
		return "uint64(" + storePkg + ".AsInt(" + expr + "))", true
	case "uintptr":
		return "uintptr(" + storePkg + ".AsInt(" + expr + "))", true
	case "rune":
		return "rune(" + storePkg + ".AsInt(" + expr + "))", true
	case "float32":
		return "float32(" + storePkg + ".AsFloat(" + expr + "))", true
	case "float64":
		return storePkg + ".AsFloat(" + expr + ")", true
	case "any":
		return expr, true
	}
	return "", false
}

// writeNodeProxies generates the element and window handles an inline body can
// call: `spin.pause()` and `window.close()`. A method takes any arguments, so
// the runtime keeps the arity check in one place.
func writeNodeProxies(b *strings.Builder, pkg string) {
	b.WriteString("type goiNode string\n\n")
	for _, m := range schema.NodeMethods {
		fmt.Fprintf(b, "func (n goiNode) %s(goiArgs ...any) { %s.NodeCall(string(n), %q, goiArgs) }\n", m, pkg, m)
	}
	b.WriteString("\ntype goiWindow struct{}\n\n")
	for _, m := range schema.WindowMethods {
		fmt.Fprintf(b, "func (goiWindow) %s(goiArgs ...any) { %s.WindowCall(%q, goiArgs) }\n", m, pkg, m)
	}
	b.WriteString("\ntype goiRouter struct{}\n\n")
	for _, m := range schema.RouterMethods {
		fmt.Fprintf(b, "func (goiRouter) %s(goiArgs ...any) { %s.RouterCall(%q, goiArgs) }\n", m, pkg, m)
	}
	b.WriteString("\n")
}

// writeProxyVars declares the window and router handles. The generated factory
// keeps them as locals; the fallback source writes them beside goiInline.
func writeProxyVars(b *strings.Builder, taken map[string]bool, indent string) {
	if !taken["window"] {
		fmt.Fprintf(b, "%svar window = goiWindow{}\n", indent)
	}
	if !taken["router"] {
		fmt.Fprintf(b, "%svar router = goiRouter{}\n", indent)
	}
}

// generatedLocal reports a name the factory already uses, so an element id
// cannot shadow it.
func generatedLocal(name string) bool {
	switch name {
	case "props", "store", "value", "call", "setupCall", "rawCall", "inline",
		"goiCurrentProps", "goiCurrentStore", "goiCurrentMethods", "goiMethods",
		"syncProps", "syncStore", "flush", "flushLocal", "goiBeforeMount", "goiMount", "goiUnmount",
		"goiGet", "goiArgs", "goiVarargs", "goiV", "goiH", "goiResult",
		"goiName", "goiIndex", "goiCap", "goiPropsArg", "raw", "v", "err", "m", "k":
		return true
	}
	return false
}

// isGoName reports whether an id can name a Go variable.
func isGoName(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			continue
		}
		if i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	switch s {
	case "break", "case", "chan", "const", "continue", "default", "defer", "else",
		"fallthrough", "for", "func", "go", "goto", "if", "import", "interface",
		"map", "package", "range", "return", "select", "struct", "switch", "type", "var":
		return false
	}
	return true
}
