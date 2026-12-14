package syntax

import (
	"bytes"
	"fmt"
	"strconv"
	"time"

	"github.com/goi-gui/goi/internal/csscolor"
)

// Parse parses src into a File. It always returns as many diagnostics as it can
// find; File is nil when nothing parseable was produced (no root element).
func Parse(src []byte) (*File, Diagnostics) {
	return parse(src, "", false)
}

// ParseNamed is Parse with a source path, so diagnostics and imports can name
// the file they came from.
func ParseNamed(src []byte, name string) (*File, Diagnostics) {
	return parse(src, name, false)
}

// ParseStore parses a `*.store.goi` file, which declares stores and shapes but
// has no root element. A page still needs ParseNamed.
func ParseStore(src []byte, name string) (*File, Diagnostics) {
	return parse(src, name, true)
}

func parse(src []byte, name string, allowNoRoot bool) (*File, Diagnostics) {
	lx := newLexer(src)
	toks, diag := lx.run()
	p := &parser{toks: toks, diag: diag, src: src, allowNoRoot: allowNoRoot}
	f := p.parseFile()
	if f == nil {
		return nil, p.diag
	}
	f.Comments = lx.comments
	for i := range f.Setups {
		f.Setups[i].Props = f.Props
	}
	if name != "" {
		f.Src = name
		for i := range f.Setups {
			f.Setups[i].Src = name
		}
		for i := range f.Stores {
			f.Stores[i].Src = name
		}
		for i := range f.Shapes {
			f.Shapes[i].Src = name
		}
		markSrc(f.Root, name)
	}
	MarkFuncLits(f, name)
	return f, p.diag
}

// markSrc records the source file on every element, so a diagnostic can point
// at the right file after imports are expanded.
func markSrc(e *Element, src string) {
	if e == nil {
		return
	}
	e.Src = src
	for i := range e.Members {
		switch m := e.Members[i].(type) {
		case *Property:
			m.Src = src
		case *Element:
			markSrc(m, src)
		case *Block:
			m.Src = src
			for j := range m.Branches {
				markSrcIn(m.Branches[j].Members, src)
			}
		}
	}
}

// markSrcIn records the source file on a block arm's members.
func markSrcIn(members []Member, src string) {
	for i := range members {
		switch m := members[i].(type) {
		case *Property:
			m.Src = src
		case *Element:
			markSrc(m, src)
		case *Block:
			m.Src = src
			for j := range m.Branches {
				markSrcIn(m.Branches[j].Members, src)
			}
		}
	}
}

type parser struct {
	src  []byte // the same source the lexer read, for line-aware literals
	toks []token
	i    int
	diag Diagnostics
	// slot records a `$children` marker, which makes the file a fragment.
	slot bool
	// allowNoRoot lets a `*.store.goi` file end after its declarations.
	allowNoRoot bool
	// caseDepth is non-zero inside a switch arm's member list, where `case` and
	// `default` end the arm instead of starting a member.
	caseDepth int
	// propName is the property whose value is being parsed, so a modifier arm
	// uses the same literal grammar as the property itself.
	propName string
	// depth counts nested bodies and deep stops the parse once the nesting is
	// past maxNesting: the reader is recursive, and a pathological file would
	// otherwise exhaust the stack with no diagnostic at all.
	depth int
	// valueDepth does the same for values: parentheses, lists, maps and
	// conditional expressions nest recursively too.
	valueDepth int
	deep       bool
}

// maxNesting bounds how deeply elements and blocks may nest. Real designs stay
// far below it; the limit exists so a generated or hostile file gets a
// diagnostic instead of a stack overflow.
const maxNesting = 1000

func (p *parser) peek() token  { return p.toks[min(p.i, len(p.toks)-1)] }
func (p *parser) peek2() token { return p.toks[min(p.i+1, len(p.toks)-1)] }

// next never advances past the trailing EOF token, so error recovery can call
// it freely without running off the slice.
func (p *parser) next() token {
	t := p.peek()
	if t.kind != tokEOF {
		p.i++
	}
	return t
}

func (p *parser) errorf(t token, msg string) {
	p.diag = append(p.diag, Diagnostic{Pos: t.pos, End: t.end, Message: msg})
}

// errorVal reports a value at its own position, for checks that run after the
// token has been consumed.
func (p *parser) errorVal(v Value, msg string) {
	p.diag = append(p.diag, Diagnostic{Pos: v.Pos(), End: v.Pos() + 1, Message: msg})
}

// sync skips tokens until a plausible member or element boundary so one bad
// literal does not swallow the rest of the file.
func (p *parser) sync() {
	depth := 0
	for {
		switch p.peek().kind {
		case tokEOF:
			return
		case tokLBrace:
			depth++
		case tokRBrace:
			if depth == 0 {
				return
			}
			depth--
		case tokSemicolon:
			if depth == 0 {
				return
			}
		case tokIdent:
			if depth == 0 && p.peek2().kind == tokColon {
				return
			}
		}
		p.next()
	}
}

func (p *parser) parseFile() *File {
	f := &File{}
	// The preamble: `import Alias "path"`, the `props` block, `store` and `type`
	// may appear in any order before the root element.
	for {
		t := p.peek()
		if t.kind != tokIdent {
			break
		}
		switch {
		case t.text == "import":
			// Report a malformed import here rather than treating it as an
			// element named "import".
			imp, ok := p.parseImport()
			if ok {
				f.Imports = append(f.Imports, imp)
			}
		case t.text == "props":
			p.parseProps(f)
		case t.text == "store":
			p.parseStore(f)
		case t.text == "type":
			p.parseShape(f)
		case t.text == "bridge", t.text == "data":
			p.errorf(t, fmt.Sprintf("'%s' has been replaced by 'store'; declare one store per file", t.text))
			p.next()
			p.sync()
		case t.text == "setup":
			p.parseSetup(f)
		default:
			// An element that happens to start the file.
			root := p.parseElement()
			if root == nil {
				return nil
			}
			f.Root = root
			f.Fragment = p.slot
			p.parseTrailer()
			return f
		}
	}
	if p.peek().kind == tokEOF && p.allowNoRoot {
		return f
	}
	root := p.parseElement()
	if root == nil {
		return nil
	}
	f.Root = root
	f.Fragment = p.slot
	p.parseTrailer()
	return f
}

// parseTrailer rejects content after the root element, one diagnostic each.
func (p *parser) parseTrailer() {
	for p.peek().kind != tokEOF {
		t := p.peek()
		if t.kind == tokRBrace {
			p.errorf(t, "unexpected '}'")
			p.next()
			continue
		}
		p.errorf(t, "unexpected content after the root element")
		if p.parseElement() == nil {
			p.next()
		}
	}
}

// parseImport reads `import Sidebar "./Sidebar.goi"` or, with no alias, the
// file's base name: `import "./Sidebar.goi"`.
func (p *parser) parseImport() (Import, bool) {
	kw := p.next() // import
	imp := Import{At: kw.pos}
	alias := p.peek()
	if alias.kind == tokString {
		p.next()
		imp.Path = alias.text
		imp.AliasAt = alias.pos
		imp.Implicit = true
		name, ok := DeriveAlias(alias.text)
		if !ok {
			p.errorf(alias, "cannot derive an element name from "+strconv.Quote(alias.text)+"; name the import: import Name "+strconv.Quote(alias.text))
			p.sync()
			return imp, false
		}
		imp.Alias = name
	} else {
		if alias.kind != tokIdent {
			p.errorf(alias, "expected an alias or a quoted path after import")
			p.sync()
			return imp, false
		}
		p.next()
		imp.Alias, imp.AliasAt = alias.text, alias.pos
		t := p.peek()
		if t.kind != tokString {
			p.errorf(t, "expected a quoted path after the import alias")
			p.sync()
			return imp, false
		}
		p.next()
		imp.Path = t.text
	}
	if p.peek().kind == tokSemicolon {
		p.next()
	}
	return imp, true
}

// parseProps reads a fragment's input block, the typed values an instance
// passes and the fragment reads as `props.Name`:
//
//	props {
//		Title string
//		Rows  []ticket
//	}
func (p *parser) parseProps(f *File) {
	f.PropsAt = p.peek().pos
	p.next() // props
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' after props")
		p.sync()
		return
	}
	p.next()
	p.parseFields(&f.Props, "prop")
}

// parseFields reads declarations until the block's '}', appending each to out.
// A declaration is `Name Type`, the way Go writes it.
func (p *parser) parseFields(out *[]Field, what string) {
	for {
		t := p.peek()
		switch t.kind {
		case tokEOF:
			p.errorf(t, "unexpected end of file: missing '}'")
			return
		case tokRBrace:
			p.next()
			return
		case tokComma, tokSemicolon:
			p.next()
		case tokIdent:
			f, ok := p.parseField()
			if !ok {
				return
			}
			*out = append(*out, f)
		case tokAssign:
			p.errorf(t, "a declaration has no default; pass the value from the instance or Go")
			p.next()
		default:
			p.errorf(t, "expected a "+what+" name")
			if !p.recoverMember() {
				p.next()
			}
		}
	}
}

// parseField reads `Name Type`.
func (p *parser) parseField() (Field, bool) {
	name := p.peek()
	if name.kind != tokIdent {
		p.errorf(name, "expected a name")
		p.sync()
		return Field{}, false
	}
	p.next()
	f := Field{Name: name.text, NameAt: name.pos}
	if p.peek().kind == tokLParen {
		// A store handler written as a method: onSave(fileName string).
		p.next()
		args, ok := p.parseFuncArgs()
		if !ok {
			p.sync()
			return f, false
		}
		typ := Type{Kind: TypeFunc, Args: args, At: name.pos}
		if result, ok := p.parseOptionalResult(); ok {
			typ.Result = &result
		}
		f.Type, f.At = typ, typ.At
		if p.peek().kind == tokSemicolon {
			p.next()
		}
		return f, true
	}
	typ, ok := p.parseType()
	if !ok {
		p.sync()
		return f, false
	}
	f.Type, f.At = typ, typ.At
	if p.peek().kind == tokSemicolon {
		p.next()
	}
	return f, true
}

// parseType reads a Go-like type: a primitive, `[]T`, `map[K]V` or `func(...)`.
func (p *parser) parseType() (Type, bool) {
	t := p.peek()
	switch {
	case t.kind == tokLBracket:
		open := p.next()
		if p.peek().kind != tokRBracket {
			p.errorf(p.peek(), "expected ']' after '[' in a slice type")
			return Type{}, false
		}
		p.next()
		elem, ok := p.parseType()
		if !ok {
			return Type{}, false
		}
		return Type{Kind: TypeSlice, Elem: &elem, At: open.pos}, true
	case t.kind == tokIdent && t.text == "map":
		at := p.next().pos
		if p.peek().kind != tokLBracket {
			p.errorf(p.peek(), "expected '[' after map")
			return Type{}, false
		}
		p.next()
		key := p.peek()
		if key.kind != tokIdent {
			p.errorf(key, "expected a map key type")
			return Type{}, false
		}
		p.next()
		if p.peek().kind != tokRBracket {
			p.errorf(p.peek(), "expected ']' after the map key type")
			return Type{}, false
		}
		p.next()
		elem, ok := p.parseType()
		if !ok {
			return Type{}, false
		}
		return Type{Kind: TypeMap, Name: key.text, Elem: &elem, At: at}, true
	case t.kind == tokIdent && t.text == "func":
		at := p.next().pos
		if p.peek().kind != tokLParen {
			p.errorf(p.peek(), "expected '(' after func")
			return Type{}, false
		}
		p.next()
		args, ok := p.parseFuncArgs()
		if !ok {
			return Type{}, false
		}
		ft := Type{Kind: TypeFunc, Args: args, At: at}
		if result, ok := p.parseOptionalResult(); ok {
			ft.Result = &result
		}
		return ft, true
	case t.kind == tokIdent:
		p.next()
		return Type{Kind: TypeScalar, Name: t.text, At: t.pos}, true
	}
	p.errorf(t, "expected a type: a primitive, []T, map[K]V or func(...)")
	return Type{}, false
}

// parseOptionalResult reads a single return type after a func's parameter
// list, but only when it sits on the same line: a shape or store field on the
// next line is the next declaration, not a result.
func (p *parser) parseOptionalResult() (Type, bool) {
	t := p.peek()
	if t.kind == tokRParen || t.kind == tokRBrace || t.kind == tokComma || t.kind == tokSemicolon {
		return Type{}, false
	}
	if !isTypeStart(t) {
		return Type{}, false
	}
	if p.i > 0 && !sameLine(p.src, p.toks[p.i-1].end, t.pos) {
		return Type{}, false
	}
	return p.parseType()
}

// sameLine reports whether a and b have no newline between them.
func sameLine(src []byte, a, b Pos) bool {
	if a < 0 {
		a = 0
	}
	if int(b) > len(src) {
		b = Pos(len(src))
	}
	for i := int(a); i < int(b); i++ {
		if src[i] == '\n' {
			return false
		}
	}
	return true
}

func isTypeStart(t token) bool {
	if t.kind == tokLBracket || t.kind == tokIdent {
		return true
	}
	return false
}

// parseFuncArgs reads `(id string, count uint)`, a handler's parameters.
func (p *parser) parseFuncArgs() ([]Field, bool) {
	var out []Field
	for {
		if p.peek().kind == tokRParen {
			p.next()
			return out, true
		}
		name := p.peek()
		if name.kind != tokIdent {
			p.errorf(name, "expected a parameter name")
			return nil, false
		}
		p.next()
		variadic := false
		if p.peek().kind == tokEllipsis {
			p.next()
			variadic = true
		}
		typ, ok := p.parseType()
		if !ok {
			return nil, false
		}
		if variadic {
			if p.peek().kind != tokRParen {
				p.errorf(p.peek(), "a variadic parameter must be last")
				return nil, false
			}
			typ.Variadic = true
		}
		out = append(out, Field{Name: name.text, NameAt: name.pos, Type: typ, At: typ.At})
		switch p.peek().kind {
		case tokComma, tokSemicolon:
			p.next()
		case tokRParen:
			p.next()
			return out, true
		default:
			p.errorf(p.peek(), "expected ',' or ')' after a parameter")
			return nil, false
		}
	}
}

// parseSetup reads `setup { ... }` and keeps its Go source raw. The lexer has
// already captured the body as one token, because the .goi grammar does not
// tokenize Go operators and rune literals.
func (p *parser) parseSetup(f *File) {
	kw := p.next()
	if len(f.Setups) > 0 {
		p.errorf(kw, "setup may appear only once per file")
	}
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' after setup")
		p.sync()
		return
	}
	p.next()
	body := p.peek()
	if body.kind != tokRaw {
		p.errorf(body, "expected Go source in the setup block")
		p.sync()
		return
	}
	p.next()
	if p.peek().kind != tokRBrace {
		p.errorf(p.peek(), "expected '}' to close setup")
		p.sync()
		return
	}
	closeTok := p.next()
	line, _ := lineStarts(p.src).locate(body.pos)
	f.Setups = append(f.Setups, Setup{
		At: kw.pos, Body: body.pos, End: closeTok.end, Line: line, Code: body.text,
	})
}

// parseStore reads `store Auth { username string }`. A file declares at most
// one store; the parser reports a second one, and the schema reports it again so
// an editor shows the mistake even after a partial parse.
func (p *parser) parseStore(f *File) {
	kw := p.next() // store
	if len(f.Stores) > 0 {
		p.errorf(kw, "a file may declare only one store")
	}
	name := p.peek()
	if name.kind != tokIdent {
		p.errorf(name, "expected a store name after 'store'")
		p.sync()
		return
	}
	p.next()
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' after the store name")
		p.sync()
		return
	}
	st := DataStore{Name: name.text, NameAt: name.pos}
	if len(f.Stores) == 0 {
		f.StoreAt = kw.pos
	}
	st.At = p.next().pos
	p.parseFields(&st.Fields, "field")
	if p.i > 0 && p.i-1 < len(p.toks) && p.toks[p.i-1].kind == tokRBrace {
		st.Close = p.toks[p.i-1].pos
	}
	f.Stores = append(f.Stores, st)
}

// parseShape reads `type Ticket struct { title string }`, the row type a for
// loop walks. The shape is the file's own; the asset loader merges the shapes of
// every file a design reads.
func (p *parser) parseShape(f *File) {
	kw := p.next() // type
	name := p.peek()
	if name.kind != tokIdent {
		p.errorf(name, "expected a shape name after 'type'")
		p.sync()
		return
	}
	p.next()
	st := p.peek()
	if st.kind != tokIdent || st.text != "struct" {
		p.errorf(st, "expected 'struct' after the shape name")
		p.sync()
		return
	}
	p.next()
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' after 'struct'")
		p.sync()
		return
	}
	sh := DataShape{Name: name.text, NameAt: name.pos}
	sh.At = p.next().pos
	var fields []Field
	p.parseFields(&fields, "field")
	sh.Fields = fields
	if p.i > 0 && p.i-1 < len(p.toks) && p.toks[p.i-1].kind == tokRBrace {
		sh.Close = p.toks[p.i-1].pos
	}
	f.Shapes = append(f.Shapes, sh)
	_ = kw
}

func (p *parser) parseElement() *Element {
	t := p.peek()
	if t.kind != tokIdent {
		if t.kind == tokEOF {
			p.errorf(t, "expected an element")
			return nil
		}
		p.errorf(t, "expected an element name")
		return nil
	}
	p.next()
	el := &Element{Name: t.text, NameAt: t.pos, Open: t.pos, Close: t.pos}
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' after element name")
		p.sync()
		return nil
	}
	el.Open = p.next().pos

	ml := p.parseMembers()
	el.Members = ml.members
	el.Close = ml.close
	return el
}

// memberList is one parsed run of members plus how it ended.
type memberList struct {
	members []Member
	// close is the position of the '}' that closed the body.
	close Pos
	// closed is true when the '}' was consumed.
	closed bool
}

// enterBody counts one nested body and reports whether it may be read. It
// bounds element, block and switch-arm nesting: past it p.deep stops the parse
// instead of growing the stack until the process dies.
func (p *parser) enterBody(t token) bool {
	if p.depth >= maxNesting {
		if !p.deep {
			p.deep = true
			p.errorf(t, fmt.Sprintf("elements are nested too deeply (limit %d)", maxNesting))
		}
		return false
	}
	p.depth++
	return true
}

// parseMembers reads members until the body's '}'.
func (p *parser) parseMembers() memberList {
	if !p.enterBody(p.peek()) {
		return memberList{}
	}
	defer func() { p.depth-- }()
	// An element or an if/for body is a body of its own: a `case` in there is
	// not the end of an enclosing switch arm.
	saved := p.caseDepth
	p.caseDepth = 0
	ml := p.parseMemberList()
	p.caseDepth = saved
	return ml
}

// parseMemberList is parseMembers without the case-depth guard, for a switch
// arm, whose own `case` and `default` do end it.
func (p *parser) parseMemberList() memberList {
	var out memberList
	for {
		if p.deep {
			// The nesting limit was hit: unwind every enclosing body instead of
			// parsing the same tokens again at each level.
			return out
		}
		t := p.peek()
		switch t.kind {
		case tokEOF:
			p.errorf(t, "unexpected end of file: missing '}'")
			out.close = t.pos
			return out
		case tokRBrace:
			out.close = p.next().pos
			out.closed = true
			return out
		case tokSemicolon, tokComma:
			p.next() // stray separators are harmless
		case tokLBrace:
			if blk := p.parseOldBlock(); blk != nil {
				out.members = append(out.members, blk)
			}
		case tokIdent:
			if p.caseDepth > 0 && (t.text == "case" || t.text == "default") {
				out.close = t.pos
				return out // the switch takes over from here
			}
			if p.peek2().kind == tokColon {
				// `Ident :` is a property, `Ident {` is a child element.
				prop, ok := p.parseProperty()
				if ok {
					out.members = append(out.members, prop)
				}
				continue
			}
			switch t.text {
			case "continue":
				p.next()
				out.members = append(out.members, &Block{Kind: BlockContinue, At: t.pos})
				continue
			case "break":
				p.next()
				out.members = append(out.members, &Block{Kind: BlockBreak, At: t.pos})
				continue
			case "if":
				if blk := p.parseIfBlock(); blk != nil {
					out.members = append(out.members, blk)
				}
				continue
			case "for":
				if blk := p.parseForBlock(); blk != nil {
					out.members = append(out.members, blk)
				}
				continue
			case "switch":
				if blk := p.parseSwitchBlock(); blk != nil {
					out.members = append(out.members, blk)
				}
				continue
			}
			child := p.parseElement()
			if child != nil {
				out.members = append(out.members, child)
			}
		case tokDollar:
			if slot := p.parseSlot(); slot != nil {
				out.members = append(out.members, slot)
			}
		default:
			p.errorf(t, "expected a property, a child element, if, for or switch")
			if !p.recoverMember() {
				p.next()
			}
		}
	}
}

// parseBlockBody reads one block body: `{ members }`. It returns the members and
// the position of the closing brace.
func (p *parser) parseBlockBody() ([]Member, Pos, bool) {
	open := p.peek()
	if open.kind != tokLBrace {
		p.errorf(open, "expected '{' to open the block body")
		return nil, open.pos, false
	}
	p.next()
	ml := p.parseMembers()
	return ml.members, ml.close, ml.closed
}

// parseScale reads a CSS scale: `none`, `2`, `50%`, `2 0.5` or
// `200% 50% 200%`. A percentage becomes its factor, and one value scales both
// axes, so `2` is `2 2`.
func (p *parser) parseScale() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseScale)
	}
	if t := p.peek(); t.kind == tokIdent && t.text == "none" {
		p.next()
		return &Scale{At: t.pos, X: 1, Y: 1, Z: 1}, true
	}
	at := p.peek().pos
	var vals []float64
	for len(vals) < 3 {
		t := p.peek()
		if t.kind != tokNumber || !p.sameLine(t.pos) {
			break
		}
		p.next()
		v := t.num
		if p.peek().kind == tokPercent && p.peek().pos == t.end {
			p.next()
			v /= 100
		}
		vals = append(vals, v)
	}
	s := &Scale{At: at, X: 1, Y: 1, Z: 1}
	switch len(vals) {
	case 1:
		s.X, s.Y = vals[0], vals[0]
	case 2:
		s.X, s.Y = vals[0], vals[1]
	case 3:
		s.X, s.Y, s.Z = vals[0], vals[1], vals[2]
	default:
		p.errorf(p.peek(), "expected a scale value: none, 2, 50%, 2 0.5 or 200% 50% 200%")
		return nil, false
	}
	return s, true
}

// parseIfBlock reads Go's if/else if/else:
//
//	if user.Adult {
//		Text { text: user.Name }
//	} else {
//		Text { text: "minor" }
//	}
func (p *parser) parseIfBlock() *Block {
	kw := p.next() // if
	blk := &Block{Kind: BlockIf, At: kw.pos}
	cond, ok := p.parseValue()
	if !ok {
		p.sync()
		return nil
	}
	blk.Branches = append(blk.Branches, Branch{Cond: cond, At: p.peek().pos})
	members, close, ok := p.parseBlockBody()
	if !ok {
		return nil
	}
	blk.Branches[0].Members = members
	blk.Close = close

	for p.peek().kind == tokIdent && p.peek().text == "else" {
		at := p.next().pos
		if p.peek().kind == tokIdent && p.peek().text == "if" {
			p.next()
			cond, ok := p.parseValue()
			if !ok {
				p.sync()
				return nil
			}
			arm := Branch{Cond: cond, At: at}
			members, close, ok := p.parseBlockBody()
			if !ok {
				return nil
			}
			arm.Members = members
			blk.Branches = append(blk.Branches, arm)
			blk.Close = close
			continue
		}
		arm := Branch{At: at}
		members, close, ok := p.parseBlockBody()
		if !ok {
			return nil
		}
		arm.Members = members
		blk.Branches = append(blk.Branches, arm)
		blk.Close = close
		break
	}
	return blk
}

// parseForBlock reads Go's range loop forms:
//
//	for i, row := range store.Auth.rows { ... }
//	for row := range store.Auth.rows { ... }   // the index, as in Go
//	for _, row := range store.Auth.rows { ... }
//	for i := range 5 { ... }
func (p *parser) parseForBlock() *Block {
	kw := p.next() // for
	blk := &Block{Kind: BlockFor, At: kw.pos}

	switch {
	case p.peek().kind == tokIdent && p.peek().text == "range":
		p.next()
	default:
		first := p.peek()
		if first.kind != tokIdent {
			p.errorf(first, "expected a loop variable, or range, after for")
			p.sync()
			return nil
		}
		p.next()
		if p.peek().kind == tokComma {
			p.next()
			second := p.peek()
			if second.kind != tokIdent {
				p.errorf(second, "expected a second loop variable after ','")
				p.sync()
				return nil
			}
			p.next()
			blk.KeyVar, blk.KeyAt = first.text, first.pos
			blk.ValVar, blk.ValAt = second.text, second.pos
		} else {
			blk.KeyVar, blk.KeyAt = first.text, first.pos
		}
		if p.peek().kind != tokDefine {
			p.errorf(p.peek(), "expected ':=' after the loop variable")
			p.sync()
			return nil
		}
		p.next()
		if p.peek().kind != tokIdent || p.peek().text != "range" {
			p.errorf(p.peek(), "expected range after ':='; a loop here is a range loop")
			p.sync()
			return nil
		}
		p.next()
	}

	rng := p.peek()
	blk.RangeAt = rng.pos
	v, ok := p.parseValue()
	if !ok {
		p.sync()
		return nil
	}
	blk.Range = v
	members, close, ok := p.parseBlockBody()
	if !ok {
		return nil
	}
	blk.Branches = []Branch{{Members: members}}
	blk.Close = close
	return blk
}

// parseSwitchBlock reads Go's switch, with comma-separated case values:
//
//	switch store.Auth.job {
//	case "swe", "eee":
//		Text { text: "engineer" }
//	default:
//		Text { text: "other" }
//	}
func (p *parser) parseSwitchBlock() *Block {
	kw := p.next() // switch
	blk := &Block{Kind: BlockSwitch, At: kw.pos, SubjectAt: p.peek().pos}
	subj, ok := p.parseValue()
	if !ok {
		p.sync()
		return nil
	}
	blk.Subject = subj
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' to open the switch body")
		p.sync()
		return nil
	}
	p.next()

	for {
		if p.deep {
			return blk
		}
		t := p.peek()
		switch {
		case t.kind == tokRBrace:
			blk.Close = p.next().pos
			return blk
		case t.kind == tokEOF:
			p.errorf(t, "unexpected end of file: missing '}'")
			blk.Close = t.pos
			return blk
		case t.kind == tokIdent && t.text == "case":
			p.next()
			br := Branch{At: t.pos}
			for {
				v, ok := p.parseValue()
				if !ok {
					p.sync()
					return blk
				}
				br.Vals = append(br.Vals, v)
				if p.peek().kind != tokComma {
					break
				}
				p.next()
			}
			if p.peek().kind != tokColon {
				p.errorf(p.peek(), "expected ':' after a case value")
				p.sync()
				return blk
			}
			p.next()
			arm := p.parseArm()
			br.Members = arm.members
			blk.Branches = append(blk.Branches, br)
			if arm.closed {
				blk.Close = arm.close
				return blk
			}
		case t.kind == tokIdent && t.text == "default":
			p.next()
			if p.peek().kind != tokColon {
				p.errorf(p.peek(), "expected ':' after default")
				p.sync()
				return blk
			}
			p.next()
			arm := p.parseArm()
			blk.Branches = append(blk.Branches, Branch{At: t.pos, Members: arm.members})
			if arm.closed {
				blk.Close = arm.close
				return blk
			}
		default:
			p.errorf(t, "expected case, default or '}' in a switch body")
			p.sync()
			return blk
		}
	}
}

// parseArm reads one case arm's members, up to the next `case`, `default` or the
// switch's closing '}'.
func (p *parser) parseArm() memberList {
	if !p.enterBody(p.peek()) {
		return memberList{}
	}
	defer func() { p.depth-- }()
	p.caseDepth++
	ml := p.parseMemberList()
	p.caseDepth--
	return ml
}

// parseOldBlock reads the `{#if ...}` / `{#each ...}` spelling, which is gone,
// and reports it with the Go form that replaces it.
func (p *parser) parseOldBlock() *Block {
	open := p.next() // '{'
	if p.peek().kind != tokHash {
		p.errorf(open, "unexpected '{': a member is a property, a child element, an if, a for or a switch")
		p.sync()
		return nil
	}
	p.next()
	name := p.peek()
	hint := "if cond { ... } else { ... }"
	if name.kind == tokIdent && name.text == "each" {
		hint = "for i, row := range list { ... }"
	}
	p.errorf(open, "the {#if}/{#each} form is gone; write "+hint)
	p.sync()
	return nil
}

func (p *parser) parseSlot() *Element {
	dollar := p.next()
	name := p.peek()
	if name.kind != tokIdent {
		p.errorf(name, "expected a name after '$'")
		return nil
	}
	p.next()
	el := &Element{Name: "$" + name.text, NameAt: dollar.pos, Open: dollar.pos, Close: name.end}
	if p.peek().kind != tokLBrace {
		p.slot = true
		return el
	}
	el.Open = p.next().pos
	ml := p.parseMembers()
	el.Members = ml.members
	el.Close = ml.close
	// Braces are the instance's fill, never a declaration: a slot in a
	// fragment body is bare, so the loader can tell one from a call argument.
	return el
}

// recoverMember advances past one broken member and reports whether it made
// progress. It stops at a '}' so the enclosing element can still close.
func (p *parser) recoverMember() bool {
	start := p.i
	for p.peek().kind != tokEOF && p.peek().kind != tokRBrace {
		if p.peek().kind == tokSemicolon {
			p.next()
			break
		}
		p.next()
	}
	return p.i > start
}

func (p *parser) parseProperty() (*Property, bool) {
	name := p.next()
	prop := &Property{Name: name.text, NameAt: name.pos}
	p.next() // ':'

	prev := p.propName
	p.propName = name.text
	v, ok := p.parsePropValue(name.text)
	p.propName = prev
	if !ok {
		p.sync()
		return nil, false
	}
	prop.Value = v

	// Optional `;`. A newline also terminates a property, and newlines are not
	// tokens, so nothing to consume in that case.
	if p.peek().kind == tokSemicolon {
		p.next()
	}
	return prop, true
}

// parsePropValue reads a value for the property named name. Most properties
// take an ordinary value; the ones with their own grammar keep it inside a
// modifier too, so `rotate: state { hover: 45deg }` parses like `rotate: 45deg`.
func (p *parser) parsePropValue(name string) (Value, bool) {
	if v, found, ok := p.parseModifierAhead(); found {
		return v, ok
	}
	switch name {
	case "shadow", "subtitleShadow":
		return p.parseShadowValue()
	case "fontWeight", "subtitleFontWeight":
		return p.parseFontWeight()
	case "decoration":
		return p.parseDecorationValue()
	case "cursor":
		return p.parseCursorValue()
	case "rotate":
		return p.parseRotate()
	case "scale":
		return p.parseScale()
	case "transition":
		return p.parseTransition()
	case "in", "out":
		return p.parseEffect()
	case "crossfadeSrc", "duration", "flip":
		return p.parseDurationValue()
	case "themeTransition":
		return p.parseThemeTransition()
	}
	return p.parseValue()
}

// parseEffect reads `fade { delay: 200ms duration: 200ms }`: an effect name,
// then its parameters. `none` turns the effect off. A parameter that reads as
// a duration keeps that form; every other one is an ordinary value, so a typo
// reaches the checker instead of failing at the brace.
func (p *parser) parseEffect() (Value, bool) {
	if t := p.peek(); t.kind == tokIdent && t.text == "none" {
		p.next()
		return &Effect{At: t.pos, Name: "none"}, true
	}
	name := p.next()
	if name.kind != tokIdent {
		p.errorf(name, "expected an effect name such as fade, fly, scale, slide or blur")
		return nil, false
	}
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' after the effect name")
		return nil, false
	}
	p.next()
	e := &Effect{At: name.pos, Name: name.text}
	for p.peek().kind != tokRBrace && p.peek().kind != tokEOF {
		key := p.next()
		if key.kind != tokIdent {
			p.errorf(key, "expected a parameter name")
			return nil, false
		}
		if p.peek().kind != tokColon {
			p.errorf(p.peek(), "expected ':' after the parameter name")
			return nil, false
		}
		p.next()
		var v Value
		var ok bool
		if key.text == "delay" || key.text == "duration" || p.durationAhead() {
			v, ok = p.parseDurationValue()
		} else {
			v, ok = p.parseValue()
		}
		if !ok {
			return nil, false
		}
		e.Entries = append(e.Entries, EffectEntry{At: key.pos, Key: key.text, KeyAt: key.pos, Value: v})
		if p.peek().kind == tokComma {
			p.next()
		}
	}
	if p.peek().kind != tokRBrace {
		p.errorf(p.peek(), "expected '}' to close the effect")
		return nil, false
	}
	p.next()
	return e, true
}

// durationAhead reports whether the next tokens are a duration literal, so an
// unknown parameter still reads as one instead of leaving its unit behind.
func (p *parser) durationAhead() bool {
	t := p.peek()
	if t.kind != tokNumber {
		return false
	}
	unit := p.peek2()
	return unit.kind == tokIdent && unit.pos == t.end && (unit.text == "ms" || unit.text == "s")
}

// timingFunctions are the CSS timing-function keywords a transition accepts.
var timingFunctions = map[string]bool{
	"linear":      true,
	"ease":        true,
	"ease-in":     true,
	"ease-out":    true,
	"ease-in-out": true,
	"spring":      true,
}

// parseTransition reads `width 500ms ease-out 100ms, height 500ms`: a property,
// its duration, and the optional timing function and delay. Durations need a
// unit; `none` is an empty list.
func (p *parser) parseTransition() (Value, bool) {
	if t := p.peek(); t.kind == tokIdent && t.text == "none" {
		p.next()
		return &Transition{At: t.pos}, true
	}
	tr := &Transition{At: p.peek().pos}
	for {
		name := p.peek()
		if name.kind != tokIdent {
			p.errorf(name, "expected a property name in transition")
			return nil, false
		}
		p.next()
		d, ok := p.parseDuration()
		if !ok {
			return nil, false
		}
		entry := TransitionEntry{Property: name.text, Duration: d}
		// The optional parts stay on the entry's line, so a property without a
		// comma is not mistaken for a timing function.
		if timing, ok := p.timingFunction(); ok {
			entry.Timing = timing
		}
		if t := p.peek(); t.kind == tokNumber && p.sameLine(t.pos) ||
			t.kind == tokMinus && p.sameLine(t.pos) {
			neg := false
			if t.kind == tokMinus {
				neg = true
				p.next()
			}
			delay, ok := p.parseDuration()
			if !ok {
				return nil, false
			}
			if neg {
				delay = -delay
			}
			entry.Delay = delay
		}
		tr.Entries = append(tr.Entries, entry)
		if p.peek().kind != tokComma {
			break
		}
		p.next()
		if p.peek().kind == tokEOF || p.peek().kind == tokRBrace {
			break
		}
	}
	if len(tr.Entries) == 0 {
		p.errorf(p.peek(), "expected a property and duration in transition")
		return nil, false
	}
	return tr, true
}

// timingFunction reads a timing-function keyword. The lexer splits ease-in-out
// into pieces, so they are joined back like a cursor name. A keyword that is not
// one of the five CSS names is left for the enclosing parser.
func (p *parser) timingFunction() (string, bool) {
	t := p.peek()
	if t.kind != tokIdent || !p.sameLine(t.pos) {
		return "", false
	}
	save := p.i
	name := t.text
	p.next()
	for p.peek().kind == tokMinus && p.peek2().kind == tokIdent && p.sameLine(p.peek2().pos) {
		p.next()
		name += "-" + p.next().text
	}
	if timingFunctions[name] {
		return name, true
	}
	p.i = save
	return "", false
}

// parseThemeTransition reads `none` or a transition name and its duration.
func (p *parser) parseThemeTransition() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseThemeTransition)
	}
	t := p.peek()
	if t.kind == tokIdent && t.text == "none" {
		p.next()
		return &ThemeTransition{At: t.pos}, true
	}
	kind := p.next()
	if kind.kind != tokIdent || (kind.text != "crossfade" && kind.text != "wipe") {
		p.errorf(kind, "expected crossfade, wipe or none in themeTransition")
		return nil, false
	}
	d, ok := p.parseDuration()
	if !ok {
		return nil, false
	}
	return &ThemeTransition{At: kind.pos, Name: kind.text, Duration: d}, true
}

// parseDurationValue reads a duration property. A bare zero is the "off"
// spelling; every other value needs its ms or s unit.
func (p *parser) parseDurationValue() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseDurationValue)
	}
	t := p.peek()
	if t.kind == tokNumber && t.num == 0 && (p.peek2().kind != tokIdent || p.peek2().pos != t.end) {
		p.next()
		return &Duration{At: t.pos}, true
	}
	d, ok := p.parseDuration()
	if !ok {
		return nil, false
	}
	return &Duration{At: t.pos, Val: d}, true
}

// parseDuration reads a number with its ms or s unit. The unit must touch the
// number, so `1 s` does not silently mean one second.
func (p *parser) parseDuration() (time.Duration, bool) {
	t := p.peek()
	if t.kind != tokNumber {
		p.errorf(t, "expected a duration such as 500ms or 1s")
		return 0, false
	}
	p.next()
	unit := p.peek()
	if unit.kind != tokIdent || unit.pos != t.end {
		p.errorf(unit, "a duration needs ms or s directly after the number")
		return 0, false
	}
	p.next()
	switch unit.text {
	case "ms":
		return time.Duration(t.num * float64(time.Millisecond)), true
	case "s":
		return time.Duration(t.num * float64(time.Second)), true
	}
	p.errorf(unit, "a duration unit is ms or s, not "+unit.text)
	return 0, false
}

// parseRotate reads a CSS rotate: `none`, `90deg`, `x 90deg` or `1 1 1 90deg`.
// The angle may use deg, rad, turn or grad; the result is always degrees.
func (p *parser) parseRotate() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseRotate)
	}
	if t := p.peek(); t.kind == tokIdent && t.text == "none" {
		p.next()
		return &Rotate{At: t.pos}, true
	}
	at := p.peek().pos
	var parts []float64
	axis := ""
	sawUnit := false
	// A keyword axis comes first in `x 90deg`.
	if t := p.peek(); t.kind == tokIdent && (t.text == "x" || t.text == "y" || t.text == "z") {
		axis = t.text
		p.next()
	}
	for {
		t := p.peek()
		if t.kind != tokNumber || !p.sameLine(t.pos) {
			break
		}
		// Look ahead for an angle unit glued to the number.
		if p.i+1 < len(p.toks) && p.toks[p.i+1].kind == tokIdent && p.toks[p.i+1].pos == t.end {
			unit := p.toks[p.i+1].text
			if f, ok := angleToDegrees(t.num, unit); ok {
				p.next()
				p.next()
				parts = append(parts, f)
				sawUnit = true
				break
			}
		}
		p.next()
		parts = append(parts, t.num)
	}
	if !sawUnit || len(parts) < 1 || len(parts) > 4 {
		p.errorf(p.peek(), "expected a rotate value: none, 90deg, x 90deg or 1 1 1 90deg")
		return nil, false
	}
	// A vector form is exactly three numbers before the angle; anything else is
	// a typo, and CSS has no two-number form.
	if axis == "" && len(parts) != 1 && len(parts) != 4 {
		p.errorf(p.peek(), "a rotate vector needs three numbers: 1 1 1 90deg")
		return nil, false
	}
	r := &Rotate{At: at, Axis: axis}
	angle := parts[len(parts)-1]
	r.Angle = angle
	if axis == "" && len(parts) > 1 {
		for i := 0; i < len(parts)-1 && i < 3; i++ {
			r.Vector[i] = parts[i]
		}
	}
	return r, true
}

// angleToDegrees converts an angle unit to degrees.
func angleToDegrees(n float64, unit string) (float64, bool) {
	switch unit {
	case "deg":
		return n, true
	case "rad":
		return n * 180 / 3.141592653589793, true
	case "turn":
		return n * 360, true
	case "grad":
		return n * 0.9, true
	}
	return 0, false
}

// sameLine reports whether a token at pos starts on the line the previous token
// ended on. A shadow is the one literal written as juxtaposed tokens, and
// newlines are not tokens, so without this it would swallow the next member.
func (p *parser) sameLine(pos Pos) bool {
	if p.i == 0 {
		return true
	}
	last := int(p.toks[p.i-1].end)
	if last > int(pos) {
		return true
	}
	return !bytes.ContainsRune(p.src[last:int(pos)], '\n')
}

// parseShadowValue reads a shadow list, or `none` for no shadow at all.
func (p *parser) parseShadowValue() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseShadowValue)
	}
	if t := p.peek(); t.kind == tokIdent && t.text == "none" {
		p.next()
		return &Shadow{At: t.pos}, true
	}
	return p.parseShadow()
}

// Font weight keywords become the numbers layout and paint read. bolder and
// lighter stay relative, so they keep sentinel values that Text resolves
// against its type role; tree's weightBolder/weightLighter are the same pair.
// They are exported so the formatters can print the keyword back.
const (
	FontWeightBolder  = -1
	FontWeightLighter = -2
)

var fontWeightWords = map[string]float64{
	"normal":  400,
	"bold":    700,
	"bolder":  FontWeightBolder,
	"lighter": FontWeightLighter,
}

// parseFontWeight reads a CSS keyword or any expression that yields a number.
func (p *parser) parseFontWeight() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseFontWeight)
	}
	if t := p.peek(); t.kind == tokIdent {
		if n, ok := fontWeightWords[t.text]; ok {
			p.next()
			return &Number{At: t.pos, Val: n}, true
		}
	}
	return p.parseValue()
}

// decorationWords are the strokes `decoration` may combine. `line-through` is
// split by the lexer, so parseDecorationValue joins it back.
var decorationWords = map[string]bool{"underline": true, "overline": true}

// parseDecorationValue reads one or more keywords on the same line, so
// `decoration: underline overline` needs no quotes. Anything else — a quoted
// string, a reference, a breakpoint map — is an ordinary value.
func (p *parser) parseDecorationValue() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseDecorationValue)
	}
	at := p.peek().pos
	if !p.decorationStart() {
		return p.parseValue()
	}
	var words []string
	for {
		t := p.peek()
		if !p.sameLine(t.pos) {
			break
		}
		if t.kind == tokIdent && (decorationWords[t.text] || t.text == "none") {
			p.next()
			words = append(words, t.text)
			continue
		}
		if t.kind == tokIdent && t.text == "line" {
			m := p.peek2()
			if m.kind == tokMinus && p.sameLine(m.pos) {
				p.next() // line
				p.next() // -
				th := p.peek()
				if th.kind != tokIdent || th.text != "through" || !p.sameLine(th.pos) {
					p.errorf(th, "expected 'line-through'")
					return nil, false
				}
				p.next()
				words = append(words, "line-through")
				continue
			}
		}
		break
	}
	if len(words) == 0 {
		p.errorf(p.peek(), "expected a decoration keyword: none, underline, overline or line-through")
		return nil, false
	}
	// A word that is neither a decoration keyword nor the next property on a
	// single-line element is a typo: report it here instead of letting it look
	// like a new element.
	if t := p.peek(); p.sameLine(t.pos) && t.kind == tokIdent && p.peek2().kind != tokColon {
		p.errorf(t, "expected a decoration keyword: none, underline, overline or line-through")
		return nil, false
	}
	text := words[0]
	for _, w := range words[1:] {
		text += " " + w
	}
	return &String{At: at, Val: text}, true
}

// parseCursorValue reads one CSS cursor name. The lexer splits a hyphenated
// name (`not-allowed` becomes `not`, `-`, `allowed`), so the pieces are joined
// back into one identifier here. A breakpoint map or any other expression falls
// through to the ordinary value parser.
func (p *parser) parseCursorValue() (Value, bool) {
	if p.peek().kind == tokLBrace {
		return p.parseMapValue(p.parseCursorValue)
	}
	t := p.peek()
	if t.kind != tokIdent {
		return p.parseValue()
	}
	at := t.pos
	name := t.text
	p.next()
	for p.peek().kind == tokMinus && p.peek2().kind == tokIdent && p.sameLine(p.peek2().pos) {
		p.next() // -
		name += "-" + p.next().text
	}
	return &Ident{At: at, Val: name}, true
}

// decorationStart reports whether the next token begins a decoration keyword.
func (p *parser) decorationStart() bool {
	t := p.peek()
	if t.kind != tokIdent {
		return false
	}
	return decorationWords[t.text] || t.text == "none" || t.text == "line"
}

// parseShadow reads one or more CSS-style shadows, separated by commas:
//
//	x y [blur [spread]] [color] [inset]
func (p *parser) parseShadow() (Value, bool) {
	sh := &Shadow{At: p.peek().pos}
	for {
		layer, ok := p.parseShadowLayer()
		if !ok {
			return nil, false
		}
		sh.Layers = append(sh.Layers, layer)
		if p.peek().kind != tokComma {
			break
		}
		p.next()
	}
	return sh, true
}

// parseShadowLayer reads one shadow. The two offsets are required; blur, spread,
// colour and the `inset` keyword are optional, in that order, as in CSS.
func (p *parser) parseShadowLayer() (ShadowLayer, bool) {
	layer := ShadowLayer{At: p.peek().pos}
	x, ok := p.shadowNumber()
	if !ok {
		p.errorf(p.peek(), "a shadow starts with two offsets: `x y`, then an optional blur, spread, colour and inset")
		return layer, false
	}
	y, ok := p.shadowNumber()
	if !ok {
		p.errorf(p.peek(), "a shadow needs a second offset: `x y`")
		return layer, false
	}
	layer.X, layer.Y = x, y
	if n, ok := p.shadowNumber(); ok {
		layer.Blur = n
		if m, ok := p.shadowNumber(); ok {
			layer.Spread = m
		}
	}
	if t := p.peek(); p.sameLine(t.pos) {
		switch t.kind {
		case tokColor:
			p.next()
			layer.Color = &Color{At: t.pos, RGBA: t.rgba}
		case tokIdent:
			switch {
			case t.text == "inset":
				p.next()
				layer.Inset = true
			case t.text == "theme" || t.text == "customColor":
				// A role carries its namespace, so a shadow never guesses between
				// the scheme and the app's own names.
				p.next()
				if p.peek().kind != tokDot {
					p.errorf(p.peek(), "expected a colour name after `"+t.text+"."+"`")
					return layer, false
				}
				p.next()
				name := p.peek()
				if name.kind != tokIdent || !p.sameLine(name.pos) {
					p.errorf(name, "expected a colour name after `"+t.text+"."+"`")
					return layer, false
				}
				p.next()
				layer.Color = &Ref{At: t.pos, ID: t.text, Prop: name.text}
			default:
				// A bare word is a CSS colour name, never a role: a role must say
				// which namespace it belongs to.
				if rgba, ok := csscolor.Parse(t.text); ok {
					p.next()
					layer.Color = &Color{At: t.pos, RGBA: rgba, Name: t.text}
					break
				}
				p.errorf(t, "a shadow colour names its namespace: theme.<role> or customColor.<name>")
				return layer, false
			}
		}
	}
	if layer.Color != nil && p.peek().kind == tokSlash && p.sameLine(p.peek().pos) {
		p.next()
		right, ok := p.parseUnary()
		if !ok {
			return layer, false
		}
		pct, ok := opacityOf(right)
		if !ok || pct < 0 || pct > 100 {
			p.errorVal(right, "shadow colour opacity must be between 0 and 100")
			return layer, false
		}
		if v, ok := applyColorOpacity(layer.Color, pct); ok {
			layer.Color = v
		} else {
			p.errorVal(right, "`/` opacity needs a colour before it")
			return layer, false
		}
	}
	if t := p.peek(); t.kind == tokIdent && t.text == "inset" && p.sameLine(t.pos) {
		p.next()
		layer.Inset = true
	}
	return layer, true
}

// shadowNumber reads one number of a shadow, including a negative offset. A
// `-` after a value is the subtraction operator everywhere else, so it is read
// here explicitly.
func (p *parser) shadowNumber() (float64, bool) {
	t := p.peek()
	if !p.sameLine(t.pos) {
		return 0, false
	}
	if t.kind == tokNumber {
		p.next()
		return t.num, true
	}
	if t.kind == tokMinus {
		n := p.peek2()
		if n.kind == tokNumber && p.sameLine(n.pos) {
			p.next()
			p.next()
			return -n.num, true
		}
	}
	return 0, false
}

func (p *parser) parseValue() (Value, bool) {
	t := p.peek()
	if !p.enterValue(t) {
		return nil, false
	}
	defer func() { p.valueDepth-- }()
	switch t.kind {
	case tokLBrace:
		return p.parseMap()
	case tokRBrace, tokEOF:
		p.errorf(t, "expected a value")
		return nil, false
	case tokError:
		// The lexer already reported this; stay quiet so the file does not
		// produce two diagnostics for one typo.
		return nil, false
	}
	if v, found, ok := p.parseModifierAhead(); found {
		return v, ok
	}
	// An unquoted gradient is a value, not a call: its stops hold colours and
	// percentages that the expression grammar does not take. Capture the raw
	// text and hand it to the same string the quoted form produces. The lexer
	// splits the hyphen in `linear-gradient`, so look at the next few tokens.
	if p.rawGradientAhead() {
		return p.parseRawGradient()
	}
	// Every other value is an expression: a literal, reference or call, with
	// the operators and a conditional on top. Starting a bare identifier here
	// is what lets `i+1` work inside a call's arguments.
	return p.parseExpr()
}

// parseModifierAhead parses a modifier when the next tokens are one: a
// keyword-led block, not an expression, with its own member syntax. found is
// false when the value is an ordinary one.
func (p *parser) parseModifierAhead() (v Value, found, ok bool) {
	t := p.peek()
	if t.kind != tokIdent || p.peek2().kind != tokLBrace {
		return nil, false, false
	}
	switch t.text {
	case "responsive":
		v, ok = p.parseModifier(ModifierResponsive)
	case "conditional":
		v, ok = p.parseModifier(ModifierConditional)
	case "state":
		v, ok = p.parseModifier(ModifierState)
	default:
		return nil, false, false
	}
	return v, true, ok
}

// rawGradientAhead reports whether the next tokens spell an unquoted
// linear-gradient or radial-gradient. The lexer reads the hyphen as a minus,
// so the name arrives as three tokens; a lexer that keeps hyphens in an
// identifier is handled too.
func (p *parser) rawGradientAhead() bool {
	t := p.peek()
	if t.kind != tokIdent {
		return false
	}
	if (t.text == "linear-gradient" || t.text == "radial-gradient") && p.peek2().kind == tokLParen {
		return true
	}
	if t.text != "linear" && t.text != "radial" {
		return false
	}
	at := func(n int) token { return p.toks[min(p.i+n, len(p.toks)-1)] }
	return at(1).kind == tokMinus && at(2).text == "gradient" && at(3).kind == tokLParen
}

// parseRawGradient captures an unquoted `linear-gradient(...)` or
// `radial-gradient(...)` as the string the quoted form would have produced.
func (p *parser) parseRawGradient() (Value, bool) {
	start := p.next()
	if p.peek().kind == tokMinus {
		p.next() // -
		p.next() // gradient
	}
	if p.peek().kind != tokLParen {
		p.errorf(p.peek(), fmt.Sprintf("expected '(' after %s", start.text))
		return nil, false
	}
	p.next()
	depth := 1
	for p.peek().kind != tokEOF {
		t := p.next()
		switch t.kind {
		case tokLParen:
			depth++
		case tokRParen:
			depth--
			if depth == 0 {
				return &String{At: start.pos, Val: string(p.src[start.pos:t.end])}, true
			}
		}
	}
	p.errorf(start, fmt.Sprintf("unterminated %s", start.text))
	return nil, false
}

// parseModifier reads `responsive { base: 8, md: 16 }`,
// `conditional { store.Auth.narrow: 20 default: 10 }` or
// `state { hover: #ff0000 active: #0000ff }`. A comma between entries is
// optional, so a one-line block reads without punctuation.
func (p *parser) parseModifier(kind ModifierKind) (Value, bool) {
	kw := p.next()
	p.next() // '{'
	m := &Modifier{At: kw.pos, Form: kind}
	for p.peek().kind != tokRBrace && p.peek().kind != tokEOF {
		at := p.peek().pos
		switch kind {
		case ModifierResponsive, ModifierState:
			key := p.next()
			if key.kind != tokIdent {
				p.errorf(key, "expected a "+kind.String()+" name")
				return nil, false
			}
			if p.peek().kind != tokColon {
				p.errorf(p.peek(), "expected ':' after the "+kind.String()+" name")
				return nil, false
			}
			p.next()
			v, ok := p.parsePropValue(p.propName)
			if !ok {
				return nil, false
			}
			m.Entries = append(m.Entries, ModifierEntry{At: at, Key: key.text, KeyAt: key.pos, Value: v})
		case ModifierConditional:
			// The condition leads, so a `default:` entry has no condition and
			// is the fallback when none of the arms is true.
			var cond Value
			if p.peek().kind == tokIdent && p.peek().text == "default" && p.peek2().kind == tokColon {
				kw := p.next()
				p.next()
				v, ok := p.parsePropValue(p.propName)
				if !ok {
					return nil, false
				}
				m.Entries = append(m.Entries, ModifierEntry{At: at, Key: "default", KeyAt: kw.pos, Value: v})
				if p.peek().kind == tokComma {
					p.next()
				}
				continue
			}
			cond, ok := p.parseValue()
			if !ok {
				return nil, false
			}
			if p.peek().kind != tokColon {
				p.errorf(p.peek(), "expected ':' after the condition")
				return nil, false
			}
			p.next()
			v, ok := p.parsePropValue(p.propName)
			if !ok {
				return nil, false
			}
			m.Entries = append(m.Entries, ModifierEntry{At: at, Value: v, Cond: cond})
		}
		if p.peek().kind == tokComma {
			p.next()
		}
	}
	if p.peek().kind != tokRBrace {
		p.errorf(p.peek(), "expected '}' to close the "+kind.String()+" block")
		return nil, false
	}
	p.next()
	return m, true
}

// parseExpr parses a full expression: a conditional at the top, then logical,
// comparison, additive and multiplicative levels.
func (p *parser) parseExpr() (Value, bool) {
	return p.parseTernary()
}

func (p *parser) parseTernary() (Value, bool) {
	cond, ok := p.parseOr()
	if !ok {
		return nil, false
	}
	if p.peek().kind != tokQuestion {
		return cond, true
	}
	at := p.next().pos
	then, ok := p.parseValue()
	if !ok {
		return nil, false
	}
	if p.peek().kind != tokColon {
		p.errorf(p.peek(), "expected ':' in a conditional expression")
		return nil, false
	}
	p.next()
	els, ok := p.parseValue()
	if !ok {
		return nil, false
	}
	return &Ternary{At: at, Cond: cond, Then: then, Else: els}, true
}

func (p *parser) parseOr() (Value, bool) {
	left, ok := p.parseAnd()
	if !ok {
		return nil, false
	}
	for p.peek().kind == tokOrOr {
		p.next()
		right, ok := p.parseAnd()
		if !ok {
			return nil, false
		}
		left = &Binary{At: left.Pos(), Op: "||", Left: left, Right: right}
	}
	return left, true
}

func (p *parser) parseAnd() (Value, bool) {
	left, ok := p.parseEquality()
	if !ok {
		return nil, false
	}
	for p.peek().kind == tokAndAnd {
		p.next()
		right, ok := p.parseEquality()
		if !ok {
			return nil, false
		}
		left = &Binary{At: left.Pos(), Op: "&&", Left: left, Right: right}
	}
	return left, true
}

func (p *parser) parseEquality() (Value, bool) {
	left, ok := p.parseComparison()
	if !ok {
		return nil, false
	}
	for {
		op := ""
		switch p.peek().kind {
		case tokEqEq:
			op = "=="
		case tokBangEq:
			op = "!="
		default:
			return left, true
		}
		p.next()
		right, ok := p.parseComparison()
		if !ok {
			return nil, false
		}
		left = &Binary{At: left.Pos(), Op: op, Left: left, Right: right}
	}
}

func (p *parser) parseComparison() (Value, bool) {
	left, ok := p.parseAdd()
	if !ok {
		return nil, false
	}
	for {
		op := ""
		switch p.peek().kind {
		case tokLt:
			op = "<"
		case tokLtEq:
			op = "<="
		case tokGt:
			op = ">"
		case tokGtEq:
			op = ">="
		default:
			return left, true
		}
		p.next()
		right, ok := p.parseAdd()
		if !ok {
			return nil, false
		}
		left = &Binary{At: left.Pos(), Op: op, Left: left, Right: right}
	}
}

func (p *parser) parseAdd() (Value, bool) {
	left, ok := p.parseMul()
	if !ok {
		return nil, false
	}
	for {
		op := ""
		switch p.peek().kind {
		case tokPlus:
			op = "+"
		case tokMinus:
			op = "-"
		default:
			return left, true
		}
		p.next()
		right, ok := p.parseMul()
		if !ok {
			return nil, false
		}
		left = &Binary{At: left.Pos(), Op: op, Left: left, Right: right}
	}
}

func (p *parser) parseMul() (Value, bool) {
	left, ok := p.parseUnary()
	if !ok {
		return nil, false
	}
	for {
		op := ""
		switch p.peek().kind {
		case tokStar:
			op = "*"
		case tokSlash:
			op = "/"
		case tokPercent:
			op = "%"
		default:
			return left, true
		}
		p.next()
		right, ok := p.parseUnary()
		if !ok {
			return nil, false
		}
		// `red / 50`, `#411f89 / 50` and `theme.primary / 50` are colours with
		// an opacity, not division. Only a colour-like left folds; `count / 2`
		// stays an expression.
		if op == "/" && colorLike(left) {
			pct, ok := opacityOf(right)
			if !ok {
				p.errorVal(right, "expected a colour opacity after `/`")
				return nil, false
			}
			if pct < 0 || pct > 100 {
				p.errorVal(right, "colour opacity must be between 0 and 100")
				return nil, false
			}
			v, ok := applyColorOpacity(left, pct)
			if !ok {
				p.errorVal(right, "`/` opacity needs a colour before it")
				return nil, false
			}
			left = v
			continue
		}
		left = &Binary{At: left.Pos(), Op: op, Left: left, Right: right}
	}
}

// colorLike reports whether v can carry the `/ 0-100` opacity suffix. A bare
// identifier counts only when it is a CSS colour name; a reference only in the
// two colour namespaces, so `props.count / 2` stays arithmetic.
func colorLike(v Value) bool {
	switch x := v.(type) {
	case *Color:
		return true
	case *Ref:
		return x.ID == "theme" || x.ID == "customColor"
	case *Ident:
		_, ok := csscolor.Parse(x.Val)
		return ok
	case *String:
		_, ok := csscolor.Parse(x.Val)
		return ok
	}
	return false
}

// opacityOf reads the number after a colour's `/`: `50` or `50%`.
func opacityOf(v Value) (float64, bool) {
	switch x := v.(type) {
	case *Number:
		return x.Val, true
	case *Percent:
		return x.Val, true
	}
	return 0, false
}

// applyColorOpacity writes the opacity into a colour literal, CSS name or a
// theme/custom role. The caller has already checked colorLike and the range.
func applyColorOpacity(v Value, percent float64) (Value, bool) {
	switch x := v.(type) {
	case *Color:
		x.RGBA = csscolor.WithOpacity(x.RGBA, percent)
		x.Opacity, x.HasOpacity = percent, true
		return x, true
	case *Ident:
		rgba, ok := csscolor.Parse(x.Val)
		if !ok {
			return v, false
		}
		return &Color{At: x.At, RGBA: csscolor.WithOpacity(rgba, percent), Name: x.Val, Opacity: percent, HasOpacity: true}, true
	case *String:
		rgba, ok := csscolor.Parse(x.Val)
		if !ok {
			return v, false
		}
		return &Color{At: x.At, RGBA: csscolor.WithOpacity(rgba, percent), Name: x.Val, NameQuoted: true, Opacity: percent, HasOpacity: true}, true
	case *Ref:
		if x.ID != "theme" && x.ID != "customColor" {
			return v, false
		}
		x.Alpha, x.HasAlpha = percent, true
		return x, true
	}
	return v, false
}

func (p *parser) parseUnary() (Value, bool) {
	switch t := p.peek(); t.kind {
	case tokBang:
		p.next()
		x, ok := p.parseUnary()
		if !ok {
			return nil, false
		}
		return &Unary{At: t.pos, Op: "!", X: x}, true
	case tokMinus:
		p.next()
		x, ok := p.parseUnary()
		if !ok {
			return nil, false
		}
		return &Unary{At: t.pos, Op: "-", X: x}, true
	}
	return p.parseTerm()
}

// numberTakesPercent reports whether the % after a number is a percentage
// rather than the modulo operator. A % touching the number is always a
// percentage, and a spaced one is a percentage when no value follows it on the
// same line, which keeps the old `50 %` spelling working. `50 % 2` and `i % 2`
// leave the % for parseMul.
func (p *parser) numberTakesPercent(num token) bool {
	percent := p.peek()
	if percent.kind != tokPercent {
		return false
	}
	if percent.pos == num.end {
		return true
	}
	next := p.peek2()
	return !p.sameLine(next.pos) || !startsValue(next)
}

func startsValue(t token) bool {
	switch t.kind {
	case tokNumber, tokString, tokBool, tokColor, tokIdent, tokDollar, tokLParen, tokLBracket, tokMinus, tokBang:
		return true
	}
	return false
}

// enterValue counts one nested value and reports whether it may be read. A file
// can nest parentheses, lists or maps as deeply as elements, and the value
// parser is recursive too.
func (p *parser) enterValue(t token) bool {
	if p.valueDepth >= maxNesting {
		if !p.deep {
			p.deep = true
			p.errorf(t, fmt.Sprintf("values are nested too deeply (limit %d)", maxNesting))
		}
		return false
	}
	p.valueDepth++
	return true
}

// parseTerm parses one literal, reference, percentage or a parenthesised
// expression. A bare identifier is a reference when a '.' follows it and an
// identifier value otherwise, so `app.theme == dark` needs no quotes.
func (p *parser) parseTerm() (Value, bool) {
	t := p.peek()
	if !p.enterValue(t) {
		return nil, false
	}
	defer func() { p.valueDepth-- }()
	switch t.kind {
	case tokNumber:
		p.next()
		if p.numberTakesPercent(t) {
			p.next()
			return &Percent{At: t.pos, Val: t.num}, true
		}
		return &Number{At: t.pos, Val: t.num}, true
	case tokString:
		p.next()
		return &String{At: t.pos, Val: t.text}, true
	case tokBool:
		p.next()
		return &Bool{At: t.pos, Val: t.b}, true
	case tokColor:
		p.next()
		return &Color{At: t.pos, RGBA: t.rgba}, true
	case tokDollar:
		// `$name` in a value is a slot: only len reads it, as the number of
		// elements an instance passed. The loader replaces it before the tree
		// exists, so nothing evaluates it at run time.
		dollar := p.next()
		name := p.peek()
		if name.kind != tokIdent {
			p.errorf(name, "expected a slot name after '$'")
			return nil, false
		}
		p.next()
		return &SlotRef{At: dollar.pos, Name: "$" + name.text}, true
	case tokLBracket:
		return p.parseList()
	case tokLParen:
		p.next()
		v, ok := p.parseExpr()
		if !ok {
			return nil, false
		}
		if p.peek().kind != tokRParen {
			p.errorf(p.peek(), "expected ')'")
			return nil, false
		}
		p.next()
		return v, true
	case tokIdent:
		id := p.next()
		if id.text == "func" && p.peek().kind == tokLParen {
			p.i-- // parseFuncLit consumes the func again
			return p.parseFuncLit()
		}
		if id.text == "nil" {
			// `nil` clears a property whose default means "inherit". The
			// schema decides where it is legal.
			return &Nil{At: id.pos}, true
		}
		if p.peek().kind == tokLParen {
			// A bare call is a builtin: formatf, today the only one.
			return p.parseBuiltin(id.text, id.pos)
		}
		var term Value
		if p.peek().kind != tokDot {
			term = &Ident{At: id.pos, Val: id.text}
		} else {
			p.next()
			prop := p.peek()
			if prop.kind != tokIdent {
				p.errorf(prop, "expected a property name after '.'")
				return nil, false
			}
			p.next()
			ref := &Ref{At: id.pos, ID: id.text, Prop: prop.text}
			for p.peek().kind == tokDot {
				p.next()
				field := p.peek()
				if field.kind != tokIdent {
					p.errorf(field, "expected a field name after '.'")
					return nil, false
				}
				p.next()
				ref.Path = append(ref.Path, field.text)
			}
			if p.peek().kind == tokLParen {
				if len(ref.Path) > 0 && !(ref.ID == "store" && len(ref.Path) == 1) {
					p.errorf(p.peek(), "a call cannot follow a field: call the handler itself")
					return nil, false
				}
				return p.parseCall(ref)
			}
			term = ref
		}
		return p.parseIndexes(term)
	default:
		p.errorf(t, "expected a value or reference")
		return nil, false
	}
}

// parseIndexes reads the `[key]` suffixes after a name, so `map[k]` and
// `list[0]` read one entry of a value the design already has.
func (p *parser) parseIndexes(term Value) (Value, bool) {
	for p.peek().kind == tokLBracket {
		open := p.next()
		key, ok := p.parseExpr()
		if !ok {
			return nil, false
		}
		if p.peek().kind != tokRBracket {
			p.errorf(p.peek(), "expected ']' to close the index")
			return nil, false
		}
		p.next()
		term = &Index{At: open.pos, Base: term, Key: key}
	}
	return term, true
}

// parseList reads `[42, 27, 18]`: a property whose value is a list. A trailing
// comma is allowed, so a long list reads like Go's. Each item is a value, which
// is what lets a colour list name a theme role next to a literal.
func (p *parser) parseList() (Value, bool) {
	open := p.next() // '['
	l := &List{At: open.pos}
	for p.peek().kind != tokRBracket && p.peek().kind != tokEOF {
		v, ok := p.parseValue()
		if !ok {
			return nil, false
		}
		l.Items = append(l.Items, v)
		if p.peek().kind == tokComma {
			p.next()
			continue
		}
		break
	}
	if p.peek().kind != tokRBracket {
		p.errorf(p.peek(), "expected ']' to close the list")
		return nil, false
	}
	p.next()
	return l, true
}

// parseBuiltin reads `formatf("%d items", count)`, a call on a bare function
// name. Today formatf is the only builtin.
func (p *parser) parseBuiltin(name string, at Pos) (Value, bool) {
	p.next() // '('
	call := &Call{At: at, Name: name}
	for p.peek().kind != tokRParen {
		v, ok := p.parseValue()
		if !ok {
			p.sync()
			return nil, false
		}
		call.Args = append(call.Args, v)
		switch p.peek().kind {
		case tokComma, tokSemicolon:
			p.next()
		case tokRParen:
		default:
			p.errorf(p.peek(), "expected ',' or ')' after an argument")
			return nil, false
		}
	}
	p.next() // ')'
	return call, true
}

// parseFuncLit reads `func(value string) { body }`, a Go function value. The
// lexer captures the body as one raw token, so only the signature is parsed by
// the .goi grammar.
func (p *parser) parseFuncLit() (Value, bool) {
	kw := p.next() // func
	if p.peek().kind != tokLParen {
		p.errorf(p.peek(), "expected '(' after func")
		return nil, false
	}
	p.next()
	params, ok := p.parseFuncArgs()
	if !ok {
		p.sync()
		return nil, false
	}
	var result *Type
	if r, ok := p.parseOptionalResult(); ok {
		result = &r
	}
	if p.peek().kind != tokLBrace {
		p.errorf(p.peek(), "expected '{' to open the function body")
		p.sync()
		return nil, false
	}
	p.next()
	body := p.peek()
	if body.kind != tokRaw {
		p.errorf(body, "expected Go source in the function body")
		p.sync()
		return nil, false
	}
	p.next()
	if p.peek().kind != tokRBrace {
		p.errorf(p.peek(), "expected '}' to close the function body")
		p.sync()
		return nil, false
	}
	close := p.next()
	return &FuncLit{At: kw.pos, Params: params, Result: result, Body: body.text, BodyAt: body.pos, End: close.end}, true
}

// parseCall reads `store.Auth.onOpen(post.id, "now")`, the value of an event
// property.
func (p *parser) parseCall(ref *Ref) (Value, bool) {
	p.next() // '('
	call := &Call{At: ref.At, Callee: ref}
	for p.peek().kind != tokRParen {
		v, ok := p.parseCallArg()
		if !ok {
			p.sync()
			return nil, false
		}
		call.Args = append(call.Args, v)
		switch p.peek().kind {
		case tokComma, tokSemicolon:
			p.next()
		case tokRParen:
		default:
			p.errorf(p.peek(), "expected ',' or ')' after a handler argument")
			return nil, false
		}
	}
	p.next() // ')'
	return call, true
}

// parseCallArg reads one argument of a handler call. A number directly followed
// by ms or s is a duration, which is how `scrollToSmooth(0, 300ms)` carries a
// time value; a bare 0 stays a number for `seek(0)`.
func (p *parser) parseCallArg() (Value, bool) {
	t := p.peek()
	if t.kind == tokNumber {
		u := p.peek2()
		if u.kind == tokIdent && u.pos == t.end && (u.text == "ms" || u.text == "s") {
			return p.parseDurationValue()
		}
	}
	return p.parseValue()
}

// parseMap parses `{ key: value, ... }`, the responsive form of a value.
func (p *parser) parseMap() (Value, bool) {
	return p.parseMapValue(p.parseValue)
}

// parseMapValue reads a breakpoint map whose entry values come from value. A
// property with its own literal form passes a parser that knows it, so
// `fontWeight: { md: bold }` keeps the keyword inside the map.
func (p *parser) parseMapValue(value func() (Value, bool)) (Value, bool) {
	open := p.peek()
	if !p.enterValue(open) {
		return nil, false
	}
	defer func() { p.valueDepth-- }()
	p.next()
	m := &Map{At: open.pos}
	for {
		t := p.peek()
		switch t.kind {
		case tokEOF:
			p.errorf(t, "unexpected end of file: missing '}' in value")
			return nil, false
		case tokRBrace:
			p.next()
			return m, true
		case tokComma, tokSemicolon:
			p.next()
		case tokIdent:
			key := p.next()
			if p.peek().kind != tokColon {
				p.errorf(p.peek(), "expected ':' after a map key")
				p.skipEntry()
				continue
			}
			p.next()
			v, ok := value()
			if !ok {
				p.skipEntry()
				continue
			}
			m.Entries = append(m.Entries, MapEntry{Key: key.text, KeyAt: key.pos, Value: v})
		default:
			p.errorf(t, "expected a map key")
			p.skipEntry()
		}
	}
}

// skipEntry advances to the next map entry boundary after a broken one.
func (p *parser) skipEntry() {
	for {
		switch p.peek().kind {
		case tokEOF, tokRBrace, tokComma:
			return
		case tokLBrace:
			depth := 0
			for {
				t := p.next()
				if t.kind == tokEOF {
					return
				}
				if t.kind == tokLBrace {
					depth++
				}
				if t.kind == tokRBrace {
					depth--
					if depth == 0 {
						return
					}
				}
			}
		default:
			p.next()
		}
	}
}
