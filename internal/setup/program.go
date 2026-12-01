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
	"github.com/traefik/yaegi/interp"
)

// program is one setup file compiled once into its own interpreter. Every
// fragment instance is a pair of closures over local variables, not another
// interpreter.
type program struct {
	m          *machine
	i          *interp.Interpreter
	registered map[string]bool
	st         syntax.Setup
	code       string
	src        string
	pkg        string
	storePkg   string
	imports    []gosetup.Import
	funcs      map[string]bool
	values     map[string]bool
	hasStore   bool
	// writesStore is set when the body assigns a bridge field, so only those
	// files pay to compare and publish the values after a call.
	writesStore bool

	newFn      reflect.Value
	compiled   bool
	compileErr error
	synced     uint64
	flush      reflect.Value
	last       map[string]any
	// inline maps a source position to the factory index inside the generated
	// setup program.
	inline map[string]int
}

type programInstance struct {
	p         *program
	value     reflect.Value
	call      reflect.Value
	mount     reflect.Value
	unmount   reflect.Value
	syncProps reflect.Value
	inline    reflect.Value
}

func newProgram(st syntax.Setup, stores []syntax.DataStore, shapes []syntax.DataShape, inlines []*syntax.FuncLit, ids []string, index int, m *machine) (*program, error) {
	storePkg := fmt.Sprintf("goisetup%d", index)
	body, imports := gosetup.PrepareImports(st.Code)
	src, err := programSource(st, body, imports, stores, shapes, inlines, ids, storePkg)
	if err != nil {
		return nil, err
	}
	p := &program{
		m:          m,
		i:          interp.New(interp.Options{}),
		registered: map[string]bool{},
		st:         st,
		code:       body,
		src:        src,
		imports:    imports,
		pkg:        fmt.Sprintf("goi%d", index),
		storePkg:   storePkg,
		hasStore:   len(storesVisible(stores, st.Src)) > 0,
		synced:     ^uint64(0),
	}
	p.funcs, _ = functionNames(st.Code)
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

// compile evaluates this file on first use. A design with a hundred fragments
// only pays for the ones the page actually shows.
func (p *program) compile() error {
	if p == nil {
		return nil
	}
	if p.compiled {
		return p.compileErr
	}
	p.compiled = true
	if err := useImports(p.i, p.imports, p.registered); err != nil {
		p.compileErr = evalError(p.st, err)
		return p.compileErr
	}
	if err := p.i.Use(interp.Exports{
		p.storePkg + "/" + p.storePkg: {
			"Data":        reflect.ValueOf(p.storeData),
			"Call":        reflect.ValueOf(p.storeCall),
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
		},
	}); err != nil {
		p.compileErr = err
		return err
	}
	if _, err := p.i.Eval("package " + p.pkg + "\n" + p.src); err != nil {
		p.compileErr = evalError(p.st, err)
		return p.compileErr
	}
	v, err := p.i.Eval(p.pkg + ".goiNewSetup")
	if err != nil || !v.IsValid() || v.Kind() != reflect.Func {
		p.compileErr = fmt.Errorf("%s: setup made no instance factory", p.st.Src)
		return p.compileErr
	}
	p.newFn = v
	if fv, err := p.i.Eval(p.pkg + ".goiFlush"); err == nil && fv.IsValid() && fv.Kind() == reflect.Func {
		p.flush = fv
	}
	return nil
}

func (p *program) newInstance(get func() map[string]any) *programInstance {
	if p == nil || !p.newFn.IsValid() {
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
	v := state.FieldByName("Value")
	c := state.FieldByName("Call")
	if !v.IsValid() || !c.IsValid() {
		return nil
	}
	return &programInstance{
		p:         p,
		value:     v,
		call:      c,
		mount:     state.FieldByName("Mount"),
		unmount:   state.FieldByName("Unmount"),
		syncProps: state.FieldByName("SyncProps"),
		inline:    state.FieldByName("Inline"),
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

func (p *program) storeCall(name string, args ...any) (any, error) {
	if p == nil || p.m.call == nil {
		return nil, fmt.Errorf("setup store is not bound to a window yet")
	}
	// Publish a local bridge assignment before the handler can change data and
	// make the next sync overwrite it.
	p.flushLocal()
	v, err := p.m.call(name, args)
	_ = p.syncStore()
	return storeDataValue(v), err
}

func (p *program) syncStore() error {
	if p == nil || !p.hasStore || p.m.version == nil {
		return nil
	}
	v := p.m.version()
	if v == p.synced {
		return nil
	}
	p.synced = v
	if _, err := p.i.Eval(p.pkg + ".goiSyncStore()"); err != nil {
		return fmt.Errorf("setup store: %w", err)
	}
	p.last = p.storeValues()
	return nil
}

func (p *program) storeValues() map[string]any {
	if p == nil || !p.flush.IsValid() {
		return nil
	}
	out := p.flush.Call(nil)
	if len(out) != 1 || !out[0].IsValid() || !out[0].CanInterface() {
		return nil
	}
	m, _ := out[0].Interface().(map[string]any)
	return m
}

// flushLocal writes the bridge fields setup assigned back to the tree.
func (p *program) flushLocal() {
	if p == nil || p.m == nil || p.m.set == nil {
		return
	}
	after := p.storeValues()
	if after == nil {
		return
	}
	if p.last == nil {
		p.last = after
		return
	}
	for name, v := range after {
		if !reflect.DeepEqual(p.last[name], v) {
			p.m.set(name, v)
		}
	}
	p.last = after
}

// sync refreshes props and the bridge before one interpreted call.
func (p *programInstance) sync() {
	if p != nil && p.syncProps.IsValid() && !p.syncProps.IsNil() {
		p.syncProps.Call(nil)
	}
	_ = p.p.syncStore()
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
func (p *programInstance) Inline(lit *syntax.FuncLit, captures []any) (any, error) {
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
	out := p.inline.Call([]reflect.Value{reflect.ValueOf(idx), reflect.ValueOf(captures)})
	if len(out) != 2 {
		return nil, fmt.Errorf("%s: inline factory returned no result", p.p.st.Src)
	}
	if !out[1].IsNil() {
		return nil, out[1].Interface().(error)
	}
	if !out[0].IsValid() || !out[0].CanInterface() {
		return nil, fmt.Errorf("%s: inline function is empty", p.p.st.Src)
	}
	return out[0].Interface(), nil
}

func (p *programInstance) HasFunc(name string) bool {
	return p != nil && p.p != nil && p.p.funcs[name]
}

func (p *programInstance) Call(name string, args []any) (result any, found bool, err error) {
	if p == nil || !p.call.IsValid() || !p.p.funcs[name] {
		return nil, false, nil
	}
	p.sync()
	if p.p.writesStore {
		defer p.p.flushLocal()
	}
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
			if isLifecycle(d.Name.Name) {
				if (d.Type.Params != nil && len(d.Type.Params.List) > 0) ||
					(d.Type.Results != nil && len(d.Type.Results.List) > 0) {
					return "", fmt.Errorf("setup %s must take no parameters and return nothing", d.Name.Name)
				}
				hooks[d.Name.Name] = d
				continue
			}
			if d.Type.Results != nil && len(d.Type.Results.List) > 1 {
				return "", fmt.Errorf("setup function %s returns more than one value", d.Name.Name)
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
					values = append(values, spec.(*ast.TypeSpec).Name.Name)
				}
			case token.VAR:
				varDecls = append(varDecls, block)
				varNodes = append(varNodes, d)
				for _, spec := range d.Specs {
					for _, name := range spec.(*ast.ValueSpec).Names {
						values = append(values, name.Name)
					}
				}
			}
		}
	}

	isFunc := map[string]bool{}
	taken := append([]string{}, values...)
	for _, fn := range funcs {
		taken = append(taken, fn.Name.Name)
		isFunc[fn.Name.Name] = true
	}
	if name := funcVarName(varNodes, funcs); name != "" {
		return "", fmt.Errorf("setup variable %s holds a function", name)
	}
	for _, m := range methods {
		taken = append(taken, m.Name.Name)
	}
	for name := range hooks {
		taken = append(taken, name)
	}
	// A method lives at package level, where the factory's variables and
	// functions are not visible; one that reads them keeps the interpreter.
	varNames := map[string]bool{}
	for _, d := range varNodes {
		for _, spec := range d.Specs {
			for _, name := range spec.(*ast.ValueSpec).Names {
				varNames[name.Name] = true
			}
		}
	}
	for _, m := range methods {
		blocked := false
		ast.Inspect(m.Body, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && (varNames[id.Name] || isFunc[id.Name]) {
				blocked = true
			}
			return !blocked
		})
		if blocked {
			return "", fmt.Errorf("setup method %s reads setup state", m.Name.Name)
		}
	}
	// A variable initializer that calls a setup function would run before the
	// function variable is assigned in the generated factory.
	for _, decl := range varNodes {
		for _, spec := range decl.Specs {
			for _, v := range spec.(*ast.ValueSpec).Values {
				early := false
				ast.Inspect(v, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						if id, ok := call.Fun.(*ast.Ident); ok && isFunc[id.Name] {
							early = true
						}
					}
					return !early
				})
				if early {
					return "", fmt.Errorf("setup variable %s calls a setup function", spec.(*ast.ValueSpec).Names[0].Name)
				}
			}
		}
	}
	takenSet := make(map[string]bool, len(taken))
	for _, name := range taken {
		takenSet[name] = true
	}
	for _, name := range taken {
		// The factory below uses these names for its own locals.
		switch name {
		case "goiSetup", "goiNewSetup", "value", "call", "goiName", "goiArgs", "goiRest", "goiArg",
			"goiMount", "goiUnmount", "goiFlush", "goiSetProps", "goiSyncStore":
			return "", fmt.Errorf("setup name %s collides with the generated program", name)
		}
	}

	needsGoisetup := len(stores) > 0 || len(inlines) > 0
	for _, fn := range funcs {
		if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
			needsGoisetup = true
		}
	}

	vis := storesVisible(stores, st.Src)
	pre, decl := gosetup.StoreParts(vis, shapes, st.Props, storePkg)
	var captureTypes []syntax.Type
	for _, lit := range inlines {
		for _, c := range lit.Captures {
			captureTypes = append(captureTypes, c.Type)
		}
	}
	convDecl, convExprs := gosetup.ConvAll(shapes, captureTypes, storePkg)
	var b strings.Builder
	b.WriteString(gosetup.ImportBlock(imports))
	if pre != "" {
		b.WriteString(pre)
	} else if needsGoisetup {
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
	b.WriteString(decl)
	b.WriteString(convDecl)
	b.WriteString("\n")
	if len(inlines) > 0 {
		writeNodeProxies(&b, storePkg, ids, takenSet)
	}
	if len(vis) > 0 {
		b.WriteString("func goiSyncStore() { (&store).goiSync() }\n\n")
	}
	b.WriteString("type goiSetup struct {\nValue func(string) any\nCall func(string, []any) (any, error)\n")
	if len(inlines) > 0 {
		b.WriteString("Inline func(int, []any) (any, error)\n")
	}
	b.WriteString("Mount func()\nUnmount func()\nSyncProps func()\nFlush func() map[string]any\n}\n\n")
	b.WriteString("func goiNewSetup(goiGet func() map[string]any) *goiSetup {\n")
	b.WriteString("syncProps := func() {}\n")
	if len(st.Props) > 0 {
		b.WriteString("syncProps = func() { goiSetProps(goiGet()) }\n")
	}
	b.WriteString("syncProps()\n")
	if len(inlines) > 0 {
		for _, id := range ids {
			if !takenSet[id] && isGoName(id) {
				fmt.Fprintf(&b, "%s := goiNode(%q)\n", id, id)
			}
		}
	}
	for _, decl := range varDecls {
		writeLine(&b, st, decl.line)
		b.WriteString(decl.text)
		b.WriteString("\n")
	}
	for _, fn := range funcs {
		sig, err := nodeText(fset, fn.Type)
		if err != nil {
			return "", err
		}
		writeLine(&b, st, fset.Position(fn.Pos()).Line)
		fmt.Fprintf(&b, "var %s %s\n", fn.Name.Name, sig)
	}
	for _, fn := range funcs {
		lit := &ast.FuncLit{Type: fn.Type, Body: fn.Body}
		text, err := nodeText(fset, lit)
		if err != nil {
			return "", err
		}
		writeLine(&b, st, fset.Position(fn.Pos()).Line)
		fmt.Fprintf(&b, "%s = %s\n", fn.Name.Name, text)
	}
	b.WriteString("var goiMount func()\nvar goiUnmount func()\n")
	for _, name := range []string{"onMount", "onUnmount"} {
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
		if name == "onUnmount" {
			local = "goiUnmount"
		}
		fmt.Fprintf(&b, "%s = %s\n", local, text)
	}

	b.WriteString("value := func(goiName string) any {\nswitch goiName {\n")
	for _, name := range values {
		fmt.Fprintf(&b, "case %q:\nreturn %s\n", name, name)
	}
	b.WriteString("}\nreturn nil\n}\n")

	b.WriteString("call := func(goiName string, goiArgs []any) (any, error) {\nswitch goiName {\n")
	for _, fn := range funcs {
		call, err := callCase(fn, storePkg)
		if err != nil {
			return "", err
		}
		b.WriteString(call)
	}
	b.WriteString("}\nreturn nil, nil\n}\n")
	fields := "Value: value, Call: call, "
	if len(inlines) > 0 {
		b.WriteString("inline := func(goiIndex int, goiCap []any) (any, error) {\n_ = goiCap\nswitch goiIndex {\n")
		capIndex := 0
		for i, lit := range inlines {
			fmt.Fprintf(&b, "case %d:\n", i)
			for _, c := range lit.Captures {
				fmt.Fprintf(&b, "goiV := goiCap[%d]\n%s := %s\n_ = %s\n", capIndex, c.Name, convExprs[capIndex], c.Name)
				capIndex++
			}
			sig := gosetup.FuncSignature(lit.Params, lit.Result, shapes)
			fmt.Fprintf(&b, "return %s {\n%s\n}, nil\n", sig, lit.Body)
		}
		b.WriteString("}\nreturn nil, nil\n}\n")
		fields += "Inline: inline, "
	}
	b.WriteString("return &goiSetup{" + fields + "Mount: goiMount, Unmount: goiUnmount, SyncProps: syncProps, Flush: goiFlush}\n}\n")

	out, err := format.Source([]byte(b.String()))
	if err != nil {
		return "", fmt.Errorf("generated setup program: %w", err)
	}
	return string(out), nil
}

type programDecl struct {
	text string
	line int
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

// funcVarName reports a setup variable that holds a function. The generated
// call switch only carries declared functions, so such a file uses the
// interpreter, where `f(args)` calls the variable like Go does.
func funcVarName(decls []*ast.GenDecl, funcs []*ast.FuncDecl) string {
	known := map[string]bool{}
	for _, fn := range funcs {
		known[fn.Name.Name] = true
	}
	first := ""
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
				if !funcValue {
					continue
				}
				for _, n := range vs.Names {
					if first == "" {
						first = n.Name
					}
					known[n.Name] = true
				}
			}
		}
	}
	return first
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
			if d.Recv == nil && !isLifecycle(d.Name.Name) {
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
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && !isLifecycle(fn.Name.Name) {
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

func callCase(fn *ast.FuncDecl, storePkg string) (string, error) {
	var params []*ast.Field
	if fn.Type.Params != nil {
		params = fn.Type.Params.List
	}
	var setup strings.Builder
	var args []string
	index := 0
	for i, field := range params {
		if ell, ok := field.Type.(*ast.Ellipsis); ok {
			if i != len(params)-1 {
				return "", fmt.Errorf("setup function %s has a variadic parameter before the end", fn.Name.Name)
			}
			typ, ok := ell.Elt.(*ast.Ident)
			if !ok {
				return "", fmt.Errorf("setup function %s has a non-primitive variadic parameter", fn.Name.Name)
			}
			conv, ok := argConversion(typ.Name, "goiArg", storePkg)
			if !ok {
				return "", fmt.Errorf("setup function %s has an unsupported variadic parameter %s", fn.Name.Name, typ.Name)
			}
			fmt.Fprintf(&setup, "var goiRest []%s\nfor _, goiArg := range goiArgs[%d:] {\ngoiRest = append(goiRest, %s)\n}\n", typ.Name, index, conv)
			args = append(args, "goiRest...")
			continue
		}
		typ, ok := field.Type.(*ast.Ident)
		if !ok {
			return "", fmt.Errorf("setup function %s has a non-primitive parameter", fn.Name.Name)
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
				return "", fmt.Errorf("setup function %s has an unsupported parameter %s", fn.Name.Name, typ.Name)
			}
			args = append(args, conv)
			index++
		}
	}
	call := fn.Name.Name + "(" + strings.Join(args, ", ") + ")"
	var b strings.Builder
	fmt.Fprintf(&b, "case %q:\n", fn.Name.Name)
	b.WriteString(setup.String())
	if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
		fmt.Fprintf(&b, "return %s, nil\n", call)
	} else {
		fmt.Fprintf(&b, "%s\nreturn nil, nil\n", call)
	}
	return b.String(), nil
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
func writeNodeProxies(b *strings.Builder, pkg string, ids []string, taken map[string]bool) {
	b.WriteString("type goiNode string\n\n")
	for _, m := range schema.NodeMethods {
		fmt.Fprintf(b, "func (n goiNode) %s(goiArgs ...any) { %s.NodeCall(string(n), %q, goiArgs) }\n", m, pkg, m)
	}
	b.WriteString("\ntype goiWindow struct{}\n\n")
	for _, m := range schema.WindowMethods {
		fmt.Fprintf(b, "func (goiWindow) %s(goiArgs ...any) { %s.WindowCall(%q, goiArgs) }\n", m, pkg, m)
	}
	if !taken["window"] {
		b.WriteString("\nvar window = goiWindow{}\n")
	}
	b.WriteString("\n")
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
