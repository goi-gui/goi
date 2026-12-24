// Package gosetup parses and type-checks a .goi setup body as a Go package.
// It is the compiler-accurate fallback for the language server: Yaegi runs the
// code, while this package answers what the editor can see before it runs.
package gosetup

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/syntax"
)

const prefix = "package setup\n"

// Symbol is one declaration of a setup body.
type Symbol struct {
	Name   string
	Kind   string // function, variable, constant, type or package
	Detail string
}

// Item is one completion the setup body offers.
type Item struct {
	Label  string
	Kind   string // function, variable, constant, type, package or keyword
	Detail string
	Doc    string
}

// Diagnostic is a type error in a setup body, with an offset into its Code.
type Diagnostic struct {
	Offset int
	Msg    string
}

// Analysis is a parsed setup body. It is safe to keep for one completion or
// diagnostic pass; Analyzer is not safe for concurrent use.
type Analysis struct {
	fset  *token.FileSet
	file  *ast.File
	pkg   *types.Package
	info  *types.Info
	code  string
	base  int
	diags []Diagnostic
}

// Analyze parses and type-checks code. A syntax error still returns the partial
// analysis when the parser produced a file, so completion keeps working while a
// line is incomplete.
// routerPrelude exposes the window's Router handle to the type checker. The
// fields are function values so completion lists the actions without leaking a
// synthetic helper type into the package scope.
const routerPrelude = "var router = struct {\n" +
	"\tpush       func(path string)\n" +
	"\treplace    func(path string)\n" +
	"\treplaceAll func(path string)\n" +
	"\treset      func(path string)\n" +
	"\topenURL    func(raw string)\n" +
	"\tback       func()\n" +
	"\tforward    func()\n" +
	"\tparam      func(name string) string\n" +
	"\tquery      func(name string) string\n" +
	"}{}\n"

func Analyze(code string) *Analysis {
	body, imports := PrepareImports(code)
	block := ImportBlock(imports)
	pre := routerPrelude
	return analyze(code, prefix+block+pre+body, len(prefix)+len(block)+len(pre))
}

// AnalyzeWithStores is Analyze with the design's stores exposed as the `store`
// value, so setup code that reads a field or calls a handler type-checks.
func AnalyzeWithStores(code string, stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop) *Analysis {
	body, imports := PrepareImports(code)
	pre, decl := storeParts(stores, shapes, props, "goisetup")
	block := ImportBlock(imports)
	// The generated setup program declares effect and the window Router; the
	// analyzer needs both or every call reads as an undefined name.
	pre = routerPrelude + "func effect(fn func(), deps ...any) {}\n" + pre
	return analyze(code, prefix+block+pre+body+"\n"+decl, len(prefix)+len(block)+len(pre))
}

func analyze(code, source string, base int) *Analysis {
	fset := token.NewFileSet()
	file, _ := parser.ParseFile(fset, "_.go", source, parser.AllErrors|parser.ParseComments)
	a := &Analysis{fset: fset, file: file, code: code, base: base}
	if file == nil {
		return a
	}
	info := &types.Info{
		Defs:   map[*ast.Ident]types.Object{},
		Uses:   map[*ast.Ident]types.Object{},
		Scopes: map[ast.Node]*types.Scope{},
		Types:  map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{
		Importer: storeImporter{base: importer.Default()},
		Error: func(err error) {
			if e, ok := err.(types.Error); ok {
				off := fset.Position(e.Pos).Offset - base
				if off >= 0 && off <= len(code) {
					a.diags = append(a.diags, Diagnostic{Offset: off, Msg: e.Msg})
				}
			}
		},
	}
	a.pkg, _ = conf.Check("setup", fset, []*ast.File{file}, info)
	a.info = info
	return a
}

// Diagnostics returns the type errors found while checking the body.
func (a *Analysis) Diagnostics() []Diagnostic {
	if a == nil {
		return nil
	}
	return a.diags
}

// CapturedNames reports which candidate names the body reads without
// declaring them itself. It puts the body in an inner block under one `var name
// any` per candidate, so go/types resolves local shadowing, parameters and
// selector fields instead of matching names. Type errors from the `any`
// placeholders are ignored; the uses are what matters.
func CapturedNames(body string, candidates []string) (map[string]bool, bool) {
	var decls strings.Builder
	for _, name := range candidates {
		if name == "" || name == "_" {
			continue
		}
		fmt.Fprintf(&decls, "var %s any\n", name)
	}
	wrapper := "func _() {\n" + decls.String() + "{\n" + body + "\n}\n}"
	code, imports := PrepareImports(wrapper)
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "captures.go", "package p\n"+ImportBlock(imports)+code, parser.SkipObjectResolution)
	if err != nil || f == nil {
		return nil, false
	}
	info := &types.Info{
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{Importer: importer.Default(), Error: func(error) {}}
	_, _ = conf.Check("p", fset, []*ast.File{f}, info)
	declared := map[types.Object]string{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		for _, stmt := range fn.Body.List {
			ds, ok := stmt.(*ast.DeclStmt)
			if !ok {
				continue
			}
			gen, ok := ds.Decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, id := range vs.Names {
					if obj := info.Defs[id]; obj != nil {
						declared[obj] = id.Name
					}
				}
			}
		}
	}
	out := map[string]bool{}
	for _, obj := range info.Uses {
		if name, ok := declared[obj]; ok {
			out[name] = true
		}
	}
	return out, true
}

// Symbols lists the declarations visible to the rest of the design.
func (a *Analysis) Symbols() []Symbol {
	if a == nil || a.pkg == nil {
		return nil
	}
	scope := a.pkg.Scope()
	out := make([]Symbol, 0, len(scope.Names()))
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if obj == nil {
			continue
		}
		out = append(out, Symbol{Name: name, Kind: objectKind(obj), Detail: objectDetail(obj, nil)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Complete lists the names usable at offset inside the setup body.
func (a *Analysis) Complete(offset int) []Item {
	if a == nil {
		return nil
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(a.code) {
		offset = len(a.code)
	}
	start := offset
	for start > 0 && isIdent(a.code[start-1]) {
		start--
	}
	word := a.code[start:offset]
	qualifier := ""
	if start > 0 && a.code[start-1] == '.' {
		qEnd := start - 1
		qStart := qEnd
		for qStart > 0 {
			i := qStart
			for i > 0 && isIdent(a.code[i-1]) {
				i--
			}
			if i == qStart {
				break
			}
			qStart = i
			if qStart > 0 && a.code[qStart-1] == '.' {
				qStart--
				continue
			}
			break
		}
		qualifier = a.code[qStart:qEnd]
	}

	scope := a.scopeAt(offset)
	var items []Item
	seen := map[string]bool{}
	add := func(obj types.Object, exportedOnly bool) {
		if obj == nil || seen[obj.Name()] {
			return
		}
		if exportedOnly && !obj.Exported() {
			return
		}
		if word != "" && !strings.HasPrefix(obj.Name(), word) {
			return
		}
		seen[obj.Name()] = true
		items = append(items, Item{Label: obj.Name(), Kind: objectKind(obj), Detail: objectDetail(obj, nil)})
	}

	if qualifier != "" {
		obj := a.lookupPath(scope, qualifier)
		if pkg, ok := obj.(*types.PkgName); ok {
			for _, name := range pkg.Imported().Scope().Names() {
				add(pkg.Imported().Scope().Lookup(name), true)
			}
		} else if obj != nil {
			a.addMembers(&items, seen, word, obj.Type())
		}
		return items
	}

	for s := scope; s != nil; s = s.Parent() {
		for _, name := range s.Names() {
			add(s.Lookup(name), false)
		}
	}
	if a.info != nil {
		for _, obj := range a.info.Implicits {
			if pn, ok := obj.(*types.PkgName); ok {
				add(pn, false)
			}
		}
	}
	items = append(items, a.keywordItems(word)...)
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })
	return items
}

func (a *Analysis) scopeAt(offset int) *types.Scope {
	if a == nil || a.pkg == nil {
		return nil
	}
	pos := token.Pos(a.base + offset)
	best := a.pkg.Scope()
	bestWidth := best.End() - best.Pos()
	for _, scope := range a.info.Scopes {
		if scope.Pos() > pos || pos > scope.End() {
			continue
		}
		if width := scope.End() - scope.Pos(); width < bestWidth {
			best, bestWidth = scope, width
		}
	}
	return best
}

func lookupInChain(scope *types.Scope, name string) types.Object {
	for s := scope; s != nil; s = s.Parent() {
		if obj := s.Lookup(name); obj != nil {
			return obj
		}
	}
	return nil
}

func (a *Analysis) lookup(scope *types.Scope, name string) types.Object {
	if obj := lookupInChain(scope, name); obj != nil {
		return obj
	}
	if a.info != nil {
		for _, obj := range a.info.Implicits {
			if obj != nil && obj.Name() == name {
				return obj
			}
		}
		for ident, obj := range a.info.Uses {
			if ident.Name == name && obj != nil {
				return obj
			}
		}
		for ident, obj := range a.info.Defs {
			if ident.Name == name && obj != nil {
				return obj
			}
		}
	}
	return nil
}

// lookupPath resolves a dotted name one step at a time, so store.Lang. finds
// the Lang field of the store rather than a setup type with the same name.
func (a *Analysis) lookupPath(scope *types.Scope, path string) types.Object {
	parts := strings.Split(path, ".")
	obj := a.lookup(scope, parts[0])
	for _, name := range parts[1:] {
		if obj == nil {
			return nil
		}
		if pkg, ok := obj.(*types.PkgName); ok {
			obj = pkg.Imported().Scope().Lookup(name)
			continue
		}
		field, _, _ := types.LookupFieldOrMethod(obj.Type(), true, a.pkg, name)
		obj = field
	}
	return obj
}

func (a *Analysis) addMembers(items *[]Item, seen map[string]bool, word string, typ types.Type) {
	if typ == nil {
		return
	}
	base := typ
	if p, ok := typ.(*types.Pointer); ok {
		base = p.Elem()
	}
	named, isNamed := base.(*types.Named)
	st, isStruct := base.(*types.Struct)
	if isNamed {
		st, isStruct = named.Underlying().(*types.Struct)
	}
	if isStruct {
		for i := 0; i < st.NumFields(); i++ {
			f := st.Field(i)
			if (!f.Exported() && f.Pkg() != a.pkg) || (word != "" && !strings.HasPrefix(f.Name(), word)) {
				continue
			}
			if seen[f.Name()] || f.Name() == "goiCall" {
				continue
			}
			seen[f.Name()] = true
			*items = append(*items, Item{Label: f.Name(), Kind: "variable", Detail: objectDetail(f, nil)})
		}
	}
	if !isNamed {
		return
	}
	for i := 0; i < named.NumMethods(); i++ {
		m := named.Method(i)
		if (!m.Exported() && m.Pkg() != a.pkg) || (word != "" && !strings.HasPrefix(m.Name(), word)) {
			continue
		}
		if seen[m.Name()] || m.Name() == "goiSync" {
			continue
		}
		seen[m.Name()] = true
		*items = append(*items, Item{Label: m.Name(), Kind: "function", Detail: objectDetail(m, nil)})
	}
}

func (a *Analysis) keywordItems(word string) []Item {
	keywords := []string{
		"break", "case", "chan", "const", "continue", "default", "defer", "else", "fallthrough", "for", "func", "go", "goto", "if", "import", "interface", "map", "package", "range", "return", "select", "struct", "switch", "type", "var",
	}
	types := []string{
		"any", "bool", "byte", "complex64", "complex128", "error", "float32", "float64", "int", "int8", "int16", "int32", "int64", "rune", "string", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
	}
	builtins := []string{"append", "cap", "close", "complex", "copy", "delete", "imag", "len", "make", "new", "panic", "print", "println", "real", "recover", "true", "false", "nil", "iota"}
	out := make([]Item, 0, len(keywords)+len(types)+len(builtins))
	add := func(kind string, names []string) {
		for _, name := range names {
			if word == "" || strings.HasPrefix(name, word) {
				out = append(out, Item{Label: name, Kind: kind})
			}
		}
	}
	add("keyword", keywords)
	add("type", types)
	add("keyword", builtins)
	return out
}

// StoreSource is the Go source a setup scope evaluates: the user body plus a
// generated `store` value and methods for the design's declarations.
func StoreSource(code string, stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop) string {
	return StoreSourcePkg(code, stores, shapes, props, "goisetup")
}

// StoreSourcePkg is StoreSource with a named synthetic package, so several
// setup files in one interpreter can each bind their own Data and Call.
func StoreSourcePkg(code string, stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop, pkg string) string {
	pre, decl := storeParts(stores, shapes, props, pkg)
	return pre + code + "\n" + decl
}

// StorePrelude is the generated import a setup program needs for store access.
func StorePrelude(stores []syntax.DataStore, props []syntax.Prop) string {
	pre, _ := storeParts(stores, nil, props, "goisetup")
	return pre
}

// StoreDecls is the generated store value and its methods.
func StoreDecls(stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop) string {
	_, decl := storeParts(stores, shapes, props, "goisetup")
	return decl
}

// StoreParts is the import and declarations a setup program needs, generated
// once because the shape converters are not cheap to write twice.
func StoreParts(stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop, pkg string) (Pre, Decl string) {
	return storeParts(stores, shapes, props, pkg)
}

// FuncSignature writes an inline function's Go signature.
func FuncSignature(params []syntax.Field, result *syntax.Type, shapes []syntax.DataShape) string {
	shapeMap := make(map[string]*syntax.DataShape, len(shapes))
	for i := range shapes {
		shapeMap[shapes[i].Name] = &shapes[i]
	}
	ps := make([]string, len(params))
	for i, p := range params {
		name := p.Name
		if name == "" {
			name = fmt.Sprintf("goiArg%d", i)
		}
		if p.Type.Variadic {
			// The parser keeps the element type itself with Variadic set, not a
			// slice wrapper; goType ignores the marker and writes the element.
			ps[i] = name + " ..." + goType(p.Type, shapeMap)
		} else {
			ps[i] = name + " " + goType(p.Type, shapeMap)
		}
	}
	sig := "func(" + strings.Join(ps, ", ") + ")"
	if result != nil {
		sig += " " + goType(*result, shapeMap)
	}
	return sig
}

// ConvAll writes one conversion function per capture type and returns the
// expression that turns a `v any` into that type. It is how an inline function
// receives a loop variable as its declared Go type.
func ConvAllKnown(shapes []syntax.DataShape, types []syntax.Type, known map[string]bool, pkg string) (decl string, exprs []string) {
	shapeMap := make(map[string]*syntax.DataShape, len(shapes))
	for i := range shapes {
		shapeMap[shapes[i].Name] = &shapes[i]
	}
	conv := &convGen{
		shapes: shapeMap, pkg: pkg, prefix: "goiCapConv", known: known,
		names: map[string]string{}, backNames: map[string]string{},
	}
	exprs = make([]string, len(types))
	for i, t := range types {
		exprs[i] = conv.expr(t, "goiV")
	}
	return conv.funcsString(), exprs
}

// storePartsData is the generated source for one setup program. The fallback
// interpreter path assembles package globals from it; the program path keeps
// props and store inside the factory, because Yaegi shares package globals by
// slot across the files of one interpreter.
type StorePartsData struct {
	Pre, Decl string
	// propSet is the body of `setProps(m map[string]any)`; it writes the local
	// `props` value.
	PropSet string
	// flush is the body of a `func() map[string]any` that reads the local
	// `store` value.
	Flush string
	// callbacks assigns the handler-call closure to every store value, so a
	// store method reaches the instance that owns it.
	Callbacks string
}

// ProgramParts is the generated source for a setup program that keeps its
// props and store in the factory's locals.
func ProgramParts(stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop, pkg string) StorePartsData {
	return buildStoreParts(stores, shapes, props, pkg, true)
}

// storeParts builds the generated declarations the fallback interpreter reads:
// props, store and the flush/sync functions are package globals there.
func storeParts(stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop, pkg string) (Pre, Decl string) {
	if len(stores) == 0 && len(shapes) == 0 && len(props) == 0 {
		// The setup factory always links Flush; an empty program still answers.
		return "", "func goiFlush() map[string]any { return nil }\n"
	}
	d := buildStoreParts(stores, shapes, props, pkg, false)
	var b strings.Builder
	b.WriteString(d.Decl)
	if len(props) > 0 {
		b.WriteString("var props goiProps\n\nfunc goiSetProps(m map[string]any) {\n")
		b.WriteString(d.PropSet)
		b.WriteString("}\n\n")
	}
	b.WriteString("var store goiStore\n\nfunc goiFlush() map[string]any {\n")
	b.WriteString(d.Flush)
	b.WriteString("}\n\nfunc goiSyncStore() { (&store).goiSync() }\n\n")
	return d.Pre, b.String()
}

func buildStoreParts(stores []syntax.DataStore, shapes []syntax.DataShape, props []syntax.Prop, pkg string, local bool) StorePartsData {
	shapeMap := make(map[string]*syntax.DataShape, len(shapes))
	for i := range shapes {
		shapeMap[shapes[i].Name] = &shapes[i]
	}
	var types strings.Builder
	for _, s := range shapes {
		fmt.Fprintf(&types, "type %s struct {\n", s.Name)
		for _, f := range s.Fields {
			fmt.Fprintf(&types, "\t%s %s\n", f.Name, goType(f.Type, shapeMap))
		}
		types.WriteString("}\n\n")
	}
	conv := &convGen{
		shapes: shapeMap, pkg: pkg,
		names: map[string]string{}, backNames: map[string]string{},
	}
	var propType, propSet strings.Builder
	if len(props) > 0 {
		propType.WriteString("type goiProps struct {\n")
		for _, pr := range props {
			if pr.Type.Kind == syntax.TypeFunc {
				sig, _ := funcSig(pr.Type, shapeMap)
				fmt.Fprintf(&propType, "\t%s %s\n", pr.Name, sig)
				continue
			}
			fmt.Fprintf(&propType, "\t%s %s\n", pr.Name, goType(pr.Type, shapeMap))
		}
		propType.WriteString("}\n\n")
		for _, pr := range props {
			if pr.Type.Kind == syntax.TypeFunc {
				sig, names := funcSig(pr.Type, shapeMap)
				propSet.WriteString("{\n")
				fmt.Fprintf(&propSet, "goiH := %s.Field(m, %q)\nif %s.IsHandler(goiH) {\n", pkg, pr.Name, pkg)
				fmt.Fprintf(&propSet, "props.%s = %s {\n", pr.Name, sig)
				propSet.WriteString("goiArgs := []any{}\n")
				for i, f := range pr.Type.Args {
					if f.Type.Variadic {
						fmt.Fprintf(&propSet, "for _, goiR := range %s { goiArgs = append(goiArgs, goiR) }\n", names[i])
					} else {
						fmt.Fprintf(&propSet, "goiArgs = append(goiArgs, %s)\n", names[i])
					}
				}
				if pr.Type.Result == nil {
					propSet.WriteString("if _, err := " + pkg + ".CallHandler(goiH, goiArgs); err != nil { panic(err) }\n")
				} else {
					fmt.Fprintf(&propSet, "goiV, err := "+pkg+".CallHandler(goiH, goiArgs)\nif err != nil { panic(err) }\nreturn %s\n",
						conv.expr(*pr.Type.Result, "goiV"))
				}
				propSet.WriteString("}\n} else {\n")
				fmt.Fprintf(&propSet, "props.%s = %s { panic(%q) }\n", pr.Name, sig, "goi: prop "+pr.Name+" has no handler")
				propSet.WriteString("}\n}\n")
				continue
			}
			fmt.Fprintf(&propSet, "props.%s = %s\n", pr.Name,
				conv.expr(pr.Type, fmt.Sprintf("%s.Field(m, %q)", pkg, pr.Name)))
		}
	}

	// Each store becomes a generated struct, with one field per value and one
	// method per handler. The setup source reads them as store.Auth.username
	// and store.Auth.login(), mirroring the .goi spelling.
	var storeFields, storeTypes, syncAll, flatFlush, callbacks strings.Builder
	dataFields := 0
	for _, st := range stores {
		typeName := "goiStore" + st.Name
		var fields, sync, methods strings.Builder
		for _, f := range st.Fields {
			key := st.Name + "." + f.Name
			if f.Type.Kind == syntax.TypeFunc {
				params, fixed, rest, variadic := methodParams(f.Type.Args, shapeMap)
				result := ""
				if f.Type.Result != nil {
					result = " " + goType(*f.Type.Result, shapeMap)
				}
				fmt.Fprintf(&methods, "func (s %s) %s(%s)%s {\n", typeName, f.Name, params, result)
				var call string
				if local {
					fmt.Fprintf(&methods, "\tgoiArgs := make([]any, 0, ")
					if variadic {
						fmt.Fprintf(&methods, "%d+len(%s))\n", len(fixed), rest)
					} else {
						fmt.Fprintf(&methods, "%d)\n", len(fixed))
					}
					for _, name := range fixed {
						fmt.Fprintf(&methods, "\tgoiArgs = append(goiArgs, %s)\n", name)
					}
					if variadic {
						fmt.Fprintf(&methods, "\tfor _, goiVar := range %s { goiArgs = append(goiArgs, goiVar) }\n", rest)
					}
					call = "s.goiCall(" + strconv.Quote(key) + ", goiArgs)"
				} else {
					call = pkg + ".Call(" + strconv.Quote(key)
					if variadic {
						methods.WriteString("\tgoiVarargs := make([]any, 0, ")
						fmt.Fprintf(&methods, "%d+len(%s))\n", len(fixed), rest)
						for _, name := range fixed {
							fmt.Fprintf(&methods, "\tgoiVarargs = append(goiVarargs, %s)\n", name)
						}
						fmt.Fprintf(&methods, "\tfor _, goiVar := range %s { goiVarargs = append(goiVarargs, goiVar) }\n", rest)
						call += ", goiVarargs...)"
					} else {
						for _, name := range fixed {
							call += ", " + name
						}
						call += ")"
					}
				}
				if f.Type.Result == nil {
					fmt.Fprintf(&methods, "\tif _, err := %s; err != nil { panic(err) }\n", call)
				} else {
					fmt.Fprintf(&methods, "\tgoiResult, err := %s\n\tif err != nil { panic(err) }\n\treturn %s\n",
						call, conv.expr(*f.Type.Result, "goiResult"))
				}
				methods.WriteString("}\n")
				continue
			}
			dataFields++
			fmt.Fprintf(&fields, "\t%s %s\n", f.Name, goType(f.Type, shapeMap))
			fmt.Fprintf(&sync, "\tif v, ok := %s.Data(%q); ok { s.%s = %s }\n",
				pkg, key, f.Name, conv.expr(f.Type, "v"))
			fmt.Fprintf(&flatFlush, "\tm[%q] = %s\n", key, conv.backExpr(f.Type, "store."+st.Name+"."+f.Name))
		}
		if local {
			fields.WriteString("\tgoiCall func(string, []any) (any, error)\n")
			fmt.Fprintf(&callbacks, "store.%s.goiCall = call\n", st.Name)
		}
		fmt.Fprintf(&storeFields, "\t%s %s\n", st.Name, typeName)
		fmt.Fprintf(&storeTypes, "type %s struct {\n%s}\n\n", typeName, fields.String())
		fmt.Fprintf(&storeTypes, "func (s *%s) goiSync() {\n%s}\n\n", typeName, sync.String())
		storeTypes.WriteString(methods.String())
		fmt.Fprintf(&syncAll, "\ts.%s.goiSync()\n", st.Name)
	}
	d := StorePartsData{}
	if len(stores) > 0 || len(props) > 0 {
		d.Pre = "import " + pkg + " \"" + pkg + "\"\n\n"
	}
	d.Decl = types.String() + conv.funcsString() + conv.backFuncsString() + propType.String() +
		storeTypes.String() +
		"type goiStore struct {\n" + storeFields.String() + "}\n\n" +
		"func (s *goiStore) goiSync() {\n" + syncAll.String() + "}\n\n"
	d.PropSet = propSet.String()
	d.Flush = fmt.Sprintf("m := make(map[string]any, %d)\n", dataFields) + flatFlush.String() + "return m\n"
	d.Callbacks = callbacks.String()
	return d
}

// convGen writes Go functions that turn the untyped rows the store callback
// returns into the type the design declared: []ticket, []string, map[string]int.
type convGen struct {
	shapes    map[string]*syntax.DataShape
	pkg       string
	prefix    string
	known     map[string]bool
	names     map[string]string
	funcs     []string
	next      int
	backNames map[string]string
	backFuncs []string
	backNext  int
}

func (c *convGen) funcsString() string { return strings.Join(c.funcs, "\n") }

func (c *convGen) backFuncsString() string { return strings.Join(c.backFuncs, "\n") }

// back turns a declared value back into the rows the tree stores, after setup
// assigned the store field.
func (c *convGen) back(t syntax.Type) string {
	key := t.String()
	if name, ok := c.backNames[key]; ok {
		return name
	}
	name := fmt.Sprintf("goiBack%d", c.backNext)
	c.backNext++
	c.backNames[key] = name
	gt := goType(t, c.shapes)
	var b strings.Builder
	switch t.Kind {
	case syntax.TypeSlice:
		fmt.Fprintf(&b, "func %s(v %s) any {\n", name, gt)
		b.WriteString("if v == nil { return nil }\n")
		b.WriteString("out := make([]any, 0, len(v))\n")
		b.WriteString("for _, x := range v {\n")
		fmt.Fprintf(&b, "out = append(out, %s)\n", c.backExpr(*t.Elem, "x"))
		b.WriteString("}\nreturn out\n}\n")
	case syntax.TypeMap:
		fmt.Fprintf(&b, "func %s(v %s) any {\n", name, gt)
		if t.Name == "string" {
			b.WriteString("if v == nil { return nil }\n")
			b.WriteString("out := make(map[string]any, len(v))\n")
			b.WriteString("for k, x := range v {\n")
			fmt.Fprintf(&b, "out[k] = %s\n", c.backExpr(*t.Elem, "x"))
			b.WriteString("}\nreturn out\n}\n")
		} else {
			b.WriteString("return v\n}\n")
		}
	case syntax.TypeScalar:
		shape := c.shapes[t.Name]
		if shape == nil {
			fmt.Fprintf(&b, "func %s(v %s) any { return v }\n", name, gt)
			break
		}
		fmt.Fprintf(&b, "func %s(v %s) any {\n", name, gt)
		b.WriteString("return map[string]any{\n")
		for _, f := range shape.Fields {
			fmt.Fprintf(&b, "%q: %s,\n", f.Name, c.backExpr(f.Type, "v."+f.Name))
		}
		b.WriteString("}\n}\n")
	}
	c.backFuncs = append(c.backFuncs, b.String())
	return name
}

func (c *convGen) backExpr(t syntax.Type, expr string) string {
	if t.Kind == syntax.TypeFunc {
		return expr
	}
	if t.Kind == syntax.TypeScalar && c.shapes[t.Name] == nil {
		return expr
	}
	return c.back(t) + "(" + expr + ")"
}

// typeName is goType with the setup-declared types this program knows.
func (c *convGen) typeName(t syntax.Type) string {
	switch t.Kind {
	case syntax.TypeSlice:
		return "[]" + c.typeName(*t.Elem)
	case syntax.TypeMap:
		return "map[" + t.Name + "]" + c.typeName(*t.Elem)
	case syntax.TypeFunc:
		return "any"
	}
	if c.known[t.Name] {
		return t.Name
	}
	return goType(t, c.shapes)
}

func (c *convGen) conv(t syntax.Type) string {
	key := t.String()
	if name, ok := c.names[key]; ok {
		return name
	}
	prefix := c.prefix
	if prefix == "" {
		prefix = "goiConv"
	}
	name := fmt.Sprintf("%s%d", prefix, c.next)
	c.next++
	c.names[key] = name
	gt := c.typeName(t)
	var b strings.Builder
	switch t.Kind {
	case syntax.TypeSlice:
		fmt.Fprintf(&b, "func %s(v any) %s {\n", name, gt)
		fmt.Fprintf(&b, "if x, ok := v.(%s); ok { return x }\n", gt)
		b.WriteString("rows, _ := v.([]any)\n")
		fmt.Fprintf(&b, "out := make(%s, 0, len(rows))\n", gt)
		b.WriteString("for _, r := range rows {\n")
		fmt.Fprintf(&b, "out = append(out, %s)\n", c.expr(*t.Elem, "r"))
		b.WriteString("}\nreturn out\n}\n")
	case syntax.TypeMap:
		fmt.Fprintf(&b, "func %s(v any) %s {\n", name, gt)
		fmt.Fprintf(&b, "if x, ok := v.(%s); ok { return x }\n", gt)
		if t.Name == "string" {
			b.WriteString("m, _ := v.(map[string]any)\n")
			fmt.Fprintf(&b, "out := make(%s, len(m))\n", gt)
			fmt.Fprintf(&b, "for k, r := range m { out[k] = %s }\n", c.expr(*t.Elem, "r"))
			b.WriteString("return out\n}\n")
		} else {
			fmt.Fprintf(&b, "return make(%s)\n}\n", gt)
		}
	case syntax.TypeScalar:
		shape := c.shapes[t.Name]
		fmt.Fprintf(&b, "func %s(v any) %s {\n", name, gt)
		if shape == nil {
			if c.known[t.Name] {
				fmt.Fprintf(&b, "x, ok := v.(%s)\nif ok { return x }\nvar zero %s\nreturn zero\n}\n", gt, gt)
				break
			}
			fmt.Fprintf(&b, "x, _ := v.(%s)\nreturn x\n}\n", gt)
			break
		}
		fmt.Fprintf(&b, "if x, ok := v.(%s); ok { return x }\n", gt)
		b.WriteString("r, _ := v.(map[string]any)\n")
		fmt.Fprintf(&b, "return %s{\n", shape.Name)
		for _, f := range shape.Fields {
			fmt.Fprintf(&b, "%s: %s,\n", f.Name, c.expr(f.Type, fmt.Sprintf("%s.Field(r, %q)", c.pkg, f.Name)))
		}
		b.WriteString("}\n}\n")
	}
	c.funcs = append(c.funcs, b.String())
	return name
}

func (c *convGen) expr(t syntax.Type, v string) string {
	if t.Kind == syntax.TypeScalar && c.shapes[t.Name] == nil {
		if c.known[t.Name] {
			return c.conv(t) + "(" + v + ")"
		}
		return scalarExpr(t, v, c.pkg)
	}
	if t.Kind == syntax.TypeFunc {
		return v
	}
	return c.conv(t) + "(" + v + ")"
}

// ConvAll is ConvAllKnown without setup-declared type names.
func ConvAll(shapes []syntax.DataShape, types []syntax.Type, pkg string) (decl string, exprs []string) {
	return ConvAllKnown(shapes, types, nil, pkg)
}

// funcSig writes a handler type and the parameter names its generated wrapper
// uses. The names stay inside the generated function, so they never collide with
// a design name.
func funcSig(t syntax.Type, shapes map[string]*syntax.DataShape) (sig string, names []string) {
	ps := make([]string, 0, len(t.Args))
	for i, f := range t.Args {
		name := fmt.Sprintf("goiA%d", i)
		names = append(names, name)
		typ := goType(f.Type, shapes)
		if f.Type.Variadic {
			ps = append(ps, name+" ..."+typ)
		} else {
			ps = append(ps, name+" "+typ)
		}
	}
	sig = "func(" + strings.Join(ps, ", ") + ")"
	if t.Result != nil {
		sig += " " + goType(*t.Result, shapes)
	}
	return sig, names
}

// methodParams writes a store handler's Go signature and the arguments its
// generated method passes on. A variadic parameter is written `...T` and its
// name is returned so the method can append each value.
func methodParams(fields []syntax.Field, shapes map[string]*syntax.DataShape) (params string, fixed []string, rest string, variadic bool) {
	var ps []string
	for _, f := range fields {
		if f.Type.Variadic {
			variadic = true
			rest = f.Name
			ps = append(ps, f.Name+" ..."+goType(f.Type, shapes))
			continue
		}
		ps = append(ps, f.Name+" "+goType(f.Type, shapes))
		fixed = append(fixed, f.Name)
	}
	return strings.Join(ps, ", "), fixed, rest, variadic
}

func goType(t syntax.Type, shapes map[string]*syntax.DataShape) string {
	switch t.Kind {
	case syntax.TypeSlice:
		return "[]" + goType(*t.Elem, shapes)
	case syntax.TypeMap:
		return "map[" + t.Name + "]" + goType(*t.Elem, shapes)
	case syntax.TypeFunc:
		return "any"
	}
	switch t.Name {
	case "string", "bool", "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune", "any":
		return t.Name
	case "color":
		return "uint32"
	}
	if _, ok := shapes[t.Name]; ok {
		return t.Name
	}
	return "any"
}

// scalarExpr converts one untyped value to the exact scalar the design
// declared, keeping int32, uint8 and friends assignable.
func scalarExpr(t syntax.Type, v, pkg string) string {
	switch t.Name {
	case "string":
		return pkg + ".AsString(" + v + ")"
	case "bool":
		return pkg + ".AsBool(" + v + ")"
	case "color", "uint32":
		return pkg + ".AsUint32(" + v + ")"
	case "int":
		return pkg + ".AsInt(" + v + ")"
	case "int8":
		return "int8(" + pkg + ".AsInt(" + v + "))"
	case "int16":
		return "int16(" + pkg + ".AsInt(" + v + "))"
	case "int32":
		return "int32(" + pkg + ".AsInt(" + v + "))"
	case "int64":
		return "int64(" + pkg + ".AsInt(" + v + "))"
	case "uint":
		return "uint(" + pkg + ".AsInt(" + v + "))"
	case "uint8", "byte":
		return "byte(" + pkg + ".AsInt(" + v + "))"
	case "uint16":
		return "uint16(" + pkg + ".AsInt(" + v + "))"
	case "uint64":
		return "uint64(" + pkg + ".AsInt(" + v + "))"
	case "uintptr":
		return "uintptr(" + pkg + ".AsInt(" + v + "))"
	case "rune":
		return "rune(" + pkg + ".AsInt(" + v + "))"
	case "float32":
		return "float32(" + pkg + ".AsFloat(" + v + "))"
	case "float64":
		return pkg + ".AsFloat(" + v + ")"
	}
	return v
}

type storeImporter struct{ base types.Importer }

func (i storeImporter) Import(path string) (*types.Package, error) {
	if path == "goisetup" {
		return storePackage(), nil
	}
	return i.base.Import(path)
}

var fakeStore *types.Package

func storePackage() *types.Package {
	if fakeStore != nil {
		return fakeStore
	}
	pkg := types.NewPackage("goisetup", "goisetup")
	anyT := types.NewInterfaceType(nil, nil)
	anyT.Complete()
	errT := types.Universe.Lookup("error").Type()
	sig := func(params []*types.Var, results []*types.Var, variadic bool) *types.Signature {
		return types.NewSignatureType(nil, nil, nil, types.NewTuple(params...), types.NewTuple(results...), variadic)
	}
	obj := func(name string, params []*types.Var, results []*types.Var, variadic bool) {
		pkg.Scope().Insert(types.NewFunc(token.NoPos, pkg, name, sig(params, results, variadic)))
	}
	anyParam := func(name string) *types.Var { return types.NewVar(0, pkg, name, anyT) }
	nameParam := func() *types.Var { return types.NewVar(0, pkg, "name", types.Typ[types.String]) }
	obj("Data", []*types.Var{nameParam()}, []*types.Var{anyParam(""), types.NewVar(0, pkg, "", types.Typ[types.Bool])}, false)
	obj("Call", []*types.Var{nameParam(), types.NewVar(0, pkg, "args", types.NewSlice(anyT))},
		[]*types.Var{anyParam(""), types.NewVar(0, pkg, "", errT)}, true)
	obj("AsString", []*types.Var{anyParam("")}, []*types.Var{types.NewVar(0, pkg, "", types.Typ[types.String])}, false)
	obj("AsBool", []*types.Var{anyParam("")}, []*types.Var{types.NewVar(0, pkg, "", types.Typ[types.Bool])}, false)
	obj("AsInt", []*types.Var{anyParam("")}, []*types.Var{types.NewVar(0, pkg, "", types.Typ[types.Int])}, false)
	obj("AsFloat", []*types.Var{anyParam("")}, []*types.Var{types.NewVar(0, pkg, "", types.Typ[types.Float64])}, false)
	obj("AsUint32", []*types.Var{anyParam("")}, []*types.Var{types.NewVar(0, pkg, "", types.Typ[types.Uint32])}, false)
	obj("IsHandler", []*types.Var{anyParam("")}, []*types.Var{types.NewVar(0, pkg, "", types.Typ[types.Bool])}, false)
	obj("CallHandler", []*types.Var{anyParam(""), types.NewVar(0, pkg, "args", types.NewSlice(anyT))},
		[]*types.Var{anyParam(""), types.NewVar(0, pkg, "", errT)}, false)
	pkg.MarkComplete()
	fakeStore = pkg
	return pkg
}

func objectKind(obj types.Object) string {
	if obj == nil {
		return "variable"
	}
	switch obj.(type) {
	case *types.Func:
		return "function"
	case *types.TypeName:
		return "type"
	case *types.Const:
		return "constant"
	case *types.PkgName:
		return "package"
	default:
		return "variable"
	}
}

func objectDetail(obj types.Object, _ types.Qualifier) string {
	if obj == nil {
		return ""
	}
	if obj.Type() == nil {
		return ""
	}
	return types.TypeString(obj.Type(), nil)
}

func isIdent(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
