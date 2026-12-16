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
				funcValue := false
				if _, ok := vs.Type.(*ast.FuncType); ok {
					funcValue = true
				}
				for _, v := range vs.Values {
					switch id := v.(type) {
					case *ast.FuncLit:
						funcValue = true
					case *ast.Ident:
						if funcSet[id.Name] {
							funcValue = true
						}
					}
				}
				if funcValue {
					for _, name := range vs.Names {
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
