package gosetup

import (
	"go/ast"
	"go/parser"
	"go/token"

	"github.com/goi-gui/goi/internal/syntax"
)

// SetupFuncTypes returns the declared signature of every setup function and of
// every setup variable that holds one. The asset loader uses it to check a
// handler prop against the function the instance passes.
func SetupFuncTypes(code string) map[string]*syntax.Type {
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, parser.SkipObjectResolution)
	if err != nil || f == nil {
		return nil
	}
	out := map[string]*syntax.Type{}
	var vars []*ast.ValueSpec
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && !IsLifecycle(d.Name.Name) {
				out[d.Name.Name] = astFuncType(d.Type)
			}
		case *ast.GenDecl:
			if d.Tok == token.VAR {
				for _, spec := range d.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						vars = append(vars, vs)
					}
				}
			}
		}
	}
	// Two passes let `var f = g` follow a g declared later.
	for pass := 0; pass < 2; pass++ {
		for _, vs := range vars {
			for i, n := range vs.Names {
				var typ *syntax.Type
				if vs.Type != nil {
					typ = astType(vs.Type)
				} else if len(vs.Values) == len(vs.Names) {
					switch x := vs.Values[i].(type) {
					case *ast.FuncLit:
						typ = astFuncType(x.Type)
					case *ast.Ident:
						typ = out[x.Name]
					}
				} else if len(vs.Values) == 1 && len(vs.Names) == 1 {
					switch x := vs.Values[0].(type) {
					case *ast.FuncLit:
						typ = astFuncType(x.Type)
					case *ast.Ident:
						typ = out[x.Name]
					}
				}
				if typ == nil || typ.Kind != syntax.TypeFunc {
					continue
				}
				out[n.Name] = typ
			}
		}
	}
	return out
}

func astFuncType(t *ast.FuncType) *syntax.Type {
	if t == nil {
		return nil
	}
	out := &syntax.Type{Kind: syntax.TypeFunc}
	if t.Params != nil {
		for _, field := range t.Params.List {
			typ := astType(field.Type)
			if ell, ok := field.Type.(*ast.Ellipsis); ok {
				typ = astType(ell.Elt)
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
		out.Result = astType(t.Results.List[0].Type)
	}
	return out
}

func astType(e ast.Expr) *syntax.Type {
	switch x := e.(type) {
	case *ast.Ident:
		return &syntax.Type{Kind: syntax.TypeScalar, Name: x.Name}
	case *ast.ArrayType:
		elem := astType(x.Elt)
		if elem == nil {
			return nil
		}
		return &syntax.Type{Kind: syntax.TypeSlice, Elem: elem}
	case *ast.MapType:
		key, ok := x.Key.(*ast.Ident)
		if !ok {
			return nil
		}
		elem := astType(x.Value)
		if elem == nil {
			return nil
		}
		return &syntax.Type{Kind: syntax.TypeMap, Name: key.Name, Elem: elem}
	case *ast.FuncType:
		return astFuncType(x)
	}
	return nil
}
