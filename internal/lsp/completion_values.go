package lsp

import (
	"fmt"
	"sort"
	"strings"

	"github.com/goi-gui/goi/internal/highlight"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/text"
)

func valueItems(file *syntax.File, prop string, src []byte, off int, prefix string, inString bool, frag *syntax.Prop) ([]completionResult, bool) {
	elName := enclosingElementName(file, src, off)
	el, ok := schema.Lookup(elName)
	var out []completionResult
	var truncated bool
	if !ok {
		// A fragment instance: its props are not in the schema, so the values
		// offered are the ones any value position has.
		return append(fragmentValueItems(file, prop, frag, prefix), setupValueItems(file, off)...), false
	}
	if pd := el.Prop(prop); pd != nil {
		if pd.Type == schema.TypeNumber && schema.NullableProp(prop) {
			out = append(out, completionResult{
				Label: "nil", Kind: kindKeyword,
				Detail: prop + ": nil · follows the inherited value",
			})
		}
		switch {
		case isIconProp(prop) && pd.Type == schema.TypeString:
			out, truncated = iconItems(prefix, inString)
		case pd.Type == schema.TypeBool:
			for _, v := range []string{"true", "false"} {
				out = append(out, completionResult{Label: v, Kind: kindKeyword, Detail: "bool"})
			}
		case pd.Type == schema.TypeEnum:
			for _, v := range pd.Enum {
				out = append(out, completionResult{
					Label: v, Kind: kindEnumMember,
					Detail: prop + ": " + v,
				})
			}
		case pd.Type == schema.TypeColor:
			out = append(out, colourItems(elName)...)
		case prop == "rotate":
			for _, v := range []string{"none", "90deg", "180deg", "0.25turn", "x 90deg", "y 90deg", "z 45deg", "1 1 1 90deg"} {
				out = append(out, completionResult{
					Label: v, Kind: kindKeyword, Detail: "rotate",
					Documentation: &doc{Kind: "markdown", Value: "**" + v + "**"},
				})
			}
		case prop == "language" && elName == "Code":
			// Code's language is a plain string in the schema, because an
			// unknown one must still draw; the lexers the highlighter ships are
			// what a reader wants to pick from here.
			out, truncated = languageItems(prefix, inString)
		case pd.Type == schema.TypeID:
			for _, id := range fileIDElements(file) {
				out = append(out, completionResult{Label: id.name, Kind: kindConstant, Detail: "id · " + id.kind})
			}
		}
	}
	// An expression may read a node by its id: `width: abc.width` reads
	// property `width` of the element whose `id: abc`. Offer the ids
	// wherever a value goes, next to the property's own values.
	for _, id := range fileIDElements(file) {
		out = append(out, completionResult{
			Label:         id.name,
			Kind:          kindVariable,
			Detail:        "id · " + id.kind,
			Documentation: &doc{Kind: "markdown", Value: "**" + id.name + "**\n\n`" + id.kind + "` element declared with `id: " + id.name + "`.\n\nRead its properties with `" + id.name + ".width`, `" + id.name + ".visible`, and so on."},
		})
	}
	pd := el.Prop(prop)
	if !isIconProp(prop) && (pd == nil || pd.Type == schema.TypeString || pd.Type == schema.TypeEnum) {
		out = append(out, builtinItems()...)
	}
	// Any value may open one of the two modifier blocks, and a string value may
	// open a block string. An icon list stays the plain names it is: the whole
	// point of it is to be short.
	if !isIconProp(prop) {
		out = append(out, modifierItems()...)
	}
	if pd != nil && (pd.Type == schema.TypeString || pd.Type == schema.TypeScalar) && !inString && !isIconProp(prop) {
		out = append(out, completionResult{
			Label: `!"…"!`, Kind: kindKeyword, Detail: "multi-line string",
			InsertText: `!""!`,
			Snippet:    `!"$0"!`,
			Documentation: &doc{Kind: "markdown", Value: "**!\"line one\nline two\"!**\n\n" +
				"A string that spans lines, with no escapes. The block's indentation is stripped, so " +
				"a document can be indented with the element around it."},
		})
	}
	out = append(out, setupValueItems(file, off)...)
	if _, ok := schema.Event(prop); ok && el.HasEvent(prop) {
		for _, f := range file.Props {
			if f.Type.Kind != syntax.TypeFunc {
				continue
			}
			out = append(out, completionResult{
				Label:         "props." + f.Name,
				InsertText:    "props." + f.Name,
				Kind:          kindFunction,
				Detail:        "handler value · " + f.Type.String(),
				Documentation: &doc{Kind: "markdown", Value: "**props." + f.Name + "**\n\n" + f.Type.String() + "\n\nThe instance passes the handler this fragment calls. An event takes it without parentheses."},
			})
		}
		for _, st := range visibleStoresFor(file, file.Src) {
			for _, f := range st.Fields {
				if f.Type.Kind != syntax.TypeFunc {
					continue
				}
				name := "store." + st.Name + "." + f.Name
				out = append(out, completionResult{
					Label:      name,
					InsertText: name,
					Kind:       kindFunction,
					Detail:     "handler value · " + f.Type.String(),
					Documentation: &doc{Kind: "markdown", Value: "**" + name + "**\n\n" + f.Type.String() +
						"\n\nRuns the Go handler registered with `window.Store(\"" + st.Name + "\").SetHandler(\"" + f.Name + "\", …)` when this event fires. An event takes it without parentheses."},
				})
			}
		}
		if ev, ok := schema.Event(prop); ok {
			params, snippet := eventSignature(ev.Payload)
			out = append(out, completionResult{
				Label:      "func(" + params + ") { … }",
				InsertText: "func(" + params + ") {\n\t",
				Snippet:    "func(" + params + ") {\n\t$0\n}",
				Kind:       kindFunction,
				Detail:     "inline handler · " + ev.Name,
				Documentation: &doc{Kind: "markdown", Value: "**An inline Go function.**\n\n`" + snippet +
					"`\n\nIt captures the loop rows, `props`, setup values and stores around it."},
			})
		}
		// An event can drive an animation or a scroll area by id without a Go
		// handler.
		for _, id := range fileIDElements(file) {
			canScroll := idCanScroll(id)
			if !animatedKind(id.kind) && !canScroll {
				continue
			}
			for _, m := range schema.NodeMethods {
				if !kindHasNodeMethod(id.kind, m) && !(canScroll && schema.ScrollMethod(m)) {
					continue
				}
				label, insert, snippet := id.name+"."+m, id.name+"."+m, ""
				if schema.MethodTakesArgs(m) {
					label = id.name + "." + m + "(…)"
					insert = "func() { " + id.name + "." + m + "() }"
					snippet = "func() { " + id.name + "." + m + "($0) }"
				}
				out = append(out, completionResult{
					Label:         label,
					InsertText:    insert,
					Snippet:       snippet,
					Kind:          kindFunction,
					Detail:        "method · " + id.kind,
					Documentation: &doc{Kind: "markdown", Value: nodeMethodDoc(m)},
				})
			}
		}
	}
	return out, truncated
}

// maxLanguageItems caps the code-language list. There are about three hundred
// lexers; sending them all on every keystroke is a lot of JSON, so the list is
// filtered by prefix and IsIncomplete asks the client for a longer one.
const maxLanguageItems = 60

// languageItems lists the languages a Code block can highlight, plus the short
// spellings people reach for. The aliases come first because `go`, `ts` and `py`
// are what a design actually writes.
func languageItems(prefix string, inString bool) ([]completionResult, bool) {
	prefix = strings.ToLower(prefix)
	out := make([]completionResult, 0, maxLanguageItems)
	add := func(name, detail string) bool {
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			return true
		}
		if len(out) == maxLanguageItems {
			return false
		}
		item := completionResult{Label: name, Kind: kindEnumMember, Detail: detail}
		if !inString && !isIdentifier(name) {
			// `c++` and `emacs-lisp` are not bare .goi identifiers.
			item.InsertText = `"` + name + `"`
		}
		out = append(out, item)
		return true
	}
	names := make([]string, 0, len(highlight.Aliases()))
	for name := range highlight.Aliases() {
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if !add(name, "alias of "+highlight.Aliases()[name]) {
			return out, true
		}
	}
	for _, name := range highlight.Languages() {
		if !add(strings.ToLower(name), "lexer") {
			return out, true
		}
	}
	return out, false
}

// isIdentifier reports whether s can be written as a bare .goi identifier.
func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			continue
		}
		if i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

// maxIconItems caps one icon list. The font names ~4300 icons; sending them all
// on every keystroke is a lot of JSON, and IsIncomplete makes the client ask
// again with a longer prefix.
const maxIconItems = 200

// isIconProp reports whether a property takes a Material Symbols ligature. The
// name is the only signal the schema carries: every icon property is spelled
// `icon`, `iconOn`, `iconOff`, `trailingIcon` and so on.
func isIconProp(name string) bool {
	return strings.Contains(strings.ToLower(name), "icon")
}

// iconItems lists icon names the font can draw, filtered by what has been
// typed. A name that starts with a digit is quoted, because `icon: 10k` would
// lex as a number followed by a word.
func iconItems(prefix string, inString bool) ([]completionResult, bool) {
	prefix = strings.ToLower(prefix)
	out := make([]completionResult, 0, maxIconItems)
	for _, name := range text.IconNames() {
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		if len(out) == maxIconItems {
			return out, true
		}
		item := completionResult{
			Label:  name,
			Kind:   kindValue,
			Detail: "Material Symbols icon",
		}
		if !inString && name[0] >= '0' && name[0] <= '9' {
			item.InsertText = `"` + name + `"`
		}
		out = append(out, item)
	}
	return out, false
}

// insideString reports whether the cursor sits in a string literal on its line,
// so an icon name is inserted without adding quotes.
func insideString(src []byte, off int) bool {
	if off > len(src) {
		off = len(src)
	}
	start := 0
	if i := lastIndexByte(src[:off], '\n'); i >= 0 {
		start = i + 1
	}
	quotes := 0
	for i := start; i < off; i++ {
		switch src[i] {
		case '\\':
			i++
		case '"':
			quotes++
		}
	}
	return quotes%2 == 1
}

// insideComment reports whether off sits in a `//` or `/* */` comment. Strings,
// including a `!"…"!` block, are skipped so their slashes are not comments.
func insideComment(src []byte, off int) bool {
	inBlock, inStr, inBlockStr := false, false, false
	for i := 0; i < off && i < len(src); i++ {
		switch {
		case inBlock:
			if src[i] == '*' && i+1 < len(src) && src[i+1] == '/' {
				inBlock = false
				i++
			}
		case inBlockStr:
			if src[i] == '"' && i+1 < len(src) && src[i+1] == '!' {
				inBlockStr = false
				i++
			}
		case inStr:
			if src[i] == '\\' {
				i++
			} else if src[i] == '"' || src[i] == '\n' {
				// An ordinary string ends at its quote or, when the design is
				// half-typed, at the line end.
				inStr = false
			}
		default:
			switch {
			case src[i] == '/' && i+1 < len(src) && src[i+1] == '/':
				nl := -1
				for j := i; j < len(src); j++ {
					if src[j] == '\n' {
						nl = j
						break
					}
				}
				if nl < 0 || off <= nl {
					return true
				}
				i = nl
			case src[i] == '/' && i+1 < len(src) && src[i+1] == '*':
				inBlock = true
				i++
			case src[i] == '!' && i+1 < len(src) && src[i+1] == '"':
				inBlockStr = true
				i++
			case src[i] == '"':
				inStr = true
			}
		}
	}
	return inBlock
}

// insideBlockString reports whether off sits inside a `!"…"!` block. The scan
// walks the source once, so a `!"` inside a comment or an ordinary string does
// not open a document and a `"!` in prose does not close one.
func insideBlockString(src []byte, off int) bool {
	inBlock := false
	for i := 0; i < off && i < len(src); i++ {
		switch {
		case inBlock:
			if src[i] == '"' && i+1 < len(src) && src[i+1] == '!' {
				inBlock = false
				i++
			}
		case src[i] == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case src[i] == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++
		case src[i] == '!' && i+1 < len(src) && src[i+1] == '"':
			inBlock = true
			i++
		case src[i] == '"':
			i++
			for i < len(src) && src[i] != '"' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
		}
	}
	return inBlock
}

// memberItems offers properties and child elements inside an element body.
func memberItems(file *syntax.File, src []byte, off int) []completionResult {
	name := enclosingElementName(file, src, off)
	el, ok := schema.Lookup(name)
	if !ok {
		return elementItems(file)
	}
	out := make([]completionResult, 0, len(el.Attrs)+len(el.Events)+8)
	for _, p := range el.Attrs {
		out = append(out, completionResult{
			Label:         p.Name,
			Kind:          kindProperty,
			Detail:        propDetail(el.Name, p),
			InsertText:    p.Name + ": ",
			Snippet:       p.Name + ": $0",
			Documentation: &doc{Kind: "markdown", Value: propDoc(el.Name, p)},
		})
	}
	for _, name := range el.Events {
		snippet := name + ": $0"
		if ev, ok := schema.Event(name); ok && len(ev.Payload) > 0 {
			params, _ := eventSignature(ev.Payload)
			snippet = name + ": func(" + params + ") {\n\t$0\n}"
		}
		out = append(out, completionResult{
			Label:         name,
			Kind:          kindEvent,
			Detail:        name + " · handler value",
			InsertText:    name + ": ",
			Snippet:       snippet,
			Documentation: &doc{Kind: "markdown", Value: "**" + name + "** on `" + el.Name + "`\n\nTakes a function value, for example `" + name + ": store.Auth.onOpen` or an inline `func(...) { … }`. It runs only when the event fires."},
		})
	}
	if el.Children {
		items := elementItems(file)
		// Three elements author data as children, so only the child that holds
		// it is worth offering there; every other element would be rejected by
		// the checker.
		if only := childElement(el.Name); only != "" {
			kept := items[:0]
			for _, it := range items {
				if it.Label == only {
					kept = append(kept, it)
				}
			}
			items = kept
		}
		out = append(out, items...)
		out = append(out, blockItems(file)...)
	}
	return out
}

// elementItems lists every element that can be written, plus the fragment
// aliases this file imports, so a call site completes like any other element.
func elementItems(file *syntax.File) []completionResult {
	names := schema.ElementNames()
	out := make([]completionResult, 0, len(names))
	if file != nil {
		for _, imp := range file.Imports {
			out = append(out, completionResult{
				Label:         imp.Alias,
				Kind:          kindClass,
				Detail:        "fragment",
				Snippet:       imp.Alias + " {\n\t$0\n}",
				Documentation: &doc{Kind: "markdown", Value: "**" + imp.Alias + "** — fragment\n\nImported from `" + imp.Path + "`. Its props are properties on the call; `$name { ... }` fills a named slot and plain children fill `$children`."},
			})
		}
	}
	for _, n := range names {
		el, ok := schema.Lookup(n)
		if !ok {
			continue
		}
		detail := "leaf"
		if el.Children {
			detail = "container"
		}
		// A container opens a body with the caret in it; a leaf opens its
		// braces on one line, where its properties go.
		body := " { $0 }"
		if el.Children {
			body = " {\n\t$0\n}"
		}
		out = append(out, completionResult{
			Label:         n,
			Kind:          kindClass,
			Detail:        detail,
			Snippet:       n + body,
			Documentation: &doc{Kind: "markdown", Value: elementDoc(el)},
		})
	}
	return out
}

// breakpointItems lists the responsive map keys.
func breakpointItems() []completionResult {
	var out []completionResult
	for _, b := range []string{"base", "sm", "md", "lg", "xl"} {
		min, _ := schema.BreakpointMin(b)
		out = append(out, completionResult{
			Label:  b,
			Kind:   kindEnumMember,
			Detail: fmt.Sprintf("from %.0fdp", min),
		})
	}
	return out
}

// stateItems lists the keys of a `state` modifier.
func stateItems() []completionResult {
	out := make([]completionResult, 0, len(schema.StateNames))
	for _, name := range schema.StateNames {
		detail := "state"
		if name == "default" {
			detail = "fallback"
		}
		out = append(out, completionResult{Label: name, Kind: kindEnumMember, Detail: detail})
	}
	return out
}

// dedupe drops items that do not match the prefix being typed.
func dedupe(items []completionResult, prefix, ref string) []completionResult {
	seen := map[string]bool{}
	out := make([]completionResult, 0, len(items))
	for _, it := range items {
		if seen[it.Label] {
			continue
		}
		// A member item may label itself with the whole reference
		// (`theme.primary`), so the filter compares the member half once a
		// reference is already typed.
		label := it.Label
		if ref != "" {
			label = strings.TrimPrefix(label, ref+".")
		}
		if prefix != "" && !strings.HasPrefix(strings.ToLower(label), strings.ToLower(prefix)) {
			continue
		}
		seen[it.Label] = true
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}
