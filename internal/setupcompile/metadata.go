package setupcompile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
)

// NativeMetadata returns the declaration names and hook presence setupnative
// needs, so the release bundle can omit the setup Go source.
func NativeMetadata(code string) (values, funcs []string, hooks bool) {
	if strings.TrimSpace(code) == "" {
		return nil, nil, false
	}
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, 0)
	if err != nil || f == nil {
		return nil, nil, false
	}
	valueSet := map[string]bool{}
	funcSet := map[string]bool{}
	var decls []*ast.GenDecl
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			if x.Recv != nil {
				continue
			}
			switch x.Name.Name {
			case "onBeforeMount", "onMount", "onUnmount":
				hooks = true
				continue
			}
			funcSet[x.Name.Name] = true
		case *ast.GenDecl:
			if x.Tok == token.VAR {
				decls = append(decls, x)
			}
			switch x.Tok {
			case token.VAR, token.CONST, token.TYPE:
			default:
				continue
			}
			for _, spec := range x.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for _, n := range s.Names {
						valueSet[n.Name] = true
					}
				case *ast.TypeSpec:
					valueSet[s.Name.Name] = true
				}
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
				for i, name := range vs.Names {
					if funcValueAt(vs, i, func(n string) bool { return funcSet[n] }) {
						funcSet[name.Name] = true
					}
				}
			}
		}
	}
	values = make([]string, 0, len(valueSet))
	for name := range valueSet {
		values = append(values, name)
	}
	sort.Strings(values)
	funcs = make([]string, 0, len(funcSet))
	for name := range funcSet {
		funcs = append(funcs, name)
	}
	sort.Strings(funcs)
	return values, funcs, hooks
}

// funcValueAt reports whether the i-th declared name in a var spec holds a
// function. A multi-name spec maps its initializers positionally, so one
// function initializer does not mark its scalar siblings.
func funcValueAt(vs *ast.ValueSpec, i int, isFunc func(string) bool) bool {
	if _, ok := vs.Type.(*ast.FuncType); ok {
		return true
	}
	if len(vs.Values) != len(vs.Names) || i >= len(vs.Values) {
		return false
	}
	switch x := vs.Values[i].(type) {
	case *ast.FuncLit:
		return true
	case *ast.Ident:
		return isFunc(x.Name)
	}
	return false
}
