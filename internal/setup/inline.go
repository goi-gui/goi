package setup

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/setupcompile"
	"github.com/goi-gui/goi/internal/syntax"
)

// inlineSource generates the top-level factory a fallback interpreter uses for
// inline handlers. The setup program path generates the same factory inside
// goiNewSetup; here the setup declarations are package globals, so the factory
// can live beside them.
func inlineSource(st syntax.Setup, body string, stores []syntax.DataStore, shapes []syntax.DataShape, inlines []*syntax.FuncLit, ids []string) (string, map[string]int, error) {
	var captureTypes []syntax.Type
	for _, lit := range inlines {
		for _, c := range lit.Captures {
			captureTypes = append(captureTypes, c.Type)
		}
	}
	known, _ := declaredNames(body)
	convDecl, convExprs := gosetup.ConvAllKnown(shapes, captureTypes, known, "goisetup")
	taken := map[string]bool{}
	for name := range known {
		taken[name] = true
	}
	for _, name := range []string{"goiInline", "goiIndex", "goiCap", "goiPropsArg"} {
		taken[name] = true
	}
	var b strings.Builder
	if convDecl != "" {
		b.WriteString(convDecl)
		b.WriteString("\n")
	}
	setupcompile.WriteNodeProxies(&b, "goisetup")
	setupcompile.WriteProxyVars(&b, taken, "")
	for _, id := range ids {
		if !taken[id] && !setupcompile.GeneratedLocal(id) && setupcompile.IsGoName(id) {
			fmt.Fprintf(&b, "var %s = goiNode(%q)\n", id, id)
		}
	}
	b.WriteString("func goiInline(goiIndex int, goiCap []any, goiPropsArg map[string]any) (any, error) {\n")
	b.WriteString("_ = goiCap\n_ = goiPropsArg\nswitch goiIndex {\n")
	index := make(map[string]int, len(inlines))
	convIndex := 0
	for i, lit := range inlines {
		index[syntax.FuncLitKey(lit)] = i
		fmt.Fprintf(&b, "case %d:\n", i)
		for j, c := range lit.Captures {
			fmt.Fprintf(&b, "goiV := goiCap[%d]\n%s := %s\n_ = %s\n", j, c.Name, convExprs[convIndex], c.Name)
			convIndex++
		}
		if len(st.Props) > 0 {
			b.WriteString("if goiPropsArg != nil { goiSetProps(goiPropsArg) }\n")
		}
		sig := gosetup.FuncSignature(lit.Params, lit.Result, shapes)
		fmt.Fprintf(&b, "return %s {\n%s\n}, nil\n", sig, lit.Body)
	}
	b.WriteString("}\nreturn nil, nil\n}\n")
	return b.String(), index, nil
}

// Inline compiles one inline handler in this fallback interpreter. The
// generated factory closes over the file's setup state; captures are converted
// from the loop row that fired it.
func (s *Scope) Inline(lit *syntax.FuncLit, captures []any, props map[string]any) (any, error) {
	if s == nil || !s.inline.IsValid() || lit == nil {
		return nil, errors.New("setup inline functions are not available in this file")
	}
	idx, ok := s.inlineIndex[syntax.FuncLitKey(lit)]
	if !ok {
		return nil, fmt.Errorf("%s: inline function was not compiled", lit.Src)
	}
	s.syncProps()
	if s.setProps.IsValid() && props != nil {
		s.setProps.Call([]reflect.Value{reflect.ValueOf(inlinePropMap(props))})
	}
	if err := s.syncStore(); err != nil {
		return nil, err
	}
	out := s.inline.Call([]reflect.Value{reflect.ValueOf(idx), reflect.ValueOf(captures), reflect.ValueOf(inlinePropMap(props))})
	if len(out) != 2 {
		return nil, fmt.Errorf("%s: inline factory returned no result", "setup")
	}
	if !out[1].IsNil() {
		return nil, out[1].Interface().(error)
	}
	if !out[0].IsValid() || !out[0].CanInterface() {
		return nil, fmt.Errorf("%s: inline function is empty", "setup")
	}
	fn := out[0]
	if s.hasStore && fn.Kind() == reflect.Func {
		inner := fn
		fn = reflect.MakeFunc(inner.Type(), func(args []reflect.Value) []reflect.Value {
			defer s.flushLocal()
			return inner.Call(args)
		})
	}
	return fn.Interface(), nil
}
