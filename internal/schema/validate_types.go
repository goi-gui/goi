package schema

import (
	"fmt"

	"github.com/goi-gui/goi/internal/syntax"
)

// scalarTypes are the primitive names a declaration may use. They are Go's
// primitives plus `color`, which the design needs and Go spells as a uint32.
var scalarTypes = []string{
	"bool", "string", "color",
	"int", "int8", "int16", "int32", "int64",
	"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
	"float32", "float64", "byte", "rune",
}

// numericTypes are the declared types that become a number in a design.
var numericTypes = []string{
	"int", "int8", "int16", "int32", "int64",
	"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
	"float32", "float64", "byte", "rune",
}

// isNumericType reports whether a declared type is a Go number.
func isNumericType(name string) bool {
	for _, n := range numericTypes {
		if n == name {
			return true
		}
	}
	return false
}

// TypeOf maps a declared type to the value type a property checks against.
// The second result is false for a slice, a map or a handler, which are not
// values a property can read.
func TypeOf(t *syntax.Type) (ValueType, bool) {
	if t == nil || t.Kind != syntax.TypeScalar {
		return TypeString, false
	}
	switch t.Name {
	case "bool":
		return TypeBool, true
	case "string":
		return TypeString, true
	case "color":
		return TypeColor, true
	}
	if isNumericType(t.Name) {
		return TypeNumber, true
	}
	return TypeString, false
}

// checkStores validates the store declarations and the row types they name.
// A file may declare one store; names are unique across the whole app, so a
// second declaration is reported here as well as by the parser and loader.
func (v *validator) checkStores() {
	v.src = ""
	seenShape := map[string]syntax.Pos{}
	for _, sh := range v.file.Shapes {
		if at, dup := seenShape[sh.Name]; dup {
			_ = at
			v.add(sh.NameAt, sh.NameAt+syntax.Pos(len(sh.Name)), fmt.Sprintf("duplicate type %q", sh.Name), "")
			continue
		}
		seenShape[sh.Name] = sh.NameAt
		seenField := map[string]bool{}
		for _, f := range sh.Fields {
			v.src = ""
			if seenField[f.Name] {
				v.add(f.NameAt, f.NameAt+syntax.Pos(len(f.Name)), fmt.Sprintf("%s repeats the field %q", sh.Name, f.Name), "")
			}
			seenField[f.Name] = true
			v.checkType(f.Type, "field "+sh.Name+"."+f.Name)
		}
	}
	seenName := map[string]syntax.DataStore{}
	perFile := map[string]string{}
	for _, st := range v.file.Stores {
		if prev, dup := perFile[st.Src]; dup {
			v.add(st.NameAt, st.NameAt+syntax.Pos(len(st.Name)),
				fmt.Sprintf("a file may declare only one store; %q is already the store of this file", prev), "")
		} else {
			perFile[st.Src] = st.Name
		}
		if prev, dup := seenName[st.Name]; dup {
			v.add(st.NameAt, st.NameAt+syntax.Pos(len(st.Name)),
				fmt.Sprintf("store %q is already declared in %s", st.Name, prev.Src), "")
			continue
		}
		seenName[st.Name] = st
		if reservedDeclName(st.Name) {
			v.add(st.NameAt, st.NameAt+syntax.Pos(len(st.Name)), fmt.Sprintf("%q is a reserved name", st.Name), "")
		}
		seenField := map[string]bool{}
		for _, f := range st.Fields {
			v.src = ""
			if seenField[f.Name] {
				v.add(f.NameAt, f.NameAt+syntax.Pos(len(f.Name)),
					fmt.Sprintf("%s repeats the field %q", st.Name, f.Name), "")
			}
			seenField[f.Name] = true
			if reservedDeclName(f.Name) {
				v.add(f.NameAt, f.NameAt+syntax.Pos(len(f.Name)), fmt.Sprintf("%q is a reserved name", f.Name), "")
			}
			v.checkType(f.Type, "store "+st.Name+"."+f.Name)
		}
	}
}

// reservedDeclName reports a name a store or field may not use because the
// design language already gives it a meaning.
func reservedDeclName(name string) bool {
	switch name {
	case "data", "bridge", "store", "props", "app", "window", "formatf", "t", "event":
		return true
	}
	return false
}

// checkType validates one declared type: a primitive, a slice or map of one, a
// declared shape (or a slice of one), or a func whose parameters are primitives.
func (v *validator) checkType(t syntax.Type, what string) {
	v.src = ""
	switch t.Kind {
	case syntax.TypeSlice:
		if t.Elem == nil {
			return
		}
		if t.Elem.Kind == syntax.TypeScalar && v.file.Shape(t.Elem.Name) == nil && !isPrimitive(t.Elem.Name) {
			v.add(t.Elem.At, t.Elem.At+syntax.Pos(len(t.Elem.Name)),
				fmt.Sprintf("%s: unknown type %q", what, t.Elem.Name),
				syntax.Suggest(t.Elem.Name, append(scalarTypes, shapeNames(v.file)...)))
			return
		}
		v.checkType(*t.Elem, what)
	case syntax.TypeMap:
		if t.Name != "string" {
			v.add(t.At, t.At+syntax.Pos(len("map")),
				fmt.Sprintf("%s: a map key must be a string, not %q", what, t.Name), "")
		}
		if t.Elem != nil {
			v.checkType(*t.Elem, what)
		}
	case syntax.TypeFunc:
		for i, a := range t.Args {
			v.checkType(a.Type, what)
			if a.Type.Kind == syntax.TypeFunc {
				v.add(a.At, a.At+syntax.Pos(len(a.Type.String())),
					fmt.Sprintf("handler parameter %q cannot be a function", a.Name), "")
			}
			if a.Type.Variadic && i != len(t.Args)-1 {
				v.add(a.At, a.At+syntax.Pos(len(a.Type.String())),
					fmt.Sprintf("variadic handler parameter %q must be last", a.Name), "")
			}
		}
		if t.Result != nil {
			v.checkType(*t.Result, what+" result")
			if t.Result.Kind == syntax.TypeFunc {
				v.add(t.Result.At, t.Result.At+syntax.Pos(len("func")),
					fmt.Sprintf("%s result cannot be a function", what), "")
			}
		}
	default:
		if isPrimitive(t.Name) || v.file.Shape(t.Name) != nil {
			return
		}
		v.add(t.At, t.At+syntax.Pos(len(t.Name)), fmt.Sprintf("%s: unknown type %q", what, t.Name),
			syntax.Suggest(t.Name, append(scalarTypes, shapeNames(v.file)...)))
	}
}

// isPrimitive reports whether name is one of the primitive type names.
func isPrimitive(name string) bool {
	for _, n := range scalarTypes {
		if n == name {
			return true
		}
	}
	return false
}

// shapeNames lists the declared shapes, for suggestions.
func shapeNames(f *syntax.File) []string {
	out := make([]string, 0, len(f.Shapes))
	for _, sh := range f.Shapes {
		out = append(out, sh.Name)
	}
	return out
}

// storeNames lists the stores a file may read, for suggestions.
func (v *validator) storeNames(src string) []string {
	out := make([]string, 0, len(v.file.Stores))
	for _, st := range v.file.Stores {
		if st.Global || st.Src == src {
			out = append(out, st.Name)
		}
	}
	return out
}

// storeFor returns the named store when it is visible from src.
func (v *validator) storeFor(name, src string) *syntax.DataStore {
	st := v.file.Store(name)
	if st == nil || (!st.Global && st.Src != src) {
		return nil
	}
	return st
}

// storeFieldNames lists a store's fields, for suggestions.
func storeFieldNames(st *syntax.DataStore) []string {
	if st == nil {
		return nil
	}
	out := make([]string, 0, len(st.Fields))
	for _, f := range st.Fields {
		out = append(out, f.Name)
	}
	return out
}

// lookupLoopType returns the primitive type a loop variable holds, if it is a
// scalar variable in scope.
func (v *validator) lookupLoopType(name string) *syntax.Type {
	for i := len(v.loopTypes) - 1; i >= 0; i-- {
		if t, ok := v.loopTypes[i][name]; ok {
			return t
		}
	}
	return nil
}

// lookupLoopName reports whether name is a loop variable in scope, even when
// the checker could not resolve its type.
func (v *validator) lookupLoopName(name string) bool {
	for i := len(v.loopNames) - 1; i >= 0; i-- {
		if v.loopNames[i][name] {
			return true
		}
	}
	return false
}

// lookupLoopVar returns the shape a loop variable holds, if it is in scope.
func (v *validator) lookupLoopVar(name string) *syntax.DataShape {
	for i := len(v.scopes) - 1; i >= 0; i-- {
		if sh, ok := v.scopes[i][name]; ok {
			return sh
		}
	}
	return nil
}
