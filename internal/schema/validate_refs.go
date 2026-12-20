package schema

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"strings"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/syntax"
)

// boolProp stands in for the property a block condition reads, so a reference
// in an `if` condition is type-checked exactly like a bool property value.
var boolProp = &Prop{Name: "condition", Type: TypeBool}

// condElement names a block condition in diagnostics: "{#if}.condition: ...".
// The caller sets Src to the block's file, so a local store in a condition
// resolves the same way it does in an element.
func condElement(src string) *syntax.Element { return &syntax.Element{Name: "{#if}", Src: src} }

// anyProp marks a reference whose target type is not checked, because a
// comparison decides the type itself (`r.title == "hide"`).
var anyProp = &Prop{Name: "value", Type: TypeString}

// walkBlockRefs checks the references inside block conditions and arms.
func (v *validator) walkBlockRefs(blk *syntax.Block) {
	v.src = blk.Src
	if blk.Kind == syntax.BlockContinue || blk.Kind == syntax.BlockBreak {
		return
	}
	if blk.Kind == syntax.BlockFor {
		v.walkForRefs(blk)
		return
	}
	if blk.Kind == syntax.BlockSwitch {
		v.checkRefs(condElement(blk.Src), anyProp, blk.Subject)
	}
	for _, br := range blk.Branches {
		if br.Cond != nil {
			v.checkRefs(condElement(blk.Src), boolProp, br.Cond)
		}
		for _, val := range br.Vals {
			v.checkRefs(condElement(blk.Src), anyProp, val)
		}
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				v.walkRefs(x)
			case *syntax.Block:
				v.walkBlockRefs(x)
			}
		}
	}
}

// walkForRefs checks the references inside a range loop with its loop variables
// in scope.
func (v *validator) walkForRefs(blk *syntax.Block) {
	v.src = blk.Src
	keyShape, valShape, keyType, valType := v.checkForRange(blk)
	defer func() {
		v.scopes = v.scopes[:len(v.scopes)-1]
		v.loopTypes = v.loopTypes[:len(v.loopTypes)-1]
		v.loopNames = v.loopNames[:len(v.loopNames)-1]
	}()
	v.scopes = append(v.scopes, map[string]*syntax.DataShape{})
	v.loopTypes = append(v.loopTypes, map[string]*syntax.Type{})
	v.loopNames = append(v.loopNames, map[string]bool{})
	top := v.scopes[len(v.scopes)-1]
	types := v.loopTypes[len(v.loopTypes)-1]
	names := v.loopNames[len(v.loopNames)-1]
	for _, lv := range []struct {
		name string
		at   syntax.Pos
	}{{blk.LoopKey(), blk.KeyAt}, {blk.LoopVal(), blk.ValAt}} {
		if lv.name != "" {
			names[lv.name] = true
		}
		if reservedValueName(lv.name) {
			v.add(lv.at, lv.at+syntax.Pos(len(lv.name)),
				fmt.Sprintf("%q is a reserved name; a loop variable cannot shadow it", lv.name), "")
		}
	}
	if k := blk.LoopKey(); k != "" {
		if keyShape != nil {
			top[k] = keyShape
		} else if keyType != nil {
			types[k] = keyType
		}
	}
	if k := blk.LoopVal(); k != "" {
		if valShape != nil {
			top[k] = valShape
		} else if valType != nil {
			types[k] = valType
		}
	}
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				v.walkRefs(x)
			case *syntax.Block:
				v.walkBlockRefs(x)
			}
		}
	}
}

func (v *validator) checkRefs(e *syntax.Element, pd *Prop, val syntax.Value) {
	switch x := val.(type) {
	case *syntax.Map:
		for _, entry := range x.Entries {
			v.checkRefs(e, pd, entry.Value)
		}
	case *syntax.Modifier:
		for _, entry := range x.Entries {
			v.checkRefs(e, pd, entry.Value)
			if entry.Cond != nil {
				v.checkRefs(e, boolProp, entry.Cond)
			}
		}
	case *syntax.Binary:
		// A comparison mixes two values of the same type on purpose, so
		// neither side is checked against the property; a logical operator
		// combines two bools.
		if isComparison(x.Op) {
			v.checkRefs(e, anyProp, x.Left)
			v.checkRefs(e, anyProp, x.Right)
			return
		}
		v.checkRefs(e, pd, x.Left)
		v.checkRefs(e, pd, x.Right)
	case *syntax.Unary:
		v.checkRefs(e, pd, x.X)
	case *syntax.Ternary:
		// The condition is a bool; only the two results feed the property.
		v.checkRefs(e, boolProp, x.Cond)
		v.checkRefs(e, pd, x.Then)
		v.checkRefs(e, pd, x.Else)
	case *syntax.Call:
		v.checkValueCall(e, pd, x)
	case *syntax.Index:
		v.checkRefs(e, anyProp, x.Base)
		v.checkRefs(e, anyProp, x.Key)
	case *syntax.Ref:
		if pd == nil {
			return
		}
		at := x.At
		end := x.End()
		free := pd == anyProp || pd == lenProp
		// A colour reference is checked by checkLiteral, which knows the two
		// namespaces; it is not an element id.
		if pd.Type == TypeColor && (x.ID == "theme" || x.ID == "customColor") {
			return
		}
		if target, key, isState, ok := v.stateRef(e, pd, x, at, end); isState {
			if !ok {
				return
			}
			switch {
			case !StateValueName(key):
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s has no state %q", e.Name, pd.Name, target.Name, key),
					syntax.Suggest(key, StateValueNames()))
			case !free && pd.Type != TypeBool:
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s.state.%s is a bool, not %s", e.Name, pd.Name, target.Name, key, typeName(pd.Type)), "")
			}
			return
		}
		if x.ID == "props" {
			v.checkPropRef(e, pd, x, at, end, free)
			return
		}
		if x.ID == "store" {
			v.checkStoreRef(e, pd, x, at, end, free)
			return
		}
		if sh := v.lookupLoopVar(x.ID); sh != nil {
			v.checkFieldRef(e, pd, x, sh, at, end, free)
			return
		}
		if v.lookupLoopType(x.ID) != nil || v.lookupLoopName(x.ID) {
			// A loop over a setup value can hold a type declared in setup,
			// whose fields only Go can check. Accept the field access rather
			// than calling the loop variable an unknown id.
			return
		}
		if x.ID == "app" || x.ID == "window" {
			if ok, hint := globalProp(x.ID, x.Prop); !ok {
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s has no property %q", e.Name, pd.Name, x.ID, x.Prop), hint)
			}
			return
		}
		target, prop, ok := v.refTarget(e, pd, x, at, end)
		if !ok {
			return
		}
		tdef, ok := Lookup(target.Name)
		if !ok {
			return
		}
		tp := tdef.Prop(prop)
		switch {
		case tp == nil:
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s has no property %q", e.Name, pd.Name, target.Name, prop),
				syntax.Suggest(prop, propNames(tdef)))
		case free:
			// The comparison decides the type.
		case tp.Type != pd.Type && !(tp.Type == TypeString && pd.Type == TypeEnum) && !(tp.Type == TypeEnum && pd.Type == TypeString):
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s.%s is %s, not %s", e.Name, pd.Name, target.Name, prop,
					typeName(tp.Type), typeName(pd.Type)), "")
		case targetValueHasPercent(target, prop):
			// A parent's percentage is resolved by the time its children are
			// placed; any other target has no parent known here.
			if x.ID != "parent" {
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s.%s is a percentage, which cannot be referenced", e.Name, pd.Name, target.Name, prop), "")
			}
		}
	}
}

// refTarget resolves the element and the property a node reference reads,
// following the `parent` steps it names: `card.width` reads the element's own
// width, `parent.width` its enclosing element's, and `parent.parent.width` the
// one above that. The last name is always the property.
func (v *validator) refTarget(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos) (*syntax.Element, string, bool) {
	var target *syntax.Element
	steps := make([]string, 0, len(x.Path)+2)
	if x.ID == "parent" {
		target = e
		steps = append(steps, "parent")
	} else {
		t, ok := v.elems[x.ID]
		if !ok {
			v.add(at, end, fmt.Sprintf("%s.%s references unknown id %q", e.Name, pd.Name, x.ID), "")
			return nil, "", false
		}
		target = t
	}
	steps = append(steps, x.Prop)
	steps = append(steps, x.Path...)
	prop := steps[len(steps)-1]
	for _, step := range steps[:len(steps)-1] {
		if step != "parent" {
			v.add(at, end,
				fmt.Sprintf("%s.%s: only `parent` can stand before a property, got %q", e.Name, pd.Name, step), "")
			return nil, "", false
		}
		target = v.parentOf[target]
		if target == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no parent element", e.Name, pd.Name, x.ID), "")
			return nil, "", false
		}
	}
	if prop == "parent" {
		v.add(at, end,
			fmt.Sprintf("%s.%s: `parent` is a step, not a value; read a property after it, such as parent.width", e.Name, pd.Name), "")
		return nil, "", false
	}
	return target, prop, true
}

// stateRef reports whether x reads a state value, `parent.state.hover` or
// `card.parent.state.focus`: the element whose state it reads and the key. The
// bools are "this is a state reference" and "it names an element".
func (v *validator) stateRef(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos) (*syntax.Element, string, bool, bool) {
	steps := make([]string, 0, len(x.Path)+2)
	steps = append(steps, x.ID, x.Prop)
	steps = append(steps, x.Path...)
	if len(steps) < 3 || steps[len(steps)-2] != "state" {
		return nil, "", false, false
	}
	base := steps[:len(steps)-2]
	key := steps[len(steps)-1]
	var target *syntax.Element
	up := base
	if x.ID == "parent" {
		target = e
	} else {
		t, ok := v.elems[x.ID]
		if !ok {
			v.add(at, end, fmt.Sprintf("%s.%s references unknown id %q", e.Name, pd.Name, x.ID), "")
			return nil, "", true, false
		}
		target = t
		up = base[1:]
	}
	for _, step := range up {
		if step != "parent" {
			v.add(at, end,
				fmt.Sprintf("%s.%s: only `parent` can stand before `state`, got %q", e.Name, pd.Name, step), "")
			return nil, "", true, false
		}
		target = v.parentOf[target]
		if target == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no parent element", e.Name, pd.Name, x.ID), "")
			return nil, "", true, false
		}
	}
	return target, key, true, true
}

// checkCallArgs checks a handler call's argument count and each argument's type
// against the declared parameters.
func (v *validator) checkCallArgs(e *syntax.Element, pname string, call *syntax.Call, params []syntax.Field, end syntax.Pos) {
	fixed := len(params)
	variadic := fixed > 0 && params[fixed-1].Type.Variadic
	if variadic {
		fixed--
	}
	if (!variadic && len(call.Args) != fixed) || (variadic && len(call.Args) < fixed) {
		want := fmt.Sprintf("%d", fixed)
		if variadic {
			want = fmt.Sprintf("at least %d", fixed)
		}
		v.add(call.At, end,
			fmt.Sprintf("%s.%s: %s takes %s argument(s), got %d",
				e.Name, pname, call.Callee.Prop, want, len(call.Args)), "")
		return
	}
	for i, a := range call.Args {
		param := &params[len(params)-1]
		if i < fixed {
			param = &params[i]
		}
		ft, known := TypeOf(&param.Type)
		if !known {
			// A slice, map, shape or any parameter: the runtime converts the
			// value, so only the reference is checked here.
			v.checkRefs(e, anyProp, a)
			continue
		}
		prop := &Prop{Name: pname, Type: ft}
		v.checkLiteral(e, prop, a)
		v.checkRefs(e, prop, a)
	}
}

// handlerNamesOf lists a store's handlers, for suggestions.
func handlerNamesOf(st *syntax.DataStore) []string {
	if st == nil {
		return nil
	}
	out := make([]string, 0, len(st.Fields))
	for _, f := range st.Fields {
		if f.Type.Kind == syntax.TypeFunc {
			out = append(out, f.Name)
		}
	}
	return out
}

// checkEventValue validates the function value an event property takes. It may
// be a store handler, a props handler, a setup function or an inline function,
// and its signature must be exactly the event's payload.
func (v *validator) checkEventValue(e *syntax.Element, ev EventDef, p *syntax.Property) {
	switch x := p.Value.(type) {
	case *syntax.FuncLit:
		v.checkFuncLit(e, p.Name, x, &syntax.Type{Kind: syntax.TypeFunc, Args: ev.Payload}, true)
	case *syntax.Ref:
		v.checkEventRef(e, ev, p, x)
	case *syntax.Ident:
		sig, ok := v.setupFuncs[x.Val]
		if !ok {
			v.add(x.At, x.At+syntax.Pos(len(x.Val)),
				fmt.Sprintf("%s.%s: %q is not a setup function; an event takes a function value such as store.Name.handler or props.handler", e.Name, p.Name, x.Val), "")
			return
		}
		v.checkFuncType(e, p.Name, x.At, x.At+syntax.Pos(len(x.Val)), x.Val, &syntax.Type{Kind: syntax.TypeFunc, Args: sig.args, Result: sig.result}, ev.Payload, true)
	case *syntax.Call:
		v.add(x.At, x.At+syntax.Pos(len(edgeOf(x))),
			fmt.Sprintf("%s.%s: an event takes a function value, not a call; write %s without parentheses",
				e.Name, p.Name, callWithoutArgs(x)), "")
	default:
		v.add(p.NameAt, p.NameAt+syntax.Pos(len(p.Name)),
			fmt.Sprintf("%s.%s expects a function value such as store.Name.handler or a func literal", e.Name, p.Name), "")
	}
}

// checkEventRef validates a named handler in an event position.
func (v *validator) checkEventRef(e *syntax.Element, ev EventDef, p *syntax.Property, x *syntax.Ref) {
	at, end := x.At, x.End()
	switch x.ID {
	case "store":
		src := x.Src
		if src == "" {
			src = e.Src
		}
		st := v.storeFor(x.Prop, src)
		if st == nil {
			if known := v.file.Store(x.Prop); known != nil {
				v.add(at, end, fmt.Sprintf("%s.%s: store %q is local to %s", e.Name, p.Name, x.Prop, known.Src), "")
			} else {
				v.add(at, end, fmt.Sprintf("%s.%s: no store %q", e.Name, p.Name, x.Prop),
					syntax.Suggest(x.Prop, v.storeNames(src)))
			}
			return
		}
		if len(x.Path) != 1 {
			v.add(at, end, fmt.Sprintf("%s.%s: %s is not a handler; write store.%s.<handler>", e.Name, p.Name, x.Text(), st.Name), "")
			return
		}
		field := st.Field(x.Path[0])
		if field == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: store %s has no handler %q", e.Name, p.Name, st.Name, x.Path[0]),
				syntax.Suggest(x.Path[0], handlerNamesOf(st)))
			return
		}
		if field.Type.Kind != syntax.TypeFunc {
			v.add(at, end, fmt.Sprintf("%s.%s: store.%s.%s is a value, not a handler; declare it as %s func(...)",
				e.Name, p.Name, st.Name, field.Name, field.Name), "")
			return
		}
		v.checkFuncType(e, p.Name, at, end, "store."+st.Name+"."+field.Name, &field.Type, ev.Payload, true)
	case "props":
		if v.entry {
			v.add(at, end, fmt.Sprintf("%s.%s: props.%s has no value: only an imported fragment receives props", e.Name, p.Name, x.Prop), "")
			return
		}
		pr := v.file.Prop(x.Prop)
		if pr == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: no prop %q", e.Name, p.Name, x.Prop),
				syntax.Suggest(x.Prop, declaredPropNames(v.file)))
			return
		}
		if pr.Type.Kind != syntax.TypeFunc {
			v.add(at, end, fmt.Sprintf("%s.%s: props.%s is a value, not a handler; declare it as %s func(...)",
				e.Name, p.Name, x.Prop, x.Prop), "")
			return
		}
		v.checkFuncType(e, p.Name, at, end, "props."+x.Prop, &pr.Type, ev.Payload, true)
	case "setup":
		sig, ok := v.setupFuncs[x.Prop]
		if !ok {
			v.add(at, end, fmt.Sprintf("%s.%s: no setup function %q", e.Name, p.Name, x.Prop), "")
			return
		}
		v.checkFuncType(e, p.Name, at, end, x.Prop, &syntax.Type{Kind: syntax.TypeFunc, Args: sig.args, Result: sig.result}, ev.Payload, true)
	case "router":
		if !RouterMethod(x.Prop) {
			v.add(at, end, fmt.Sprintf("%s.%s: router has no method %q", e.Name, p.Name, x.Prop),
				syntax.Suggest(x.Prop, RouterMethods))
			return
		}
		if routerMethodTakesArgs(x.Prop) {
			v.add(at, end,
				fmt.Sprintf("%s.%s: router.%s takes arguments; write onClick: func() { router.%s(…) }",
					e.Name, p.Name, x.Prop, x.Prop), "")
			return
		}
		v.checkNoPayload(e, p.Name, at, end, x.Text(), ev.Payload)
	case "window":
		if !WindowMethod(x.Prop) {
			v.add(at, end, fmt.Sprintf("%s.%s: window has no method %q", e.Name, p.Name, x.Prop),
				syntax.Suggest(x.Prop, WindowMethods))
			return
		}
		if windowMethodTakesArgs(x.Prop) {
			v.add(at, end,
				fmt.Sprintf("%s.%s: window.%s takes arguments; write onClick: func() { window.%s(…) }",
					e.Name, p.Name, x.Prop, x.Prop), "")
			return
		}
		v.checkNoPayload(e, p.Name, at, end, x.Text(), ev.Payload)
	default:
		if target, ok := v.elems[x.ID]; ok && NodeMethod(x.Prop) {
			if nodeMethodTakesArgs(x.Prop) {
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s takes arguments; write onClick: func() { %s(…) }",
						e.Name, p.Name, x.Text(), x.Text()), "")
				return
			}
			v.checkNodeMethodTarget(e, p.Name, at, end, target, x.Prop)
			v.checkNoPayload(e, p.Name, at, end, x.Text(), ev.Payload)
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is not a handler; an event takes store.Name.handler, props.handler or a func literal",
				e.Name, p.Name, x.Text()), "")
	}
}

// MethodTakesArgs reports whether a node method needs arguments of its own.
func MethodTakesArgs(name string) bool { return nodeMethodTakesArgs(name) }

func nodeMethodTakesArgs(name string) bool {
	switch name {
	case "play", "pause", "stop", "toggle", "expand", "clear", "toggleFullscreen",
		"fullscreen", "windowed":
		return false
	}
	return true
}

// routerMethodTakesArgs reports whether a Router action needs an inline call in
// an event position.
func routerMethodTakesArgs(name string) bool {
	switch name {
	case "back", "forward":
		return false
	}
	return true
}

func windowMethodTakesArgs(name string) bool {
	switch name {
	case "minimize", "toggleMaximize", "close":
		return false
	}
	return true
}

// checkNodeMethodTarget rejects a method the target element does not have.
func (v *validator) checkNodeMethodTarget(e *syntax.Element, pname string, at, end syntax.Pos, target *syntax.Element, method string) {
	def, ok := Lookup(target.Name)
	if !ok {
		return
	}
	switch method {
	case "expand":
		if def.Prop("expanded") == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no expanded state to set", e.Name, pname, target.Name), "")
		}
	case "clear":
		switch target.Name {
		case "TextField", "SearchBar", "TextArea":
		default:
			v.add(at, end, fmt.Sprintf("%s.%s: only a text input has clear", e.Name, pname), "")
		}
	case "setObscureText":
		if def.Prop("obscureText") == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no obscureText to set", e.Name, pname, target.Name), "")
		}
	case "show":
		if def.Name != "Popover" {
			v.add(at, end, fmt.Sprintf("%s.%s: only a Popover has show", e.Name, pname), "")
		}
	case "scrollTo", "scrollToSmooth", "scrollToNthChild", "scrollToNthChildSmooth",
		"scrollToChild", "scrollToChildSmooth", "autoScroll", "autoScrollSmooth":
		if def.Prop("scroll") == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s does not scroll", e.Name, pname, target.Name), "")
		}
	}
}

// checkNoPayload accepts an element or window method value, which takes no
// arguments of its own, only on an event that passes none.
func (v *validator) checkNoPayload(e *syntax.Element, pname string, at, end syntax.Pos, label string, payload []syntax.Field) {
	if len(payload) > 0 {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s takes no parameters; this event passes %s",
				e.Name, pname, label, funcText(payload, nil)), "")
	}
}

// checkFuncType reports a function value whose signature is not the exact one
// the position needs. A handler for an event takes the event's payload and
// returns nothing; a callback prop may return the value its props block names.
func (v *validator) checkFuncType(e *syntax.Element, pname string, at, end syntax.Pos, label string, ft *syntax.Type, want []syntax.Field, event bool) {
	if ft == nil || ft.Kind != syntax.TypeFunc {
		v.add(at, end, fmt.Sprintf("%s.%s: %s is not a function", e.Name, pname, label), "")
		return
	}
	if event && ft.Result != nil {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns a value; an event needs a function that returns nothing", e.Name, pname, label), "")
	}
	if !sameFields(ft.Args, want) {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s has signature %s; this event passes %s",
				e.Name, pname, label, funcText(ft.Args, ft.Result), funcText(want, nil)), "")
	}
}

// checkFuncLit validates an inline function's signature and body.
func (v *validator) checkFuncLit(e *syntax.Element, pname string, lit *syntax.FuncLit, want *syntax.Type, event bool) {
	if event && lit.Result != nil {
		v.add(lit.At, lit.At+syntax.Pos(len("func")),
			fmt.Sprintf("%s.%s: an inline event handler returns nothing", e.Name, pname), "")
	}
	if want != nil && !sameFields(lit.Params, want.Args) {
		v.add(lit.At, lit.At+syntax.Pos(len("func")),
			fmt.Sprintf("%s.%s: the inline function has signature %s; this position needs %s",
				e.Name, pname, funcText(lit.Params, lit.Result), funcText(want.Args, want.Result)), "")
	}
	v.checkFuncBody(e, pname, lit)
}

// collectBaseIdents collects the identifiers a selector base reads, walking
// through nested selectors without treating a field name as a variable.
func collectBaseIdents(n ast.Node, out map[string]bool) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			collectBaseIdents(x.X, out)
			return false
		case *ast.Ident:
			out[x.Name] = true
		}
		return true
	})
}

// checkFuncBody parses the raw Go body, records the loop variables it captures
// and reports a body that is not Go.
func (v *validator) checkFuncBody(e *syntax.Element, pname string, lit *syntax.FuncLit) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "inline.go", "package p\nfunc _() {\n"+lit.Body+"\n}\n", parser.SkipObjectResolution)
	if err != nil {
		line := 1
		if scan, ok := err.(scanner.ErrorList); ok && len(scan) > 0 {
			line = scan[0].Pos.Line
		}
		at := lit.BodyAt
		if line > 1 {
			at += syntax.Pos(line - 1)
		}
		v.add(at, at+1, fmt.Sprintf("%s.%s: inline function body: %v", e.Name, pname, err), "")
		return
	}
	params := map[string]bool{}
	for _, p := range lit.Params {
		params[p.Name] = true
	}
	captures := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			// The selected field is not a capture; its base expression may be.
			// Walk the whole base chain, so `row.meta.title` still captures row.
			collectBaseIdents(x.X, captures)
			return false
		case *ast.Ident:
			captures[x.Name] = true
		}
		return true
	})
	// A name-based walk over-captures locals and composite-literal keys and
	// under-captures a shadowed name. Let go/types resolve the body against the
	// loop variables when it can; fall back to names if the wrapper does not
	// type-check.
	candidates := make([]string, 0, len(captures))
	for name := range captures {
		if v.lookupLoopName(name) {
			candidates = append(candidates, name)
		}
	}
	free, resolved := gosetup.CapturedNames(lit.Body, candidates)
	seen := map[string]bool{}
	var list []syntax.Field
	for _, name := range identOrder(f) {
		if !captures[name] || params[name] || seen[name] || !v.lookupLoopName(name) {
			continue
		}
		if resolved && !free[name] {
			continue
		}
		seen[name] = true
		t := v.lookupLoopType(name)
		if t == nil {
			if sh := v.lookupLoopVar(name); sh != nil {
				t = &syntax.Type{Kind: syntax.TypeScalar, Name: sh.Name, At: lit.BodyAt}
			} else {
				t = &syntax.Type{Kind: syntax.TypeScalar, Name: "any", At: lit.BodyAt}
			}
		}
		list = append(list, syntax.Field{Name: name, Type: *t, At: lit.BodyAt, Raw: rawCaptureType(t, v.file)})
	}
	key := syntax.FuncLitKey(lit)
	if cached, ok := v.funcCaptures[key]; ok && len(cached) > 0 {
		lit.Captures = cached
		return
	}
	// A fragment copy can be validated before the caller copy; its scope has no
	// caller loop variable, so an empty result must not win the cache.
	v.funcCaptures[key] = list
	lit.Captures = list
}

// rawCaptureType reports a capture whose Go value must be passed through: a
// type declared in setup, which the tree cannot turn into a design row map.
func rawCaptureType(t *syntax.Type, f *syntax.File) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case syntax.TypeSlice, syntax.TypeMap:
		return rawCaptureType(t.Elem, f)
	case syntax.TypeFunc:
		return false
	}
	switch t.Name {
	case "any", "string", "bool", "color",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return false
	}
	return f == nil || f.Shape(t.Name) == nil
}

// identOrder lists every identifier in the parsed body once, in source order.
func identOrder(f *ast.File) []string {
	seen := map[string]bool{}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && !seen[id.Name] {
			seen[id.Name] = true
			out = append(out, id.Name)
		}
		return true
	})
	return out
}

// sameFields reports whether two parameter lists are exactly the same types.
func sameFields(a, b []syntax.Field) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameParamType(&a[i].Type, &b[i].Type) {
			return false
		}
	}
	return true
}

// sameParamType is sameType for a parameter position: the design has one
// number type, so an int and a float64 are the same argument, and color is the
// uint32 Go carries it in.
func sameParamType(a, b *syntax.Type) bool {
	if a == nil || b == nil || a.Kind != b.Kind {
		return sameType(a, b)
	}
	if a.Kind == syntax.TypeScalar {
		if isNumericType(a.Name) && isNumericType(b.Name) {
			return true
		}
		if (a.Name == "color" && b.Name == "uint32") || (a.Name == "uint32" && b.Name == "color") {
			return true
		}
	}
	return sameType(a, b)
}

// sameType reports whether two design types are identical.
func sameType(a, b *syntax.Type) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.Variadic != b.Variadic || a.Name != b.Name {
		return false
	}
	if !sameType(a.Elem, b.Elem) {
		return false
	}
	if !sameFields(a.Args, b.Args) {
		return false
	}
	return sameType(a.Result, b.Result)
}

// funcText writes a signature for a diagnostic, with the parameter names the
// declaration used.
func funcText(args []syntax.Field, result *syntax.Type) string {
	parts := make([]string, len(args))
	for i, a := range args {
		name := a.Name
		if name == "" {
			name = fmt.Sprintf("arg%d", i+1)
		}
		parts[i] = name + " " + a.Type.String()
	}
	s := "func(" + strings.Join(parts, ", ") + ")"
	if result != nil {
		s += " " + result.String()
	}
	return s
}

// callWithoutArgs is the callee text a diagnostic suggests for a call written
// where a function value belongs.
func callWithoutArgs(call *syntax.Call) string {
	if call.Callee != nil {
		return call.Callee.Text()
	}
	return call.Name
}

// visibleStores lists the stores a file may read: every global store plus the
// local store declared in src.
func visibleStores(f *syntax.File, src string) []syntax.DataStore {
	out := make([]syntax.DataStore, 0, len(f.Stores))
	for _, st := range f.Stores {
		if st.Global || st.Src == src {
			out = append(out, st)
		}
	}
	return out
}

// checkStoreRef validates `store.Name.field` against the store declaration and
// the property it feeds.
func (v *validator) checkStoreRef(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos, free bool) {
	src := x.Src
	if src == "" {
		src = e.Src
	}
	if len(x.Path) == 0 {
		v.add(at, end, fmt.Sprintf("%s.%s: a store is not a value; read store.%s.<field>", e.Name, pd.Name, x.Prop), "")
		return
	}
	st := v.file.Store(x.Prop)
	if st == nil {
		v.add(at, end, fmt.Sprintf("%s.%s: no store %q", e.Name, pd.Name, x.Prop),
			syntax.Suggest(x.Prop, v.storeNames(src)))
		return
	}
	if !st.Global && st.Src != src {
		v.add(at, end, fmt.Sprintf("%s.%s: store %q is local to %s; declare it in a .store.goi file to use it here",
			e.Name, pd.Name, x.Prop, st.Src), "")
		return
	}
	field := st.Field(x.Path[0])
	if field == nil {
		v.add(at, end, fmt.Sprintf("%s.%s: store %s has no field %q", e.Name, pd.Name, st.Name, x.Path[0]),
			syntax.Suggest(x.Path[0], storeFieldNames(st)))
		return
	}
	if field.Type.Kind == syntax.TypeFunc {
		v.add(at, end, fmt.Sprintf("%s.%s: store.%s.%s is a handler; call it in an event such as onClick: store.%s.%s(...)",
			e.Name, pd.Name, st.Name, field.Name, st.Name, field.Name), "")
		return
	}
	ft := &field.Type
	if len(x.Path) > 1 {
		next, sh, missing := resolveFieldPath(v.file, ft, x.Path[1:])
		if next == nil {
			v.add(at, end, pathDiagnostic(x, ft, sh, missing), pathSuggestion(sh, missing))
			return
		}
		ft = &next.Type
	}
	switch ft.Kind {
	case syntax.TypeFunc:
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is a handler; call it in an event", e.Name, pd.Name, x.Text()), "")
		return
	case syntax.TypeSlice, syntax.TypeMap:
		if pd == lenProp || free {
			return
		}
		if pd.Type == TypeList && listSliceFits(*ft, pd.Elem) {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is not a value; walk it with for i, row := range %s",
				e.Name, pd.Name, x.Text(), x.Text()), "")
		return
	}
	vft, _ := TypeOf(ft)
	if !free && !typesFit(vft, pd.Type) {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, x.Text(), typeName(vft), typeName(pd.Type)), "")
	}
}

// checkFieldRef validates `row.field` for a loop variable, against the shape the
// list holds.
func (v *validator) checkFieldRef(e *syntax.Element, pd *Prop, x *syntax.Ref, sh *syntax.DataShape, at, end syntax.Pos, free bool) {
	var field *syntax.DataField
	for i := range sh.Fields {
		if sh.Fields[i].Name == x.Prop {
			field = &sh.Fields[i]
			break
		}
	}
	if field == nil {
		names := make([]string, 0, len(sh.Fields))
		for _, f := range sh.Fields {
			names = append(names, f.Name)
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s has no field %q", e.Name, pd.Name, sh.Name, x.Prop),
			syntax.Suggest(x.Prop, names))
		return
	}
	ft := &field.Type
	if len(x.Path) > 0 {
		next, nsh, missing := resolveFieldPath(v.file, ft, x.Path)
		if next == nil {
			v.add(at, end, pathDiagnostic(x, ft, nsh, missing), pathSuggestion(nsh, missing))
			return
		}
		ft = &next.Type
	}
	if (ft.Kind == syntax.TypeSlice || ft.Kind == syntax.TypeMap) && pd != lenProp {
		if pd.Type == TypeList && listSliceFits(*ft, pd.Elem) {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is not a value; walk it with for i, row := range %s",
				e.Name, pd.Name, x.Text(), x.Text()), "")
		return
	}
	vft, _ := TypeOf(ft)
	if !free && !typesFit(vft, pd.Type) {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, x.Text(), typeName(vft), typeName(pd.Type)), "")
	}
}

// isComparison reports whether op compares two values.
func isComparison(op string) bool {
	switch op {
	case "==", "!=", "<", "<=", ">", ">=":
		return true
	}
	return false
}

// typesFit reports whether a data field type can feed a property type. A string
// may feed an enum and the other way round, as with id references.
// listSliceFits reports whether a store slice can feed a list property: the
// slice's element type must be the list's element type. A coordinate list also
// accepts a slice of two-number slices, which is how a GIS export writes pairs.
func listSliceFits(t syntax.Type, elem ValueType) bool {
	if t.Kind != syntax.TypeSlice || t.Elem == nil {
		return false
	}
	if elem == TypeCoords {
		if t.Elem.Kind != syntax.TypeSlice || t.Elem.Elem == nil {
			return false
		}
		ft, ok := TypeOf(t.Elem.Elem)
		return ok && typesFit(ft, TypeNumber)
	}
	ft, ok := TypeOf(t.Elem)
	return ok && typesFit(ft, elem)
}

func typesFit(from, to ValueType) bool {
	if from == to {
		return true
	}
	if from == TypeString && to == TypeEnum || from == TypeEnum && to == TypeString {
		return true
	}
	// A string field can name a colour role, which the runtime resolves; the
	// same leniency the schema gives a bare identifier.
	if from == TypeString && to == TypeColor {
		return true
	}
	// A scalar property takes any of the three, so a data field of any simple
	// type can fill a table cell's value.
	if to == TypeScalar {
		return from == TypeString || from == TypeNumber || from == TypeBool || from == TypeEnum
	}
	// A number can feed a string property: the runtime formats it, so
	// `text: store.Auth.count` shows the count.
	return from == TypeNumber && to == TypeString
}

// targetValueHasPercent reports whether the element declares the property as a
// percentage, directly or in a breakpoint map.
func targetValueHasPercent(e *syntax.Element, name string) bool {
	p := e.Prop(name)
	return p != nil && valueHasPercent(p.Value)
}

func valueHasPercent(val syntax.Value) bool {
	switch x := val.(type) {
	case *syntax.Percent:
		return true
	case *syntax.Binary:
		return valueHasPercent(x.Left) || valueHasPercent(x.Right)
	case *syntax.Unary:
		return valueHasPercent(x.X)
	case *syntax.Ternary:
		return valueHasPercent(x.Cond) || valueHasPercent(x.Then) || valueHasPercent(x.Else)
	case *syntax.Call:
		for _, a := range x.Args {
			if valueHasPercent(a) {
				return true
			}
		}
	case *syntax.Index:
		return valueHasPercent(x.Base) || valueHasPercent(x.Key)
	case *syntax.Map:
		for _, entry := range x.Entries {
			if valueHasPercent(entry.Value) {
				return true
			}
		}
	case *syntax.Modifier:
		for _, entry := range x.Entries {
			if valueHasPercent(entry.Value) || valueHasPercent(entry.Cond) {
				return true
			}
		}
	}
	return false
}

func literalText(val syntax.Value) (string, bool) {
	switch v := val.(type) {
	case *syntax.String:
		return v.Val, true
	case *syntax.Ident:
		return v.Val, true
	}
	return "", false
}

func kindName(val syntax.Value) string {
	switch val.Kind() {
	case syntax.StringKind:
		return "a string"
	case syntax.NumberKind:
		return "a number"
	case syntax.BoolKind:
		return "a bool"
	case syntax.ColorKind:
		return "a color"
	case syntax.IdentKind:
		return "an identifier"
	case syntax.MapKind:
		return "a map"
	case syntax.ModifierValueKind:
		return "a modifier"
	case syntax.PercentKind:
		return "a percentage"
	case syntax.RefKind:
		return "a reference"

	case syntax.BinaryKind, syntax.UnaryKind, syntax.TernaryKind:
		return "an expression"
	case syntax.CallKind:
		return "a handler call"
	case syntax.IndexKind:
		return "an index expression"
	}
	return "an unknown value"
}

// isChart reports whether an element name is one of the chart kinds, which are
// the only elements whose children are series.
func isChart(name string) bool { return componentdef.Chart(name) }

// listExample shows the shape a list property wants, so the diagnostic names
// the form instead of only rejecting the value.
func listExample(elem ValueType) string {
	switch elem {
	case TypeNumber:
		return "[42, 27, 18]"
	case TypeColor:
		return "[theme.primary, theme.tertiary, #c62828]"
	case TypeCoords:
		return "[[28.97, 41.01], [29.06, 41.08]]"
	}
	return `["Direct", "Search"]`
}

// listItemLen is how many source bytes an item covers, so a diagnostic can
// underline it. A literal with a known width uses it; everything else gets one
// byte, which still marks the spot.
func listItemLen(v syntax.Value) int {
	switch x := v.(type) {
	case *syntax.String:
		return len(x.Val) + 2
	case *syntax.Ident:
		return len(x.Val)
	case *syntax.Ref:
		return int(x.End() - x.At)
	}
	return 1
}
