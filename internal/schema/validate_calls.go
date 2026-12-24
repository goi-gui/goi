package schema

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"sort"
	"strings"

	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/syntax"
)

// lenProp stands in for the argument of len and cap, where a list is a value
// like any other.
var lenProp = &Prop{Name: "len", Type: TypeNumber}

// builtinSigs is the arity of each Go builtin a design may call: formatf and t
// are ours, the rest are the pure ones. -1 means "any number".
var builtinSigs = map[string]struct {
	min, max int
	detail   string
}{
	"formatf":        {1, -1, `formatf("%d items", count) — Go's fmt verbs`},
	"t":              {1, -1, `t("settings.theme") — a translation from the i18n folder`},
	"tn":             {2, -1, `tn("cart.items", count, args…) — a plural translation`},
	"tg":             {2, -1, `tg("friend", gender, args…) — a gender-specific translation`},
	"formatNumber":   {1, 2, `formatNumber(1234.5, maxFractionDigits) — a local number`},
	"formatPercent":  {1, 2, `formatPercent(0.12, maxFractionDigits) — a local percent`},
	"formatCurrency": {2, 2, `formatCurrency(19.9, "TRY") — a local currency amount`},
	"formatDate":     {1, 2, `formatDate("2026-12-14", "medium") — a local date`},
	"len":            {1, 1, "len(x) — the length of a string, a list or a map"},
	"cap":            {1, 1, "cap(x) — a design list has no spare capacity, so this is its length"},
	"min":            {1, -1, "min(a, b, …) — the smallest number or string"},
	"max":            {1, -1, "max(a, b, …) — the largest number or string"},
}

// checkSetupArgs reports a setup call whose argument count does not fit the
// declaration, so the editor shows the mistake before the interpreter runs.
func (v *validator) checkSetupArgs(call *syntax.Call, sig setupSig, at syntax.Pos) {
	n := len(call.Args)
	if n >= sig.min && (sig.max < 0 || n <= sig.max) {
		return
	}
	want := fmt.Sprintf("%d", sig.min)
	switch {
	case sig.max < 0:
		want = fmt.Sprintf("at least %d", sig.min)
	case sig.max != sig.min:
		want = fmt.Sprintf("%d to %d", sig.min, sig.max)
	}
	v.add(at, at+syntax.Pos(len(call.Name)+2),
		fmt.Sprintf("%s takes %s argument(s), got %d", call.Name, want, n), "")
}

// checkValueCall validates a call in a value position: a setup function, a
// store handler, a props handler or a builtin. The result type must fit the
// property, and a boolean position only takes a bool result or a comparison.
func (v *validator) checkValueCall(e *syntax.Element, pd *Prop, call *syntax.Call) {
	if call.Name != "" {
		if sig, ok := v.setupFuncs[call.Name]; ok {
			v.checkSetupArgs(call, sig, call.At)
			for _, a := range call.Args {
				v.checkRefs(e, anyProp, a)
			}
			v.checkCallResult(e, pd, call, "setup function "+call.Name, sig.result)
			return
		}
		v.checkBuiltin(e, call)
		if t := builtinResultType(call); t != nil {
			v.checkCallResult(e, pd, call, call.Name, t)
		}
		return
	}
	callee := call.Callee
	if callee == nil {
		return
	}
	switch callee.ID {
	case "store":
		src := callee.Src
		if src == "" {
			src = e.Src
		}
		st := v.storeFor(callee.Prop, src)
		if st == nil {
			if known := v.file.Store(callee.Prop); known != nil {
				v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: store %q is local to %s", e.Name, pd.Name, callee.Prop, known.Src), "")
			} else {
				v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: no store %q", e.Name, pd.Name, callee.Prop),
					syntax.Suggest(callee.Prop, v.storeNames(src)))
			}
			return
		}
		if len(callee.Path) != 1 {
			v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: %s is not a handler; write store.%s.<handler>(…)", e.Name, pd.Name, callee.Text(), st.Name), "")
			return
		}
		field := st.Field(callee.Path[0])
		if field == nil {
			v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: store %s has no handler %q", e.Name, pd.Name, st.Name, callee.Path[0]),
				syntax.Suggest(callee.Path[0], handlerNamesOf(st)))
			return
		}
		if field.Type.Kind != syntax.TypeFunc {
			v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: store.%s.%s is a value, not a handler; declare it as %s func(...)",
				e.Name, pd.Name, st.Name, field.Name, field.Name), "")
			return
		}
		v.checkCallArgs(e, pd.Name, call, field.Type.Args, callee.End())
		v.checkCallResult(e, pd, call, "store."+st.Name+"."+field.Name, field.Type.Result)
	case "setup":
		sig, ok := v.setupFuncs[callee.Prop]
		if !ok {
			v.add(call.At, call.At+syntax.Pos(len("setup.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: no setup function %q", e.Name, pd.Name, callee.Prop), "")
			return
		}
		v.checkSetupArgs(call, sig, call.At)
		for _, a := range call.Args {
			v.checkRefs(e, anyProp, a)
		}
		v.checkCallResult(e, pd, call, "setup function "+callee.Prop, sig.result)
	case "props":
		if v.entry {
			v.add(call.At, call.At+syntax.Pos(len("props.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: props.%s has no value: only an imported fragment receives props", e.Name, pd.Name, callee.Prop), "")
			return
		}
		pr := v.file.Prop(callee.Prop)
		if pr == nil {
			v.add(call.At, call.At+syntax.Pos(len("props.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: no prop %q", e.Name, pd.Name, callee.Prop),
				syntax.Suggest(callee.Prop, declaredPropNames(v.file)))
			return
		}
		if pr.Type.Kind != syntax.TypeFunc {
			v.add(call.At, call.At+syntax.Pos(len("props.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: props.%s is a value, not a handler; declare it as %s func(...)",
					e.Name, pd.Name, callee.Prop, callee.Prop), "")
			return
		}
		v.checkCallArgs(e, pd.Name, call, pr.Type.Args, call.At+syntax.Pos(len("props.")+len(callee.Prop)))
		v.checkCallResult(e, pd, call, "props."+callee.Prop, pr.Type.Result)
	case "router":
		if !RouterMethod(callee.Prop) {
			v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: router has no method %q", e.Name, pd.Name, callee.Prop),
				syntax.Suggest(callee.Prop, RouterMethods))
			return
		}
		if !RouterStringMethod(callee.Prop) {
			v.add(call.At, callee.End(),
				fmt.Sprintf("%s.%s: router.%s is an action, not a value; call it from an event or setup function", e.Name, pd.Name, callee.Prop), "")
			return
		}
		if len(call.Args) != 1 {
			v.add(call.At, callee.End(),
				fmt.Sprintf("%s.%s: router.%s takes 1 argument(s), got %d", e.Name, pd.Name, callee.Prop, len(call.Args)), "")
			return
		}
		param := &Prop{Name: "router." + callee.Prop, Type: TypeString}
		for _, a := range call.Args {
			v.checkLiteral(e, param, a)
			v.checkRefs(e, param, a)
		}
		v.checkCallResult(e, pd, call, "router."+callee.Prop, &syntax.Type{Kind: syntax.TypeScalar, Name: "string"})
	default:
		v.add(call.At, call.At+syntax.Pos(len(callee.ID)+1+len(callee.Prop)),
			fmt.Sprintf("%s.%s: a call on %q is an event, not a value; use a store handler or a setup function", e.Name, pd.Name, callee.ID), "")
	}
}

// builtinResultType is the type a builtin returns, or nil when it is unknown.
func builtinResultType(call *syntax.Call) *syntax.Type {
	if call.Callee != nil {
		return nil
	}
	switch call.Name {
	case "formatf", "t", "tn", "tg", "formatNumber", "formatPercent", "formatCurrency", "formatDate":
		return &syntax.Type{Kind: syntax.TypeScalar, Name: "string", At: call.At}
	case "len", "cap":
		return &syntax.Type{Kind: syntax.TypeScalar, Name: "int", At: call.At}
	case "min", "max":
		return &syntax.Type{Kind: syntax.TypeScalar, Name: "any", At: call.At}
	}
	return nil
}

// checkCallResult reports a call whose declared result cannot feed the
// property, including the boolean case where a comparison is the way out.
func (v *validator) checkCallResult(e *syntax.Element, pd *Prop, call *syntax.Call, what string, result *syntax.Type) {
	n := len(call.Name) + 2
	if call.Callee != nil {
		n = len(call.Callee.ID) + 1 + len(call.Callee.Prop) + 2
	}
	at, end := call.At, call.At+syntax.Pos(n)
	if result == nil {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns nothing; a value needs a result", e.Name, pd.Name, what), "")
		return
	}
	if pd == nil || pd == anyProp || pd == lenProp {
		return
	}
	if result.Kind == syntax.TypeScalar && result.Name == "any" {
		return
	}
	if pd.Type == TypeID {
		v.add(at, end, fmt.Sprintf("%s.%s cannot come from a call: an id names a node once", e.Name, pd.Name), "")
		return
	}
	if pd.Type == TypeBool {
		if ft, ok := TypeOf(result); ok && ft == TypeBool {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns %s, not bool; compare it, as %s(...) == ...",
				e.Name, pd.Name, what, result.String(), what), "")
		return
	}
	if pd.Type == TypeList {
		if result.Kind == syntax.TypeSlice && listSliceFits(*result, pd.Elem) {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns %s, not a list of %s", e.Name, pd.Name, what, result.String(), pd.Elem), "")
		return
	}
	ft, known := TypeOf(result)
	if known && typesFit(ft, pd.Type) {
		return
	}
	v.add(at, end,
		fmt.Sprintf("%s.%s: %s returns %s, not %s", e.Name, pd.Name, what, result.String(), typeName(pd.Type)), "")
}

// checkBuiltin validates a call in a value position: the name is a builtin, the
// argument count fits, and each argument can be a value. len and cap accept a
// list, which no other value position does. A function a setup block declares is
// accepted too; its body and arguments are the interpreter's concern.
func (v *validator) checkBuiltin(e *syntax.Element, call *syntax.Call) {
	at := call.At
	end := at + syntax.Pos(len(call.Name)+2)
	if sig, ok := v.setupFuncs[call.Name]; ok {
		v.checkSetupArgs(call, sig, at)
		for _, a := range call.Args {
			v.checkRefs(e, anyProp, a)
		}
		return
	}
	sig, ok := builtinSigs[call.Name]
	if !ok {
		names := make([]string, 0, len(builtinSigs))
		for n := range builtinSigs {
			names = append(names, n+"(…)")
		}
		sort.Strings(names)
		v.add(at, end,
			fmt.Sprintf("%s.%s: %q is not a builtin; a value can call %s", e.Name, condName(call), call.Name, strings.Join(names, ", ")),
			syntax.Suggest(call.Name, builtinNames()))
		return
	}
	if len(call.Args) < sig.min || (sig.max >= 0 && len(call.Args) > sig.max) {
		want := fmt.Sprintf("%d", sig.min)
		if sig.max < 0 {
			want = fmt.Sprintf("at least %d", sig.min)
		} else if sig.max != sig.min {
			want = fmt.Sprintf("%d to %d", sig.min, sig.max)
		}
		v.add(at, end, fmt.Sprintf("%s.%s: %s takes %s argument(s), got %d", e.Name, condName(call), call.Name, want, len(call.Args)), "")
		return
	}
	argProp := anyProp
	if call.Name == "len" || call.Name == "cap" {
		argProp = lenProp
	}
	for _, a := range call.Args {
		v.checkRefs(e, argProp, a)
	}
}

// InlineDiagnostics type-checks each inline function body in the setup
// environment of its file. The body's captures become parameters of a wrapper,
// so go/types can see lang.Code or a store handler call with a wrong arity.
func InlineDiagnostics(f *syntax.File) syntax.Diagnostics {
	if f == nil {
		return nil
	}
	var out syntax.Diagnostics
	seen := map[string]bool{}
	ids := inlineIDs(f)
	for _, lit := range syntax.FuncLits(f) {
		if lit == nil || lit.Src == "" {
			continue
		}
		var st *syntax.Setup
		for i := range f.Setups {
			if f.Setups[i].Src == lit.Src {
				st = &f.Setups[i]
				break
			}
		}
		if st == nil {
			// A file with inline handlers but no setup block still gets a
			// synthetic setup at runtime; type-check the body the same way.
			st = &syntax.Setup{Src: lit.Src, Props: lit.Props}
		}
		var params []string
		used := map[string]bool{}
		add := func(name string, t syntax.Type) {
			if name == "" || name == "_" || used[name] {
				return
			}
			used[name] = true
			params = append(params, name+" "+t.String())
		}
		for _, c := range lit.Captures {
			add(c.Name, c.Type)
		}
		for _, p := range lit.Params {
			add(p.Name, p.Type)
		}
		prefix := "\nfunc goiInline(" + strings.Join(params, ", ") + ")"
		if lit.Result != nil {
			prefix += " " + lit.Result.String()
		}
		prefix += " {\n"
		code := st.Code + prefix + lit.Body + "\n}"
		var stores []syntax.DataStore
		for _, store := range f.Stores {
			if store.Global || store.Src == st.Src {
				stores = append(stores, store)
			}
		}
		a := gosetup.AnalyzeWithStores(code, stores, f.Shapes, st.Props)
		bodyStart := len(st.Code) + len(prefix)
		for _, item := range a.Diagnostics() {
			if item.Offset < bodyStart || item.Offset > bodyStart+len(lit.Body) {
				continue
			}
			if isInlineKnownName(item.Msg, ids) {
				continue
			}
			pos := lit.BodyAt + syntax.Pos(item.Offset-bodyStart)
			key := fmt.Sprintf("%s:%d:%s", lit.Src, pos, item.Msg)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, syntax.Diagnostic{Src: lit.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	return out
}

// isInlineKnownName drops the undefined-name errors for element ids and
// window, which the setup analyzer does not declare but the runtime does.
func isInlineKnownName(msg string, ids map[string]bool) bool {
	for _, prefix := range []string{"undefined: ", "undefined selector: "} {
		if strings.HasPrefix(msg, prefix) {
			name := strings.TrimPrefix(msg, prefix)
			if name == "window" || name == "router" || ids[name] {
				return true
			}
		}
	}
	return false
}

// inlineIDs lists the element ids in the design, for the analyzer's placeholders.
func inlineIDs(f *syntax.File) map[string]bool {
	out := map[string]bool{}
	if f == nil || f.Root == nil {
		return out
	}
	syntax.WalkElements(f.Root, func(e *syntax.Element) {
		for _, p := range e.Props() {
			if p.Name != "id" {
				continue
			}
			if txt, ok := literalText(p.Value); ok {
				out[txt] = true
			}
		}
	})
	return out
}

func SetupDiagnostics(f *syntax.File) syntax.Diagnostics {
	if f == nil || len(f.Setups) == 0 {
		return nil
	}
	const prefix = "package setup\n"
	var out syntax.Diagnostics
	for _, st := range f.Setups {
		_, err := parser.ParseFile(token.NewFileSet(), "_.go", prefix+st.Code, parser.AllErrors)
		if err == nil {
			continue
		}
		list, ok := err.(scanner.ErrorList)
		if !ok {
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: st.Body, End: st.Body + 1, Message: err.Error()})
			continue
		}
		starts := setupLineStarts(st.Code)
		for _, item := range list {
			// go/parser sees `package setup` as line 1, so the body's first
			// line is line 2. Column is already a byte offset within that line.
			line := item.Pos.Line - 2
			if line < 0 {
				line = 0
			}
			base := 0
			if line < len(starts) {
				base = starts[line]
			}
			off := base + item.Pos.Column - 1
			pos := st.Body + syntax.Pos(off)
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	// A lifecycle hook with the wrong signature, a generic declaration or a
	// name that collides with the generated program is rejected before it can
	// fall back to an interpreter that hides the mistake.
	for _, st := range f.Setups {
		for _, item := range gosetup.CheckSetup(st.Code, f.Shapes) {
			pos := st.Body + syntax.Pos(item.Offset)
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	// Type-check the body with the compiler's own checker. It knows the
	// standard library, which is what a setup block may import.
	for _, st := range f.Setups {
		for _, item := range gosetup.AnalyzeWithStores(st.Code, visibleStores(f, st.Src), f.Shapes, st.Props).Diagnostics() {
			pos := st.Body + syntax.Pos(item.Offset)
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	return out
}

// setupLineStarts returns the byte offset of each line in a setup body.
func setupLineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// setupSig is what the checker knows about one setup function: its declared
// result type and the number of arguments a call takes. max is -1 for a
// variadic function, where min is the fixed part.
type setupSig struct {
	result   *syntax.Type
	args     []syntax.Field
	min, max int
}

// setupDecls collects the top-level functions and values a file's setup blocks
// declare. A broken block is reported by the interpreter at load; validation
// only needs the names it can read.
func setupDecls(f *syntax.File) (funcs map[string]setupSig, values map[string]*syntax.Type) {
	if f == nil || len(f.Setups) == 0 {
		return nil, nil
	}
	funcs, values = map[string]setupSig{}, map[string]*syntax.Type{}
	for _, st := range f.Setups {
		pf, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+st.Code, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		funcTypes := map[string]*syntax.Type{}
		// Functions first, so `var f = picked` can take picked's type.
		for _, d := range pf.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			var result *syntax.Type
			if fn.Type.Results != nil && len(fn.Type.Results.List) == 1 {
				result = goSetupType(fn.Type.Results.List[0].Type)
			}
			fixed, variadic := 0, false
			if fn.Type.Params != nil {
				for _, field := range fn.Type.Params.List {
					if _, ok := field.Type.(*ast.Ellipsis); ok {
						variadic = true
						continue
					}
					n := len(field.Names)
					if n == 0 {
						n = 1
					}
					fixed += n
				}
			}
			ft := goSetupFuncType(fn.Type)
			if ft == nil {
				ft = &syntax.Type{Kind: syntax.TypeFunc}
			}
			sig := setupSig{result: result, args: ft.Args, min: fixed, max: fixed}
			if variadic {
				sig.max = -1
			}
			funcs[fn.Name.Name] = sig
			funcTypes[fn.Name.Name] = ft
		}
		for _, d := range pf.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				typ := goSetupType(vs.Type)
				if typ == nil && len(vs.Values) == 1 {
					switch v := vs.Values[0].(type) {
					case *ast.FuncLit:
						typ = goSetupFuncType(v.Type)
					case *ast.Ident:
						typ = funcTypes[v.Name]
						if typ == nil {
							if prev := values[v.Name]; prev != nil && prev.Kind == syntax.TypeFunc {
								typ = prev
							}
						}
					default:
						typ = goSetupValueType(vs.Values)
					}
				}
				for _, name := range vs.Names {
					values[name.Name] = typ
					if typ != nil && typ.Kind == syntax.TypeFunc {
						funcs[name.Name] = sigOfType(typ)
					}
				}
			}
		}
	}
	return funcs, values
}

// sigOfType turns a function type into the call signature setupDecls records.
func sigOfType(t *syntax.Type) setupSig {
	fixed := 0
	variadic := false
	for _, a := range t.Args {
		if a.Type.Variadic {
			variadic = true
			continue
		}
		fixed++
	}
	sig := setupSig{result: t.Result, args: t.Args, min: fixed, max: fixed}
	if variadic {
		sig.max = -1
	}
	return sig
}

// goSetupFuncType converts a Go func type to the design's type form, which is
// what makes a function-valued setup variable callable from a design.
func goSetupFuncType(t *ast.FuncType) *syntax.Type {
	if t == nil {
		return nil
	}
	out := &syntax.Type{Kind: syntax.TypeFunc}
	if t.Params != nil {
		for _, field := range t.Params.List {
			typ := goSetupType(field.Type)
			if ell, ok := field.Type.(*ast.Ellipsis); ok {
				typ = goSetupType(ell.Elt)
				if typ != nil {
					typ.Variadic = true
				}
			}
			if typ == nil {
				return nil
			}
			n := len(field.Names)
			if n == 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				name := ""
				if i < len(field.Names) {
					name = field.Names[i].Name
				}
				out.Args = append(out.Args, syntax.Field{Name: name, Type: *typ})
			}
		}
	}
	if t.Results != nil && len(t.Results.List) == 1 {
		out.Result = goSetupType(t.Results.List[0].Type)
	}
	return out
}

// condName names the property a call was found in, for a diagnostic.
func condName(call *syntax.Call) string {
	if call.Name == "" {
		return "value"
	}
	return call.Name
}

// builtinNames lists the builtins, for suggestions.
func builtinNames() []string {
	out := make([]string, 0, len(builtinSigs))
	for n := range builtinSigs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// goSetupType turns a Go type expression in a setup declaration into the
// design's type shape, so a block condition or a loop range can be checked
// without running the interpreter. nil means "not known here".
func goSetupType(e ast.Expr) *syntax.Type {
	switch x := e.(type) {
	case *ast.Ident:
		return &syntax.Type{Kind: syntax.TypeScalar, Name: x.Name}
	case *ast.ArrayType:
		elem := goSetupType(x.Elt)
		if elem == nil {
			return nil
		}
		return &syntax.Type{Kind: syntax.TypeSlice, Elem: elem}
	case *ast.MapType:
		key, ok := x.Key.(*ast.Ident)
		if !ok {
			return nil
		}
		elem := goSetupType(x.Value)
		if elem == nil {
			return nil
		}
		return &syntax.Type{Kind: syntax.TypeMap, Name: key.Name, Elem: elem}
	case *ast.FuncType:
		return goSetupFuncType(x)
	}
	return nil
}

// goSetupValueType infers the type of a setup value from its initializer when
// it has no written type: the common `var ready = true` or `var items =
// []string{}` forms.
func goSetupValueType(values []ast.Expr) *syntax.Type {
	if len(values) == 0 {
		return nil
	}
	switch x := values[0].(type) {
	case *ast.BasicLit:
		switch x.Kind {
		case token.STRING:
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "string"}
		case token.INT:
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "int"}
		case token.FLOAT:
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "float64"}
		}
	case *ast.Ident:
		if x.Name == "true" || x.Name == "false" {
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "bool"}
		}
	case *ast.CompositeLit:
		return goSetupType(x.Type)
	}
	return nil
}
