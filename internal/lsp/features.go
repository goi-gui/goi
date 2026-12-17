package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/goifmt"
	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/highlight"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/text"
)

// diagnostic is one published problem, in LSP shape.
type diagnostic struct {
	Range    rng    `json:"range"`
	Severity int    `json:"severity"` // 1 error, 2 warning, 3 info, 4 hint
	Source   string `json:"source"`
	Message  string `json:"message"`
}

// parseDoc parses an open document. A `*.store.goi` file has no root element,
// so it uses the store parser; every other file is a page or fragment.
func (s *Server) parseDoc(d *document) (*syntax.File, syntax.Diagnostics) {
	if d == nil {
		return nil, nil
	}
	if strings.HasSuffix(d.path, ".store.goi") {
		return syntax.ParseStore([]byte(d.text), filepath.Base(d.path))
	}
	f, diag := syntax.Parse(d.text)
	if f == nil || s == nil {
		return f, diag
	}
	// The open page may be incomplete while the editor types, so the stores are
	// scanned on their own instead of loading the whole design.
	stores, shapes := s.globalStores(d)
	for _, st := range stores {
		if f.Store(st.Name) == nil {
			f.Stores = append(f.Stores, st)
		}
	}
	for _, sh := range shapes {
		if f.Shape(sh.Name) == nil {
			f.Shapes = append(f.Shapes, sh)
		}
	}
	return f, diag
}

// globalStores scans the *.store.goi files under the document's container. A
// short cache keeps one keystroke from repeating the walk for every completion
// path; a new or edited store shows up within the cache window.
func (s *Server) globalStores(d *document) ([]syntax.DataStore, []syntax.DataShape) {
	fsys, _ := s.designOverlay(d)
	if s.storeRoot == fsys.dir && time.Since(s.storeAt) < 300*time.Millisecond {
		return s.storeStores, s.storeShapes
	}
	stores, shapes, _ := asset.ScanStores(fsys)
	s.storeRoot, s.storeAt = fsys.dir, time.Now()
	s.storeStores, s.storeShapes = stores, shapes
	return stores, shapes
}

// validate parses and validates one open document, publishing diagnostics to
// every file they point at (a broken import is reported in the fragment, not in
// the entry file).
func (s *Server) validate(d *document) {
	idx := newLineIndex(d.text)
	if _, diag := s.parseDoc(d); !diag.Empty() {
		s.publish(d.uri, convertDiags(idx, diag))
		return
	}

	fsys, name := s.designOverlay(d)
	if strings.HasSuffix(name, ".store.goi") {
		bundle, diag := asset.LoadStore(fsys, name)
		if !diag.Empty() {
			s.publishDiagSet(d, idx, diag, bundle)
			return
		}
		_, vdiag := schema.ValidateStore(bundle.File)
		s.publishDiagSet(d, idx, vdiag, bundle)
		return
	}
	bundle, diag := asset.Load(fsys, name)
	if !diag.Empty() {
		// The bundle carries the sources it managed to read, so each diagnostic
		// can land in its own file.
		s.publishDiagSet(d, idx, diag, bundle)
		return
	}
	// The editor never requires a Window root: a design split into pages has
	// many roots, and the runtime is where the entry point is checked.
	_, vdiag := schema.Validate(bundle.File)
	vdiag = append(vdiag, schema.SetupDiagnostics(bundle.File)...)
	vdiag = append(vdiag, schema.InlineDiagnostics(bundle.File)...)
	s.publishDiagSet(d, idx, vdiag, bundle)
}

// publishDiagSet groups diagnostics by file and publishes each group, then
// clears any file in this design that no longer has one.
func (s *Server) publishDiagSet(d *document, idx lineIndex, diag syntax.Diagnostics, bundle *asset.Bundle) {
	root, _ := s.designRootFor(d)
	byURI := map[string]syntax.Diagnostics{}
	for _, item := range diag {
		// An empty Src means "the file being validated".
		uri := d.uri
		if item.Src != "" {
			target := filepath.Join(root, filepath.FromSlash(item.Src))
			if filepath.Clean(target) != filepath.Clean(d.path) {
				uri = pathToURI(target)
			}
		}
		byURI[uri] = append(byURI[uri], item)
	}

	for uri, items := range byURI {
		useIdx := idx
		if uri != d.uri {
			// Each file has its own offsets, so the index follows the file.
			if body, ok := bundle.Sources[items[0].Src]; ok {
				useIdx = newLineIndex(body)
			}
		}
		s.publish(uri, convertDiags(useIdx, items))
	}
	// A fix removes the squiggle from files that had one.
	for uri := range s.published {
		if _, ok := byURI[uri]; ok {
			continue
		}
		if _, ok := relUnder(root, uriToPath(uri)); ok {
			s.publish(uri, nil)
		}
	}
}

// convertDiags turns parser diagnostics into LSP diagnostics for one file.
func convertDiags(idx lineIndex, diag syntax.Diagnostics) []diagnostic {
	if len(diag) == 0 {
		return nil
	}
	out := make([]diagnostic, 0, len(diag))
	for _, item := range diag {
		msg := item.Message
		if item.Hint != "" {
			msg += fmt.Sprintf(" (did you mean %q?)", item.Hint)
		}
		out = append(out, diagnostic{
			Range:    idx.at(int(item.Pos), int(item.End)),
			Severity: 1,
			Source:   "goipls",
			Message:  msg,
		})
	}
	return out
}

// ---------------------------------------------------------------- completion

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
	for i > 0 && isWordByte(text[i-1]) {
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

// routerMethod describes one Router action exposed through the window's router
// handle.
type routerMethod struct {
	sig string
	doc string
}

var routerMethodDocs = map[string]routerMethod{
	"push": {
		sig: "router.push(path string)",
		doc: "Records a new location and shows its Route with a transition. The current page stays on the stack; use router.replace for a one-way page such as login.",
	},
	"replace": {
		sig: "router.replace(path string)",
		doc: "Replaces the current stack entry with path. Going back skips the page that was replaced, so a signed-in Dashboard does not return to Login.",
	},
	"replaceAll": {
		sig: "router.replaceAll(path string)",
		doc: "Clears the whole navigation stack and starts it at path. Use it for sign-out or sign-in flows that must forget every previous page.",
	},
	"reset": {
		sig: "router.reset(path string)",
		doc: "Starts a fresh history at path, like replaceAll.",
	},
	"openURL": {
		sig: "router.openURL(raw string)",
		doc: "Routes an app link: an https URL contributes its path, and a custom scheme such as myapp://users/42 contributes its host and path. The result is pushed.",
	},
	"back": {
		sig: "router.back()",
		doc: "Pops the current entry and returns to the previous page; the page left is removed from the stack. Takes no arguments, so it can be passed directly as a handler: onClick: router.back.",
	},
	"forward": {
		sig: "router.forward()",
		doc: "Moves to the entry ahead when one exists. Takes no arguments and can be passed directly as a handler.",
	},
}

func routerNamespaceDoc() string {
	var b strings.Builder
	b.WriteString("**router**\n\nThe window's one Router handle. Actions:")
	for _, name := range schema.RouterMethods {
		if m, ok := routerMethodDocs[name]; ok {
			b.WriteString("\n\n- " + m.sig + " - " + m.doc)
		}
	}
	return b.String()
}

func routerMethodDoc(name string) (string, bool) {
	m, ok := routerMethodDocs[name]
	if !ok {
		return "", false
	}
	return "**" + m.sig + "**\n\n" + m.doc, true
}

// routerItems completes router. with the Router actions in schema order.
func routerItems() []completionResult {
	out := make([]completionResult, 0, len(schema.RouterMethods))
	for _, name := range schema.RouterMethods {
		m, ok := routerMethodDocs[name]
		if !ok {
			m = routerMethod{sig: "router." + name + "(…)"}
		}
		out = append(out, completionResult{
			Label: name, Kind: kindFunction,
			Detail:        m.sig + " · Router action",
			Documentation: &doc{Kind: "markdown", Value: "**" + m.sig + "**\n\n" + m.doc},
		})
	}
	return out
}

// routerGoMemberAt finds router or a router.method selector at off inside Go
// source. member is empty when the cursor is on the router identifier.
func routerGoMemberAt(src string, off int) (start, end int, member string, ok bool) {
	if off < 0 || off > len(src) {
		return 0, 0, "", false
	}
	start = off
	for start > 0 && isWordByte(src[start-1]) {
		start--
	}
	end = start
	for end < len(src) && isWordByte(src[end]) {
		end++
	}
	if end == start && off < len(src) && isWordByte(src[off]) {
		end = off + 1
		for end < len(src) && isWordByte(src[end]) {
			end++
		}
	}
	word := src[start:end]
	if word == "router" {
		return start, end, "", true
	}
	if word == "" {
		return 0, 0, "", false
	}
	j := start
	for j > 0 && (src[j-1] == ' ' || src[j-1] == '\t') {
		j--
	}
	if j == 0 || src[j-1] != '.' {
		return 0, 0, "", false
	}
	j--
	for j > 0 && (src[j-1] == ' ' || src[j-1] == '\t') {
		j--
	}
	e := j
	for j > 0 && isWordByte(src[j-1]) {
		j--
	}
	if src[j:e] != "router" {
		return 0, 0, "", false
	}
	return start, end, word, true
}

// routerQualifierAt reports whether the completion cursor follows router.
func routerQualifierAt(src string, off int) bool {
	if off < 0 || off > len(src) {
		return false
	}
	start := off
	for start > 0 && isWordByte(src[start-1]) {
		start--
	}
	if start == 0 || src[start-1] != '.' {
		return false
	}
	e := start - 1
	for e > 0 && isWordByte(src[e-1]) {
		e--
	}
	return src[e:start-1] == "router"
}

// routerFixItems gives the synthetic router members their human-readable
// signatures and documentation; go/types only knows them as struct fields.
func routerFixItems(items []completionResult, isRouter bool) {
	for i := range items {
		if isRouter {
			if m, ok := routerMethodDocs[items[i].Label]; ok {
				items[i].Kind = kindFunction
				items[i].Detail = m.sig + " · Router action"
				items[i].Documentation = &doc{Kind: "markdown", Value: "**" + m.sig + "**\n\n" + m.doc}
			}
			continue
		}
		if items[i].Label == "router" {
			items[i].Kind = kindClass
			items[i].Detail = "router · the window's navigation handle"
			items[i].Documentation = &doc{Kind: "markdown", Value: routerNamespaceDoc()}
		}
	}
}

// enclosingRefPath reports the dotted path the cursor is completing, given the
// text before the word being typed: `store.Auth.` yields ["store","Auth"].
// The second result is the last segment, which a one-dot reference uses as its
// namespace.
func enclosingRefPath(before []byte) ([]string, string) {
	// Only the current line counts: a dot on an earlier line belongs to
	// another value.
	if i := lastIndexByte(before, '\n'); i >= 0 {
		before = before[i+1:]
	}
	end := lastIndexByte(before, '.')
	if end < 0 {
		return nil, ""
	}
	var segs []string
	for {
		start := end
		for start > 0 && isWordByte(before[start-1]) {
			start--
		}
		if start == end {
			return nil, ""
		}
		segs = append(segs, string(before[start:end]))
		if start == 0 || before[start-1] != '.' {
			break
		}
		end = start - 1
	}
	for i, j := 0, len(segs)-1; i < j; i, j = i+1, j-1 {
		segs[i], segs[j] = segs[j], segs[i]
	}
	return segs, segs[len(segs)-1]
}

// nestedRefItems completes a field of a shape value: `store.Auth.device.` offers the
// fields Device declares, and a second dot walks one field further.
func nestedRefItems(file *syntax.File, src []byte, off int, path []string) []completionResult {
	// `parent.state.` or `card.state.` lists the state keys a value can read.
	if len(path) >= 2 && path[len(path)-1] == "state" &&
		path[0] != "store" && path[0] != "props" {
		for _, step := range path[1 : len(path)-1] {
			if step != "parent" {
				return nil
			}
		}
		return stateValueItems()
	}
	if path[0] == "store" {
		if len(path) < 2 {
			return nil
		}
		st := file.Store(path[1])
		if st == nil || (!st.Global && st.Src != file.Src) {
			return nil
		}
		if len(path) == 2 {
			return storeFieldItems(st)
		}
		field := st.Field(path[2])
		if field == nil {
			return nil
		}
		sh := shapeInPath(file, shapeOfType(file, &field.Type), path[3:])
		if sh == nil {
			return nil
		}
		return fieldItems(sh.Fields, strings.Join(path, "."), "Field of `"+sh.Name+"`.")
	}
	if path[0] == "parent" {
		// `parent.parent.` walks that many elements up from the one at the
		// cursor; only a parent step can stand before the property.
		for _, step := range path[1:] {
			if step != "parent" {
				return nil
			}
		}
		return parentItems(file, off, len(path))
	}
	sh := shapeAtPath(file, src, off, path)
	if sh == nil {
		return nil
	}
	return fieldItems(sh.Fields, strings.Join(path, "."), "Field of `"+sh.Name+"`.")
}

// shapeAtPath resolves the shape a dotted path holds, so completion can list its
// fields. A store field or a prop names a declared type, a loop variable holds a
// row, and every later segment is a shape field.
func shapeAtPath(file *syntax.File, src []byte, off int, path []string) *syntax.DataShape {
	if file == nil || len(path) == 0 {
		return nil
	}
	switch path[0] {
	case "props":
		if len(path) < 2 {
			return nil
		}
		pr := file.Prop(path[1])
		if pr == nil {
			return nil
		}
		return shapeInPath(file, shapeOfType(file, &pr.Type), path[2:])
	case "store":
		if len(path) < 3 {
			return nil
		}
		st := file.Store(path[1])
		if st == nil || (!st.Global && st.Src != file.Src) {
			return nil
		}
		field := st.Field(path[2])
		if field == nil {
			return nil
		}
		return shapeInPath(file, shapeOfType(file, &field.Type), path[3:])
	}
	return shapeInPath(file, loopShapeAt(file, src, off, path[0]), path[1:])
}

// shapeOfType resolves a field type to the shape it names, if any.
func shapeOfType(file *syntax.File, t *syntax.Type) *syntax.DataShape {
	if t == nil || t.Kind != syntax.TypeScalar {
		return nil
	}
	return file.Shape(t.Name)
}

// shapeInPath walks shape fields, returning the shape the last name holds.
func shapeInPath(file *syntax.File, sh *syntax.DataShape, path []string) *syntax.DataShape {
	for _, name := range path {
		if sh == nil {
			return nil
		}
		var next *syntax.Type
		for i := range sh.Fields {
			if sh.Fields[i].Name == name {
				next = &sh.Fields[i].Type
				break
			}
		}
		sh = shapeOfType(file, next)
	}
	return sh
}

// refItems completes the member of a dotted reference: a reserved namespace
// (`app.`, `window.`), the `props` block, the `store` namespace, a loop variable
// or an element id.
func refItems(file *syntax.File, src []byte, off int, ref string) []completionResult {
	if file == nil {
		return nil
	}
	switch ref {
	case "theme":
		// The scheme's colour roles, which is the whole list a colour position
		// accepts after `theme.`.
		return colourRoleItems("theme.")
	case "customColor":
		return []completionResult{{
			Label:  "myColor",
			Kind:   kindColor,
			Detail: "customColor.name · the app defines it",
			Documentation: &doc{Kind: "markdown", Value: "**customColor.name**\n\n" +
				"A colour the app defined with `ui.SetCustomColor(\"name\", …)`. " +
				"The design cannot list these, because they are declared in Go."},
		}}
	case "app", "window":
		return globalItems(ref)
	case "router":
		return routerItems()
	case "parent":
		return parentItems(file, off, 1)
	case "props":
		return fieldItems(file.Props, "props", "An instance sets it as a property on the call.")
	case "store":
		return storeNameItems(file)
	}
	sh := loopShapeAt(file, src, off, ref)
	if sh == nil {
		return idMemberItems(file, ref)
	}
	return fieldItems(sh.Fields, ref, "Field of `"+sh.Name+"`.")
}

// storeNameItems lists the stores a file may read: every global store plus the
// local store declared in the same file.
func storeNameItems(file *syntax.File) []completionResult {
	if file == nil {
		return nil
	}
	out := make([]completionResult, 0, len(file.Stores))
	for _, st := range file.Stores {
		if !st.Global && st.Src != file.Src {
			continue
		}
		out = append(out, completionResult{
			Label:  st.Name,
			Kind:   kindClass,
			Detail: "store",
			Documentation: &doc{Kind: "markdown", Value: "**store." + st.Name + "**\n\n" +
				"A named store declared in " + st.Src + ". Set a field from Go with `window.Store(\"" + st.Name + "\").SetData(…)`; register a handler with `SetHandler`."},
		})
	}
	return out
}

// storeFieldItems lists a store's fields, marking handlers with a call.
func storeFieldItems(st *syntax.DataStore) []completionResult {
	if st == nil {
		return nil
	}
	out := make([]completionResult, 0, len(st.Fields))
	for _, f := range st.Fields {
		label, kind, note := f.Name, kindProperty, "Set it from Go with `window.Store(\""+st.Name+"\").SetData(\""+f.Name+"\", …)`."
		if f.Type.Kind == syntax.TypeFunc {
			label = f.Name + "()"
			kind = kindFunction
			note = "A handler; call it in an event such as `onClick: store." + st.Name + "." + f.Name + "(…)`. Register the body with `window.Store(\"" + st.Name + "\").SetHandler(\"" + f.Name + "\", …)`."
		}
		out = append(out, completionResult{
			Label:  label,
			Kind:   kind,
			Detail: "store." + st.Name + "." + f.Name + " · " + f.Type.String(),
			Documentation: &doc{Kind: "markdown", Value: "**store." + st.Name + "." + f.Name + "**\n\n" +
				"Type: `" + f.Type.String() + "`\n\n" + note},
		})
	}
	return out
}

// fieldItems lists declarations as completion items, with their type and the
// one line that explains where the value comes from.
func fieldItems(fields []syntax.Field, prefix, source string) []completionResult {
	out := make([]completionResult, 0, len(fields))
	for _, f := range fields {
		typ := f.Type.String()
		kind := kindVariable
		if f.Type.Kind == syntax.TypeFunc {
			kind = kindFunction
		}
		out = append(out, completionResult{
			Label:  f.Name,
			Kind:   kind,
			Detail: prefix + "." + f.Name + " · " + typ,
			Documentation: &doc{Kind: "markdown", Value: "**" + prefix + "." + f.Name + "**\n\n" +
				declDoc(f, prefix) + "\n\n" + source},
		})
	}
	return out
}

// declDoc is the hover text of one declaration: its Go type and what it holds.
// storeDoc describes a store declaration for hover.
func storeDoc(st *syntax.DataStore) string {
	if st == nil {
		return ""
	}
	where := "local to " + st.Src
	if st.Global {
		where = "global"
	}
	return "A " + where + " store with " + fmt.Sprint(len(st.Fields)) + " field(s). Set a field from Go with `window.Store(\"" + st.Name + "\").SetData(…)`; register a handler with `SetHandler`."
}

func declDoc(f syntax.Field, prefix string) string {
	var b strings.Builder
	b.WriteString("Type: `" + f.Type.String() + "`")
	switch f.Type.Kind {
	case syntax.TypeSlice:
		b.WriteString("\n\nA list. Walk it with `for i, row := range " + prefix + "." + f.Name + "`; " +
			"`_` ignores the index.")
	case syntax.TypeMap:
		b.WriteString("\n\nA map. Walk it with `for key, value := range " + prefix + "." + f.Name + "`.")
	case syntax.TypeFunc:
		b.WriteString("\n\nHandler: `" + f.Type.String() + "`")
		switch prefix {
		case "props":
			b.WriteString("\n\nA handler prop. The instance passes it without parentheses: `" + f.Name +
				": store.App.handler`, a setup function, or an inline `" + f.Type.String() +
				" { … }`. Inside the fragment, call it as `props." + f.Name + "(…)`.")
		case "store field":
			b.WriteString("\n\nA handler the app registers with `window.Store(…).SetHandler(…)`. " +
				"An event takes it without parentheses: `onClick: store.App." + f.Name + "`.")
		default:
			b.WriteString("\n\nA function value: an event takes it without parentheses.")
		}
	case syntax.TypeScalar:
		if f.Type.Name == "color" {
			b.WriteString("\n\nA colour: a theme role, a name the app defines with `ui.SetCustomColor`, or a `#rrggbb` literal.")
		} else if isNumericName(f.Type.Name) {
			b.WriteString("\n\nA number: arithmetic, comparisons and `formatf` verbs all apply.")
		} else if f.Type.Name == "bool" {
			b.WriteString("\n\nA bool: use it as an `if` condition, directly or in a comparison.")
		} else {
			b.WriteString("\n\nA string: `+` joins it with any value, and `formatf` formats it.")
		}
	}
	return b.String()
}

// isNumericName reports whether a declared type is a Go number.
func isNumericName(name string) bool {
	switch name {
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return true
	}
	return false
}

// idMemberItems completes `abc.width`, where `abc` is an id declared in the
// file. It offers the element's properties (the schema already merges the
// common ones into Attrs), so an id reference reads like the node it names.
func idMemberItems(file *syntax.File, ref string) []completionResult {
	id, ok := idElementAt(file, ref)
	if !ok {
		return nil
	}
	return elementMemberItems(id.kind, ref, idCanScroll(id))
}

// parentItems completes `parent.` and `parent.parent.`: the properties of the
// element that many steps above the one holding the cursor.
func parentItems(file *syntax.File, off, steps int) []completionResult {
	chain := elementChain(file, off)
	i := len(chain) - 1 - steps
	if i < 0 {
		return nil
	}
	return elementMemberItems(chain[i].Name, "parent", scrollsKind(chain[i].Name))
}

// elementMemberItems lists what `prefix.` offers for an element of this kind.
func elementMemberItems(kind, ref string, canScroll bool) []completionResult {
	el, ok := schema.Lookup(kind)
	if !ok {
		return nil
	}
	out := make([]completionResult, 0, len(el.Attrs)+3)
	for _, p := range el.Attrs {
		out = append(out, completionResult{
			Label:         p.Name,
			Kind:          kindProperty,
			Detail:        ref + "." + p.Name + " · " + p.Type.String(),
			Documentation: &doc{Kind: "markdown", Value: propDoc(el.Name, p)},
		})
	}
	if animatedKind(el.Name) || canScroll {
		for _, m := range schema.NodeMethods {
			if !kindHasNodeMethod(el.Name, m) && !(canScroll && schema.ScrollMethod(m)) {
				continue
			}
			detail := ref + "." + m + "() · playback"
			if schema.ScrollMethod(m) {
				detail = ref + "." + m + "() · scroll"
			}
			out = append(out, completionResult{
				Label:         m + "(…)",
				InsertText:    m + "(",
				Kind:          kindFunction,
				Detail:        detail,
				Documentation: &doc{Kind: "markdown", Value: nodeMethodDoc(m)},
			})
		}
	}
	out = append(out, completionResult{
		Label:         "state",
		Kind:          kindProperty,
		Detail:        ref + ".state.hover · bool",
		Documentation: &doc{Kind: "markdown", Value: stateNamespaceDoc},
	})
	return out
}

// stateValueItems lists the state keys a value can read, without `default`,
// which is a modifier fallback rather than a state.
func stateValueItems() []completionResult {
	out := make([]completionResult, 0, len(schema.StateNames))
	for _, name := range schema.StateValueNames() {
		out = append(out, completionResult{
			Label:         name,
			Kind:          kindEnumMember,
			Detail:        "state." + name + " · bool",
			Documentation: &doc{Kind: "markdown", Value: stateKeyDoc(name)},
		})
	}
	return out
}

// animatedKind reports whether an element plays an animation, so an id of that
// kind offers the playback methods.
func animatedKind(kind string) bool {
	switch kind {
	case "Image", "SVG", "Audio", "Video":
		return true
	}
	return false
}

// kindHasNodeMethod reports whether a kind accepts a node method: the playback
// transport on an animation or a player, and expand on a component with an
// expanded state.
func kindHasNodeMethod(kind, method string) bool {
	if method == "clear" {
		switch kind {
		case "TextField", "SearchBar", "TextArea":
			return true
		}
		return false
	}
	if method == "expand" || method == "setObscureText" {
		el, ok := schema.Lookup(kind)
		if !ok {
			return false
		}
		if method == "expand" {
			return el.Prop("expanded") != nil
		}
		return el.Prop("obscureText") != nil
	}
	return animatedKind(kind)
}

// nodeMethodDoc explains one playback method, for completion and hover.
// idCanScroll reports whether an id names an element that scrolls: one that
// does so by kind, or one whose design says `scroll: true`.
func idCanScroll(id idElement) bool {
	if id.scrollSet {
		return id.scroll
	}
	return scrollsKind(id.kind)
}

// scrollsKind reports whether a kind scrolls without the `scroll` property:
// the containers that do so by default and the components that always do.
func scrollsKind(kind string) bool {
	switch kind {
	case "Column", "Row", "Flex", "Carousel", "NavigationRail",
		"List", "Menu", "NavigationDrawer", "Dialog", "DatePicker", "Table":
		return true
	}
	return false
}

func nodeMethodDoc(name string) string {
	switch name {
	case "play":
		return "**play()**\n\nResumes the animation, or replays it after `stop()` or a finished one-shot."
	case "pause":
		return "**pause()**\n\nHolds the current frame; `play()` carries on from it."
	case "stop":
		return "**stop()**\n\nRewinds to the first frame and pauses there; `play()` starts it again."
	case "toggle":
		return "**toggle()**\n\nStarts a paused player and pauses a playing one."
	case "seek":
		return "**seek(seconds)**\n\nJumps to a position in seconds; the decoder restarts there."
	case "volume":
		return "**volume(0..1)**\n\nSets the player's volume."
	case "fullscreen":
		return "**fullscreen()**\n\nFills the window with a video and puts the window in fullscreen; Escape leaves."
	case "windowed":
		return "**windowed()**\n\nLeaves fullscreen and puts the video back in its box."
	case "audioTrack":
		return "**audioTrack(0)**\n\nPicks the audio stream, 0 being the first."
	case "expand":
		return "**expand(on?)**\n\nSets the component's `expanded` state; with no argument it toggles. `split.expand(true)` opens, `split.expand()` flips it, and a design reads the result as `split.expanded`."
	case "clear":
		return "**clear()**\n\nEmpties the field, drops the selection and returns the caret to the start."
	case "setObscureText":
		return "**setObscureText(true|false)**\n\nHides or shows a text field's value; a hidden field paints one dot per character. The value is unchanged, so `onEdit` keeps reporting the real string."
	case "toggleFullscreen":
		return "**toggleFullscreen()**\n\nFlips between fullscreen and windowed."
	case "scrollTo":
		return "**scrollTo(offset)**\n\nJumps to an offset along the area's scrolling axis, clamped to the content."
	case "scrollToSmooth":
		return "**scrollToSmooth(offset, duration)**\n\nEases to an offset over a duration such as `300ms`; the default curve starts fast and lands soft."
	case "scrollToNthChild":
		return "**scrollToNthChild(n, align?)**\n\nScrolls the nth visible direct child, counting from one, into view. The optional alignment is `start` (the default), `center` or `end`."
	case "scrollToNthChildSmooth":
		return "**scrollToNthChildSmooth(n, align?, duration)**\n\nEases the nth visible direct child into view over a duration; the optional `start`, `center` or `end` comes before the duration."
	case "scrollToChild":
		return "**scrollToChild(id, align?)**\n\nScrolls an element anywhere inside the area into view. The optional alignment is `start` (the default), `center` or `end`."
	case "scrollToChildSmooth":
		return "**scrollToChildSmooth(id, align?, duration)**\n\nEases an element anywhere inside the area into view over a duration; the optional `start`, `center` or `end` comes before the duration."
	}
	return ""
}

// loopShapeAt resolves a loop variable at off: the innermost loop whose body
// contains the cursor and whose value name is ref. A loop over a slice of a
// declared type completes that type's fields.
func loopShapeAt(file *syntax.File, src []byte, off int, ref string) *syntax.DataShape {
	if file == nil || file.Root == nil {
		return nil
	}
	var found *syntax.DataShape
	var walk func(blk *syntax.Block)
	walk = func(blk *syntax.Block) {
		if off <= int(blk.At) || off > int(blk.Close) {
			return
		}
		if blk.Kind == syntax.BlockFor && blk.LoopVal() == ref {
			found = rangeElemShape(file, blk)
		}
		for _, br := range blk.Branches {
			for _, m := range br.Members {
				switch x := m.(type) {
				case *syntax.Block:
					walk(x)
				case *syntax.Element:
					walkElementsIn(x, walk)
				}
			}
		}
	}
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if blk, ok := m.(*syntax.Block); ok {
				walk(blk)
			}
		}
	})
	return found
}

// rangeElemShape resolves the declared shape a loop's value holds.
func rangeElemShape(file *syntax.File, blk *syntax.Block) *syntax.DataShape {
	if id, ok := blk.Range.(*syntax.Ident); ok {
		for i := range file.Setups {
			if file.Setups[i].Src == blk.Src {
				return setupValueShape(&file.Setups[i], id.Val)
			}
		}
		return nil
	}
	ref, ok := blk.Range.(*syntax.Ref)
	if !ok {
		return nil
	}
	var t *syntax.Type
	path := ref.Path
	switch ref.ID {
	case "store":
		st := file.Store(ref.Prop)
		if st == nil || (!st.Global && st.Src != file.Src) || len(ref.Path) == 0 {
			return nil
		}
		f := st.Field(ref.Path[0])
		if f == nil {
			return nil
		}
		t = &f.Type
		path = ref.Path[1:]
	case "props":
		if pr := file.Prop(ref.Prop); pr != nil {
			t = &pr.Type
		}
	}
	t = typeAtFieldPath(file, t, path)
	if t == nil || t.Kind != syntax.TypeSlice {
		return nil
	}
	return shapeOf(file, t.Elem)
}

// typeAtFieldPath walks the fields a reference names after its first one, so a
// loop over `store.Auth.device.Users` holds a User.
func typeAtFieldPath(file *syntax.File, t *syntax.Type, path []string) *syntax.Type {
	for _, name := range path {
		sh := shapeOf(file, t)
		if sh == nil {
			return nil
		}
		var next *syntax.Type
		for i := range sh.Fields {
			if fieldMatchesName(sh.Fields[i].Name, name) {
				next = &sh.Fields[i].Type
				break
			}
		}
		if next == nil {
			return nil
		}
		t = next
	}
	return t
}

// switchHeaderAt reports whether off sits in a switch body before its first
// arm, where only case and default are legal. Inside an arm the body takes
// elements, so completion must offer those instead.
func switchHeaderAt(file *syntax.File, src []byte, off int) bool {
	if braceWord(src, off) != "switch" {
		return false
	}
	if file == nil || file.Root == nil {
		return true
	}
	var best *syntax.Block
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if b, ok := m.(*syntax.Block); ok {
				walkBlocks(b, func(x *syntax.Block) {
					if x.Kind != syntax.BlockSwitch || off <= int(x.At) || off > int(x.Close) {
						return
					}
					if best == nil || int(x.At) > int(best.At) {
						best = x
					}
				})
			}
		}
	})
	if best == nil {
		return true
	}
	for _, br := range best.Branches {
		if int(br.At) < off {
			return false
		}
	}
	return true
}

// shapeOf resolves a type to the declared shape it names.
func shapeOf(file *syntax.File, t *syntax.Type) *syntax.DataShape {
	if t == nil || t.Kind != syntax.TypeScalar {
		return nil
	}
	return file.Shape(t.Name)
}

// walkElementsIn visits the blocks directly inside an element.
func walkElementsIn(e *syntax.Element, fn func(*syntax.Block)) {
	for _, m := range e.Members {
		if blk, ok := m.(*syntax.Block); ok {
			fn(blk)
		}
	}
}

// valueItems offers the values a property accepts. The bool reports that the
// list was cut short, so the client asks again as the user types.
// setupAt reports the setup block containing off.
func setupAt(file *syntax.File, off int) (syntax.Setup, bool) {
	if file == nil {
		return syntax.Setup{}, false
	}
	for _, st := range file.Setups {
		if off >= int(st.Body) && off <= int(st.Body)+len(st.Code) {
			return st, true
		}
	}
	return syntax.Setup{}, false
}

// visibleStoresFor lists the stores a file may read.
func visibleStoresFor(file *syntax.File, src string) []syntax.DataStore {
	if file == nil {
		return nil
	}
	out := make([]syntax.DataStore, 0, len(file.Stores))
	for _, st := range file.Stores {
		if st.Global || st.Src == src {
			out = append(out, st)
		}
	}
	return out
}

// inlineAt returns the inline function whose body contains off.
func inlineAt(file *syntax.File, off int) (*syntax.FuncLit, *syntax.Setup, bool) {
	if file == nil {
		return nil, nil, false
	}
	for _, lit := range syntax.FuncLits(file) {
		if lit == nil || off < int(lit.BodyAt) || off > int(lit.BodyAt)+len(lit.Body) {
			continue
		}
		for i := range file.Setups {
			if file.Setups[i].Src == lit.Src {
				return lit, &file.Setups[i], true
			}
		}
		// An inline handler can live in a page with no setup block at all; give
		// the Go analysis an empty setup so the handler still completes.
		return lit, &syntax.Setup{Src: lit.Src}, true
	}
	return nil, nil, false
}

// inlineCompletionItems lists Go names inside an inline handler, with the
// captures and parameters in scope.
func inlineCompletionItems(st *syntax.Setup, lit *syntax.FuncLit, off int, file *syntax.File) []completionResult {
	if len(lit.Captures) == 0 {
		// Completion parses the document without validating it. The capture
		// list is what puts loop rows in the wrapper's scope.
		_, _ = schema.Validate(file)
	}
	if q := inlineQualifier(lit, off); q != "" {
		for _, c := range append(append([]syntax.Field(nil), lit.Captures...), lit.Params...) {
			if c.Name != q || c.Type.Kind != syntax.TypeScalar {
				continue
			}
			if sh := setupTypeShape(st, c.Type.Name); sh != nil {
				return fieldItems(sh.Fields, q, "Field of "+sh.Name+".")
			}
		}
	}
	a, bodyStart := inlineAnalysis(st, lit, file)
	items := a.Complete(bodyStart + off - int(lit.BodyAt))
	isRouter := routerQualifierAt(lit.Body, off-int(lit.BodyAt))
	out := make([]completionResult, 0, len(items))
	for _, item := range items {
		out = append(out, completionResult{
			Label:         item.Label,
			Kind:          setupKind(item.Kind),
			Detail:        item.Detail,
			Documentation: &doc{Kind: "markdown", Value: "**" + item.Label + "**\n\n" + setupKindName(item.Kind) + " in this inline handler's scope."},
		})
	}
	routerFixItems(out, isRouter)
	return out
}

// inlineQualifier is the name before the dot at off inside an inline body.
func inlineQualifier(lit *syntax.FuncLit, off int) string {
	if lit == nil {
		return ""
	}
	body := lit.Body
	i := off - int(lit.BodyAt)
	if i <= 0 || i > len(body) || body[i-1] != '.' {
		return ""
	}
	j := i - 1
	for j > 0 {
		c := body[j-1]
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			break
		}
		j--
	}
	if j == i-1 {
		return ""
	}
	return body[j : i-1]
}

// inlineAnalysis type-checks an inline body with its captures as parameters.
func inlineAnalysis(st *syntax.Setup, lit *syntax.FuncLit, file *syntax.File) (*gosetup.Analysis, int) {
	var params []string
	used := map[string]bool{}
	add := func(name string, t syntax.Type) {
		if name == "" || name == "_" || used[name] {
			return
		}
		used[name] = true
		params = append(params, name+" "+t.String())
	}
	for _, c := range lit.Captures {
		add(c.Name, c.Type)
	}
	for _, p := range lit.Params {
		add(p.Name, p.Type)
	}
	prefix := "\nfunc goiInline(" + strings.Join(params, ", ") + ")"
	if lit.Result != nil {
		prefix += " " + lit.Result.String()
	}
	prefix += " {\n"
	code := st.Code + prefix + lit.Body + "\n}"
	a := gosetup.AnalyzeWithStores(code, visibleStoresFor(file, st.Src), file.Shapes, st.Props)
	return a, len(st.Code) + len(prefix)
}

// setupValueShape resolves a setup variable holding a slice of a struct
// declared in the same setup block, so a loop over it offers the row fields.
func setupValueShape(st *syntax.Setup, name string) *syntax.DataShape {
	f, _ := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+st.Code, 0)
	if f == nil {
		return nil
	}
	var elem string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, n := range vs.Names {
					if n.Name != name {
						continue
					}
					var typ ast.Expr = vs.Type
					if typ == nil && i < len(vs.Values) {
						if c, ok := vs.Values[i].(*ast.CompositeLit); ok {
							typ = c.Type
						}
					}
					if arr, ok := typ.(*ast.ArrayType); ok {
						if id, ok := arr.Elt.(*ast.Ident); ok {
							elem = id.Name
						}
					}
				}
			}
		}
	}
	if elem == "" {
		return nil
	}
	return setupTypeShape(st, elem)
}

// setupTypeShape resolves a struct declared in the setup block.
func setupTypeShape(st *syntax.Setup, name string) *syntax.DataShape {
	f, _ := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+st.Code, 0)
	if f == nil {
		return nil
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != name {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			sh := &syntax.DataShape{Name: name}
			for _, field := range st.Fields.List {
				typ, ok := goInlineType(field.Type)
				if !ok {
					continue
				}
				for _, n := range field.Names {
					sh.Fields = append(sh.Fields, syntax.Field{Name: n.Name, Type: typ})
				}
			}
			return sh
		}
	}
	return nil
}

func goInlineType(e ast.Expr) (syntax.Type, bool) {
	switch x := e.(type) {
	case *ast.Ident:
		return syntax.Type{Kind: syntax.TypeScalar, Name: x.Name}, true
	case *ast.ArrayType:
		el, ok := goInlineType(x.Elt)
		if !ok {
			return syntax.Type{}, false
		}
		return syntax.Type{Kind: syntax.TypeSlice, Elem: &el}, true
	case *ast.MapType:
		key, ok := x.Key.(*ast.Ident)
		if !ok {
			return syntax.Type{}, false
		}
		el, ok := goInlineType(x.Value)
		if !ok {
			return syntax.Type{}, false
		}
		return syntax.Type{Kind: syntax.TypeMap, Name: key.Name, Elem: &el}, true
	case *ast.StarExpr:
		return goInlineType(x.X)
	}
	return syntax.Type{}, false
}

// setupCompletionItems lists Go names at a position inside a setup body.
func setupCompletionItems(st syntax.Setup, off int, file *syntax.File) []completionResult {
	a := gosetup.AnalyzeWithStores(st.Code, visibleStoresFor(file, st.Src), file.Shapes, st.Props)
	items := a.Complete(off - int(st.Body))
	isRouter := routerQualifierAt(st.Code, off-int(st.Body))
	out := make([]completionResult, 0, len(items))
	for _, item := range items {
		out = append(out, completionResult{
			Label:         item.Label,
			Kind:          setupKind(item.Kind),
			Detail:        item.Detail,
			Documentation: &doc{Kind: "markdown", Value: "**" + item.Label + "**\n\n" + setupKindName(item.Kind) + " declared in this file's `setup` block."},
		})
	}
	routerFixItems(out, isRouter)
	return out
}

// setupValueItems lists the declarations of the setup block that owns off.
// A fragment's elements see only the fragment's setup; an entry page sees its
// own.
func setupValueItems(file *syntax.File, off int) []completionResult {
	if file == nil {
		return nil
	}
	src := ""
	if el := elementAt(file, off); el != nil {
		src = el.Src
	}
	var out []completionResult
	for _, st := range file.Setups {
		if src != "" && st.Src != src {
			continue
		}
		a := gosetup.Analyze(st.Code)
		for _, sym := range a.Symbols() {
			if sym.Name == "router" {
				out = append(out, completionResult{
					Label: "router", Kind: kindClass,
					Detail:        "router · the window's navigation handle",
					Documentation: &doc{Kind: "markdown", Value: routerNamespaceDoc()},
				})
				continue
			}
			item := completionResult{
				Label:         sym.Name,
				Kind:          setupKind(sym.Kind),
				Detail:        "setup · " + sym.Detail,
				Documentation: &doc{Kind: "markdown", Value: "**" + sym.Name + "**\n\nA " + setupKindName(sym.Kind) + " declared in this file's setup block."},
			}
			if sym.Kind == "function" {
				item.Label += "(…)"
				item.InsertText = sym.Name + "("
			}
			out = append(out, item)
		}
	}
	return out
}

func setupKind(kind string) int {
	switch kind {
	case "function":
		return kindFunction
	case "variable":
		return kindVariable
	case "constant":
		return kindConstant
	case "type":
		return kindClass
	case "package":
		return kindFolder
	default:
		return kindKeyword
	}
}

func setupKindName(kind string) string {
	switch kind {
	case "function":
		return "function"
	case "type":
		return "type"
	case "constant":
		return "constant"
	case "package":
		return "package"
	default:
		return "variable"
	}
}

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
				label, insert := id.name+"."+m, id.name+"."+m
				if schema.MethodTakesArgs(m) {
					label, insert = id.name+"."+m+"(…)", "func() { "+id.name+"."+m+"() }"
				}
				out = append(out, completionResult{
					Label:         label,
					InsertText:    insert,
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

// ---------------------------------------------------------------- hover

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

// ---------------------------------------------------------------- formatting

// textEdit is one edit the client applies. goifmt rewrites the whole document,
// so the server answers with one edit covering every byte.
type textEdit struct {
	Range   rng    `json:"range"`
	NewText string `json:"newText"`
}

// formatting formats a whole document. A file that does not parse comes back
// untouched, which is what a save mid-edit needs.
func (s *Server) formatting(raw json.RawMessage) any {
	d := s.docFor(raw)
	if d == nil {
		return nil
	}
	out := goifmt.Source(d.text)
	if string(out) == string(d.text) {
		return []textEdit{}
	}
	idx := newLineIndex(d.text)
	return []textEdit{{
		Range:   idx.at(0, len(d.text)),
		NewText: string(out),
	}}
}

// ---------------------------------------------------------------- symbols

type symbol struct {
	Name           string   `json:"name"`
	Kind           int      `json:"kind"`
	Range          rng      `json:"range"`
	SelectionRange rng      `json:"selectionRange"`
	Children       []symbol `json:"children,omitempty"`
}

func (s *Server) symbols(raw json.RawMessage) any {
	d := s.docFor(raw)
	if d == nil {
		return nil
	}
	file, diag := s.parseDoc(d)
	if !diag.Empty() || file == nil || file.Root == nil {
		return []symbol{}
	}
	idx := newLineIndex(d.text)
	return []symbol{symbolOf(idx, file.Root, d.text)}
}

func symbolOf(idx lineIndex, e *syntax.Element, src []byte) symbol {
	sym := symbol{
		Name:           e.Name,
		Kind:           19, // Object: a design element, not a language symbol
		Range:          idx.at(int(e.NameAt), int(e.Close)+1),
		SelectionRange: idx.at(int(e.NameAt), int(e.NameAt)+len(e.Name)),
	}
	for _, kid := range e.Children() {
		sym.Children = append(sym.Children, symbolOf(idx, kid, src))
	}
	for _, m := range e.Members {
		if blk, ok := m.(*syntax.Block); ok {
			sym.Children = append(sym.Children, symbolOfBlock(idx, blk, src))
		}
	}
	return sym
}

// symbolOfBlock shows a control block in the outline. Its arms are not nodes, so
// they have no kind of their own; the block is named after its first condition.
func symbolOfBlock(idx lineIndex, blk *syntax.Block, src []byte) symbol {
	name := "if"
	switch {
	case blk.Kind == syntax.BlockContinue:
		name = "continue"
	case blk.Kind == syntax.BlockBreak:
		name = "break"
	case blk.Kind == syntax.BlockFor:
		name = "for"
		if blk.Range != nil {
			name = "for " + sourceSpan(src, int(blk.RangeAt))
		}
	case blk.Kind == syntax.BlockSwitch:
		name = "switch"
		if blk.Subject != nil {
			name = "switch " + sourceSpan(src, int(blk.SubjectAt))
		}
	case len(blk.Branches) > 0 && blk.Branches[0].Cond != nil:
		name = "if " + sourceSpan(src, int(blk.Branches[0].Cond.Pos()))
	}
	end := int(blk.Close) + 1
	if blk.Kind == syntax.BlockContinue || blk.Kind == syntax.BlockBreak {
		end = int(blk.At) + len(name)
	}
	sym := symbol{
		Name:           name,
		Kind:           19,
		Range:          idx.at(int(blk.At), end),
		SelectionRange: idx.at(int(blk.At), end),
	}
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				sym.Children = append(sym.Children, symbolOf(idx, x, src))
			case *syntax.Block:
				sym.Children = append(sym.Children, symbolOfBlock(idx, x, src))
			}
		}
	}
	return sym
}

// ---------------------------------------------------------------- folding

type foldingRange struct {
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Kind      string `json:"kind,omitempty"`
}

func (s *Server) foldingRanges(raw json.RawMessage) any {
	d := s.docFor(raw)
	if d == nil {
		return nil
	}
	file, diag := s.parseDoc(d)
	if !diag.Empty() || file == nil || file.Root == nil {
		return []foldingRange{}
	}
	idx := newLineIndex(d.text)
	var out []foldingRange
	var walk func(e *syntax.Element)
	walk = func(e *syntax.Element) {
		start := idx.position(int(e.Open)).Line
		end := idx.position(int(e.Close)).Line
		if end > start {
			out = append(out, foldingRange{StartLine: start, EndLine: end, Kind: "region"})
		}
		for _, kid := range e.Children() {
			walk(kid)
		}
		for _, m := range e.Members {
			if blk, ok := m.(*syntax.Block); ok {
				walkBlockFold(blk, idx, &out, walk)
			}
		}
	}
	walk(file.Root)
	return out
}

// walkBlockFold folds a block on its own and descends into its arms.
func walkBlockFold(blk *syntax.Block, idx lineIndex, out *[]foldingRange, walk func(*syntax.Element)) {
	start := idx.position(int(blk.At)).Line
	end := idx.position(int(blk.Close)).Line
	if end > start {
		*out = append(*out, foldingRange{StartLine: start, EndLine: end, Kind: "region"})
	}
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				walk(x)
			case *syntax.Block:
				walkBlockFold(x, idx, out, walk)
			}
		}
	}
}

// ---------------------------------------------------------------- definition

type location struct {
	URI   string `json:"uri"`
	Range rng    `json:"range"`
}

// typeLocation maps a declared type to the file that declares it. The loader
// merges shapes from store files, and those offsets belong to that file, so a
// jump on a type declared elsewhere leaves the open document.
func (s *Server) typeLocation(d *document, sh *syntax.DataShape, cur lineIndex) location {
	name := func() rng { return cur.at(int(sh.NameAt), int(sh.NameAt)+len(sh.Name)) }
	if s.localSource(d, sh.Src) {
		return location{URI: d.uri, Range: name()}
	}
	root, _ := s.designRootFor(d)
	fsys, _ := s.designOverlay(d)
	src, err := fs.ReadFile(fsys, sh.Src)
	if err != nil {
		return location{URI: d.uri, Range: name()}
	}
	idx := newLineIndex(src)
	return location{
		URI:   pathToURI(filepath.Join(root, filepath.FromSlash(sh.Src))),
		Range: idx.at(int(sh.NameAt), int(sh.NameAt)+len(sh.Name)),
	}
}

// definition jumps from an import path or alias to the fragment file.
func (s *Server) definition(raw json.RawMessage) any {
	d, pos, ok := s.atPos(raw)
	if !ok {
		return nil
	}
	file, diag := s.parseDoc(d)
	if !diag.Empty() || file == nil {
		return nil
	}
	idx := newLineIndex(d.text)
	off := idx.offset(pos)
	for _, imp := range file.Imports {
		// The alias names the element that instantiates the fragment.
		if off >= int(imp.AliasAt) && off <= int(imp.AliasAt)+len(imp.Alias) {
			if target, ok := s.resolveImport(d, imp.Path); ok {
				return []location{{URI: pathToURI(target)}}
			}
			return nil
		}
		// The path itself: find the quoted token that follows `import`.
		if start, end, ok := importPathRange(d.text, int(imp.At)); ok && off >= start && off <= end {
			if target, ok := s.resolveImport(d, imp.Path); ok {
				return []location{{URI: pathToURI(target)}}
			}
			return nil
		}
	}
	// A name written inside a setup block is Go: a setup function call, a
	// bridge field or a selector into one.
	if st, ok := setupAt(file, off); ok {
		if at, n, ok := setupDefinitionAt(file, st, off); ok {
			return []location{{URI: d.uri, Range: idx.at(at, at+n)}}
		}
	}
	// A declared type's name jumps to the `type` that declares it.
	if t := typeRefAt(file, off, func(src string) bool { return s.localSource(d, src) }); t != nil {
		if sh := file.Shape(t.Name); sh != nil {
			return []location{s.typeLocation(d, sh, idx)}
		}
	}
	// A bare setup value or function used as a value jumps to its declaration.
	// A loop variable shadows a setup name, so it wins when it is in scope.
	if id := identAt(file, off); id != nil {
		if at, ok := loopVarDeclAt(file, off, id.Val); ok {
			return []location{{URI: d.uri, Range: idx.at(at, at+len(id.Val))}}
		}
	}
	// A setup name jumps to its declaration: a call, a bare value, or a
	// `setup.` call, in the block that owns the element.
	if sn, ok := setupNameAt(file, off); ok {
		return []location{{URI: d.uri, Range: idx.at(sn.decl, sn.decl+len(sn.name))}}
	}
	// A state read has no declaration to jump to; its base is the element.
	if r := refAt(file, off); r != nil {
		if _, seg, ok := stateRefAt(r, off); ok && seg >= len(r.Path) {
			return nil
		}
	}
	// A reference jumps to the declaration each of its parts names: the
	// bridge or props block, its variable or prop, and a shape field.
	if r := refAt(file, off); r != nil {
		seg := refSegment(r, off)
		// A parent chain jumps to the element it names: the base goes to its
		// id, a step to the ancestor, and the property to the line that wrote
		// it on that ancestor.
		if hasParentStep(r) && (r.ID == "parent" || seg > 0) {
			target, ok := parentTarget(file, r, off)
			if !ok {
				return nil
			}
			at, n := int(target.NameAt), len(target.Name)
			if prop, isProp := parentProperty(r, off); isProp {
				if p := propertyOf(target, prop); p != nil {
					at, n = int(p.NameAt), len(p.Name)
				}
			}
			return []location{{URI: d.uri, Range: idx.at(at, at+n)}}
		}
		switch r.ID {
		case "store":
			st := file.Store(r.Prop)
			switch {
			case seg == 0:
				if int(file.StoreAt)+len("store") <= len(d.text) &&
					string(d.text[file.StoreAt:file.StoreAt+syntax.Pos(len("store"))]) == "store" {
					return []location{{URI: d.uri, Range: idx.at(int(file.StoreAt), int(file.StoreAt)+len("store"))}}
				}
			case seg == 1:
				if st != nil {
					return []location{{URI: d.uri, Range: idx.at(int(st.NameAt), int(st.NameAt)+len(st.Name))}}
				}
			default:
				if st == nil || len(r.Path) == 0 {
					return nil
				}
				field := st.Field(r.Path[0])
				if field == nil {
					return nil
				}
				if seg == 2 {
					return []location{{URI: d.uri, Range: idx.at(int(field.NameAt), int(field.NameAt)+len(field.Name))}}
				}
				if next := typeFieldAt(file, &field.Type, r.Path[1:], seg-3); next != nil {
					return []location{{URI: d.uri, Range: idx.at(int(next.NameAt), int(next.NameAt)+len(next.Name))}}
				}
			}
		case "props":
			switch {
			case seg == 0:
				at := int(file.PropsAt)
				if at+len("props") <= len(d.text) && string(d.text[at:at+len("props")]) == "props" {
					return []location{{URI: d.uri, Range: idx.at(at, at+len("props"))}}
				}
			case seg == 1:
				if pr := file.Prop(r.Prop); pr != nil {
					return []location{{URI: d.uri, Range: idx.at(int(pr.NameAt), int(pr.NameAt)+len(pr.Name))}}
				}
			default:
				if pr := file.Prop(r.Prop); pr != nil {
					if field := typeFieldAt(file, &pr.Type, r.Path, seg-2); field != nil {
						return []location{{URI: d.uri, Range: idx.at(int(field.NameAt), int(field.NameAt)+len(field.Name))}}
					}
				}
			}
		default:
			// A loop variable names the binding in its for, and its fields
			// name the declared shape of the element the loop walks.
			if sh := loopShapeAt(file, d.text, off, r.ID); sh != nil {
				switch seg {
				case 0:
					if at, ok := loopVarDeclAt(file, off, r.ID); ok {
						return []location{{URI: d.uri, Range: idx.at(at, at+len(r.ID))}}
					}
				case 1:
					if field := fieldInShape(sh, r.Prop); field != nil {
						return []location{{URI: d.uri, Range: idx.at(int(field.NameAt), int(field.NameAt)+len(field.Name))}}
					}
				default:
					if field := fieldInShape(sh, r.Prop); field != nil {
						if next := typeFieldAt(file, &field.Type, r.Path, seg-2); next != nil {
							return []location{{URI: d.uri, Range: idx.at(int(next.NameAt), int(next.NameAt)+len(next.Name))}}
						}
					}
				}
			}
		}
		// A reference namespace jumps to the element that declares the id.
		if seg == 0 && off < int(r.At)+len(r.ID) {
			for _, id := range fileIDElements(file) {
				if id.name == r.ID {
					return []location{{URI: d.uri, Range: idx.at(id.at, id.at+len(id.name))}}
				}
			}
		}
	}
	// A call site jumps to the fragment it instantiates.
	if _, _, el := elementNameAt(file, off); el != nil {
		for _, imp := range file.Imports {
			if imp.Alias == el.Name {
				if target, ok := s.resolveImport(d, imp.Path); ok {
					return []location{{URI: pathToURI(target)}}
				}
				return nil
			}
		}
	}
	return nil
}

// importPathRange returns the offsets of the quoted path after an `import`
// keyword at kw.
func importPathRange(src []byte, kw int) (start, end int, ok bool) {
	i := kw
	for i < len(src) && src[i] != '"' {
		if src[i] == '\n' {
			return 0, 0, false
		}
		i++
	}
	if i >= len(src) {
		return 0, 0, false
	}
	start = i
	for i++; i < len(src); i++ {
		if src[i] == '"' {
			return start, i + 1, true
		}
	}
	return 0, 0, false
}

// ---------------------------------------------------------------- AST helpers

// elementAt finds the innermost element containing off.
func elementAt(file *syntax.File, off int) *syntax.Element {
	chain := elementChain(file, off)
	if len(chain) == 0 {
		return nil
	}
	return chain[len(chain)-1]
}

// elementChain returns the elements containing off, outermost first, so a
// `parent` completion can walk up from the one the cursor sits in.
func elementChain(file *syntax.File, off int) []*syntax.Element {
	if file == nil || file.Root == nil {
		return nil
	}
	var chain []*syntax.Element
	var walk func(e *syntax.Element)
	walk = func(e *syntax.Element) {
		if off < int(e.NameAt) || off > int(e.Close) {
			return
		}
		chain = append(chain, e)
		for _, kid := range e.Children() {
			walk(kid)
		}
		for _, m := range e.Members {
			if blk, ok := m.(*syntax.Block); ok {
				walkBlockElements(blk, walk)
			}
		}
	}
	walk(file.Root)
	return chain
}

// sourceSpan reads a short expression from src up to the end of its line or the
// closing brace, for an outline label.
func sourceSpan(src []byte, from int) string {
	end := from
	for end < len(src) && src[end] != '}' && src[end] != '\n' {
		end++
	}
	return strings.TrimSpace(string(src[from:end]))
}

// walkBlockElements visits the elements inside a block's arms.
func walkBlockElements(blk *syntax.Block, walk func(*syntax.Element)) {
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				walk(x)
			case *syntax.Block:
				walkBlockElements(x, walk)
			}
		}
	}
}

// enclosingElementName is the element a completion request is inside. When the
// buffer does not parse yet (the usual case mid-typing) it falls back to a
// brace scan, so completion keeps working while a brace is missing.
func enclosingElementName(file *syntax.File, src []byte, off int) string {
	// A half-typed slot parses as an element named `$…`, so the owner is the
	// brace around it; the same walk answers when the file does not parse yet.
	if el := elementAt(file, off); el != nil && !strings.HasPrefix(el.Name, "$") {
		return el.Name
	}
	return braceElementName(src, off)
}

// beforeRoot reports whether off sits before the file's root element, which is
// the only place an import, a declaration block or a type may go.
func beforeRoot(file *syntax.File, off int) bool {
	if file == nil || file.Root == nil {
		return true
	}
	return off < int(file.Root.NameAt)
}

// braceWord reads the keyword that opened the brace body holding off, lowercase:
// `switch app.os {` reports "switch" and `Column {` reports "Column". It is what
// tells a switch's arm body from an element's children.
func braceWord(src []byte, off int) string {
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
			// The keyword is the first word of the line that opened the body,
			// so the subject of a switch does not hide it.
			start := i
			for start > 0 && src[start-1] != '\n' {
				start--
			}
			fields := strings.Fields(string(src[start:i]))
			if len(fields) == 0 {
				return ""
			}
			return fields[0]
		}
	}
	return ""
}

// braceElementName reads the identifier before the `{` that encloses off.
func braceElementName(src []byte, off int) string {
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
			j := i - 1
			for j >= 0 && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
				j--
			}
			end := j + 1
			for j >= 0 && isWordByte(src[j]) {
				j--
			}
			name := string(src[j+1 : end])
			if name != "" && name[0] >= 'A' && name[0] <= 'Z' {
				return name
			}
			return ""
		}
	}
	return ""
}

// modifierKeys says which key set a modifier block expects at the cursor.
type modifierKeys uint8

const (
	noKeys modifierKeys = iota
	breakpointKeys
	stateKeys
)

// enclosingProperty reports the property whose value the cursor sits in, and
// whether that value is a responsive or state block whose keys are being typed.
func enclosingProperty(file *syntax.File, src []byte, off int) (string, modifierKeys) {
	el := elementAt(file, off)
	// Mid-typing the AST drops the broken property, so the line is the more
	// reliable witness when it names a property this element really has. A
	// fragment instance is not in the schema, so for it the line is the only
	// witness: every `name:` there is a prop or a root override.
	if name, keys := braceProperty(src, off); keys != noKeys || isElementMember(el, name) ||
		(name != "" && el != nil && !isSchemaElement(el.Name)) {
		return name, keys
	}
	if el != nil {
		props := el.Props()
		for i, p := range props {
			start, end := valueExtent(src, p)
			// A value ends where the next property begins, or two properties
			// on one line would both own the cursor.
			if i+1 < len(props) && int(props[i+1].NameAt) < end {
				end = int(props[i+1].NameAt)
			}
			if off < start || off > end {
				continue
			}
			switch v := p.Value.(type) {
			case *syntax.Map:
				// Inside the braces of a map the keys are breakpoints.
				if mapKeyPosition(src, start, off) {
					return "", breakpointKeys
				}
			case *syntax.Modifier:
				switch v.Form {
				case syntax.ModifierResponsive:
					if mapKeyPosition(src, start, off) {
						return "", breakpointKeys
					}
				case syntax.ModifierState:
					if mapKeyPosition(src, start, off) {
						return "", stateKeys
					}
				}
			}
			return p.Name, noKeys
		}
	}
	return "", noKeys
}

// isSchemaElement reports whether the element name is a core element.
func isSchemaElement(name string) bool {
	_, ok := schema.Lookup(name)
	return ok
}

// isElementMember reports whether name is a property or event the element
// accepts, which is what makes a line-based guess trustworthy.
func isElementMember(el *syntax.Element, name string) bool {
	if el == nil || name == "" {
		return false
	}
	def, ok := schema.Lookup(el.Name)
	if !ok {
		return false
	}
	return def.Prop(name) != nil || def.HasEvent(name)
}

// mapKeyPosition reports whether off sits in the key half of a map entry: past
// the opening brace or a comma, with no colon yet.
func mapKeyPosition(src []byte, open, off int) bool {
	depth := 0
	sawColon := false
	inString := false
	for i := open; i < off && i < len(src); i++ {
		c := src[i]
		if inString {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 1 {
				sawColon = false
			}
		case ':':
			if depth == 1 {
				sawColon = true
			}
		}
	}
	return !sawColon
}

// braceProperty is the fallback for an unparsable buffer: the property name on
// the current line, if the cursor is after its colon.
func braceProperty(src []byte, off int) (string, modifierKeys) {
	line := off
	for line > 0 && src[line-1] != '\n' {
		line--
	}
	colon := -1
	for i := line; i < off && i < len(src); i++ {
		if src[i] == ':' {
			colon = i
		}
	}
	if colon < 0 {
		return "", noKeys
	}
	j := colon - 1
	for j >= line && (src[j] == ' ' || src[j] == '\t') {
		j--
	}
	end := j + 1
	for j >= line && isWordByte(src[j]) {
		j--
	}
	name := string(src[j+1 : end])
	if name == "" {
		return "", noKeys
	}
	// A value that opens a brace is a responsive map, and the responsive
	// modifier spells the same keys after a word: both offer breakpoints.
	j = colon + 1
	for j < off && j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j < len(src) && src[j] == '{' {
		if mapKeyPosition(src, j, off) {
			return "", breakpointKeys
		}
	}
	if j+len("responsive") <= len(src) && string(src[j:j+len("responsive")]) == "responsive" {
		for j < off && j < len(src) && src[j] != '{' {
			j++
		}
		if mapKeyPosition(src, j, off) {
			return "", breakpointKeys
		}
	}
	if j+len("state") <= len(src) && string(src[j:j+len("state")]) == "state" {
		for j < off && j < len(src) && src[j] != '{' {
			j++
		}
		if mapKeyPosition(src, j, off) {
			return "", stateKeys
		}
	}
	return name, noKeys
}

// valueExtent returns the byte span of a property's value.
func valueExtent(src []byte, p *syntax.Property) (int, int) {
	start := int(p.Value.Pos())
	end := valueEnd(src, start)
	return start, end
}

// valueEnd walks to the end of a value: the next newline that closes the value
// or the brace that closes the element.
func valueEnd(src []byte, start int) int {
	depth := 0
	inString := false
	for i := start; i < len(src); i++ {
		c := src[i]
		if inString {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			if depth == 0 {
				return i
			}
			depth--
		case '\n':
			if depth == 0 {
				return i
			}
		case ';':
			if depth == 0 {
				return i
			}
		}
	}
	return len(src)
}

// elementNameAt returns the element name under off.
func elementNameAt(file *syntax.File, off int) (int, int, *syntax.Element) {
	if el := elementAt(file, off); el != nil {
		start, end := int(el.NameAt), int(el.NameAt)+len(el.Name)
		if off >= start && off <= end {
			return start, end, el
		}
	}
	return 0, 0, nil
}

// propertyAt returns the property name under off.
func propertyAt(file *syntax.File, off int) (int, int, *syntax.Element, *schema.Prop) {
	if el := elementAt(file, off); el != nil {
		elDef, ok := schema.Lookup(el.Name)
		for _, p := range el.Props() {
			start, end := int(p.NameAt), int(p.NameAt)+len(p.Name)
			if off < start || off > end {
				continue
			}
			if !ok {
				return start, end, el, nil
			}
			if pd := elDef.Prop(p.Name); pd != nil {
				return start, end, el, pd
			}
			return start, end, el, nil
		}
	}
	return 0, 0, nil, nil
}

// valueAt returns the identifier value under off.
func valueAt(file *syntax.File, off int) (int, int, *schema.Prop, string, bool) {
	el := elementAt(file, off)
	if el == nil {
		return 0, 0, nil, "", false
	}
	elDef, ok := schema.Lookup(el.Name)
	if !ok {
		return 0, 0, nil, "", false
	}
	for _, p := range el.Props() {
		// A bare word (a role) and a quoted string (a CSS colour, a gradient)
		// are both values a reader points at.
		var start, end int
		var val string
		bare := false
		switch v := p.Value.(type) {
		case *syntax.Ident:
			start, end, val = int(v.At), int(v.At)+len(v.Val), v.Val
			bare = true
		case *syntax.String:
			// The lexer records the opening quote, so the value starts after it.
			start, end, val = int(v.At), int(v.At)+len(v.Val)+2, v.Val
		default:
			continue
		}
		if off < start || off > end {
			continue
		}
		if pd := elDef.Prop(p.Name); pd != nil {
			return start, end, pd, val, bare
		}
	}
	return 0, 0, nil, "", false
}

// idElement pairs a declared id with the kind of element that carries it,
// so an expression `abc.width` can complete from the schema alone.
type idElement struct {
	name string
	kind string
	// at is the byte offset of the id's value, for go-to-definition.
	at int
	// scroll is the design's `scroll` value, and scrollSet says whether it
	// wrote one; an unwritten property follows the kind's default.
	scroll    bool
	scrollSet bool
}

// fileIDElements lists the ids a design declares, with their element kind,
// for `id:` values and for `abc.property` references.
func fileIDElements(file *syntax.File) []idElement {
	var out []idElement
	if file == nil || file.Root == nil {
		return nil
	}
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		if p := e.Prop("id"); p != nil {
			scroll, scrollSet := false, false
			if sp := e.Prop("scroll"); sp != nil {
				switch v := sp.Value.(type) {
				case *syntax.Bool:
					scroll, scrollSet = v.Val, true
				case *syntax.Ident:
					if v.Val == "true" || v.Val == "false" {
						scroll, scrollSet = v.Val == "true", true
					}
				}
			}
			switch v := p.Value.(type) {
			case *syntax.Ident:
				out = append(out, idElement{name: v.Val, kind: e.Name, at: int(v.At), scroll: scroll, scrollSet: scrollSet})
			case *syntax.String:
				out = append(out, idElement{name: v.Val, kind: e.Name, at: int(v.At) + 1, scroll: scroll, scrollSet: scrollSet})
			}
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// idElementAt finds the id ref names in the file, for `abc.` completion.
func idElementAt(file *syntax.File, ref string) (idElement, bool) {
	for _, id := range fileIDElements(file) {
		if id.name == ref {
			return id, true
		}
	}
	return idElement{}, false
}

// walkFileValues visits every value in the file, however deeply nested: the
// properties of every element, a loop range, a switch subject and its cases,
// and the entries of a modifier.
func walkFileValues(file *syntax.File, fn func(syntax.Value)) {
	var val func(syntax.Value)
	val = func(v syntax.Value) {
		if v == nil {
			return
		}
		fn(v)
		switch x := v.(type) {
		case *syntax.Index:
			val(x.Base)
			val(x.Key)
		case *syntax.Call:
			for _, a := range x.Args {
				val(a)
			}
		case *syntax.Map:
			for i := range x.Entries {
				val(x.Entries[i].Value)
			}
		case *syntax.Modifier:
			for i := range x.Entries {
				val(x.Entries[i].Value)
				if x.Entries[i].Cond != nil {
					val(x.Entries[i].Cond)
				}
			}
		case *syntax.Binary:
			val(x.Left)
			val(x.Right)
		case *syntax.Unary:
			val(x.X)
		case *syntax.Ternary:
			val(x.Cond)
			val(x.Then)
			val(x.Else)
		case *syntax.List:
			for _, it := range x.Items {
				val(it)
			}
		}
	}
	var members func([]syntax.Member)
	members = func(ms []syntax.Member) {
		for _, m := range ms {
			switch x := m.(type) {
			case *syntax.Property:
				val(x.Value)
			case *syntax.Element:
				members(x.Members)
			case *syntax.Block:
				val(x.Range)
				val(x.Subject)
				for i := range x.Branches {
					if x.Branches[i].Cond != nil {
						val(x.Branches[i].Cond)
					}
					for _, v := range x.Branches[i].Vals {
						val(v)
					}
					members(x.Branches[i].Members)
				}
			}
		}
	}
	if file != nil && file.Root != nil {
		members(file.Root.Members)
	}
}

// refAt finds the reference under off, for hover and go-to-definition.
func refAt(file *syntax.File, off int) *syntax.Ref {
	var found *syntax.Ref
	walkFileValues(file, func(v syntax.Value) {
		if found != nil {
			return
		}
		switch x := v.(type) {
		case *syntax.Ref:
			if off >= int(x.At) && off <= int(x.End()) {
				found = x
			}
		case *syntax.Call:
			if x.Callee != nil {
				start := int(x.Callee.At)
				if off >= start && off <= int(x.Callee.End()) {
					found = x.Callee
				}
			}
		}
	})
	return found
}

// identAt finds the bare identifier under off: a setup value or function
// written as a property value, a condition or a modifier entry.
func identAt(file *syntax.File, off int) *syntax.Ident {
	var found *syntax.Ident
	walkFileValues(file, func(v syntax.Value) {
		if found != nil {
			return
		}
		if x, ok := v.(*syntax.Ident); ok && off >= int(x.At) && off <= int(x.At)+len(x.Val) {
			found = x
		}
	})
	return found
}

// setupCallAt returns the call whose bare function name contains off, which is
// a call into a setup block rather than a store handler or an element method.
func setupCallAt(file *syntax.File, off int) *syntax.Call {
	var found *syntax.Call
	walkFileValues(file, func(v syntax.Value) {
		if found != nil {
			return
		}
		if x, ok := v.(*syntax.Call); ok && x.Name != "" {
			start := int(x.At)
			if off >= start && off <= start+len(x.Name) {
				found = x
			}
		}
	})
	return found
}

// refSegment reports which part of r is under off: 0 for the namespace, 1 for
// the first field and 2 or more for the fields after it.
func refSegment(r *syntax.Ref, off int) int {
	pos := int(r.At)
	if off >= pos && off <= pos+len(r.ID) {
		return 0
	}
	pos += len(r.ID) + 1
	if off >= pos && off <= pos+len(r.Prop) {
		return 1
	}
	pos += len(r.Prop) + 1
	for i, f := range r.Path {
		if off >= pos && off <= pos+len(f) {
			return i + 2
		}
		pos += len(f) + 1
	}
	return -1
}

// typeRefAt finds a declared type name under off in a field, a prop or a
// store field, so `[]Connection` can jump to `type Connection`. local filters
// the merged stores and shapes to the ones written in the open document: their
// offsets are the document's, a merged declaration's are its own file's.
func typeRefAt(file *syntax.File, off int, local func(string) bool) *syntax.Type {
	var found *syntax.Type
	var visit func(*syntax.Type)
	visit = func(t *syntax.Type) {
		if t == nil || found != nil {
			return
		}
		if t.Kind == syntax.TypeScalar && t.Name != "" &&
			off >= int(t.At) && off <= int(t.At)+len(t.Name) {
			found = t
			return
		}
		visit(t.Elem)
		for i := range t.Args {
			visit(&t.Args[i].Type)
		}
		visit(t.Result)
	}
	for i := range file.Stores {
		if !local(file.Stores[i].Src) {
			continue
		}
		for j := range file.Stores[i].Fields {
			visit(&file.Stores[i].Fields[j].Type)
		}
	}
	for i := range file.Props {
		visit(&file.Props[i].Type)
	}
	for i := range file.Shapes {
		sh := &file.Shapes[i]
		if !local(sh.Src) {
			continue
		}
		for j := range sh.Fields {
			visit(&sh.Fields[j].Type)
		}
	}
	return found
}

// setupDefinitionAt resolves an identifier inside a setup block. The block's
// body is Go, so this parses it and maps the file offset back to the Go token.
func setupDefinitionAt(file *syntax.File, st syntax.Setup, off int) (int, int, bool) {
	const prefix = "package setup\n"
	codeOff := off - int(st.Body)
	if codeOff < 0 || codeOff > len(st.Code) {
		return 0, 0, false
	}
	fset := token.NewFileSet()
	// Object resolution is what links a local name to the `:=`, parameter or
	// declaration that introduced it inside the setup body.
	pf, err := parser.ParseFile(fset, "_.go", prefix+st.Code, 0)
	if err != nil {
		return 0, 0, false
	}
	var ident *ast.Ident
	ast.Inspect(pf, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		start := fset.Position(id.Pos()).Offset - len(prefix)
		end := fset.Position(id.End()).Offset - len(prefix)
		if codeOff >= start && codeOff <= end {
			ident = id
		}
		return true
	})
	if ident == nil {
		return 0, 0, false
	}
	var sel *ast.SelectorExpr
	ast.Inspect(pf, func(n ast.Node) bool {
		if x, ok := n.(*ast.SelectorExpr); ok && x.Sel == ident {
			sel = x
		}
		return true
	})
	if sel != nil {
		if base, parts, ok := selectorPath(sel.X); ok && base == "store" {
			// selectorPath returns everything before the selected member; the
			// member the cursor is on is this selector's Sel.
			parts = append(parts, sel.Sel.Name)
			st := file.Store(parts[0])
			if st == nil {
				return 0, 0, false
			}
			if len(parts) == 1 {
				return int(st.NameAt), len(st.Name), true
			}
			if f := st.Field(parts[1]); f != nil {
				return int(f.NameAt), len(f.Name), true
			}
			return 0, 0, false
		}
	}
	// A local variable, parameter or type declared in the body resolves to the
	// identifier that introduced it.
	if ident.Obj != nil && ident.Obj.Pos().IsValid() {
		at := fset.Position(ident.Obj.Pos()).Offset - len(prefix)
		if at >= 0 && at <= len(st.Code) {
			return int(st.Body) + at, len(ident.Name), true
		}
	}
	if at, ok := setupDeclAt(file, ident.Name); ok {
		return at, len(ident.Name), true
	}
	return 0, 0, false
}

// selectorPath splits `store.Auth.selectedDevice.CPUUsage` into its base and the
// selected field names after it.
func selectorPath(e ast.Expr) (base string, parts []string, ok bool) {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name, nil, true
	case *ast.SelectorExpr:
		b, p, ok := selectorPath(x.X)
		if !ok {
			return "", nil, false
		}
		return b, append(p, x.Sel.Name), true
	}
	return "", nil, false
}

// typeFieldAt walks the fields a reference names after its first one and
// returns the field the index-th path segment names.
func typeFieldAt(file *syntax.File, t *syntax.Type, path []string, want int) *syntax.DataField {
	for i := 0; i < len(path) && i <= want; i++ {
		sh := shapeOfType(file, t)
		if sh == nil {
			return nil
		}
		var field *syntax.DataField
		for j := range sh.Fields {
			if fieldMatchesName(sh.Fields[j].Name, path[i]) {
				field = &sh.Fields[j]
				break
			}
		}
		if field == nil {
			return nil
		}
		if i == want {
			return field
		}
		t = &field.Type
	}
	return nil
}

// fieldInShape finds a declared field by name, ignoring the first letter's case.
func fieldInShape(sh *syntax.DataShape, name string) *syntax.DataField {
	if sh == nil {
		return nil
	}
	for i := range sh.Fields {
		if fieldMatchesName(sh.Fields[i].Name, name) {
			return &sh.Fields[i]
		}
	}
	return nil
}

// loopVarDeclAt returns the position of the loop binding named name in the for
// block that contains off.
func loopVarDeclAt(file *syntax.File, off int, name string) (int, bool) {
	if file == nil || file.Root == nil {
		return 0, false
	}
	var at int
	found := false
	var walk func(*syntax.Block)
	walk = func(blk *syntax.Block) {
		if found || off <= int(blk.At) || off > int(blk.Close) {
			return
		}
		if blk.Kind == syntax.BlockFor {
			if blk.LoopVal() == name {
				at, found = int(blk.ValAt), true
				return
			}
			if blk.LoopKey() == name {
				at, found = int(blk.KeyAt), true
				return
			}
		}
		for _, br := range blk.Branches {
			for _, m := range br.Members {
				switch x := m.(type) {
				case *syntax.Block:
					walk(x)
				case *syntax.Element:
					walkElementsIn(x, walk)
				}
			}
		}
	}
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if blk, ok := m.(*syntax.Block); ok {
				walk(blk)
			}
		}
	})
	return at, found
}

// setupDeclAt returns the file offset of a setup declaration's name: a
// function, variable, constant or type the setup blocks declare.
func setupDeclAt(file *syntax.File, name string) (int, bool) {
	for _, st := range file.Setups {
		if at, ok := setupDeclIn(st, name); ok {
			return at, true
		}
	}
	return 0, false
}

// setupDeclIn returns the file offset of name in one setup body, when the body
// declares it at the top level.
func setupDeclIn(st syntax.Setup, name string) (int, bool) {
	const prefix = "package setup\n"
	// Blank the imports first, so a setup block that imports a package still
	// parses at its original offsets.
	body, _ := gosetup.PrepareImports(st.Code)
	fset := token.NewFileSet()
	pf, err := parser.ParseFile(fset, "_.go", prefix+body, parser.SkipObjectResolution)
	if err != nil {
		return 0, false
	}
	var at token.Pos
	for _, d := range pf.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == name {
				at = d.Name.Pos()
			}
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.ValueSpec:
					for _, id := range sp.Names {
						if id.Name == name {
							at = id.Pos()
						}
					}
				case *ast.TypeSpec:
					if sp.Name.Name == name {
						at = sp.Name.Pos()
					}
				}
			}
		}
	}
	if !at.IsValid() {
		return 0, false
	}
	off := fset.Position(at).Offset - len(prefix)
	if off < 0 || off > len(st.Code) {
		return 0, false
	}
	return int(st.Body) + off, true
}

// setupDeclInScope finds a declaration only in the setup block the element at
// scope belongs to, so two fragments with the same setup name never mix.
func setupDeclInScope(file *syntax.File, name, scope string) (int, bool) {
	for _, st := range file.Setups {
		if st.Src != scope {
			continue
		}
		if at, ok := setupDeclIn(st, name); ok {
			return at, true
		}
	}
	return 0, false
}

// setupName is the setup declaration a design name or a setup-body Go name
// refers to. start and end are the occurrence under the cursor, decl the name
// in the declaration.
type setupName struct {
	name       string
	scope      string
	decl       int
	start, end int
}

// setupNameAt resolves the setup declaration under off, from a design value (a
// bare name, a call or a `setup.` call) or from a name inside a setup body.
func setupNameAt(file *syntax.File, off int) (setupName, bool) {
	if st, ok := setupAt(file, off); ok {
		fset, pf, ok := parseSetup(st)
		if !ok {
			return setupName{}, false
		}
		const prefixLen = len("package setup\n")
		var id *ast.Ident
		ast.Inspect(pf, func(n ast.Node) bool {
			x, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			start := int(st.Body) + fset.Position(x.Pos()).Offset - prefixLen
			if off >= start && off <= start+len(x.Name) {
				id = x
			}
			return true
		})
		if id == nil || id.Obj == nil {
			return setupName{}, false
		}
		decl := int(st.Body) + fset.Position(id.Obj.Pos()).Offset - prefixLen
		// A local that shadows a setup name belongs to Go, not the design.
		if top, ok := setupDeclIn(st, id.Name); !ok || top != decl {
			return setupName{}, false
		}
		start := int(st.Body) + fset.Position(id.Pos()).Offset - prefixLen
		return setupName{name: id.Name, scope: st.Src, decl: decl, start: start, end: start + len(id.Name)}, true
	}

	scope := ""
	if el := elementAt(file, off); el != nil {
		scope = el.Src
	}
	if call := setupCallAt(file, off); call != nil {
		if at, ok := setupDeclInScope(file, call.Name, scope); ok {
			return setupName{name: call.Name, scope: scope, decl: at,
				start: int(call.At), end: int(call.At) + len(call.Name)}, true
		}
		return setupName{}, false
	}
	if r := refAt(file, off); r != nil && r.ID == "setup" {
		start := int(r.At) + len("setup.")
		if off < start || off > start+len(r.Prop) {
			return setupName{}, false
		}
		if at, ok := setupDeclInScope(file, r.Prop, scope); ok {
			return setupName{name: r.Prop, scope: scope, decl: at, start: start, end: start + len(r.Prop)}, true
		}
		return setupName{}, false
	}
	if id := identAt(file, off); id != nil {
		if _, shadowed := loopVarDeclAt(file, off, id.Val); shadowed {
			return setupName{}, false
		}
		if at, ok := setupDeclInScope(file, id.Val, scope); ok {
			return setupName{name: id.Val, scope: scope, decl: at,
				start: int(id.At), end: int(id.At) + len(id.Val)}, true
		}
	}
	return setupName{}, false
}

// parseSetup parses one setup body with Go's object resolution, so an
// identifier's Obj links it to the declaration that introduced it.
func parseSetup(st syntax.Setup) (*token.FileSet, *ast.File, bool) {
	const prefix = "package setup\n"
	body, _ := gosetup.PrepareImports(st.Code)
	fset := token.NewFileSet()
	pf, err := parser.ParseFile(fset, "_.go", prefix+body, 0)
	if err != nil || pf == nil {
		return nil, nil, false
	}
	return fset, pf, true
}

// setupOccurrences lists every place the setup name appears: the design's bare
// values and calls, and the Go identifiers that resolve to the declaration.
func setupOccurrences(file *syntax.File, name, scope string) [][2]int {
	var out [][2]int
	walkFileValues(file, func(v syntax.Value) {
		pos := -1
		switch x := v.(type) {
		case *syntax.Ident:
			if x.Val == name {
				pos = int(x.At)
			}
		case *syntax.Call:
			switch {
			case x.Name == name:
				pos = int(x.At)
			case x.Callee != nil && x.Callee.ID == "setup" && x.Callee.Prop == name:
				pos = int(x.Callee.At) + len("setup.")
			}
		}
		if pos < 0 {
			return
		}
		if el := elementAt(file, pos); el == nil || el.Src != scope {
			return
		}
		if _, shadowed := loopVarDeclAt(file, pos, name); shadowed {
			return
		}
		out = append(out, [2]int{pos, pos + len(name)})
	})
	const prefixLen = len("package setup\n")
	for _, st := range file.Setups {
		if st.Src != scope {
			continue
		}
		decl, ok := setupDeclIn(st, name)
		if !ok {
			continue
		}
		fset, pf, ok := parseSetup(st)
		if !ok {
			continue
		}
		var declIdent *ast.Ident
		ast.Inspect(pf, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || id.Obj == nil {
				return true
			}
			if int(st.Body)+fset.Position(id.Pos()).Offset-prefixLen == decl {
				declIdent = id
			}
			return true
		})
		if declIdent == nil || declIdent.Obj == nil {
			continue
		}
		ast.Inspect(pf, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || id.Obj != declIdent.Obj {
				return true
			}
			start := int(st.Body) + fset.Position(id.Pos()).Offset - prefixLen
			out = append(out, [2]int{start, start + len(id.Name)})
			return true
		})
	}
	return out
}

// setupDoc explains a setup declaration: what it is and the Go type the
// interpreter gives it.
func setupDoc(file *syntax.File, name, scope string) string {
	kind, detail := "variable", ""
	for _, st := range file.Setups {
		if st.Src != scope {
			continue
		}
		a := gosetup.AnalyzeWithStores(st.Code, visibleStoresFor(file, st.Src), file.Shapes, st.Props)
		for _, sym := range a.Symbols() {
			if sym.Name == name {
				kind, detail = sym.Kind, sym.Detail
			}
		}
	}
	body := "**" + name + "**\n\nA setup " + setupKindName(kind)
	if detail != "" {
		body += ": `" + detail + "`"
	}
	return body + "\n\nDeclared in this file's `setup` block."
}

// loopRefDoc explains `row` or `row.title` when row is a loop variable.
func loopRefDoc(file *syntax.File, src []byte, off int, r *syntax.Ref) (doc, bool) {
	sh := loopShapeAt(file, src, off, r.ID)
	if sh == nil {
		return doc{}, false
	}
	for _, f := range sh.Fields {
		if fieldMatchesName(f.Name, r.Prop) {
			return doc{Kind: "markdown", Value: "**" + r.ID + "." + r.Prop + "**\n\n" + declDoc(f, "row")}, true
		}
	}
	return doc{Kind: "markdown", Value: "**" + r.ID + "** — loop variable\n\nHolds one `" + sh.Name + "`: " + fieldList(sh)}, true
}

// fieldMatchesName compares a declared field name with the one a reference
// reads, ignoring the first letter's case.
func fieldMatchesName(got, want string) bool {
	return got != "" && strings.EqualFold(got, want)
}

// loopVarAt returns the bare loop variable under off, if there is one.
func loopVarAt(file *syntax.File, off int) (int, int, string) {
	var out struct {
		start, end int
		name       string
	}
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			blk, ok := m.(*syntax.Block)
			if !ok {
				continue
			}
			walkBlocks(blk, func(b *syntax.Block) {
				if b.Kind != syntax.BlockFor {
					return
				}
				for _, v := range []struct {
					name string
					at   syntax.Pos
				}{{b.LoopKey(), b.KeyAt}, {b.LoopVal(), b.ValAt}} {
					if v.name == "" {
						continue
					}
					start, end := int(v.at), int(v.at)+len(v.name)
					if off >= start && off <= end {
						out.start, out.end, out.name = start, end, v.name
					}
				}
			})
		}
	})
	return out.start, out.end, out.name
}

// walkBlocks visits a block and every block nested in its arms.
func walkBlocks(blk *syntax.Block, fn func(*syntax.Block)) {
	fn(blk)
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Block:
				walkBlocks(x, fn)
			case *syntax.Element:
				for _, sm := range x.Members {
					if nested, ok := sm.(*syntax.Block); ok {
						walkBlocks(nested, fn)
					}
				}
			}
		}
	}
}

// loopVarDoc explains a loop variable, and the shape it holds when the loop
// walks a list of a declared type.
func loopVarDoc(file *syntax.File, src []byte, off int, name string) string {
	var blk *syntax.Block
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if b, ok := m.(*syntax.Block); ok {
				walkBlocks(b, func(x *syntax.Block) {
					if x.Kind == syntax.BlockFor && off > int(x.At) && off <= int(x.Close) &&
						(x.LoopKey() == name || x.LoopVal() == name) {
						blk = x
					}
				})
			}
		}
	})
	if blk == nil {
		return "**" + name + "**"
	}
	value := "**" + name + "** — loop variable\n\nFrom `for … := range " + sourceSpan(src, int(blk.RangeAt)) + "`."
	if sh := rangeElemShape(file, blk); sh != nil {
		value += "\n\nEach iteration holds one `" + sh.Name + "`: " + fieldList(sh)
	} else if blk.LoopKey() == name && blk.LoopVal() == "" {
		value += "\n\nThe index, or the key of a map."
	}
	return value
}

// fieldList writes a shape's fields as `Name type, …` for a hover line.
func fieldList(sh *syntax.DataShape) string {
	parts := make([]string, len(sh.Fields))
	for i, f := range sh.Fields {
		parts[i] = f.Name + " " + f.Type.String()
	}
	return strings.Join(parts, ", ")
}

// declaredPropDoc explains one `props` declaration.
func declaredPropDoc(f syntax.Field) string {
	return "**props." + f.Name + "**\n\n" + declDoc(f, "props")
}

func elementDoc(el *schema.Element) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s**", el.Name)
	if el.Children {
		b.WriteString(" — container")
	} else {
		b.WriteString(" — leaf")
	}
	if len(el.Attrs) > 0 {
		names := make([]string, 0, len(el.Attrs))
		for _, p := range el.Attrs {
			names = append(names, p.Name)
		}
		fmt.Fprintf(&b, "\n\nProperties: %s", strings.Join(names, ", "))
	}
	return b.String()
}

func propDetail(el string, p schema.Prop) string {
	s := fmt.Sprintf("%s · %s", el, p.Type)
	if len(p.Enum) > 0 {
		s += " (" + strings.Join(p.Enum, " | ") + ")"
	}
	if p.Default != nil {
		s += fmt.Sprintf(" · default %v", p.Default)
	}
	return s
}

// isNaN reports the unset value of a numeric property such as Slider.center,
// which would otherwise print as a bare NaN default.
func isNaN(v any) bool {
	f, ok := v.(float64)
	return ok && math.IsNaN(f)
}

func propDoc(el string, p schema.Prop) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** on `%s`\n\nType: `%s`", p.Name, el, p.Type)
	if len(p.Enum) > 0 {
		fmt.Fprintf(&b, "\n\nValues: %s", codeList(p.Enum))
	}
	if p.Default != nil && !isNaN(p.Default) {
		fmt.Fprintf(&b, "\n\nDefault: `%v`", p.Default)
	}
	if p.Common {
		b.WriteString("\n\nAccepted by every element.")
	}
	if p.Type == schema.TypeColor {
		b.WriteString("\n\nA theme role (`theme.primary`, `theme.onSurface`), an app colour " +
			"(`customColor.brand`, defined with `ui.SetCustomColor`), or CSS colour syntax: " +
			"`#rrggbb`, any of the 148 CSS names (`white`, `rebeccapurple`), " +
			"`rgb()`/`rgba()` and `hsl()`/`hsla()`. " +
			"Quote a function or a gradient: `background: \"linear-gradient(90deg, red, blue)\")`. " +
			"Any form takes `/ 0-100` for opacity: `theme.primary / 50`.")
	}
	if p.Name == "src" {
		b.WriteString("\n\n`goi://path` reads the design's asset container, `./path` or an absolute " +
			"path reads this machine, and `http(s)://` is fetched in the background.")
		switch el {
		case "Image":
			b.WriteString(" `SetImage` from Go skips the file entirely. An animated GIF or " +
				"APNG plays on its own; `paused` stops it.")
		case "SVG":
			b.WriteString(" `currentColor` in the file takes the element's `color`, so one icon " +
				"follows the theme; `SetDataString`/`SetDataBytes` supply the document from Go. " +
				"A SMIL `<animate>` or `<animateTransform>` plays on its own; `paused` stops it.")
		}
	}
	switch p.Name {
	case "size":
		b.WriteString("\n\nSets width and height together: `size: 32` is a 32 by 32 box. " +
			"A later `width` or `height` moves only the axis it names.")
	case "opacity":
		b.WriteString("\n\n0 to 1, or a percentage such as `50%`. Fades the element and " +
			"everything under it. From Go: `node.SetOpacity(0.5)`, which a `Tween` can drive.")
	case "hideScrollbar":
		b.WriteString("\n\nRemoves the scrollbar of a scrolling element. The gesture still scrolls.")
	case "autoHideScrollbar":
		b.WriteString("\n\n`true` (default) shows the bar only while the pointer is over the " +
			"area or it scrolled in the last two seconds. `false` keeps it up.")
	case "scrollbarWidth":
		b.WriteString("\n\nThickness of the scrollbar in dp, 4 by default. The thumb keeps its " +
			"rounded pill shape at any width.")
	case "sortable":
		b.WriteString("\n\n`true` makes a table header clickable: it gets a pointer cursor and an " +
			"arrow that follows the direction.")
	case "sortColumn":
		b.WriteString("\n\nThe sorted column index, `-1` (default) for declaration order. A " +
			"header click sets it; `Table.Sort` and `SortBy` set it from Go.")
	case "sortAscending":
		b.WriteString("\n\nSort direction, `true` by default. Reversing the same header flips it.")
	case "selectable":
		b.WriteString("\n\nHow rows are selected: `none` (default) makes cells inert, " +
			"`single` holds one row, `multiple` adds or removes a row per click. " +
			"Clicking a selected row deselects it.")
	case "selectedRow":
		b.WriteString("\n\nThe selected row index, `-1` by default. It counts rows as they are " +
			"shown, so it stays meaningful after sorting. In `multiple` mode use " +
			"`Table.SelectedRows` and the rows' own `selected` flags.")
	case "striped":
		b.WriteString("\n\nTints every second row; off by default.")
	case "showHeader":
		b.WriteString("\n\n`true` by default. `false` hides the header band and starts the rows " +
			"at the table's top edge.")
	case "rowHeight":
		b.WriteString("\n\nRow height in dp; 48 by default. A row's own `height` wins.")
	case "headerHeight":
		b.WriteString("\n\nHeader height in dp; 40 by default.")
	case "theme":
		b.WriteString("\n\n`light` and `dark` are built in, and `app.systemMode` follows the " +
			"desktop. A scheme the app defines with `Window.DefineTheme` is selected by its " +
			"`Theme.Name`; `ui.NewThemeFromSeed(color, dark)` names its result " +
			"`lightFromSeed` or `darkFromSeed`. A name defined after `LoadWindow` still " +
			"applies on the next frame.")
	case "rotate":
		b.WriteString("\n\nCSS `rotate`: `none`, an angle (`90deg`, `0.25turn`, `1.57rad`), " +
			"an axis plus angle (`x 90deg`, `y 0.25turn`, `z 1.57rad`) or a vector plus " +
			"angle (`1 1 1 90deg`). It turns the element and its subtree about its own " +
			"centre; layout ignores it. The renderer is two-dimensional, so only a z-axis " +
			"turn shows.")
	case "data":
		if el == "Mermaid" {
			b.WriteString("\n\nThe Mermaid source. A block string (`!\"…\"!`) keeps line breaks and " +
				"strips the common indentation. The diagram is rendered when its box is on screen, " +
				"off the UI goroutine, and the bitmap is cached by source and scheme.")
		}
	case "lazy":
		b.WriteString("\n\nDefers reading, fetching or probing the source until the element's " +
			"box is on screen. The box itself is laid out at once, so declare a `width` and " +
			"`height`; an image or SVG with no size loads immediately because its content is " +
			"what gives it one. A player that has loaded stays loaded after it scrolls away.")
	case "paused":
		b.WriteString("\n\nHolds an animation where it is: a GIF or APNG frame, or an SVG's " +
			"SMIL clock. A design can start it paused with `paused: true`; from Go, " +
			"`Paused.Set(false)` resumes it, and the node's `play()`, `pause()` and " +
			"`stop()` do the same from an event: `onClick: spin.pause`.")
	case "loop":
		b.WriteString("\n\n`true` (default) loops an animation forever. `false` plays one pass " +
			"and holds the last frame, whatever loop count the file declares.")
	case "center":
		b.WriteString("\n\nThe value a `centered` slider fills from. Left out, it is the " +
			"midpoint of `min` and `max`, so the fill marks above or below the middle.")
	case "end":
		b.WriteString("\n\nThe high value of a `range` slider; `value` is the low one. " +
			"From Go: `SetRange(lo, hi)` and `OnRange`.")
	case "text":
		if el == "Text" {
			b.WriteString("\n\nEmoji draw in colour from the embedded Noto Color Emoji font, " +
				"at the size of the run, so a line can mix text and emoji.")
		}
		if el == "ColorPicker" {
			b.WriteString("\n\nThe value as `#rrggbb`, or `#rrggbbaa` when translucent. Any CSS " +
				"colour is read, and picking, typing in the hex field or moving the alpha " +
				"bar rewrites it; `onEdit` fires on every change, `onSubmit` on release and " +
				"`onOK`/`onCancel` on the actions.")
		}
	case "type":
		b.WriteString("\n\nFilters what reaches the value: `text` (default), `numeric`, " +
			"`alpha`, `alphanumeric`, or the characters themselves " +
			"(`type: \"0123456789.\"`). Typed, pasted and IME text all take the same path.")
	case "mask":
		b.WriteString("\n\nFormats typed text: `#` is a digit, `@` a letter, `*` either, " +
			"and every other character is a literal the field inserts itself. " +
			"`mask: \"(###) ###-####\"` turns `5551234567` into `(555) 123-4567`; " +
			"the value keeps the literals. A backslash makes the next character " +
			"literal, so `\\#` is a hash to show; a `.goi` string spells it `\"\\\\#\"`.")
	case "keyboardType":
		b.WriteString("\n\nThe on-screen keyboard the field asks for: `text` (the default), " +
			"`multiline`, `number`, `phone`, `datetime`, `emailAddress`, `url`, " +
			"`visiblePassword`, `name` or `streetAddress`. `emailAddress` puts @ and " +
			".com on a phone's keyboard, `number` a keypad, `phone` the dial pad. It " +
			"shapes the keyboard only; `type` filters what the field accepts. A hidden " +
			"value takes the password keyboard and a TextArea the multiline one unless " +
			"the design names another.")
	case "numeric":
		b.WriteString("\n\nRight-aligns the column by default and sorts by the number inside " +
			"each cell's `value`, so `1,200` orders as 1200.")
	case "value":
		if el == "TableCell" {
			b.WriteString("\n\nThe sort key for this cell, which may differ from what the cell " +
				"draws: `value: \"2026-11-08\"` with a `Text` showing \"8 Nov 2026\". " +
				"A string, number or bool all work, and two numbers compare as numbers.")
		}
	case "key":
		b.WriteString("\n\nNames a table column for Go: `table.SortBy(\"age\", false)` needs no " +
			"index.")
	case "cursor":
		b.WriteString("\n\nThe pointer shape over this element, named the way CSS names it: " +
			"`pointer`, `text`, `move`, `not-allowed`, `grab`, the resize arrows, " +
			"`wait`, `crosshair`, `none` and every other CSS cursor value. A child " +
			"inherits it; `cursor: auto` asks for the framework's own shape again. " +
			"From Go: `node.SetCursor(\"grab\")`.")
	case "zIndex":
		b.WriteString("\n\nPaint order among siblings, like CSS: a higher value paints later, " +
			"so it lands on top, and equal values keep document order. Layout ignores " +
			"it, so a design can restack without moving anything. Negative values go " +
			"below siblings with the default 0. From Go: `node.SetZIndex(2)`.")
	case "scrollbarColor":
		b.WriteString("\n\nColour of the bar; defaults to the scheme's onSurfaceVariant at " +
			"40%. A hex literal is used as written, alpha included.")
	case "scrollShadow":
		b.WriteString("\n\nDraws a gradient at each edge the content has scrolled away from, " +
			"so it marks hidden content the way CSS scroll shadows do. Tint it with " +
			"`scrollShadowColor`.")
	case "scrollShadowColor":
		b.WriteString("\n\nColour of the `scrollShadow` gradient; defaults to the scheme's " +
			"shadow colour.")
	case "disableResize":
		b.WriteString("\n\n`true` turns off the user's resize and the title bar's maximize button. " +
			"`resizable` is the same switch read the other way round. `fullscreen` is a " +
			"separate switch and still works. Reactive: a `Set` from Go reaches the " +
			"platform on the next frame.")
	case "resizable":
		b.WriteString("\n\n`false` turns off the user's resize and the title bar's maximize " +
			"button. `disableResize: true` is the older spelling of the same thing. " +
			"Reactive from Go with `SetResizable`.")
	case "minimizable":
		b.WriteString("\n\n`false` makes the framework refuse minimize requests, so a " +
			"custom title bar can hide its button. SDL has no flag for the platform's " +
			"own title bar button. Reactive from Go with `SetMinimizable`.")
	case "maximizable":
		b.WriteString("\n\n`false` makes the framework refuse maximize requests, and restores " +
			"a window that is already maximized. Reactive from Go with `SetMaximizable`.")
	case "minimized":
		b.WriteString("\n\na request: `true` asks the window to minimize and `false` to " +
			"restore. Read the live state as `window.minimized` or with `Window.Minimized`, " +
			"which follow the user's title bar and task bar actions too.")
	case "maximized":
		b.WriteString("\n\na request: `true` asks the window to maximize and `false` to " +
			"restore. Read the live state as `window.maximized` or with `Window.Maximized`, " +
			"which follow the user's title bar actions too.")
	case "fullscreen":
		b.WriteString("\n\n`true` fills the display. A request when written; read the live " +
			"state as `window.fullscreen` or with `Window.Fullscreen`. Reactive from Go, " +
			"with no reload.")
	case "barIcons":
		b.WriteString("\n\nThe system bar icons: `auto` (the default) reads what the design " +
			"draws behind each bar and picks light or dark icons to contrast with it, " +
			"following scrolls and picture changes. `light` forces light icons on a " +
			"dark backdrop and `dark` forces dark ones. Only a phone has system bars, " +
			"so a desktop window ignores it.")
	case "minWidth", "minHeight":
		b.WriteString("\n\nThe smallest the element may lay out, and on `Window` the smallest the user " +
			"may drag the native window.")
	case "maxWidth", "maxHeight":
		b.WriteString("\n\nThe largest the element may lay out, and on `Window` the largest the user " +
			"may drag the native window. `-1` means no limit.")
	case "shadow":
		where := "the element's box, like CSS `box-shadow`"
		if el == "Text" {
			where = "the glyphs, like CSS `text-shadow`"
		}
		b.WriteString("\n\nShadows " + where + ":\n\n" +
			"`x y [blur [spread]] [color] [inset]`, and several comma separated. " +
			"`x y` is the offset, `blur` softens the edge, `spread` grows the shape " +
			"(box only), and `inset` paints inside it. A colour is a `#rrggbb` " +
			"literal, a CSS name such as `red`, `theme.<role>` or " +
			"`customColor.<name>`, or left out for the scheme's shadow. " +
			"`shadow: none` removes it.")
	}
	return b.String()
}

func codeList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "`" + v + "`"
	}
	return strings.Join(quoted, ", ")
}

// ---------------------------------------------------------------- fragments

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

// ---------------------------------------------------------------- small utils

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c == '#' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func lastIndexByte(b []byte, c byte) int {
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// childElement is the one element a data-carrying parent accepts as a child, or
// "" when a parent takes any element. It mirrors the checker's own rule.
func childElement(parent string) string {
	switch {
	case parent == "RichText":
		return "Text"
	case componentdef.Chart(parent):
		return "ChartSeries"
	}
	return ""
}

// declItems lists what a .goi file may declare before its window: an import, a
// props or store block, a row type. They are the only words legal outside an
// element, so they complete there and nowhere else.
func declItems() []completionResult {
	return []completionResult{
		{
			Label: "import", Kind: kindKeyword, Detail: "fragment",
			Snippet: "import ${1:Alias} \"./${2:File}.goi\"$0",
			Documentation: &doc{Kind: "markdown", Value: "**import Alias \"./File.goi\"**\n\n" +
				"Pulls a fragment into this file. The alias is the element name the file uses for it, " +
				"so `import Card \"./Card.goi\"` lets the design write `Card { … }`."},
		},
		{
			Label: "props", Kind: kindKeyword, Detail: "declaration",
			Snippet: "props {\n\t$0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**props { Name string }**\n\n" +
				"Declares the values a fragment expects from the file that instantiates it. Go reads " +
				"one as `props.Name` in a value, and an event reads a handler here."},
		},
		{
			Label: "store", Kind: kindKeyword, Detail: "declaration",
			Snippet: "store ${1:Name} {\n\t$0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**store Auth { username string }**\n\n" +
				"Declares a named store. Go sets a field with `window.Store(\"Auth\").SetData(…)` and " +
				"registers a handler with `SetHandler`; a design reads one as `store.Auth.username`. " +
				"A store in a `*.store.goi` file is global; one in a page file is local to that page."},
		},
		{
			Label: "type", Kind: kindKeyword, Detail: "declaration",
			Snippet: "type ${1:Name} struct {\n\t$0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**type Row struct { title string }**\n\n" +
				"Declares the shape of one row a `for … range` loop walks. A store field of this " +
				"type becomes `[]Row`."},
		},
	}
}

// modifierItems lists the three blocks any value may open. Their keys are the
// breakpoints for `responsive`, the element state for `state`, and an ordinary
// condition for `conditional`, so each snippet writes the first entry.
func modifierItems() []completionResult {
	return []completionResult{
		{
			Label: "responsive", Kind: kindKeyword, Detail: "modifier",
			InsertText: "responsive ",
			Snippet:    "responsive {\n\tbase: $0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**responsive { base: 8 md: 16 }**\n\n" +
				"One value per window size class: `base`, `sm`, `md`, `lg`, `xl`. The layout picks " +
				"the entry for the current width and falls back to `base`."},
		},
		{
			Label: "conditional", Kind: kindKeyword, Detail: "modifier",
			InsertText: "conditional ",
			Documentation: &doc{Kind: "markdown", Value: "**conditional { store.Auth.isWide: 10 default: 4 }**\n\n" +
				"The first true condition picks the value, and `default` is the fallback when none " +
				"is true. Write entries as `condition: value`."},
		},
		{
			Label: "state", Kind: kindKeyword, Detail: "modifier",
			InsertText: "state ",
			Snippet:    "state {\n\tdefault: $0\n}",
			Documentation: &doc{Kind: "markdown", Value: "**state { hover: #ff0000 active: #0000ff }**\n\n" +
				"One value per interaction state: `default`, `hover`, `active`, `focus`, " +
				"`disabled`, `enabled`, `checked`, `unchecked`, `selected`, `expanded`, " +
				"`collapsed`. The last matching entry wins."},
		},
	}
}

// switchArmItems lists what a switch body holds. An arm is a keyword, not an
// element, so a body that completes elements would offer nothing legal.
func switchArmItems() []completionResult {
	return []completionResult{
		{
			Label: "case", Kind: kindKeyword, Detail: "switch arm",
			Snippet: "case $0:",
			Documentation: &doc{Kind: "markdown", Value: "**case a, b: …**\n\n" +
				"Shows the arm when the subject equals one of the values. A comma separates them, " +
				"and the arm holds elements and blocks, not properties."},
		},
		{
			Label: "default", Kind: kindKeyword, Detail: "switch arm",
			Snippet: "default:",
			Documentation: &doc{Kind: "markdown", Value: "**default: …**\n\n" +
				"Shows when no case matches. A switch has at most one, and it is written last."},
		},
	}
}
