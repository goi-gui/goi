package schema

import (
	"fmt"

	"github.com/goi-gui/goi/internal/syntax"
)

func propNames(def *Element) []string {
	out := make([]string, len(def.Attrs), len(def.Attrs)+len(def.Events))
	for i, a := range def.Attrs {
		out[i] = a.Name
	}
	return append(out, def.Events...)
}

// checkValue verifies the literal kind and records the element's id.
func (v *validator) checkValue(e *syntax.Element, p *syntax.Property, pd *Prop) {
	v.checkEntryValue(e, pd, p.Value)
}

// checkEntryValue checks one value inside a map or modifier entry, where a
// nested modifier is legal.
func (v *validator) checkEntryValue(e *syntax.Element, pd *Prop, val syntax.Value) {
	// A setup variable carries the type its Go declaration gives it, which is
	// what decides whether it can feed this property.
	if id, ok := val.(*syntax.Ident); ok {
		if t, exists := v.setupValues[id.Val]; exists {
			v.checkSetupValue(e, pd, id, t)
			return
		}
		if _, exists := v.setupFuncs[id.Val]; exists {
			v.add(id.At, id.At+syntax.Pos(len(id.Val)),
				fmt.Sprintf("%s.%s: %s is a setup function; call it, as %s(...)", e.Name, pd.Name, id.Val, id.Val), "")
			return
		}
	}
	switch x := val.(type) {
	case *syntax.Map:
		v.checkMap(e, pd, x)
	case *syntax.Modifier:
		v.checkModifier(e, pd, x)
	default:
		v.checkLiteral(e, pd, val)
	}
}

// checkProps validates a fragment's input block: unique names and a declared
// type. A prop is filled by the instance, so it has no default.
func (v *validator) checkProps() {
	v.src = ""
	seen := map[string]syntax.Pos{}
	for i := range v.file.Props {
		pr := &v.file.Props[i]
		at := pr.NameAt
		if _, dup := seen[pr.Name]; dup {
			v.add(at, at+syntax.Pos(len(pr.Name)), fmt.Sprintf("duplicate prop %q", pr.Name), "")
			continue
		}
		seen[pr.Name] = at
		if pr.Name == "props" {
			v.add(at, at+syntax.Pos(len(pr.Name)), `"props" is a reserved name`, "")
		}
		v.checkType(pr.Type, "prop "+pr.Name)
	}
}

// declaredPropNames lists the props a fragment declares, for suggestions.
func declaredPropNames(f *syntax.File) []string {
	out := make([]string, 0, len(f.Props))
	for _, pr := range f.Props {
		out = append(out, pr.Name)
	}
	return out
}

// checkPropRef validates `props.name` in a fragment against the property it
// feeds, using the prop's declared type. Expansion replaces every reference
// before a design is loaded, so one that is still here was written in the
// fragment itself.
func (v *validator) checkPropRef(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos, free bool) {
	if v.entry {
		v.add(at, end, fmt.Sprintf("%s.%s has no value: only an imported fragment receives props", x.ID, x.Prop), "")
		return
	}
	pr := v.file.Prop(x.Prop)
	if pr == nil {
		v.add(at, end,
			fmt.Sprintf("%s.%s: no prop %q", e.Name, pd.Name, x.Prop),
			syntax.Suggest(x.Prop, declaredPropNames(v.file)))
		return
	}
	if pd.Type == TypeID {
		v.add(at, end,
			fmt.Sprintf("%s.%s cannot come from a prop: an id names a node once", e.Name, pd.Name), "")
		return
	}
	ft := &pr.Type
	if len(x.Path) > 0 {
		field, sh, missing := resolveFieldPath(v.file, ft, x.Path)
		if field == nil {
			v.add(at, end, pathDiagnostic(x, ft, sh, missing), pathSuggestion(sh, missing))
			return
		}
		ft = &field.Type
	}
	nested := len(x.Path) > 0
	switch ft.Kind {
	case syntax.TypeFunc:
		if nested {
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s is a handler; call it in an event", e.Name, pd.Name, x.Text()), "")
		} else {
			v.add(at, end,
				fmt.Sprintf("%s.%s: props.%s is a handler; call it in an event, as onClick: props.%s(...)", e.Name, pd.Name, pr.Name, pr.Name), "")
		}
		return
	case syntax.TypeSlice, syntax.TypeMap:
		if pd == lenProp || free {
			return // len and cap take a list; an index reads one entry
		}
		if pd.Type == TypeList && listSliceFits(*ft, pd.Elem) {
			return
		}
		if nested {
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s is not a value; walk it with for i, row := range %s",
					e.Name, pd.Name, x.Text(), x.Text()), "")
		} else {
			v.add(at, end,
				fmt.Sprintf("%s.%s: props.%s is not a value; walk it with for i, row := range props.%s", e.Name, pd.Name, pr.Name, pr.Name), "")
		}
		return
	}
	vft, ok := TypeOf(ft)
	if !ok || free {
		return
	}
	if !typesFit(vft, pd.Type) {
		if nested {
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, x.Text(), typeName(vft), typeName(pd.Type)), "")
		} else {
			v.add(at, end,
				fmt.Sprintf("%s.%s: prop %q is %s, not %s", e.Name, pd.Name, x.Prop, typeName(vft), typeName(pd.Type)), "")
		}
	}
}

// checkMap verifies the older brace map, which is the responsive form.
func (v *validator) checkMap(e *syntax.Element, pd *Prop, m *syntax.Map) {
	if pd.Type == TypeID {
		v.add(m.At, m.At+1, fmt.Sprintf("%s.%s cannot be responsive", e.Name, pd.Name), "")
		return
	}
	seen := map[string]bool{}
	for _, entry := range m.Entries {
		keyAt, keyEnd := entry.KeyAt, entry.KeyAt+syntax.Pos(len(entry.Key))
		if _, ok := BreakpointMin(entry.Key); !ok {
			v.add(keyAt, keyEnd,
				fmt.Sprintf("%s.%s has no breakpoint %q", e.Name, pd.Name, entry.Key),
				syntax.Suggest(entry.Key, BreakpointNames()))
			continue
		}
		if seen[entry.Key] {
			v.add(keyAt, keyEnd,
				fmt.Sprintf("%s.%s repeats the breakpoint %q", e.Name, pd.Name, entry.Key), "")
			continue
		}
		seen[entry.Key] = true
		v.checkEntryValue(e, pd, entry.Value)
	}
}

// checkModifier verifies a responsive, conditional or state value block. Every
// entry value may itself be a modifier, so the three forms nest in any order.
func (v *validator) checkModifier(e *syntax.Element, pd *Prop, m *syntax.Modifier) {
	if pd.Type == TypeID {
		v.add(m.At, m.At+1, fmt.Sprintf("%s.%s cannot be %s", e.Name, pd.Name, m.Form), "")
		return
	}
	if len(m.Entries) == 0 {
		v.add(m.At, m.At+1, fmt.Sprintf("%s.%s: an empty %s block does nothing", e.Name, pd.Name, m.Form), "")
		return
	}
	switch m.Form {
	case syntax.ModifierResponsive:
		seen := map[string]bool{}
		for _, entry := range m.Entries {
			keyAt, keyEnd := entry.KeyAt, entry.KeyAt+syntax.Pos(len(entry.Key))
			if _, ok := BreakpointMin(entry.Key); !ok {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s has no breakpoint %q", e.Name, pd.Name, entry.Key),
					syntax.Suggest(entry.Key, BreakpointNames()))
				continue
			}
			if seen[entry.Key] {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s repeats the breakpoint %q", e.Name, pd.Name, entry.Key), "")
				continue
			}
			seen[entry.Key] = true
			v.checkEntryValue(e, pd, entry.Value)
		}
	case syntax.ModifierState:
		seen := map[string]bool{}
		for _, entry := range m.Entries {
			keyAt, keyEnd := entry.KeyAt, entry.KeyAt+syntax.Pos(len(entry.Key))
			if !StateName(entry.Key) {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s has no state %q", e.Name, pd.Name, entry.Key),
					syntax.Suggest(entry.Key, StateNames))
				continue
			}
			if seen[entry.Key] {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s repeats the state %q", e.Name, pd.Name, entry.Key), "")
				continue
			}
			seen[entry.Key] = true
			v.checkEntryValue(e, pd, entry.Value)
		}
	case syntax.ModifierConditional:
		sawDefault := false
		for _, entry := range m.Entries {
			if entry.Cond == nil {
				if sawDefault {
					v.add(entry.At, entry.At+1,
						fmt.Sprintf("%s.%s repeats the default value", e.Name, pd.Name), "")
				}
				sawDefault = true
				v.checkEntryValue(e, pd, entry.Value)
				continue
			}
			if !isExprValue(entry.Cond) {
				ok := false
				switch c := entry.Cond.(type) {
				case *syntax.Bool:
					ok = c.Val
				case *syntax.Ident:
					// A bare setup variable or loop variable can hold a bool,
					// which is how a toggle reads: `isFavourite: red`.
					ok = v.boolIdent(c.Val)
				}
				if !ok {
					v.add(entry.Cond.Pos(), entry.Cond.Pos()+1,
						fmt.Sprintf("%s.%s: a condition must be a bool, got %s", e.Name, pd.Name, kindName(entry.Cond)), "")
				}
			}
			v.checkEntryValue(e, pd, entry.Value)
		}
	}
}

// checkSetupValue checks a setup variable against the property it feeds. A
// nil type is one the parser could not infer; the interpreter decides then.
func (v *validator) checkSetupValue(e *syntax.Element, pd *Prop, id *syntax.Ident, t *syntax.Type) {
	if t == nil || pd == nil || pd == anyProp {
		return
	}
	if t.Kind == syntax.TypeScalar && t.Name == "any" {
		return
	}
	at, end := id.At, id.At+syntax.Pos(len(id.Val))
	if pd == lenProp {
		switch t.Kind {
		case syntax.TypeSlice, syntax.TypeMap:
			return
		}
		if t.Kind == syntax.TypeScalar && t.Name == "string" {
			return
		}
		v.add(at, end, fmt.Sprintf("%s takes a string, a list or a map, but %s is %s", pd.Name, id.Val, t.String()), "")
		return
	}
	if pd.Type == TypeID {
		v.add(at, end, fmt.Sprintf("%s.%s cannot come from a setup value: an id names a node once", e.Name, pd.Name), "")
		return
	}
	if pd.Type == TypeList {
		if t.Kind == syntax.TypeSlice && listSliceFits(*t, pd.Elem) {
			return
		}
		v.add(at, end, fmt.Sprintf("%s.%s: %s is %s, not a list of %s", e.Name, pd.Name, id.Val, t.String(), pd.Elem), "")
		return
	}
	ft, known := TypeOf(t)
	if known && typesFit(ft, pd.Type) {
		return
	}
	v.add(at, end, fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, id.Val, t.String(), typeName(pd.Type)), "")
}

// bareString reports a bare name in a text position: a name means a setup or
// loop variable, so text itself needs quotes. It returns true when the value
// was rejected, and BareStringProp's words (an icon, a scheme) pass silently.
func (v *validator) bareString(e *syntax.Element, pd *Prop, id *syntax.Ident) bool {
	if BareStringProp(pd.Name) {
		return false
	}
	at := id.At
	end := at + syntax.Pos(len(id.Val))
	v.add(at, end, fmt.Sprintf("%s.%s: %s is not a variable; a string value needs quotes, as \"%s\"",
		e.Name, pd.Name, id.Val, id.Val), "")
	return true
}
