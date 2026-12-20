package lsp

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

type completionParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position position `json:"position"`
}

// completionList is the LSP result for a completion request.
type completionList struct {
	IsIncomplete bool               `json:"isIncomplete"`
	Items        []completionResult `json:"items"`
}

type completionResult struct {
	Label         string `json:"label"`
	Kind          int    `json:"kind"`
	Detail        string `json:"detail,omitempty"`
	Documentation *doc   `json:"documentation,omitempty"`
	// InsertText differs from Label only when the label cannot be typed bare,
	// such as an icon name that starts with a digit (`"10k"`).
	InsertText string `json:"insertText,omitempty"`
	// TextEdit replaces the text the client would otherwise substitute. A member
	// of a typed reference needs it: after `theme.` the word under the cursor is
	// empty, so a bare insert of `theme.primary` would leave
	// `theme.theme.primary`.
	TextEdit *completionTextEdit `json:"textEdit,omitempty"`
	// Snippet is the insertion written when the client supports snippets: an
	// element opens its braces, a property its colon, and `$0` says where the
	// caret lands. It is not sent as written; completion() indents it and moves
	// it into InsertText.
	Snippet string `json:"-"`
	// InsertTextFormat is 1 (plain) or 2 (snippet), per the LSP.
	InsertTextFormat int `json:"insertTextFormat,omitempty"`
	// AdditionalTextEdits run with the insertion, which is where an auto-import
	// adds the import for the fragment the reader just picked.
	AdditionalTextEdits []completionTextEdit `json:"additionalTextEdits,omitempty"`
}

// completionTextEdit is a single replacement range, the shape LSP completion
// items use for `textEdit`.
type completionTextEdit struct {
	Range   rng    `json:"range"`
	NewText string `json:"newText"`
}

type doc struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// CompletionItemKind values the server uses.
const (
	kindVariable   = 6
	kindClass      = 7
	kindProperty   = 10
	kindKeyword    = 14
	kindFile       = 17
	kindFolder     = 19
	kindColor      = 16
	kindValue      = 12
	kindEnumMember = 20
	kindConstant   = 21
	kindEvent      = 23
	kindFunction   = 3
)

func (s *Server) completion(raw json.RawMessage) any {
	var p completionParams
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}
	d, ok := s.docs[p.TextDocument.URI]
	if !ok {
		return nil
	}
	idx := newLineIndex(d.text)
	off := idx.offset(p.Position)

	wordStart := off
	for wordStart > 0 && isWordByte(d.text[wordStart-1]) {
		wordStart--
	}
	prefix := string(d.text[wordStart:off])
	before := d.text[:wordStart]
	line := before
	if i := lastIndexByte(line, '\n'); i >= 0 {
		line = line[i+1:]
	}

	file, _ := s.parseDoc(d)
	// A comment is prose: it names no element and no property, so completion
	// there would only insert words into the note.
	if insideComment(d.text, off) {
		return completionList{}
	}
	if strings.HasSuffix(d.path, ".store.goi") {
		// A store file has no element tree. It only accepts declarations and
		// the types of its fields.
		if inDeclBlock(d.text, off) {
			items := declTypeItems(file, d.text, off)
			return completionList{Items: items}
		}
		return completionList{Items: declItems()}
	}
	// A setup body or an inline handler body is Go, not design syntax: hand it
	// to the Go scope instead of offering elements and properties.
	if st, ok := setupAt(file, off); ok {
		return completionList{Items: setupCompletionItems(st, off, file)}
	}
	if lit, st, ok := inlineAt(file, off); ok {
		return completionList{Items: inlineCompletionItems(st, lit, off, file)}
	}
	// A block string is a document: nothing in it is a property or a value, so
	// a popup there would only interrupt the prose.
	if insideBlockString(d.text, off) {
		return completionList{}
	}
	if kind, start, end, prefix, ok := pathAt(d.text, off); ok {
		return completionList{Items: s.pathItems(d, kind, prefix, start, end)}
	}

	items := []completionResult{}
	incomplete := false
	prop, keys := enclosingProperty(file, d.text, off)
	refPath, ref := enclosingRefPath(before)
	// refStart is where the whole reference begins, so an item can replace
	// `theme.pr` instead of inserting after it.
	refStart := off - len(prefix)
	if ref != "" {
		refStart -= len(strings.Join(refPath, ".")) + 1
	}

	// A responsive map key, a prop declaration inside the `props` block, the
	// value of a property, or a member of a reserved namespace (`app.`,
	// `window.`).
	switch {
	case keys == breakpointKeys:
		items = append(items, breakpointItems()...)
	case keys == stateKeys:
		items = append(items, stateItems()...)
	case inDeclBlock(d.text, off):
		items = append(items, declTypeItems(file, d.text, off)...)
	case prop != "" && slotPrefix(string(d.text), off):
		// `len($slot)`: only the slots the fragment declares can be counted.
		items = append(items, fileSlotItems(file)...)
	case prop != "":
		values, cut := valueItems(file, prop, d.text, off, prefix, insideString(d.text, off), s.fragmentProp(d, file, d.text, off, prop))
		items = append(items, values...)
		incomplete = cut
	}
	if ref != "" {
		if len(refPath) > 1 {
			items = append(items, nestedRefItems(file, d.text, off, refPath)...)
		} else {
			items = append(items, refItems(file, d.text, off, ref)...)
		}
	}

	// Member position: the line so far is only whitespace, we are right after an
	// opening brace, or the word being typed is the first thing on it (typing
	// `te` should offer `text:` beside `Text`).
	trimmed := strings.TrimSpace(string(line))
	switch {
	case prop == "" && keys == noKeys && strings.HasPrefix(prefix, "{"):
		// The Svelte spelling is gone; point at the Go one.
		items = append(items, completionResult{
			Label: "if", Kind: kindKeyword, Detail: "control",
			Documentation: &doc{Kind: "markdown", Value: "The `{#if}` form is gone: write `if cond { … } else { … }`."},
		})
	case prop == "" && keys == noKeys && strings.HasPrefix(prefix, "$"):
		// `$` starts a slot here: a slot is an element, a prop is a value.
		items = append(items, slotItems(file, d.text, off)...)
	case prop == "" && keys == noKeys && beforeRoot(file, off):
		// Before the root element only the file's own declarations are legal.
		items = append(items, declItems()...)
	case prop == "" && keys == noKeys && switchHeaderAt(file, d.text, off):
		// Before the first arm a switch body holds case and default; once an
		// arm has started its body holds elements like any other.
		items = append(items, switchArmItems()...)
	case prop == "" && keys == noKeys && (trimmed == "" || strings.HasSuffix(trimmed, "{") || trimmed == prefix):
		if imp, ok := s.fragmentAt(d, file, d.text, off); ok {
			// A fragment instance body: its props, the root's overridable
			// properties and the slots it fills.
			items = append(items, s.fragmentMemberItems(d, imp)...)
			items = append(items, elementItems(file)...)
		} else {
			items = append(items, memberItems(file, d.text, off)...)
			items = append(items, blockItems(file)...)
			items = append(items, loopControlItems(file, off)...)
		}
		items = append(items, s.autoImportItems(d, file)...)
	case prop == "" && keys == noKeys:
		items = append(items, elementItems(file)...)
		items = append(items, s.autoImportItems(d, file)...)
	}

	// A snippet lands with the caret where the entry wants it, indented one
	// level under the line the completion started on. A client without snippet
	// support gets the plain insertion, which at least opens the colon.
	s.applySnippets(items, line)
	// A slot label already carries its `$`, but the client's word under the
	// cursor does too. Replace that word so choosing `$leading` after typing
	// `$` cannot produce `$$leading`.
	if strings.HasPrefix(prefix, "$") {
		for i := range items {
			it := &items[i]
			if !strings.HasPrefix(it.Label, "$") {
				continue
			}
			text := it.InsertText
			if text == "" {
				text = it.Label
			}
			it.TextEdit = &completionTextEdit{Range: idx.at(wordStart, off), NewText: text}
		}
	}
	// A member item that carries the whole reference as its text needs an edit
	// covering the reference the design already typed: the client replaces the
	// word under the cursor, which is empty right after the dot.
	if ref != "" {
		for i := range items {
			it := &items[i]
			text := it.InsertText
			if text == "" {
				text = it.Label
			}
			// `theme` typed, then `theme` again: the item inserts itself only by
			// replacing what is there.
			if !strings.HasPrefix(text, ref+".") {
				continue
			}
			it.TextEdit = &completionTextEdit{Range: idx.at(refStart, off), NewText: text}
		}
	}
	return completionList{Items: dedupe(items, prefix, ref), IsIncomplete: incomplete}
}

// applySnippets moves each item's Snippet into the insertion, re-indented, when
// the client can take one.
func (s *Server) applySnippets(items []completionResult, line []byte) {
	if !s.snippets {
		return
	}
	indent := string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
	for i := range items {
		it := &items[i]
		if it.Snippet == "" {
			continue
		}
		it.InsertText = indentSnippet(it.Snippet, indent)
		it.InsertTextFormat = 2
		if it.TextEdit != nil {
			it.TextEdit.NewText = it.InsertText
		}
	}
}

// indentSnippet puts the line's indentation in front of every line a snippet
// starts, so a body opens under the element it belongs to whatever the client's
// own indentation rules are.
func indentSnippet(snippet, indent string) string {
	if indent == "" {
		return snippet
	}
	lines := strings.Split(snippet, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = indent + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// inDeclBlock reports whether off sits inside a top-level declaration block
// (`props`, `store` or `type Name struct`), tracked by braces so an
// element body that happens to contain the word does not count.
func inDeclBlock(src []byte, off int) bool {
	prevWord := func(pos int) (string, int) {
		for pos >= 0 && (src[pos] == ' ' || src[pos] == '\t' || src[pos] == '\n' || src[pos] == '\r') {
			pos--
		}
		end := pos + 1
		for pos >= 0 && isWordByte(src[pos]) {
			pos--
		}
		return string(src[pos+1 : end]), pos
	}
	depth := 0
	for i := off - 1; i >= 0; i-- {
		switch src[i] {
		case '}':
			depth++
		case '{':
			if depth > 0 {
				depth--
				continue
			}
			word, j := prevWord(i - 1)
			switch word {
			case "props", "store":
				return true
			case "struct":
				// `type Name struct {` — skip struct and the shape name.
				_, j = prevWord(j)
				word, _ = prevWord(j)
				return word == "type"
			}
			// `type Name {` while the writer has not typed `struct` yet, or
			// `store Name {` before the block's fields.
			if word != "" {
				word, _ = prevWord(j)
				return word == "type" || word == "store"
			}
			return false
		}
	}
	return false
}

// declTypeItems offers a type after a declaration's name. Nothing else in a
// declaration is a choice: the name belongs to the design.
func declTypeItems(file *syntax.File, src []byte, off int) []completionResult {
	line := off
	for line > 0 && src[line-1] != '\n' {
		line--
	}
	// The type follows the name, so a word on the line means the cursor is in
	// type position.
	if !strings.ContainsAny(string(src[line:off]), "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_") {
		return nil
	}
	out := make([]completionResult, 0, len(propTypes)+6)
	for _, t := range []string{"[]", "map[string]", "func("} {
		out = append(out, completionResult{
			Label: t, Kind: kindKeyword, Detail: "composite type",
			Documentation: &doc{Kind: "markdown", Value: "**" + t + "…**\n\nA slice (`[]Ticket`), a map (`map[string]int`) or a handler (`func(id string)`)."},
		})
	}
	for _, t := range propTypes {
		out = append(out, completionResult{
			Label: t, Kind: kindKeyword, Detail: "type",
			Documentation: &doc{Kind: "markdown", Value: "**" + t + "**\n\nA value of this type reads as a `" + typeNameOf(t) +
				"` in the design. Every primitive Go has is accepted, plus `color`."},
		})
	}
	if file != nil {
		for _, sh := range file.Shapes {
			out = append(out, completionResult{
				Label: sh.Name, Kind: kindClass, Detail: "declared type",
				Documentation: &doc{Kind: "markdown", Value: "**" + sh.Name + "**\n\nA declared row type. Use it as `[]" + sh.Name +
					"` to hold a list and `for i, row := range` to walk one."},
			})
		}
	}
	return out
}

// typeNameOf names the value type a declaration reads as.
func typeNameOf(t string) string {
	switch t {
	case "bool":
		return "bool"
	case "string", "byte", "rune":
		return "string"
	case "color":
		return "color"
	}
	return "number"
}

// propTypes are the primitive names a declaration may use: Go's primitives plus
// `color`, which the design needs and Go spells as a uint32.
var propTypes = []string{
	"bool", "string", "color",
	"int", "int8", "int16", "int32", "int64",
	"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
	"float32", "float64", "byte", "rune",
}

// builtinItems lists the Go builtins a value can call, with the signature and
// one line that explains it.
func builtinItems() []completionResult {
	type entry struct{ name, insert, snippet, doc string }
	// The plain insertion is what a client without snippets gets; the snippet
	// puts the caret inside the call's first argument.
	entries := []entry{
		{"formatf", `formatf("")`, `formatf("$0")`, `formatf("%d items", store.Auth.Count) — build a string with Go's fmt verbs: ` + "`%d`" + ` counts, ` + "`%s`" + ` text, ` + "`%v`" + ` any value, ` + "`%0.2f`" + ` money.`},
		{"t", `t("")`, `t("$0")`, `t("settings.theme") — a translation from the design's i18n folder. A nested key uses dots, and later arguments fill the entry's verbs: ` + "`t(\"welcome_with_name\", \"Kaan\")`" + `.`},
		{"tn", `tn("", 0)`, `tn("$0", 0)`, `tn("cart.items", count, count) — a plural translation. The count picks one/few/many/other; later arguments fill the pattern.`},
		{"tg", `tg("", "")`, `tg("$0", "")`, `tg("friend.label", person.gender, person.name) — a gender-specific translation, falling back to .other and then the key.`},
		{"formatNumber", `formatNumber(0)`, `formatNumber($0)`, `formatNumber(1234.5, 2) — a number with the active language's separators and an optional maximum fraction digits.`},
		{"formatPercent", `formatPercent(0)`, `formatPercent($0)`, `formatPercent(0.125, 1) — a fraction as a local percentage.`},
		{"formatCurrency", `formatCurrency(0, "")`, `formatCurrency($0, "USD")`, `formatCurrency(19.9, "TRY") — a local currency amount from an ISO code.`},
		{"formatDate", `formatDate("")`, `formatDate("$0")`, `formatDate("2026-12-14", "medium") — a local date; style is short, medium (default), long, time or datetime.`},
		{"len", "len()", "len($0)", "len(x) — the length of a string, a list or a map. A list is a value here, unlike anywhere else."},
		{"cap", "cap()", "cap($0)", "cap(x) — a design list has no spare capacity, so this is its length."},
		{"min", "min()", "min($0)", "min(a, b, …) — the smallest number or string."},
		{"max", "max()", "max($0)", "max(a, b, …) — the largest number or string."},
	}
	out := make([]completionResult, 0, len(entries))
	for _, e := range entries {
		out = append(out, completionResult{
			Label:         e.name,
			InsertText:    e.insert,
			Snippet:       e.snippet,
			Kind:          kindFunction,
			Detail:        "builtin",
			Documentation: &doc{Kind: "markdown", Value: e.doc},
		})
	}
	return out
}

// blockItems offers the control statements a body can contain, written the way
// Go writes them.
// loopControlItems offers continue and break only where a for body can use
// them. A nested element under the loop still counts as inside for completion;
// the validator rejects the statement there, but the popup is not the place to
// explain that.
func loopControlItems(file *syntax.File, off int) []completionResult {
	if !insideFor(file, off) {
		return nil
	}
	return []completionResult{
		{
			Label: "continue", Kind: kindKeyword, Detail: "loop control",
			Documentation: &doc{Kind: "markdown", Value: "**continue**\n\nSkips the rest of the current loop iteration. Write it directly in a `for` body or in an `if` arm there."},
		},
		{
			Label: "break", Kind: kindKeyword, Detail: "loop control",
			Documentation: &doc{Kind: "markdown", Value: "**break**\n\nStops the loop after the current iteration. Write it directly in a `for` body or in an `if` arm there."},
		},
	}
}

// insideFor reports whether off sits in the body of a range loop.
func insideFor(file *syntax.File, off int) bool {
	if file == nil || file.Root == nil {
		return false
	}
	found := false
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if b, ok := m.(*syntax.Block); ok {
				walkBlocks(b, func(x *syntax.Block) {
					if x.Kind == syntax.BlockFor && off > int(x.At) && off <= int(x.Close) {
						found = true
					}
				})
			}
		}
	})
	return found
}

func blockItems(file *syntax.File) []completionResult {
	list := "store.Auth.rows"
	if lists := listVars(file); len(lists) > 0 {
		list = lists[0]
	}
	return []completionResult{
		{
			Label: "if", Kind: kindKeyword, Detail: "control",
			InsertText: "if ",
			Snippet:    "if $0 {\n}",
			Documentation: &doc{Kind: "markdown", Value: "**if cond { … } else if cond { … } else { … }**\n\n" +
				"Shows the first arm whose condition holds. The arms are ordinary children of the " +
				"enclosing element, so a block adds no box of its own."},
		},
		{
			Label: "for", Kind: kindKeyword, Detail: "control",
			InsertText: "for i, row := range " + list + " ",
			Snippet:    "for i, row := range " + list + " {\n\t$0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**for i, row := range " + list + " { … }**\n\n" +
				"A range loop, with Go's rules: a slice gives index and element, a map gives key and " +
				"value, and a number counts from zero. `_` ignores a name you do not need."},
		},
		{
			Label: "switch", Kind: kindKeyword, Detail: "control",
			InsertText: "switch ",
			Snippet:    "switch $0 {\n}",
			Documentation: &doc{Kind: "markdown", Value: "**switch value { case a, b: … default: … }**\n\n" +
				"Shows the first arm holding a value equal to the subject. Arms take a comma-separated " +
				"list of values; `default` shows when none matches. A block adds no box of its own."},
		},
		{
			Label: "t", Kind: kindFunction, Detail: "builtin",
			InsertText: `t("")`,
			Snippet:    `t("$0")`,
			Documentation: &doc{Kind: "markdown", Value: "**t(\"settings.theme\")**\n\n" +
				"Reads a translation from the design's `i18n/<language>.json` files. A nested " +
				"key uses dots, and later arguments fill the entry's verbs: " +
				"`t(\"welcome_with_name\", \"Kaan\")` with `\"Hoşgeldin %s\"`. A missing key " +
				"falls back to the fallback language, then shows the key itself."},
		},
		{
			Label: "formatf", Kind: kindFunction, Detail: "builtin",
			InsertText: `formatf("")`,
			Snippet:    `formatf("$0")`,
			Documentation: &doc{Kind: "markdown", Value: "**formatf(\"Count is %d\", bridge.count)**\n\n" +
				"Builds a string with Go's `fmt` verbs: `%d` counts, `%s` text, `%v` any value, " +
				"`%0.2f` money. The format string comes first; every later argument fills one verb."},
		},
		{
			Label: "tn", Kind: kindFunction, Detail: "builtin",
			InsertText: `tn("", 0)`, Snippet: `tn("$0", 0)`,
			Documentation: &doc{Kind: "markdown", Value: "**tn(\"cart.items\", count, count)**\n\n" +
				"Picks `one`, `few`, `many`, `two`, `zero` or `other` from the active language's plural rules, " +
				"then fills the pattern. Falls back to `.other` and then the bare key."},
		},
		{
			Label: "tg", Kind: kindFunction, Detail: "builtin",
			InsertText: `tg("", "")`, Snippet: `tg("$0", "")`,
			Documentation: &doc{Kind: "markdown", Value: "**tg(\"friend.label\", person.gender, person.name)**\n\n" +
				"A gender-specific translation: `key.female`, `key.male`, another suffix, then `.other` and the key."},
		},
		{
			Label: "formatNumber", Kind: kindFunction, Detail: "builtin",
			InsertText: `formatNumber(0)`, Snippet: `formatNumber($0)`,
			Documentation: &doc{Kind: "markdown", Value: "**formatNumber(1234.5, 2)**\n\n" +
				"Uses the active language's separators and digits. The optional second argument caps fraction digits."},
		},
		{
			Label: "formatPercent", Kind: kindFunction, Detail: "builtin",
			InsertText: `formatPercent(0)`, Snippet: `formatPercent($0)`,
			Documentation: &doc{Kind: "markdown", Value: "**formatPercent(0.125, 1)**\n\n" +
				"Writes a fraction as a percentage in the active language."},
		},
		{
			Label: "formatCurrency", Kind: kindFunction, Detail: "builtin",
			InsertText: `formatCurrency(0, "")`, Snippet: `formatCurrency($0, "USD")`,
			Documentation: &doc{Kind: "markdown", Value: "**formatCurrency(19.9, \"TRY\")**\n\n" +
				"Writes an amount in an ISO currency with the active language's separators and symbol."},
		},
		{
			Label: "formatDate", Kind: kindFunction, Detail: "builtin",
			InsertText: `formatDate("")`, Snippet: `formatDate("$0")`,
			Documentation: &doc{Kind: "markdown", Value: "**formatDate(\"2026-12-14\", \"long\")**\n\n" +
				"Parses an ISO date or Unix timestamp and writes it in the active language. Styles are short, " +
				"medium (default), long, time and datetime."},
		},
	}
}

// slotDoc explains a slot marker. It takes no properties; the instance supplies
// the elements, at `$children` for its plain children or `$name` for a named
// slot it fills with `$name { ... }`.
const slotDoc = "**$children** — slot\n\n" +
	"A fragment declares a slot bare and the instance fills it with braces: " +
	"write `$children` in the fragment, and plain children at the call. A " +
	"fragment that writes this takes children; passing children to one that " +
	"does not is an error. With no children the slot draws nothing, so the " +
	"fragment still previews on its own. A file that writes a slot is a fragment.\n\n" +
	"A named slot works the same way: write `$header`, and an instance fills it " +
	"with `$header { ... }`.\n\n" +
	"`len($children)` is how many elements were passed, so " +
	"`if len($children) > 0 { $children }` hides an empty slot."

// builtinSlotDoc explains a slot the component itself declares.
func builtinSlotDoc(kind, name string) string {
	return "**" + name + "** — slot\n\n" +
		"Where " + kind + " takes the elements it draws as its panel. Write " +
		name + " { … } directly inside " + kind + "; it takes elements only, and " +
		"its content floats against the element's children."
}

// namedSlotDoc explains `$name` at a hover position.
func namedSlotDoc(name string) string {
	return "**" + name + "** — named slot\n\n" +
		"Declared bare, like `" + name + "`; the instance fills it with " +
		"`" + name + " { ... }`. Passing one the fragment does not declare is an " +
		"error. With nothing passed the slot draws nothing, so the fragment still " +
		"previews on its own, and `len(" + name + ")` is zero."
}

// listVars lists every collection a design can range over: store fields and
// props whose type is a slice, written as the reference a loop takes.
func listVars(file *syntax.File) []string {
	if file == nil {
		return nil
	}
	var out []string
	for _, st := range file.Stores {
		if !st.Global && st.Src != file.Src {
			continue
		}
		for _, f := range st.Fields {
			if f.Type.Kind == syntax.TypeSlice {
				out = append(out, "store."+st.Name+"."+f.Name)
			}
		}
	}
	for _, pr := range file.Props {
		if pr.Type.Kind == syntax.TypeSlice {
			out = append(out, "props."+pr.Name)
		}
	}
	return out
}

// slotItems offers the slots an element body accepts: `$children` for a
// fragment, and the built-in slots a component declares (a popover's panel).
func slotItems(file *syntax.File, src []byte, off int) []completionResult {
	name := enclosingElementName(file, src, off)
	slots := componentdef.Slots(name)
	children := true
	if el, ok := schema.Lookup(name); ok {
		children = el.Children
		if !children && len(slots) == 0 {
			return nil
		}
	}
	out := make([]completionResult, 0, len(slots)+1)
	if children {
		out = append(out, completionResult{
			Label:         "$children",
			Kind:          kindKeyword,
			Detail:        "slot",
			Snippet:       "$children",
			Documentation: &doc{Kind: "markdown", Value: slotDoc},
		})
	}
	for _, slot := range slots {
		label := "$" + slot
		out = append(out, completionResult{
			Label:         label,
			Kind:          kindKeyword,
			Detail:        "slot",
			Snippet:       label,
			Documentation: &doc{Kind: "markdown", Value: builtinSlotDoc(name, label)},
		})
	}
	return out
}

// slotPrefix reports whether the value being typed is a `$name` argument: the
// only reader of a slot in a value is len, so the `$` after `len(` is enough.
func slotPrefix(text string, off int) bool {
	i := off
	for i > 0 && isWordByte(text[i-1]) && text[i-1] != '$' {
		i--
	}
	return i > 0 && text[i-1] == '$'
}

// fileSlotItems lists the slots this file declares bare, which are the names
// len can count.
func fileSlotItems(file *syntax.File) []completionResult {
	if file == nil || file.Root == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []completionResult
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		if e.Name == "" || e.Name[0] != '$' || e.Open != e.NameAt || seen[e.Name] {
			return
		}
		seen[e.Name] = true
		out = append(out, completionResult{
			Label:         e.Name,
			Kind:          kindKeyword,
			Detail:        "slot",
			Snippet:       e.Name,
			Documentation: &doc{Kind: "markdown", Value: namedSlotDoc(e.Name)},
		})
	})
	return out
}

// globalItems lists the members of a reserved namespace. A design can read
// `app.theme`, `app.dark`, `app.os`, `app.systemLanguage` and the `window.*`
// state; nothing else is accepted, so completing the closed set is the whole
// story.
func globalItems(ref string) []completionResult {
	type member struct {
		name, typ, doc string
	}
	var names []member
	switch ref {
	case "app":
		names = []member{
			{"theme", "string", "the resolved scheme: light, dark or a registered name"},
			{"mode", "light | dark", "the resolved scheme's mood; feed an enum or compare it"},
			{"systemMode", "light | dark", "the desktop's preference; `theme: app.systemMode` follows it"},
			{"systemLanguage", "string", "the desktop's language as an ISO 639-1 code, e.g. tr or en"},
			{"dark", "bool", "true when the resolved scheme is dark"},
			{"os", "string", "runtime.GOOS: linux, darwin, windows, freebsd"},
			{"statusBarHeight", "number", "the status bar's height in logical pixels, 0 without one"},
			{"navigationBarHeight", "number", "the navigation bar's height in logical pixels, 0 without one"},
			{"safeAreaLeft", "number", "the cutout on the left edge in logical pixels, 0 without one"},
			{"safeAreaRight", "number", "the cutout on the right edge in logical pixels, 0 without one"},
			{"keyboardHeight", "number", "how much of the window the on-screen keyboard takes, 0 without one"},
			{"textScale", "number", "the phone's font-size setting, 1 when it has none"},
		}
	case "window":
		names = []member{
			{"width", "number", "logical client width, updated on resize"},
			{"height", "number", "logical client height, updated on resize"},
			{"minimized", "bool", "whether the window is minimized, reported by the platform"},
			{"minimizable", "bool", "whether the framework may minimize the window"},
			{"maximized", "bool", "whether the window is maximized, reported by the platform"},
			{"maximizable", "bool", "whether the framework may maximize the window"},
			{"resizable", "bool", "whether the user may resize the window"},
			{"fullscreen", "bool", "whether the window fills the display"},
			{"barIcons", "auto | light | dark", "the system bar icon colour; `auto` follows what the design draws behind them"},
		}
	default:
		return nil
	}
	out := make([]completionResult, 0, len(names))
	for _, m := range names {
		out = append(out, completionResult{
			Label:  m.name,
			Kind:   kindProperty,
			Detail: ref + "." + m.name + " · " + m.typ,
			Documentation: &doc{
				Kind:  "markdown",
				Value: "**" + ref + "." + m.name + "**\n\nType: `" + m.typ + "`\n\n" + m.doc,
			},
		})
	}
	return out
}
