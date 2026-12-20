package lsp

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// fragmentAt reports the import whose alias is the element the cursor sits in,
// so a fragment instance body completes with that fragment's props.
func (s *Server) fragmentAt(d *document, file *syntax.File, src []byte, off int) (syntax.Import, bool) {
	if file == nil {
		return syntax.Import{}, false
	}
	name := enclosingElementName(file, src, off)
	if name == "" {
		return syntax.Import{}, false
	}
	for _, imp := range file.Imports {
		if imp.Alias == name {
			return imp, true
		}
	}
	return syntax.Import{}, false
}

// importFile parses the file an import points at: the editor's buffer when it
// has one open, the file on disk otherwise. A broken or missing fragment gives
// nil, and completion falls back to the schema only.
func (s *Server) importFile(d *document, imp syntax.Import) *syntax.File {
	target, ok := s.resolveImport(d, imp.Path)
	if !ok {
		return nil
	}
	if open, ok := s.docs[pathToURI(target)]; ok {
		f, diag := syntax.Parse(open.text)
		if diag.Empty() {
			return f
		}
		return nil
	}
	src, err := os.ReadFile(target)
	if err != nil {
		return nil
	}
	f, diag := syntax.ParseNamed(src, target)
	if !diag.Empty() {
		return nil
	}
	return f
}

// fragmentMemberItems lists what an instance can write inside a fragment: the
// props the fragment declares, the properties its root lets the instance
// override, and the slots it fills.
func (s *Server) fragmentMemberItems(d *document, imp syntax.Import) []completionResult {
	frag := s.importFile(d, imp)
	if frag == nil || frag.Root == nil {
		return nil
	}
	out := make([]completionResult, 0, len(frag.Props)+8)
	for _, pr := range frag.Props {
		out = append(out, completionResult{
			Label:         pr.Name,
			Kind:          kindProperty,
			Detail:        imp.Alias + "." + pr.Name + " · " + pr.Type.String(),
			Documentation: &doc{Kind: "markdown", Value: "**" + pr.Name + "** on `" + imp.Alias + "`\n\n" + declDoc(pr, "props")},
		})
	}
	// An instance property the fragment does not declare replaces the root's
	// own value, so those names work here too.
	if def, ok := schema.Lookup(frag.Root.Name); ok {
		for _, p := range def.Attrs {
			out = append(out, completionResult{
				Label:         p.Name,
				Kind:          kindProperty,
				Detail:        propDetail(frag.Root.Name+" root", p),
				Documentation: &doc{Kind: "markdown", Value: propDoc(frag.Root.Name, p)},
			})
		}
	}
	for _, slot := range fragmentSlots(frag) {
		out = append(out, completionResult{
			Label:         slot,
			Kind:          kindKeyword,
			Detail:        "slot",
			Documentation: &doc{Kind: "markdown", Value: "**" + slot + " { … }**\n\nElements written here appear where `" + imp.Alias + "` writes `" + slot + "`."},
		})
	}
	return out
}

// fragmentProp resolves the prop a fragment instance property names, so the
// value after it completes like the declared type.
func (s *Server) fragmentProp(d *document, file *syntax.File, src []byte, off int, prop string) *syntax.Prop {
	imp, ok := s.fragmentAt(d, file, src, off)
	if !ok {
		return nil
	}
	frag := s.importFile(d, imp)
	if frag == nil {
		return nil
	}
	return frag.Prop(prop)
}

// fragmentValueItems offers the values a fragment-instance property accepts: the
// declared type's own values when the prop exists, plus what any value position
// has.
func fragmentValueItems(file *syntax.File, prop string, frag *syntax.Prop, prefix string) []completionResult {
	var out []completionResult
	if frag != nil {
		switch frag.Type.Kind {
		case syntax.TypeFunc:
			for _, st := range visibleStoresFor(file, file.Src) {
				for _, f := range st.Fields {
					if f.Type.Kind == syntax.TypeFunc {
						out = append(out, handlerCallItem("store."+st.Name, f.Name, f.Type.String()))
					}
				}
			}
			return out
		case syntax.TypeSlice, syntax.TypeMap:
			for _, l := range listVars(file) {
				out = append(out, completionResult{Label: l, Kind: kindVariable, Detail: "list · " + frag.Type.String()})
			}
			return out
		case syntax.TypeScalar:
			switch typeNameOf(frag.Type.Name) {
			case "bool":
				return []completionResult{
					{Label: "true", Kind: kindKeyword, Detail: "bool"},
					{Label: "false", Kind: kindKeyword, Detail: "bool"},
				}
			case "color":
				return append(out, colourItems("")...)
			}
		}
	}
	for _, st := range visibleStoresFor(file, file.Src) {
		for _, f := range st.Fields {
			if f.Type.Kind == syntax.TypeFunc {
				continue
			}
			name := "store." + st.Name + "." + f.Name
			out = append(out, completionResult{
				Label:         name,
				InsertText:    name,
				Kind:          kindVariable,
				Detail:        name + " · " + f.Type.String(),
				Documentation: &doc{Kind: "markdown", Value: "**" + name + "**\n\n" + declDoc(f, "store field")},
			})
		}
	}
	if frag == nil || frag.Type.Kind == syntax.TypeScalar {
		out = append(out, builtinItems()...)
	}
	for _, id := range fileIDElements(file) {
		out = append(out, completionResult{Label: id.name, Kind: kindVariable, Detail: "id · " + id.kind})
	}
	return out
}

// fragmentSlots lists the slots a fragment takes, as the call writes them.
func fragmentSlots(frag *syntax.File) []string {
	var out []string
	seen := map[string]bool{}
	add := func(name string) {
		if strings.HasPrefix(name, "$") && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	if frag == nil || frag.Root == nil {
		return nil
	}
	syntax.WalkElements(frag.Root, func(e *syntax.Element) {
		for _, kid := range e.Children() {
			add(kid.Name)
		}
	})
	sort.Strings(out)
	return out
}

// eventSignature writes an event's payload as parameter names and a function
// snippet for completion.
func eventSignature(payload []syntax.Field) (params, snippet string) {
	parts := make([]string, len(payload))
	names := make([]string, len(payload))
	for i, f := range payload {
		name := f.Name
		if name == "" {
			name = "value"
		}
		parts[i] = name + " " + f.Type.String()
		names[i] = name
	}
	params = strings.Join(parts, ", ")
	snippet = "func(" + params + ") { … }"
	return params, snippet
}

// eventPropertyAt finds an event property name under off. Events are not schema
// attrs: the element lists their names and the schema keeps the payload, so
// the hover asks both. An event on a fragment instance is applied to the
// fragment's root, so that root's element decides whether it is accepted.
func (s *Server) eventPropertyAt(d *document, file *syntax.File, off int) (int, int, *syntax.Element, schema.EventDef, bool) {
	el := elementAt(file, off)
	if el == nil {
		return 0, 0, nil, schema.EventDef{}, false
	}
	def, ok := schema.Lookup(el.Name)
	if !ok {
		if imp, found := s.fragmentAt(d, file, d.text, off); found && imp.Alias == el.Name {
			if frag := s.importFile(d, imp); frag != nil && frag.Root != nil {
				def, ok = schema.Lookup(frag.Root.Name)
			}
		}
	}
	if !ok {
		return 0, 0, nil, schema.EventDef{}, false
	}
	for _, p := range el.Props() {
		start, end := int(p.NameAt), int(p.NameAt)+len(p.Name)
		if off < start || off > end || !def.HasEvent(p.Name) {
			continue
		}
		ev, ok := schema.Event(p.Name)
		return start, end, el, ev, ok
	}
	return 0, 0, nil, schema.EventDef{}, false
}

// eventDoc is the hover of an event property: the function it expects and how
// a design supplies one.
func eventDoc(el string, ev schema.EventDef) string {
	params, _ := eventSignature(ev.Payload)
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** on `%s`\n\nHandler: `func(%s)`", ev.Name, el, params)
	if msg := eventPayloadDoc(ev.Name); msg != "" {
		b.WriteString("\n\n" + msg)
	} else if len(ev.Payload) == 0 {
		b.WriteString("\n\nThe handler takes no parameters.")
	}
	fmt.Fprintf(&b, "\n\nTakes a function value, not a call: `%s: store.App.handler`, a setup function, "+
		"a handler prop (`props.%s`), or an inline `func(%s) { … }`. An inline handler captures "+
		"the loop row, `props` and the stores around it.", ev.Name, ev.Name, params)
	return b.String()
}

// eventPayloadDoc says what an event's parameters carry, where the name alone
// does not.
func eventPayloadDoc(name string) string {
	switch name {
	case "onToggle":
		return "`value` is the new checked state."
	case "onChange":
		return "`value` is the new value."
	case "onEdit":
		return "`value` is the field's new text."
	case "onSubmit":
		return "`value` is the submitted text."
	case "onSelect":
		return "`value` is the selected index."
	case "onHover":
		return "`value` is the hovered entry's index."
	case "onScroll":
		return "`x` and `y` are the scroll offsets, `maxX` and `maxY` their maximum, and " +
			"`byUser` says whether the reader moved them."
	case "onPlay", "onPause", "onEnd":
		return "`value` is the position in seconds."
	case "onCancel", "onOK":
		return "`value` is the picker's value: a time or a colour."
	}
	return ""
}

// handlerCallItem is the completion item for calling a store handler.
func handlerCallItem(ns, name, sig string) completionResult {
	detail := "handler call"
	if sig != "" {
		detail += " · " + sig
	}
	return completionResult{
		Label:         ns + "." + name,
		InsertText:    ns + "." + name,
		Kind:          kindFunction,
		Detail:        detail,
		Documentation: &doc{Kind: "markdown", Value: "**" + ns + "." + name + "**\n\nHandler value; pass it without parentheses to an event, or call it from setup or a value position."},
	}
}

// fragmentPropertyAt returns the property of a fragment instance under off and
// the prop the fragment declares for it.
func (s *Server) fragmentPropertyAt(d *document, file *syntax.File, off int) (int, int, *syntax.Prop, bool) {
	el := elementAt(file, off)
	if el == nil {
		return 0, 0, nil, false
	}
	imp, ok := s.fragmentAt(d, file, d.text, off)
	if !ok || imp.Alias != el.Name {
		return 0, 0, nil, false
	}
	for _, p := range el.Props() {
		start, end := int(p.NameAt), int(p.NameAt)+len(p.Name)
		if off < start || off > end {
			continue
		}
		frag := s.importFile(d, imp)
		if frag == nil {
			return 0, 0, nil, false
		}
		pr := frag.Prop(p.Name)
		if pr == nil {
			return 0, 0, nil, false
		}
		return start, end, pr, true
	}
	return 0, 0, nil, false
}

// fragmentAliasAt names the fragment instance the cursor is inside.
func fragmentAliasAt(file *syntax.File, off int) string {
	if el := elementAt(file, off); el != nil {
		return el.Name
	}
	return ""
}

// fragmentDoc explains a fragment alias: what the instance can pass and fill.
func fragmentDoc(imp syntax.Import, frag *syntax.File) string {
	var b strings.Builder
	b.WriteString("**" + imp.Alias + "** — fragment\n\nImported from `" + imp.Path + "`.")
	if len(frag.Props) > 0 {
		b.WriteString("\n\nProps: ")
		for i, pr := range frag.Props {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString("`" + pr.Name + " " + pr.Type.String() + "`")
		}
	}
	if slots := fragmentSlots(frag); len(slots) > 0 {
		b.WriteString("\n\nSlots: " + strings.Join(slots, ", "))
	}
	return b.String()
}
