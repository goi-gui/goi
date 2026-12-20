package gosetup

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/goi-gui/goi/internal/syntax"
)

// IsLifecycle reports a framework hook name, which setup never exposes as a
// design function and which must take no parameters and return nothing.
func IsLifecycle(name string) bool {
	return name == "onBeforeMount" || name == "onMount" || name == "onUnmount"
}

// setupReserved are names the generated setup program uses for its own
// declarations. A setup name that shadows one makes the fast path impossible
// and used to fall back silently, which is why this is a diagnostic now.
var setupReserved = map[string]bool{
	"value": true, "call": true, "store": true, "props": true,
	"goiSetup": true, "goiNewSetup": true, "goiGet": true, "goiName": true,
	"goiArgs": true, "goiArg": true, "goiRest": true, "goiMount": true,
	"goiUnmount": true, "goiBeforeMount": true, "goiFlush": true, "goiSetProps": true, "goiStore": true, "goiSync": true,
	"goiVarargs": true, "goiVar": true, "goiResult": true,
	"goiInline": true, "goiIndex": true, "goiCap": true, "goiPropsArg": true,
	"effect": true, "setProps": true, "syncProps": true, "syncStore": true,
	"flush": true, "flushLocal": true, "rawCall": true, "setupCall": true, "inline": true,
	"goiProps": true, "goiNode": true, "goiWindow": true, "goiRouter": true, "goiBridge": true,
	"GoiNewSetup": true, "goiCurrentProps": true, "goiCurrentStore": true,
	"goiCurrentMethods": true, "goiMethods": true, "goiSyncStore": true,
}

// CheckSetup reports declarations the design cannot express: a lifecycle hook
// with a signature the framework cannot call, a generic function the Yaegi
// release does not run, or a name the generated setup program or a declared
// shape reserves.
func CheckSetup(code string, shapes []syntax.DataShape) []Diagnostic {
	const prefix = "package setup\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "_.go", prefix+code, parser.SkipObjectResolution)
	if err != nil || f == nil {
		return nil // the syntax diagnostic covers this
	}
	offset := func(p token.Pos) int {
		return fset.Position(p).Offset - len(prefix)
	}
	reserved := map[string]bool{}
	for name := range setupReserved {
		reserved[name] = true
	}
	for _, sh := range shapes {
		reserved[sh.Name] = true
	}
	var out []Diagnostic
	add := func(p token.Pos, format string, args ...any) {
		out = append(out, Diagnostic{Offset: offset(p), Msg: fmt.Sprintf(format, args...)})
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil {
				continue
			}
			name := d.Name.Name
			if reserved[name] || generatedPrefix(name) {
				add(d.Name.Pos(), "setup name %s collides with the generated program", name)
			}
			if IsLifecycle(name) {
				if (d.Type.Params != nil && len(d.Type.Params.List) > 0) ||
					(d.Type.Results != nil && len(d.Type.Results.List) > 0) {
					add(d.Name.Pos(), "setup %s must take no parameters and return nothing", name)
				}
			}
			if d.Type.TypeParams != nil && len(d.Type.TypeParams.List) > 0 {
				add(d.Name.Pos(), "setup function %s is generic; the interpreter does not run generic setup functions", name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if reserved[n.Name] || generatedPrefix(n.Name) {
							add(n.Pos(), "setup name %s collides with the generated program", n.Name)
						}
					}
				case *ast.TypeSpec:
					if reserved[s.Name.Name] || generatedPrefix(s.Name.Name) {
						add(s.Name.Pos(), "setup name %s collides with the generated program", s.Name.Name)
					}
					if s.TypeParams != nil && len(s.TypeParams.List) > 0 {
						add(s.Name.Pos(), "setup type %s is generic; the interpreter does not run generic setup code", s.Name.Name)
					}
				}
			}
		}
	}
	out = append(out, checkEffects(f, add)...)
	return out
}

// checkEffects reports the ways an effect call can be wrong: no dependency, a
// dependency that is not an address, and a call outside onMount. The generated
// program defines effect, so a design function of that name is already a
// collision; these are the calls.
func checkEffects(f *ast.File, add func(token.Pos, string, ...any)) []Diagnostic {
	var out []Diagnostic
	report := func(p token.Pos, format string, args ...any) {
		add(p, format, args...)
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		inMount := fn.Recv == nil && fn.Name.Name == "onMount"
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok || id.Name != "effect" {
				return true
			}
			if !inMount {
				report(call.Pos(), "effect must be called from onMount")
			}
			if len(call.Args) < 2 {
				report(call.Pos(), "effect needs a callback and at least one dependency, written as &name")
				return true
			}
			for _, arg := range call.Args[1:] {
				un, ok := arg.(*ast.UnaryExpr)
				if ok && un.Op == token.AND {
					continue
				}
				report(arg.Pos(), "effect dependencies are addresses: write &name")
			}
			return true
		})
	}
	return out
}

// generatedPrefix catches the numbered helpers the store generator writes for
// shape conversions, which a setup declaration could otherwise shadow.
func generatedPrefix(name string) bool {
	return strings.HasPrefix(name, "goiConv") || strings.HasPrefix(name, "goiBack")
}
