package lsp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

func (s *Server) hover(raw json.RawMessage) any {
	d, pos, ok := s.atPos(raw)
	if !ok {
		return nil
	}
	idx := newLineIndex(d.text)
	off := idx.offset(pos)
	file, diag := s.parseDoc(d)
	if !diag.Empty() || file == nil {
		return nil
	}
	if st, ok := setupAt(file, off); ok {
		if start, end, member, ok := routerGoMemberAt(st.Code, off-int(st.Body)); ok {
			body := routerNamespaceDoc()
			if member != "" {
				if v, ok := routerMethodDoc(member); ok {
					body = v
				}
			}
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: body},
				"range":    idx.at(int(st.Body)+start, int(st.Body)+end),
			}
		}
	}
	if lit, _, ok := inlineAt(file, off); ok {
		if start, end, member, ok := routerGoMemberAt(lit.Body, off-int(lit.BodyAt)); ok {
			body := routerNamespaceDoc()
			if member != "" {
				if v, ok := routerMethodDoc(member); ok {
					body = v
				}
			}
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: body},
				"range":    idx.at(int(lit.BodyAt)+start, int(lit.BodyAt)+end),
			}
		}
	}

	// A declaration explains itself: its Go type and what it holds.
	for _, pr := range file.Props {
		if start, end := int(pr.NameAt), int(pr.NameAt)+len(pr.Name); off >= start && off <= end {
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: "**props." + pr.Name + "**\n\n" + declDoc(pr, "props")},
				"range":    idx.at(start, end),
			}
		}
	}
	// A merged store or shape keeps its own file's offsets, so only the ones
	// written in this document can be found by position.
	for _, st := range file.Stores {
		if !s.localSource(d, st.Src) {
			continue
		}
		if start, end := int(st.NameAt), int(st.NameAt)+len(st.Name); off >= start && off <= end {
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: "**store " + st.Name + "**\n\n" + storeDoc(&st)},
				"range":    idx.at(start, end),
			}
		}
		for _, f := range st.Fields {
			start, end := int(f.NameAt), int(f.NameAt)+len(f.Name)
			if off >= start && off <= end {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: "**store." + st.Name + "." + f.Name + "**\n\n" + declDoc(f, "store field")},
					"range":    idx.at(start, end),
				}
			}
		}
	}
	// A shape's field explains itself too.
	for _, sh := range file.Shapes {
		if !s.localSource(d, sh.Src) {
			continue
		}
		for _, f := range sh.Fields {
			start, end := int(f.NameAt), int(f.NameAt)+len(f.Name)
			if off >= start && off <= end {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: "**" + sh.Name + "." + f.Name + "**\n\n" + declDoc(f, "row")},
					"range":    idx.at(start, end),
				}
			}
		}
	}
	// A bare loop variable is a value, and its fields are the shape it holds.
	if start, end, v := loopVarAt(file, off); v != "" {
		return map[string]any{
			"contents": doc{Kind: "markdown", Value: loopVarDoc(file, d.text, off, v)},
			"range":    idx.at(start, end),
		}
	}
	if start, end, el := elementNameAt(file, off); el != nil {
		if strings.HasPrefix(el.Name, "$") {
			value := slotDoc
			if owner := componentdef.SlotOwner(el.Name); owner != "" {
				value = builtinSlotDoc(owner, el.Name)
			} else if el.Name != "$children" {
				value = namedSlotDoc(el.Name)
			}
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: value},
				"range":    idx.at(start, end),
			}
		}
		if def, ok := schema.Lookup(el.Name); ok {
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: elementDoc(def)},
				"range":    idx.at(start, end),
			}
		}
		// An instance of a fragment: say what it takes.
		if imp, ok := s.fragmentAt(d, file, d.text, off); ok && imp.Alias == el.Name {
			if frag := s.importFile(d, imp); frag != nil {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: fragmentDoc(imp, frag)},
					"range":    idx.at(start, end),
				}
			}
		}
		return map[string]any{
			"contents": doc{Kind: "markdown", Value: "**" + el.Name + "**"},
			"range":    idx.at(start, end),
		}
	}
	// A fragment instance's property is not in the schema, but the fragment
	// declares it.
	if start, end, pr, ok := s.fragmentPropertyAt(d, file, off); ok {
		return map[string]any{
			"contents": doc{Kind: "markdown", Value: "**" + pr.Name + "** on `" + fragmentAliasAt(file, off) + "`\n\n" + declDoc(*pr, "props")},
			"range":    idx.at(start, end),
		}
	}
	// An event is not a schema attr: it names the function the event calls, so
	// its hover is the signature the design has to provide.
	if start, end, el, ev, ok := s.eventPropertyAt(d, file, off); ok {
		return map[string]any{
			"contents": doc{Kind: "markdown", Value: eventDoc(el.Name, ev)},
			"range":    idx.at(start, end),
		}
	}
	if start, end, el, prop := propertyAt(file, off); prop != nil {
		return map[string]any{
			"contents": doc{Kind: "markdown", Value: propDoc(el.Name, *prop)},
			"range":    idx.at(start, end),
		}
	}
	// A setup name explains its declaration, from the design or the setup body.
	// It runs after the property names: a prop may share the name of the setup
	// function that fills it, and the property is what the cursor is on.
	if sn, ok := setupNameAt(file, off); ok {
		return map[string]any{
			"contents": doc{Kind: "markdown", Value: setupDoc(file, sn.name, sn.scope)},
			"range":    idx.at(sn.decl, sn.decl+len(sn.name)),
		}
	}
	// A reference reads another element by id: `abc.width` explains either the
	// element it names or the property it reads.
	if r := refAt(file, off); r != nil {
		if key, seg, ok := stateRefAt(r, off); ok && seg >= len(r.Path) {
			start, end := refSegmentRange(r, seg)
			value := stateNamespaceDoc
			if seg > len(r.Path) {
				value = stateKeyDoc(key)
			}
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: value},
				"range":    idx.at(start, end),
			}
		}
		propStart := int(r.At) + len(r.ID) + 1
		// A loop variable and the field it reads explain themselves.
		if doc, ok := loopRefDoc(file, d.text, off, r); ok {
			return map[string]any{
				"contents": doc,
				"range":    idx.at(int(r.At), int(r.At)+len(r.ID)+1),
			}
		}
		if r.ID == "theme" || r.ID == "customColor" {
			// A colour reference: the first half names the namespace, the second
			// the colour.
			if off < propStart {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: namespaceDoc(r.ID)},
					"range":    idx.at(int(r.At), int(r.At)+len(r.ID)),
				}
			}
			body := colourRefDoc(r.ID, r.Prop)
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: body},
				"range":    idx.at(propStart, propStart+len(r.Prop)),
			}
		}
		if hasParentStep(r) && (r.ID == "parent" || refSegment(r, off) > 0) {
			target, ok := parentTarget(file, r, off)
			if !ok {
				return nil
			}
			seg := refSegment(r, off)
			start, end := refSegmentRange(r, seg)
			if prop, isProp := parentProperty(r, off); isProp {
				if el, ok := schema.Lookup(target.Name); ok {
					if pd := el.Prop(prop); pd != nil {
						return map[string]any{
							"contents": doc{Kind: "markdown", Value: propDoc(el.Name, *pd)},
							"range":    idx.at(start, end),
						}
					}
				}
			}
			if el, ok := schema.Lookup(target.Name); ok {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: elementDoc(el)},
					"range":    idx.at(start, end),
				}
			}
			return nil
		}
		if r.ID == "router" {
			if off < propStart {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: routerNamespaceDoc()},
					"range":    idx.at(int(r.At), int(r.At)+len(r.ID)),
				}
			}
			if value, ok := routerMethodDoc(r.Prop); ok {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: value},
					"range":    idx.at(propStart, propStart+len(r.Prop)),
				}
			}
			return map[string]any{
				"contents": doc{Kind: "markdown", Value: "**router." + r.Prop + "** is not a Router action." + syntax.Suggest(r.Prop, schema.RouterMethods)},
				"range":    idx.at(propStart, propStart+len(r.Prop)),
			}
		}
		if r.ID == "props" {
			// Either half of props.title explains the prop.
			if pr := file.Prop(r.Prop); pr != nil {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: declaredPropDoc(*pr)},
					"range":    idx.at(propStart, propStart+len(r.Prop)),
				}
			}
			return nil
		}
		if off >= propStart {
			if id, ok := idElementAt(file, r.ID); ok {
				if schema.NodeMethod(r.Prop) && (kindHasNodeMethod(id.kind, r.Prop) || schema.ScrollMethod(r.Prop)) {
					return map[string]any{
						"contents": doc{Kind: "markdown", Value: nodeMethodDoc(r.Prop)},
						"range":    idx.at(propStart, propStart+len(r.Prop)),
					}
				}
				if el, ok := schema.Lookup(id.kind); ok {
					if pd := el.Prop(r.Prop); pd != nil {
						return map[string]any{
							"contents": doc{Kind: "markdown", Value: propDoc(el.Name, *pd)},
							"range":    idx.at(propStart, propStart+len(r.Prop)),
						}
					}
				}
			}
			return nil
		}
		if id, ok := idElementAt(file, r.ID); ok {
			kind := id.kind
			if el, ok := schema.Lookup(kind); ok {
				return map[string]any{
					"contents": doc{Kind: "markdown", Value: "**" + r.ID + "**\n\n" + elementDoc(el)},
					"range":    idx.at(int(r.At), int(r.At)+len(r.ID)),
				}
			}
		}
		return nil
	}
	// A value in an enum, icon or colour position explains itself.
	if start, end, prop, value, bare := valueAt(file, off); value != "" {
		summary := fmt.Sprintf("`%s` for `%s`", value, prop.Name)
		if bare && prop.Type == schema.TypeString && !schema.BareStringProp(prop.Name) {
			if _, ok := loopVarDeclAt(file, start, value); ok {
				summary = "**" + value + "** — loop variable"
			} else {
				summary = fmt.Sprintf("`%s` is not a variable; a string value needs quotes, as \"%s\"", value, value)
			}
		} else if isIconProp(prop.Name) {
			summary = "Material Symbols icon `" + value + "`"
		} else if prop.Type == schema.TypeColor {
			summary = colourDoc(value)
		}
		return map[string]any{
			"contents": doc{Kind: "markdown", Value: summary},
			"range":    idx.at(start, end),
		}
	}
	return nil
}

// stateRefAt reports whether r reads an element state, `parent.state.hover`,
// and which segment off sits on: the `state` word is len(r.Path), the key
// len(r.Path)+1.
func stateRefAt(r *syntax.Ref, off int) (string, int, bool) {
	steps := make([]string, 0, len(r.Path)+2)
	steps = append(steps, r.ID, r.Prop)
	steps = append(steps, r.Path...)
	if len(steps) < 3 || steps[len(steps)-2] != "state" {
		return "", 0, false
	}
	seg := refSegment(r, off)
	if seg < 0 || seg >= len(steps) {
		return "", 0, false
	}
	return steps[len(steps)-1], seg, true
}

// stateNamespaceDoc explains the `state` word in a reference.
const stateNamespaceDoc = "**state**\n\nThe interaction state of the element before it: `hover`, " +
	"`pressed`, `focus`, `disabled`, `checked`, `selected`, `expanded`, and their opposites. " +
	"It is a bool, the same one a `state { … }` modifier matches."

// stateKeyDoc explains one state key read as a value.
func stateKeyDoc(name string) string {
	switch name {
	case "hover":
		return "**state.hover**\n\nTrue while the pointer is over the element or one of its children."
	case "active", "pressed":
		return "**state." + name + "**\n\nTrue while a pointer press is held on the element."
	case "focus":
		return "**state.focus**\n\nTrue while the element holds keyboard focus."
	case "disabled":
		return "**state.disabled**\n\nThe component's `disabled` property."
	case "enabled":
		return "**state.enabled**\n\nTrue unless the component is disabled."
	case "checked":
		return "**state.checked**\n\nThe component's `checked` property."
	case "unchecked":
		return "**state.unchecked**\n\nTrue unless the component is checked."
	case "selected":
		return "**state.selected**\n\nThe component's `selected` property."
	case "expanded":
		return "**state.expanded**\n\nThe component's `expanded` property."
	case "collapsed":
		return "**state.collapsed**\n\nTrue unless the component is expanded."
	}
	return "**state." + name + "**"
}

// colourDoc explains a colour value: a scheme role follows the theme, a custom
// name follows the app, and anything else is a typo the runtime warns about.
func colourDoc(name string) string {
	if _, ok := (m3.Colors{}).Role(name); ok {
		return "`" + name + "` is a theme colour, but a role is a reference: write " +
			"`theme." + name + "` so it follows the light/dark scheme."
	}
	if strings.HasPrefix(name, "#") {
		return "`" + name + "` is a fixed hex literal: it does not follow the scheme."
	}
	if csscolor.IsName(name) {
		return "`" + name + "` is a CSS colour name, so its value is the same in every theme."
	}
	low := strings.ToLower(name)
	if strings.HasPrefix(low, "rgb(") || strings.HasPrefix(low, "rgba(") ||
		strings.HasPrefix(low, "hsl(") || strings.HasPrefix(low, "hsla(") {
		return "`" + name + "` is a CSS colour function. Its alpha is the fourth argument, " +
			"0..1 or a percentage."
	}
	if csscolor.IsGradient(name) {
		return "`" + name + "` is a CSS gradient. The stops may carry a position " +
			"(`0%`, `50%`, `100%`); a missing one is spread between its neighbours."
	}
	return "`" + name + "` is not a colour. Write `customColor." + name + "` for a colour " +
		"the app defines with `ui.SetCustomColor`, or a CSS colour such as `#rrggbb`."
}

// namespaceDoc explains one of the two colour namespaces.
func namespaceDoc(id string) string {
	if id == "theme" {
		return "**theme**\n\nThe colour scheme: `theme.primary`, `theme.onSurface`. " +
			"A role follows the light/dark scheme, so one design serves both."
	}
	return "**customColor**\n\nA colour the app defined with `ui.SetCustomColor`. " +
		"The names live in Go, so completion cannot list them."
}

// colourRefDoc explains the second half of a colour reference.
func colourRefDoc(id, name string) string {
	if id != "theme" {
		return "**customColor." + name + "**\n\nA colour the app defined with " +
			"`ui.SetCustomColor(\"" + name + "\", …)`. If nothing defines it, the runtime " +
			"logs a warning and draws `onSurface`."
	}
	if _, ok := (m3.Colors{}).Role(name); !ok {
		hint := syntax.Suggest(name, m3.ColorRoles())
		return "**theme." + name + "** is not a theme colour." + hint
	}
	return "**theme." + name + "**\n\nA theme role: it follows the light/dark scheme."
}

// colourRoleItems lists the scheme's roles, prefixed so a member completion
// shows `theme.primary` as the whole reference.
func colourRoleItems(prefix string) []completionResult {
	out := make([]completionResult, 0, len(m3.ColorRoles()))
	for _, v := range m3.ColorRoles() {
		out = append(out, completionResult{
			Label: prefix + v, InsertText: prefix + v, Kind: kindColor,
			Detail: "theme colour",
			Documentation: &doc{Kind: "markdown", Value: "**" + prefix + v + "**\n\n" +
				"A theme role: it follows the light/dark scheme."},
		})
	}
	return out
}

// colourItems completes a colour position: the two references, the theme roles,
// the CSS names a design may write, then a gradient snippet.
func colourItems(elName string) []completionResult {
	out := make([]completionResult, 0, len(m3.ColorRoles())+16)
	out = append(out,
		completionResult{
			Label: "theme", InsertText: "theme.", Kind: kindVariable,
			Detail: "theme.<role> · follows the scheme",
			Documentation: &doc{Kind: "markdown", Value: "**theme.<role>**\n\n" +
				"The scheme's colour: `theme.primary`, `theme.surfaceContainerHigh`. " +
				"It follows the light/dark scheme."},
		},
		completionResult{
			Label: "customColor", InsertText: "customColor.", Kind: kindVariable,
			Detail: "customColor.<name> · app-defined",
			Documentation: &doc{Kind: "markdown", Value: "**customColor.<name>**\n\n" +
				"A colour the app defined with `ui.SetCustomColor`. The name is Go's, " +
				"so completion cannot list it."},
		},
	)
	for _, v := range m3.ColorRoles() {
		out = append(out, completionResult{
			Label: "theme." + v, InsertText: "theme." + v, Kind: kindColor,
			Detail: "colour role",
			Documentation: &doc{
				Kind: "markdown",
				Value: "Theme role: follows the scheme. A `#rrggbb` literal stays fixed, " +
					"and a name the app defines with `ui.SetCustomColor` follows the app.",
			},
		})
	}
	for _, v := range []string{"white", "black", "red", "green", "blue", "transparent"} {
		out = append(out, completionResult{
			Label: v, Kind: kindColor, Detail: "CSS colour name",
			Documentation: &doc{Kind: "markdown", Value: colourDoc(v)},
		})
	}
	out = append(out, completionResult{
		Label:      `"linear-gradient(…)"`,
		InsertText: `"linear-gradient(90deg, `,
		Kind:       kindColor, Detail: "CSS gradient",
		Documentation: &doc{Kind: "markdown", Value: "**linear-gradient(angle, stop, stop …)**\n\n" +
			"Fills the box along an angle: `90deg` points right, `0deg` up. Only " +
			"`background` takes one, and a stop may be a literal, a CSS name, " +
			"`theme.<role>` or `customColor.<name>`."},
	})
	out = append(out, completionResult{
		Label:      `"radial-gradient(…)"`,
		InsertText: `"radial-gradient(circle, `,
		Kind:       kindColor, Detail: "CSS gradient",
		Documentation: &doc{Kind: "markdown", Value: "**radial-gradient(size, stop, stop …)**\n\n" +
			"Fills the box out from its centre. `circle` and `closest-side` are accepted and the " +
			"element's own box is the circle."},
	})
	return out
}
