package lsp

import (
	"sort"
	"strings"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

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
	if file == nil || file.Root == nil {
		return
	}
	val := func(v syntax.Value) {
		syntax.WalkValue(v, fn)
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
					val(x.Branches[i].Cond)
					for _, v := range x.Branches[i].Vals {
						val(v)
					}
					members(x.Branches[i].Members)
				}
			}
		}
	}
	members(file.Root.Members)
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
