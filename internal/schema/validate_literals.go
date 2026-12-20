package schema

import (
	"fmt"
	"strings"

	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/syntax"
)

// checkLiteral verifies one non-map value against the property type.
func (v *validator) checkLiteral(e *syntax.Element, pd *Prop, val syntax.Value) {
	at, end := val.Pos(), val.Pos()+1
	fail := func(want string) {
		v.add(at, end, fmt.Sprintf("%s.%s expects %s, got %s", e.Name, pd.Name, want, kindName(val)), "")
	}

	// A bare name may be a loop variable, and Go says what it holds: an index
	// for a slice, a key for a map, the element for a scalar list. It is a value
	// of that type, not the literal word a string property would read. The same
	// holds for a setup value when this is an argument rather than a property.
	if id, ok := val.(*syntax.Ident); ok {
		if t, exists := v.setupValues[id.Val]; exists {
			v.checkSetupValue(e, pd, id, t)
			return
		}
		if t := v.lookupLoopType(id.Val); t != nil {
			if ft, ok := TypeOf(t); ok && !typesFit(ft, pd.Type) {
				v.add(at, end, fmt.Sprintf("%s.%s: %s is %s, which cannot feed %s",
					e.Name, pd.Name, id.Val, typeName(ft), typeName(pd.Type)), "")
			}
			return
		}
		if v.lookupLoopName(id.Val) {
			return // a loop variable whose type the checker cannot resolve
		}
	}

	if isExprValue(val) {
		// `theme.primary` and `customColor.brand` are colour references, not
		// expressions: the checker knows both namespaces.
		if r, ok := val.(*syntax.Ref); ok && pd.Type == TypeColor {
			switch r.ID {
			case "theme":
				if _, ok := (m3.Colors{}).Role(r.Prop); !ok {
					v.add(at, end,
						fmt.Sprintf("%s.%s: %q is not a theme colour", e.Name, pd.Name, r.Prop),
						syntax.Suggest(r.Prop, m3.ColorRoles()))
				}
				return
			case "customColor":
				if !idPattern.MatchString(r.Prop) {
					v.add(at, end, fmt.Sprintf("%s.%s: %q is not a custom colour name", e.Name, pd.Name, r.Prop), "")
				}
				return
			}
			// Any other reference is an ordinary expression (an id's property,
			// props.x, a store field) and goes through the expression path.
		}
		// Expressions are evaluated at runtime against the property type, so a
		// string, bool, color or enum can be conditional too. A percentage is
		// still only meaningful where a parent offers a size.
		if pd.Type == TypeNumber {
			if !v.checkNumeric(e, pd, val) {
				fail("a number")
			}
			return
		}
		if valueHasPercent(val) && !percentAllowed(pd.Name) {
			v.add(at, at+1,
				fmt.Sprintf("%s.%s: a percentage is only supported for width, height, size and opacity", e.Name, pd.Name), "")
		}
		return
	}

	switch pd.Type {
	case TypeTransition:
		if _, ok := val.(*syntax.Transition); !ok {
			fail("a transition list like `width 500ms, background 1s`")
		}
		return
	case TypeDuration:
		if _, ok := val.(*syntax.Duration); !ok {
			fail("a duration like `500ms`, `1s` or `0`")
		}
		return
	case TypeThemeTransition:
		if _, ok := val.(*syntax.ThemeTransition); !ok {
			fail("a theme transition like `crossfade 500ms`, `wipe 500ms` or `none`")
		}
		return
	case TypeEffect:
		eff, ok := val.(*syntax.Effect)
		if !ok {
			fail("an effect such as `fade { duration: 200ms }`, or `none`")
			return
		}
		v.checkEffect(e.Name, pd.Name, eff)
		return
	case TypeBackdropBlur:
		switch x := val.(type) {
		case *syntax.Number:
			if x.Val < 0 {
				fail("a non-negative blur radius or a blur gradient")
			}
			return
		case *syntax.String:
			if !csscolor.IsGradient(x.Val) {
				fail("a blur radius or a linear-gradient/radial-gradient of radii")
				return
			}
			if _, ok := csscolor.ParseValueGradient(x.Val); !ok {
				fail("a valid blur gradient such as `linear-gradient(90deg, 0 0%, 6 60%, 0 100%)`")
			}
			return
		case *syntax.Call, *syntax.Binary, *syntax.Unary, *syntax.Ternary, *syntax.Ref:
			// A numeric expression evaluates at runtime and lands in the
			// scalar form; a gradient expression is not supported.
			if !v.checkNumeric(e, pd, val) {
				fail("a number or a blur gradient")
			}
			return
		}
		fail("a blur radius or a linear-gradient/radial-gradient of radii")
		return
	case TypeRotate:
		if _, ok := val.(*syntax.Rotate); !ok {
			fail("a rotate value: none, 90deg, x 90deg or 1 1 1 90deg")
		}
		return
	case TypeScale:
		if _, ok := val.(*syntax.Scale); !ok {
			fail("a scale value: none, 2, 50%, 2 0.5 or 200% 50% 200%")
		}
		return
	case TypeList:
		list, ok := val.(*syntax.List)
		if !ok {
			fail(fmt.Sprintf("a list like %s", listExample(pd.Elem)))
			return
		}
		for _, item := range list.Items {
			// A string item follows the same rule as a string property: a bare
			// name is a setup or loop variable, never the text itself.
			if id, ok := item.(*syntax.Ident); ok && pd.Elem == TypeString {
				if t, exists := v.setupValues[id.Val]; exists {
					v.checkSetupValue(e, &Prop{Name: pd.Name, Type: TypeString}, id, t)
					continue
				}
				if t := v.lookupLoopType(id.Val); t != nil {
					if ft, known := TypeOf(t); known && !typesFit(ft, TypeString) {
						v.add(id.At, id.At+syntax.Pos(len(id.Val)),
							fmt.Sprintf("%s: %s is %s, which cannot feed a string list",
								pd.Name, id.Val, typeName(ft)), "")
					}
					continue
				}
				if v.lookupLoopName(id.Val) {
					continue
				}
				v.bareString(e, pd, id)
				continue
			}
			// An expression is only typed when it runs, so the checker leaves
			// it alone. A colour role is known now, which is why the one thing
			// it can still get wrong is asking a number list for a colour.
			if isColorRefValue(item) && pd.Elem != TypeColor {
				at := item.Pos()
				v.add(at, at+syntax.Pos(listItemLen(item)),
					fmt.Sprintf("%s: a colour role does not belong in a %s list", pd.Name, pd.Elem), "")
				continue
			}
			if dynamicValue(item) {
				continue
			}
			if _, err := ListItem(pd.Elem, item); err != nil {
				at := item.Pos()
				v.add(at, at+syntax.Pos(listItemLen(item)), fmt.Sprintf("%s: %v", pd.Name, err), "")
			}
		}
		return
	case TypeScalar:
		switch x := val.(type) {
		case *syntax.String, *syntax.Number, *syntax.Bool:
			return
		case *syntax.Ident:
			v.bareString(e, pd, x)
			return
		}
		fail("a string, number or bool")
		return
	case TypeShadow:
		sh, ok := val.(*syntax.Shadow)
		if !ok {
			fail("a shadow, written `x y [blur [spread]] [color] [inset]`")
			return
		}
		v.checkShadow(e, pd, sh)
		return
	case TypeID:
		txt, ok := literalText(val)
		if !ok {
			fail("an identifier")
			return
		}
		if !idPattern.MatchString(txt) {
			v.add(at, end, fmt.Sprintf("invalid id %q: must match [a-z][A-Za-z0-9_]* (or a.b, the form an instance gives its fragment's ids)", txt), "")
			return
		}
		if _, dup := v.seen[txt]; dup {
			msg := fmt.Sprintf("duplicate id %q", txt)
			if !strings.Contains(txt, ".") {
				msg += ": two fragment instances declare it; give each instance an id to scope them"
			}
			v.add(at, end, msg, "")
			return
		}
		v.seen[txt] = at
		v.ids[e] = txt
		v.elems[txt] = e

	case TypeString:
		switch x := val.(type) {
		case *syntax.String, *syntax.Call:
		case *syntax.Ident:
			if v.bareString(e, pd, x) {
				return
			}
		default:
			fail("a string")
			return
		}
		if pd.Name == "decoration" {
			if txt, ok := literalText(val); ok {
				v.checkDecoration(e, pd, txt, at, end)
			}
		}

	case TypeNumber:
		if !v.checkNumeric(e, pd, val) {
			fail("a number")
		}

	case TypeBool:
		if _, ok := val.(*syntax.Bool); !ok {
			fail("true or false")
		}

	case TypeColor:
		switch c := val.(type) {
		case *syntax.Color:
			// Already normalized by the lexer.
		case *syntax.String:
			if csscolor.IsGradient(c.Val) {
				if pd.Name != "background" {
					v.add(at, end, fmt.Sprintf("%s.%s cannot be a gradient: a gradient is a box fill, so only background takes one", e.Name, pd.Name), "")
					return
				}
				if _, ok := csscolor.ParseGradient(c.Val); !ok {
					v.add(at, end, fmt.Sprintf("%s.%s is not a valid gradient: %q", e.Name, pd.Name, c.Val), "")
				}
				return
			}
			if _, ok := csscolor.ParseWithOpacity(c.Val); !ok {
				v.add(at, end, fmt.Sprintf("%s.%s is not a valid color: %q (a hex literal, a CSS colour name, rgb()/rgba() or a gradient)", e.Name, pd.Name, c.Val), "")
			}
		case *syntax.Ident:
			// A CSS keyword is a fixed colour. A scheme role has to be written
			// as a reference: a bare `surfaceContainerHigh` is a typo the
			// compiler can catch, and a bare word that is neither a role nor a
			// CSS colour is not a colour at all.
			if _, ok := csscolor.ParseWithOpacity(c.Val); ok {
				return
			}
			if _, ok := (m3.Colors{}).Role(c.Val); ok {
				v.add(at, end, fmt.Sprintf("%s.%s: %q is a theme colour; write theme.%s",
					e.Name, pd.Name, c.Val, c.Val), "")
				return
			}
			v.add(at, end, fmt.Sprintf("%s.%s: %q is not a colour; write theme.<role> or customColor.<name>, or a CSS colour such as #rrggbb",
				e.Name, pd.Name, c.Val), "")
		default:
			fail("a color like #3b82f6 or a role like surfaceContainerHigh")
		}

	case TypeEnum:
		name, ok := literalText(val)
		if !ok {
			fail("an identifier (" + strings.Join(pd.Enum, ", ") + ")")
			return
		}
		for _, allowed := range pd.Enum {
			if name == allowed {
				return
			}
		}
		v.add(at, end, fmt.Sprintf("%s.%s has no value %q", e.Name, pd.Name, name), syntax.Suggest(name, pd.Enum))
	}
}

// checkNumeric accepts a number, a percentage, a reference or an arithmetic
// expression. Percentages only make sense where a parent offers a width or
// height; more than one `%` in one value would mix unrelated parent axes, so
// the whole value must be one percentage.
func (v *validator) checkNumeric(e *syntax.Element, pd *Prop, val syntax.Value) bool {
	switch x := val.(type) {
	case *syntax.Number:
		return true
	case *syntax.Percent:
		if !percentAllowed(pd.Name) {
			v.add(x.At, x.At+1,
				fmt.Sprintf("%s.%s: a percentage is only supported for width, height, size and opacity", e.Name, pd.Name), "")
		}
		return true
	case *syntax.Ref:
		return true // the target is checked in walkRefs, after every id exists
	case *syntax.Nil:
		if !NullableProp(pd.Name) {
			v.add(x.At, x.At+4,
				fmt.Sprintf("%s.%s cannot be nil: only an inherited side or a size can (margin, padding, radius, border, a Positioned edge, or width/height/size/min/max)", e.Name, pd.Name), "")
		}
		return true
	case *syntax.Index:
		// A map or a list entry is a value of its container's element type,
		// which the checker does not resolve here; the runtime reads it.
		return true
	case *syntax.Call:
		// Every call is resolved in walkRefs, where its result type is checked
		// against the property; checking here too would report the same mistake
		// twice.
		return true
	case *syntax.Binary, *syntax.Unary, *syntax.Ternary:
		if valueHasPercent(val) && !percentAllowed(pd.Name) {
			v.add(val.Pos(), val.Pos()+1,
				fmt.Sprintf("%s.%s: a percentage is only supported for width, height, size and opacity", e.Name, pd.Name), "")
		}
		return true
	}
	return false
}

// percentAllowed reports whether a property resolves a percentage. Size uses
// the parent's space; opacity uses the whole range, so 50% is 0.5.
func percentAllowed(name string) bool {
	return name == "width" || name == "height" || name == "size" || name == "opacity"
}

// checkDecoration checks the keywords a `decoration` value combines. `none`
// stands alone; the other three may appear together.
func (v *validator) checkDecoration(e *syntax.Element, pd *Prop, text string, at, end syntax.Pos) {
	words := strings.Fields(text)
	for _, w := range words {
		switch w {
		case "underline", "overline", "line-through":
		case "none":
			if len(words) > 1 {
				v.add(at, end, fmt.Sprintf("%s.%s: `none` cannot be combined with another decoration", e.Name, pd.Name), "")
				return
			}
		default:
			v.add(at, end, fmt.Sprintf("%s.%s has no decoration %q", e.Name, pd.Name, w),
				syntax.Suggest(w, []string{"none", "underline", "overline", "line-through"}))
			return
		}
	}
}

// checkShadow checks a shadow list: offsets, a non-negative blur and spread, and
// a colour that is a hex literal or a name. A shadow is CSS-shaped, so the
// validator's job is the shape, not the numbers: a negative offset is how every
// text shadow works.
func (v *validator) checkShadow(e *syntax.Element, pd *Prop, sh *syntax.Shadow) {
	for _, l := range sh.Layers {
		if l.Blur < 0 || l.Spread < 0 {
			v.add(l.At, l.At+1,
				fmt.Sprintf("%s.%s: blur and spread cannot be negative", e.Name, pd.Name), "")
		}
		switch c := l.Color.(type) {
		case nil, *syntax.Color:
		case *syntax.Ref:
			// `theme.primary` or `customColor.brand`: the namespace is what
			// keeps the scheme and the app's own names apart. An unknown name is
			// invisible here and warns at runtime, like a colour property.
			if c.ID != "theme" && c.ID != "customColor" || c.Prop == "" {
				v.add(c.At, c.At+syntax.Pos(len(c.ID)+len(c.Prop)+1),
					fmt.Sprintf("%s.%s: a shadow color names theme.<role> or customColor.<name>", e.Name, pd.Name), "")
			}
		case *syntax.String:
			if _, ok := csscolor.ParseWithOpacity(c.Val); !ok {
				v.add(c.At, c.At+syntax.Pos(len(c.Val)+2),
					fmt.Sprintf("%s.%s is not a valid shadow color: %q", e.Name, pd.Name, c.Val), "")
			}
		case *syntax.Ident:
			v.add(c.At, c.At+syntax.Pos(len(c.Val)),
				fmt.Sprintf("%s.%s: a shadow color needs its namespace: theme.%s or customColor.<name>",
					e.Name, pd.Name, c.Val), "")
		default:
			v.add(l.At, l.At+1,
				fmt.Sprintf("%s.%s: a shadow color is a hex literal, a CSS name, or theme.<role>/customColor.<name>", e.Name, pd.Name), "")
		}
	}
}

// globalProp validates the two namespaces an expression can read besides node
// properties. They are reserved ids, so a design cannot shadow them.
func globalProp(id, prop string) (bool, string) {
	var names []string
	switch id {
	case "app":
		names = []string{"theme", "mode", "systemMode", "systemLanguage", "language", "dark", "os",
			"statusBarHeight", "navigationBarHeight", "safeAreaLeft", "safeAreaRight", "keyboardHeight", "textScale", "reduceMotion"}
	case "window":
		names = []string{"width", "height", "minimized", "minimizable", "maximized", "maximizable", "resizable", "fullscreen"}
	default:
		return true, ""
	}
	for _, n := range names {
		if n == prop {
			return true, ""
		}
	}
	return false, syntax.Suggest(prop, names)
}

func typeName(t ValueType) string { return t.String() }

// isExprValue reports whether a value is computed rather than a literal.
func isExprValue(v syntax.Value) bool {
	switch v.(type) {
	// A builtin call is a value too: `width: max(120, min(window.width / 3, 480))`
	// is evaluated at runtime like any other expression.
	case *syntax.Ref, *syntax.Index, *syntax.Binary, *syntax.Unary, *syntax.Ternary, *syntax.Call:
		return true
	}
	return false
}

// walkRefs checks every reference once all ids are known, so a forward
// reference works like a backward one.
func (v *validator) walkRefs(e *syntax.Element) {
	def, ok := Lookup(e.Name)
	if !ok {
		// A slot wrapper has no definition of its own, but the elements the
		// caller wrote inside it still need their references checked. An
		// unknown element already has its diagnostic from walk.
		for _, m := range e.Members {
			switch x := m.(type) {
			case *syntax.Element:
				v.walkRefs(x)
			case *syntax.Block:
				v.walkBlockRefs(x)
			}
		}
		return
	}
	for _, p := range e.Props() {
		if ev, ok := Event(p.Name); ok && def.HasEvent(p.Name) {
			v.checkEventValue(e, ev, p)
			continue
		}
		v.checkRefs(e, def.Prop(p.Name), p.Value)
	}
	for _, m := range e.Members {
		switch x := m.(type) {
		case *syntax.Element:
			v.walkRefs(x)
		case *syntax.Block:
			v.walkBlockRefs(x)
		}
	}
}
