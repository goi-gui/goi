package schema

import (
	"fmt"

	"github.com/goi-gui/goi/internal/syntax"
)

// intType is the type of a slice index, which is Go's int.
func intType() *syntax.Type {
	return &syntax.Type{Kind: syntax.TypeScalar, Name: "int"}
}

// keyTypeOf is the type of the first loop variable for a ranged value: the key's
// own type for a map, an int for a slice, Go's rule.
func keyTypeOf(t *syntax.Type) *syntax.Type {
	if t != nil && t.Kind == syntax.TypeMap {
		return &syntax.Type{Kind: syntax.TypeScalar, Name: t.Name}
	}
	return intType()
}

// valueTypeOf is the type of the second loop variable: a scalar, a nested
// slice, or the value of a map. A row is a shape, not a type.
func valueTypeOf(t *syntax.Type, f *syntax.File) *syntax.Type {
	if t == nil || t.Elem == nil {
		return nil
	}
	if t.Elem.Kind == syntax.TypeScalar && f.Shape(t.Elem.Name) != nil {
		return nil // a row: its fields are what a design reads
	}
	return t.Elem
}

// reservedValueName reports a name a reference reads as a namespace, so a loop
// variable cannot take it.
func reservedValueName(name string) bool {
	switch name {
	case "app", "window", "theme", "customColor", "store", "props", "parent":
		return true
	}
	return false
}

// callReturnType is the declared result of a setup function or a store/props
// handler call, so a loop can walk a list it returns.
func (v *validator) callReturnType(call *syntax.Call) (*syntax.Type, bool) {
	if call.Callee == nil {
		if sig, ok := v.setupFuncs[call.Name]; ok && sig.result != nil {
			return sig.result, true
		}
		return nil, false
	}
	switch call.Callee.ID {
	case "setup":
		if sig, ok := v.setupFuncs[call.Callee.Prop]; ok && sig.result != nil {
			return sig.result, true
		}
	case "store":
		if len(call.Callee.Path) != 1 {
			return nil, false
		}
		if st := v.file.Store(call.Callee.Prop); st != nil {
			if f := st.Field(call.Callee.Path[0]); f != nil && f.Type.Kind == syntax.TypeFunc && f.Type.Result != nil {
				return f.Type.Result, true
			}
		}
	case "props":
		if pr := v.file.Prop(call.Callee.Prop); pr != nil && pr.Type.Kind == syntax.TypeFunc && pr.Type.Result != nil {
			return pr.Type.Result, true
		}
	}
	return nil, false
}

// rangeTypesOf is what a range over a declared type yields: an int key and a
// value for a list, the key's type and a value for a map, or an int key for a
// number.
func (v *validator) rangeTypesOf(t *syntax.Type) (keyType, valType *syntax.Type, keyShape, valShape *syntax.DataShape, ok bool) {
	if t == nil {
		return nil, nil, nil, nil, false
	}
	switch t.Kind {
	case syntax.TypeSlice:
		return intType(), valueTypeOf(t, v.file), nil, shapeFor(t.Elem, v.file), true
	case syntax.TypeMap:
		return &syntax.Type{Kind: syntax.TypeScalar, Name: t.Name}, valueTypeOf(t, v.file), nil, shapeFor(t.Elem, v.file), true
	case syntax.TypeScalar:
		if isNumericType(t.Name) {
			return intType(), nil, nil, nil, true
		}
	}
	return nil, nil, nil, nil, false
}

// checkForRange resolves `range X` and returns what the loop variables hold: a
// shape for a row, a type for a scalar, and an int key for a slice or the key's
// type for a map, Go's rule. A number range gives an int key and no value.
func (v *validator) checkForRange(blk *syntax.Block) (keyShape, valShape *syntax.DataShape, keyType, valType *syntax.Type) {
	at, end := blk.RangeAt, blk.RangeAt+1
	if blk.Range != nil {
		end = blk.RangeAt + syntax.Pos(len(edgeOf(blk.Range)))
	}
	ref, ok := blk.Range.(*syntax.Ref)
	if !ok {
		switch x := blk.Range.(type) {
		case *syntax.Ident:
			if t, ok := v.setupValues[x.Val]; ok {
				if t == nil {
					return nil, nil, intType(), nil // a setup value whose type is not known here
				}
				switch t.Kind {
				case syntax.TypeSlice, syntax.TypeMap:
					return nil, shapeFor(t.Elem, v.file), keyTypeOf(t), valueTypeOf(t, v.file)
				case syntax.TypeScalar:
					switch t.Name {
					case "int", "int8", "int16", "int32", "int64",
						"uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "byte", "rune":
						return nil, nil, intType(), nil
					}
				}
				v.add(at, end, fmt.Sprintf("cannot range over %s: it is %s, not a slice, a map or a number",
					x.Val, t.String()), "")
				return nil, nil, nil, nil
			}
			if v.lookupLoopType(x.Val) != nil || v.lookupLoopVar(x.Val) != nil {
				return nil, nil, intType(), nil // `range imageList`
			}
		case *syntax.Number, *syntax.Binary:
			return nil, nil, intType(), nil // `for i := range 5`
		case *syntax.Call:
			if x.Name == "len" || x.Name == "cap" {
				return nil, nil, intType(), nil // `for i := range len(store.Auth.rows)`
			}
			if t, ok := v.callReturnType(x); ok {
				if kt, vt, ks, vs, ok := v.rangeTypesOf(t); ok {
					return ks, vs, kt, vt
				}
			}
		}
		v.add(at, end, "a for loop ranges over a list, a map or a number", "")
		return nil, nil, nil, nil
	}
	var typ *syntax.Type
	path := ref.Path
	switch ref.ID {
	case "store":
		src := ref.Src
		if src == "" {
			src = blk.Src
		}
		st := v.storeFor(ref.Prop, src)
		if st == nil {
			if known := v.file.Store(ref.Prop); known != nil {
				v.add(at, end, fmt.Sprintf("store %q is local to %s; declare it in a .store.goi file to use it here", ref.Prop, known.Src), "")
			} else {
				v.add(at, end, fmt.Sprintf("no store %q", ref.Prop),
					syntax.Suggest(ref.Prop, v.storeNames(src)))
			}
			return nil, nil, nil, nil
		}
		if len(ref.Path) == 0 {
			v.add(at, end, "a store is not a value; read store.Name.field", "")
			return nil, nil, nil, nil
		}
		field := st.Field(ref.Path[0])
		if field == nil {
			v.add(at, end, fmt.Sprintf("store %s has no field %q", st.Name, ref.Path[0]),
				syntax.Suggest(ref.Path[0], storeFieldNames(st)))
			return nil, nil, nil, nil
		}
		typ = &field.Type
		path = ref.Path[1:]
	case "props":
		pr := v.file.Prop(ref.Prop)
		if pr == nil {
			v.add(at, end, fmt.Sprintf("no prop %q", ref.Prop),
				syntax.Suggest(ref.Prop, declaredPropNames(v.file)))
			return nil, nil, nil, nil
		}
		typ = &pr.Type
	default:
		if sh := v.lookupLoopVar(ref.ID); sh != nil {
			for i := range sh.Fields {
				if sh.Fields[i].Name != ref.Prop {
					continue
				}
				typ = &sh.Fields[i].Type
				break
			}
		}
	}
	if typ == nil {
		v.add(at, end, fmt.Sprintf("cannot range over %s", ref.Text()), "")
		return nil, nil, nil, nil
	}
	if len(path) > 0 {
		field, sh, missing := resolveFieldPath(v.file, typ, path)
		if field == nil {
			v.add(at, end, pathDiagnostic(ref, typ, sh, missing), pathSuggestion(sh, missing))
			return nil, nil, nil, nil
		}
		typ = &field.Type
	}
	if typ.Kind == syntax.TypeScalar && isNumericType(typ.Name) {
		return nil, nil, intType(), nil // `for i := range store.Auth.count`
	}
	if typ.Kind != syntax.TypeSlice && typ.Kind != syntax.TypeMap {
		v.add(at, end, fmt.Sprintf("cannot range over %s: it is %s, not a slice, a map or a number",
			ref.Text(), typ.String()), "")
		return nil, nil, nil, nil
	}
	return nil, shapeFor(typ.Elem, v.file), keyTypeOf(typ), valueTypeOf(typ, v.file)
}

// shapeFor resolves a type to the declared shape it names, or nil.
func shapeFor(t *syntax.Type, f *syntax.File) *syntax.DataShape {
	if t == nil || t.Kind != syntax.TypeScalar {
		return nil
	}
	return f.Shape(t.Name)
}

// resolveFieldPath walks the fields a reference names after its first one,
// returning the field it ends on. A nil field also returns the shape and the
// name it did not have, so the caller can suggest the real ones.
func resolveFieldPath(f *syntax.File, t *syntax.Type, path []string) (field *syntax.DataField, sh *syntax.DataShape, missing string) {
	for _, name := range path {
		sh = shapeFor(t, f)
		if sh == nil {
			return nil, nil, name
		}
		field = nil
		for i := range sh.Fields {
			if sh.Fields[i].Name == name {
				field = &sh.Fields[i]
				break
			}
		}
		if field == nil {
			return nil, sh, name
		}
		t = &field.Type
	}
	return field, nil, ""
}

// fieldNames lists a shape's fields, for a "did you mean" hint.
func fieldNames(sh *syntax.DataShape) []string {
	if sh == nil {
		return nil
	}
	out := make([]string, len(sh.Fields))
	for i := range sh.Fields {
		out[i] = sh.Fields[i].Name
	}
	return out
}

// pathDiagnostic explains the first field of a nested reference that did not
// resolve.
func pathDiagnostic(ref *syntax.Ref, t *syntax.Type, sh *syntax.DataShape, missing string) string {
	if sh == nil {
		return fmt.Sprintf("%s has no field %q: it is %s, not a declared type", ref.Text(), missing, t.String())
	}
	return fmt.Sprintf("%s has no field %q", ref.Text(), missing)
}

func pathSuggestion(sh *syntax.DataShape, missing string) string {
	return syntax.Suggest(missing, fieldNames(sh))
}

// edgeOf returns a short text for a value, so a diagnostic can cover it.
func edgeOf(val syntax.Value) string {
	return fmt.Sprintf("%v", val.Kind())
}

// checkCond accepts the value types that can produce a bool. A bare identifier
// or a string is a value, not a condition, and would silently never be true.
func (v *validator) checkCond(br syntax.Branch) {
	switch x := br.Cond.(type) {
	case *syntax.Bool, *syntax.Unary, *syntax.Binary, *syntax.Ternary, *syntax.Ref, *syntax.Call:
	case *syntax.Ident:
		// A setup variable is typed by the interpreter; a known non-bool is
		// never true, so reject it here. An unknown initializer is left to Go.
		if t, ok := v.setupValues[x.Val]; ok {
			if t == nil || (t.Kind == syntax.TypeScalar && t.Name == "bool") {
				return
			}
			v.add(br.Cond.Pos(), br.Cond.Pos()+1,
				fmt.Sprintf("an if condition must be a bool: %s is %s", x.Val, t.String()), "")
			return
		}
		if t := v.lookupLoopType(x.Val); t != nil {
			if t.Kind == syntax.TypeScalar && t.Name == "bool" {
				return
			}
			v.add(br.Cond.Pos(), br.Cond.Pos()+1,
				fmt.Sprintf("an if condition must be a bool: %s is %s", x.Val, t.String()), "")
			return
		}
		v.add(br.Cond.Pos(), br.Cond.Pos()+1,
			"an if condition must be a bool: a comparison, app.dark, store.Auth.loading or an id.prop that is a bool", "")
	case *syntax.String, *syntax.Number, *syntax.Color, *syntax.Percent:
		v.add(br.Cond.Pos(), br.Cond.Pos()+1,
			"an if condition must be a bool: a comparison, app.dark, store.Auth.loading or an id.prop that is a bool", "")
	}
}

// boolIdent reports whether a bare name holds a bool: a setup variable or a
// loop variable whose Go type is known to be bool. An unknown setup type is
// left to the interpreter.
func (v *validator) boolIdent(name string) bool {
	if t, ok := v.setupValues[name]; ok {
		return t == nil || (t.Kind == syntax.TypeScalar && t.Name == "bool")
	}
	if t := v.lookupLoopType(name); t != nil {
		return t.Kind == syntax.TypeScalar && t.Name == "bool"
	}
	return false
}
