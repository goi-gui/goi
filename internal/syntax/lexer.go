package syntax

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokString
	tokNumber
	tokColor
	tokLBrace
	tokRBrace
	tokColon
	tokComma
	tokSemicolon
	tokBool
	tokDot
	tokEllipsis
	tokPlus
	tokMinus
	tokStar
	tokSlash
	tokPercent
	tokLParen
	tokRParen
	tokDollar
	tokAssign
	tokDefine
	tokEqEq
	tokBang
	tokBangEq
	tokLt
	tokLtEq
	tokGt
	tokGtEq
	tokAndAnd
	tokOrOr
	tokQuestion
	tokHash
	tokLBracket
	tokRBracket
	tokError
	// tokRaw is the uninterpreted Go source inside a setup block.
	tokRaw
)

type token struct {
	kind tokenKind
	pos  Pos
	end  Pos
	text string  // identifier text, or the decoded string value
	num  float64 // for tokNumber
	b    bool    // for tokBool
	rgba uint32  // for tokColor
}

type lexer struct {
	src  []byte
	off  int
	toks []token
	diag Diagnostics
	// comments records every comment with its span, so the formatter can put
	// it back where the design wrote it. The parser ignores them.
	comments []Comment
	// depth counts open braces, so a setup keyword inside an element is read as
	// an ordinary identifier rather than a raw block.
	depth int
	// funcBodyOpen/Close mark an inline Go function literal's body, captured as
	// raw source so the .goi lexer never sees its operators.
	funcBodyOpen  int
	funcBodyClose int
	funcBodySet   bool
}

func newLexer(src []byte) *lexer {
	// A .goi file averages close to three bytes per token, so one reservation
	// avoids the repeated slice growth that used to dominate parse allocations.
	// The cap keeps a file that is mostly one long string from reserving a huge
	// token slice it will never fill.
	n := len(src)/3 + 8
	if n > 256<<10 {
		n = 256 << 10
	}
	return &lexer{src: src, toks: make([]token, 0, n)}
}

func (l *lexer) run() ([]token, Diagnostics) {
	for {
		l.skipSpaceAndComments()
		if l.off >= len(l.src) {
			l.emit(token{kind: tokEOF, pos: Pos(l.off), end: Pos(l.off)})
			return l.toks, l.diag
		}
		start := l.off
		c := l.src[l.off]
		switch {
		case c == '{':
			if l.funcBodySet && start == l.funcBodyOpen {
				l.lexFuncBody(start)
				continue
			}
			if l.depth == 0 && l.setupAhead() {
				l.lexSetup(start)
				continue
			}
			l.depth++
			l.off++
			l.emit(token{kind: tokLBrace, pos: Pos(start), end: Pos(l.off)})
		case c == '}':
			if l.depth > 0 {
				l.depth--
			}
			l.off++
			l.emit(token{kind: tokRBrace, pos: Pos(start), end: Pos(l.off)})
		case c == ':' && l.off+1 < len(l.src) && l.src[l.off+1] == '=':
			l.off += 2
			l.emit(token{kind: tokDefine, pos: Pos(start), end: Pos(l.off)})
		case c == ':':
			l.off++
			l.emit(token{kind: tokColon, pos: Pos(start), end: Pos(l.off)})
		case c == '[':
			l.off++
			l.emit(token{kind: tokLBracket, pos: Pos(start), end: Pos(l.off)})
		case c == ']':
			l.off++
			l.emit(token{kind: tokRBracket, pos: Pos(start), end: Pos(l.off)})
		case c == ',':
			l.off++
			l.emit(token{kind: tokComma, pos: Pos(start), end: Pos(l.off)})
		case c == ';':
			l.off++
			l.emit(token{kind: tokSemicolon, pos: Pos(start), end: Pos(l.off)})
		case c == '.':
			l.off++
			if l.off+1 < len(l.src) && l.src[l.off] == '.' && l.src[l.off+1] == '.' {
				l.off += 2
				l.emit(token{kind: tokEllipsis, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			l.emit(token{kind: tokDot, pos: Pos(start), end: Pos(l.off)})
		case c == '=':
			l.off++
			if l.off < len(l.src) && l.src[l.off] == '=' {
				l.off++
				l.emit(token{kind: tokEqEq, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			// A lone '=' is a prop default; a comparison is '=='.
			l.emit(token{kind: tokAssign, pos: Pos(start), end: Pos(l.off)})
		case c == '!':
			// `!"` opens a multi-line string; `!=` is a comparison and a lone
			// `!` is negation.
			if l.off+1 < len(l.src) && l.src[l.off+1] == '"' {
				l.lexMultiline(start)
				continue
			}
			l.off++
			if l.off < len(l.src) && l.src[l.off] == '=' {
				l.off++
				l.emit(token{kind: tokBangEq, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			l.emit(token{kind: tokBang, pos: Pos(start), end: Pos(l.off)})
		case c == '<':
			l.off++
			if l.off < len(l.src) && l.src[l.off] == '=' {
				l.off++
				l.emit(token{kind: tokLtEq, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			l.emit(token{kind: tokLt, pos: Pos(start), end: Pos(l.off)})
		case c == '>':
			l.off++
			if l.off < len(l.src) && l.src[l.off] == '=' {
				l.off++
				l.emit(token{kind: tokGtEq, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			l.emit(token{kind: tokGt, pos: Pos(start), end: Pos(l.off)})
		case c == '&':
			l.off++
			if l.off < len(l.src) && l.src[l.off] == '&' {
				l.off++
				l.emit(token{kind: tokAndAnd, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			l.fail(start, l.off, "unexpected '&'; conjunction is '&&'")
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
		case c == '|':
			l.off++
			if l.off < len(l.src) && l.src[l.off] == '|' {
				l.off++
				l.emit(token{kind: tokOrOr, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			l.fail(start, l.off, "unexpected '|'; disjunction is '||'")
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
		case c == '?':
			l.off++
			l.emit(token{kind: tokQuestion, pos: Pos(start), end: Pos(l.off)})
		case c == '+':
			l.off++
			l.emit(token{kind: tokPlus, pos: Pos(start), end: Pos(l.off)})
		case c == '-':
			// A '-' starts a negative number only where a value is expected;
			// after a value it is the subtraction operator, so `a.width - 1`
			// needs no spacing rule.
			if l.off+1 < len(l.src) && isDigit(l.src[l.off+1]) && !l.endsValue() {
				l.lexNumber(start)
				continue
			}
			l.off++
			l.emit(token{kind: tokMinus, pos: Pos(start), end: Pos(l.off)})
		case c == '*':
			l.off++
			l.emit(token{kind: tokStar, pos: Pos(start), end: Pos(l.off)})
		case c == '/':
			l.off++
			l.emit(token{kind: tokSlash, pos: Pos(start), end: Pos(l.off)})
		case c == '%':
			l.off++
			l.emit(token{kind: tokPercent, pos: Pos(start), end: Pos(l.off)})
		case c == '(':
			l.off++
			l.emit(token{kind: tokLParen, pos: Pos(start), end: Pos(l.off)})
		case c == ')':
			l.off++
			l.emit(token{kind: tokRParen, pos: Pos(start), end: Pos(l.off)})
		case c == '$':
			l.off++
			l.emit(token{kind: tokDollar, pos: Pos(start), end: Pos(l.off)})
		case c == '"':
			l.lexString(start)
		case c == '#':
			// A '# right after '{' may open the old {#if}/{#each} spelling. Only
			// those words are directives: a colour literal such as
			// `conditional { #411f89ff: ... }` starts with a hex digit and must
			// still reach the colour lexer.
			if n := len(l.toks); n > 0 && l.toks[n-1].kind == tokLBrace &&
				(strings.HasPrefix(string(l.src[l.off+1:]), "if") ||
					strings.HasPrefix(string(l.src[l.off+1:]), "each")) {
				l.off++
				l.emit(token{kind: tokHash, pos: Pos(start), end: Pos(l.off)})
				continue
			}
			l.lexColor(start)
		case c >= '0' && c <= '9':
			l.lexNumber(start)
		case c == '_' || isLetter(c):
			if l.funcLiteralAhead(start) {
				// Header tokens still parse normally; the body at funcBodyOpen
				// is captured raw by lexFuncBody.
			}
			l.lexIdent(start)
		default:
			r, size := utf8.DecodeRune(l.src[l.off:])
			l.off += size
			l.fail(start, l.off, "unexpected character "+quoteRune(r))
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
		}
	}
}

func (l *lexer) emit(t token) { l.toks = append(l.toks, t) }

// setupAhead reports whether the previous token is the setup keyword and the
// next body starts here.
func (l *lexer) setupAhead() bool {
	n := len(l.toks)
	return n > 0 && l.toks[n-1].kind == tokIdent && l.toks[n-1].text == "setup"
}

// funcLiteralAhead reports whether the func at start opens a function literal,
// and records the body braces. A func type in a declaration is preceded by a
// name, so the previous-token guard keeps it out.
func (l *lexer) funcLiteralAhead(start int) bool {
	if start+4 > len(l.src) || string(l.src[start:start+4]) != "func" {
		return false
	}
	if n := len(l.toks); n > 0 {
		switch l.toks[n-1].kind {
		case tokIdent, tokRParen, tokRBracket, tokRBrace:
			return false
		}
	}
	i := start + 4
	i = skipSpaceNoNewline(l.src, i)
	if i >= len(l.src) || l.src[i] != '(' {
		return false
	}
	close, ok := scanGoParens(l.src, i)
	if !ok {
		return false
	}
	i = skipSpaceNoNewline(l.src, close+1)
	if i < len(l.src) && l.src[i] == '{' {
		return l.setFuncBody(i)
	}
	next, ok := skipTypeNoNewline(l.src, i)
	if !ok {
		return false
	}
	i = skipSpaceNoNewline(l.src, next)
	if i >= len(l.src) || l.src[i] != '{' {
		return false
	}
	return l.setFuncBody(i)
}

func (l *lexer) setFuncBody(open int) bool {
	save := l.off
	l.off = open + 1
	end, ok := l.scanSetupBody()
	l.off = save
	if !ok {
		return false
	}
	l.funcBodyOpen, l.funcBodyClose, l.funcBodySet = open, end, true
	return true
}

// lexFuncBody emits the literal body as one raw token, then its closing brace.
func (l *lexer) lexFuncBody(open int) {
	l.off++ // '{'
	l.emit(token{kind: tokLBrace, pos: Pos(open), end: Pos(l.off)})
	start := l.off
	l.off = l.funcBodyClose
	l.emit(token{kind: tokRaw, pos: Pos(start), end: Pos(l.funcBodyClose), text: string(l.src[start:l.funcBodyClose])})
	l.off++ // the closing '}'
	l.emit(token{kind: tokRBrace, pos: Pos(l.funcBodyClose), end: Pos(l.off)})
	l.funcBodySet = false
}

func skipSpaceNoNewline(src []byte, i int) int {
	for i < len(src) && (src[i] == ' ' || src[i] == '\t' || src[i] == '\r') {
		i++
	}
	return i
}

// scanGoParens finds the ')' matching the '(' at i, skipping strings, runes,
// raw strings and comments.
func scanGoParens(src []byte, i int) (int, bool) {
	depth := 0
	for i < len(src) {
		switch src[i] {
		case '(':
			depth++
			i++
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
			i++
		case '"', '\'':
			q := src[i]
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == q || src[i] == '\n' {
					i++
					break
				}
				i++
			}
		case '`':
			i++
			for i < len(src) && src[i] != '`' {
				i++
			}
			if i < len(src) {
				i++
			}
		case '/':
			if i+1 < len(src) && src[i+1] == '/' {
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				continue
			}
			if i+1 < len(src) && src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				if i+1 < len(src) {
					i += 2
				}
				continue
			}
			i++
		default:
			i++
		}
	}
	return 0, false
}

// skipTypeNoNewline skips a .goi type on the same line, so a function literal's
// optional result can be told from the next declaration.
func skipTypeNoNewline(src []byte, i int) (int, bool) {
	i = skipSpaceNoNewline(src, i)
	if i >= len(src) {
		return 0, false
	}
	if src[i] == '[' {
		j := skipSpaceNoNewline(src, i+1)
		if j >= len(src) || src[j] != ']' {
			return 0, false
		}
		return skipTypeNoNewline(src, j+1)
	}
	if !isLetter(src[i]) && src[i] != '_' {
		return 0, false
	}
	start := i
	for i < len(src) && (isLetter(src[i]) || isDigit(src[i]) || src[i] == '_') {
		i++
	}
	name := string(src[start:i])
	if name == "map" {
		j := skipSpaceNoNewline(src, i)
		if j >= len(src) || src[j] != '[' {
			return 0, false
		}
		j = skipSpaceNoNewline(src, j+1)
		// key type
		k, ok := skipTypeNoNewline(src, j)
		if !ok {
			return 0, false
		}
		k = skipSpaceNoNewline(src, k)
		if k >= len(src) || src[k] != ']' {
			return 0, false
		}
		return skipTypeNoNewline(src, k+1)
	}
	if name == "func" {
		j := skipSpaceNoNewline(src, i)
		if j >= len(src) || src[j] != '(' {
			return 0, false
		}
		end, ok := scanGoParens(src, j)
		if !ok {
			return 0, false
		}
		j = skipSpaceNoNewline(src, end+1)
		if j < len(src) && src[j] == '{' {
			return j, true
		}
		return skipTypeNoNewline(src, j)
	}
	return i, true
}

// lexSetup captures a setup body as raw Go source. The .goi lexer does not know
// Go operators or rune literals, so the body must not be tokenized by it.
func (l *lexer) lexSetup(open int) {
	l.off++ // '{'
	l.emit(token{kind: tokLBrace, pos: Pos(open), end: Pos(l.off)})
	start := l.off
	end, ok := l.scanSetupBody()
	l.emit(token{kind: tokRaw, pos: Pos(start), end: Pos(end), text: string(l.src[start:end])})
	if !ok {
		l.fail(open, len(l.src), "unterminated setup block")
		l.off = len(l.src)
		return
	}
	l.off = end + 1 // the closing '}'
	l.emit(token{kind: tokRBrace, pos: Pos(end), end: Pos(l.off)})
}

// scanSetupBody finds the '}' that closes a setup block, skipping Go strings,
// runes, raw strings and comments. It returns the index of that brace.
func (l *lexer) scanSetupBody() (int, bool) {
	depth := 1
	for i := l.off; i < len(l.src); {
		switch l.src[i] {
		case '{':
			depth++
			i++
		case '}':
			depth--
			if depth == 0 {
				return i, true
			}
			i++
		case '"', '\'':
			q := l.src[i]
			i++
			for i < len(l.src) {
				if l.src[i] == '\\' {
					i += 2
					continue
				}
				if l.src[i] == q || l.src[i] == '\n' {
					i++
					break
				}
				i++
			}
		case '`':
			i++
			for i < len(l.src) && l.src[i] != '`' {
				i++
			}
			if i < len(l.src) {
				i++
			}
		case '/':
			if i+1 < len(l.src) && l.src[i+1] == '/' {
				i += 2
				for i < len(l.src) && l.src[i] != '\n' {
					i++
				}
				continue
			}
			if i+1 < len(l.src) && l.src[i+1] == '*' {
				i += 2
				for i+1 < len(l.src) && !(l.src[i] == '*' && l.src[i+1] == '/') {
					i++
				}
				if i+1 < len(l.src) {
					i += 2
				}
				continue
			}
			i++
		default:
			i++
		}
	}
	return len(l.src), false
}

// endsValue reports whether the last emitted token can end a value, which makes
// a following '-' a subtraction rather than a negative sign.
func (l *lexer) endsValue() bool {
	if len(l.toks) == 0 {
		return false
	}
	switch l.toks[len(l.toks)-1].kind {
	case tokNumber, tokIdent, tokBool, tokString, tokColor, tokPercent, tokRParen, tokRBracket, tokRBrace:
		return true
	}
	return false
}

func (l *lexer) fail(start, end int, msg string) {
	l.diag = append(l.diag, Diagnostic{Pos: Pos(start), End: Pos(end), Message: msg})
}

func (l *lexer) skipSpaceAndComments() {
	for l.off < len(l.src) {
		c := l.src[l.off]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			l.off++
		case c == '/' && l.off+1 < len(l.src) && l.src[l.off+1] == '/':
			start := l.off
			for l.off < len(l.src) && l.src[l.off] != '\n' {
				l.off++
			}
			l.comments = append(l.comments, Comment{At: Pos(start), End: Pos(l.off), Text: string(l.src[start:l.off])})
		case c == '/' && l.off+1 < len(l.src) && l.src[l.off+1] == '*':
			start := l.off
			l.off += 2
			for l.off+1 < len(l.src) && !(l.src[l.off] == '*' && l.src[l.off+1] == '/') {
				l.off++
			}
			if l.off+1 >= len(l.src) {
				l.off = len(l.src)
				l.fail(start, l.off, "unterminated block comment")
				return
			}
			l.off += 2
			l.comments = append(l.comments, Comment{
				At: Pos(start), End: Pos(l.off),
				Text: string(l.src[start:l.off]), Block: true,
			})
		default:
			return
		}
	}
}

func (l *lexer) lexIdent(start int) {
	for l.off < len(l.src) && (l.src[l.off] == '_' || isLetter(l.src[l.off]) || isDigit(l.src[l.off])) {
		l.off++
	}
	text := string(l.src[start:l.off])
	if text == "true" || text == "false" {
		l.emit(token{kind: tokBool, pos: Pos(start), end: Pos(l.off), b: text == "true", text: text})
		return
	}
	l.emit(token{kind: tokIdent, pos: Pos(start), end: Pos(l.off), text: text})
}

func (l *lexer) lexNumber(start int) {
	if l.src[l.off] == '-' {
		l.off++
		if l.off >= len(l.src) || !isDigit(l.src[l.off]) {
			l.fail(start, l.off, "expected a digit after '-'")
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
			return
		}
	}
	for l.off < len(l.src) && isDigit(l.src[l.off]) {
		l.off++
	}
	if l.off < len(l.src) && l.src[l.off] == '.' {
		l.off++
		if l.off >= len(l.src) || !isDigit(l.src[l.off]) {
			l.fail(start, l.off, "expected a digit after '.'")
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
			return
		}
		for l.off < len(l.src) && isDigit(l.src[l.off]) {
			l.off++
		}
	}
	text := string(l.src[start:l.off])
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		l.fail(start, l.off, "invalid number "+text)
		l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
		return
	}
	l.emit(token{kind: tokNumber, pos: Pos(start), end: Pos(l.off), num: f, text: text})
}

// lexMultiline reads `!"…"!`, a string that spans lines. The text is kept as
// written, except for the indentation of the block: the whitespace that starts
// the line the closing `"!` sits on is removed from every line after the first,
// so a design indents the whole block once and the value comes out flush. No
// escape is interpreted, because the point of the form is to hold a document.
func (l *lexer) lexMultiline(start int) {
	l.off += 2 // !"
	content := l.off
	lineStart := content
	for {
		if l.off >= len(l.src) {
			l.fail(start, l.off, `unterminated multi-line string: close it with "!`)
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
			return
		}
		c := l.src[l.off]
		if c == '"' && l.off+1 < len(l.src) && l.src[l.off+1] == '!' {
			raw := string(l.src[content:l.off])
			base := leadingSpace(string(l.src[lineStart:l.off]))
			l.off += 2
			l.emit(token{kind: tokString, pos: Pos(start), end: Pos(l.off), text: dedentBlock(raw, base)})
			return
		}
		if c == '\n' {
			l.off++
			lineStart = l.off
			continue
		}
		l.off++
	}
}

// leadingSpace is the run of spaces and tabs at the start of s.
func leadingSpace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

// dedentBlock removes base from the start of every line but the first, as far
// as the line actually starts with it: a line indented further keeps the extra
// indentation, which is how a nested markdown list survives.
func dedentBlock(raw, base string) string {
	if base == "" || !strings.Contains(raw, "\n") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	for i := 1; i < len(lines); i++ {
		j := 0
		for j < len(base) && j < len(lines[i]) && lines[i][j] == base[j] {
			j++
		}
		lines[i] = lines[i][j:]
	}
	return strings.Join(lines, "\n")
}

func (l *lexer) lexString(start int) {
	l.off++ // opening quote
	var b strings.Builder
	for {
		if l.off >= len(l.src) {
			l.fail(start, l.off, "unterminated string")
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
			return
		}
		c := l.src[l.off]
		if c == '"' {
			l.off++
			l.emit(token{kind: tokString, pos: Pos(start), end: Pos(l.off), text: b.String()})
			return
		}
		if c != '\\' {
			if c == '\n' {
				l.fail(start, l.off, "unterminated string")
				l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
				return
			}
			r, size := utf8.DecodeRune(l.src[l.off:])
			b.WriteRune(r)
			l.off += size
			continue
		}
		// Escape sequence.
		if l.off+1 >= len(l.src) {
			l.fail(start, l.off+1, "unterminated escape sequence")
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off + 1)})
			l.off = len(l.src)
			return
		}
		esc := l.src[l.off+1]
		l.off += 2
		switch esc {
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case '/':
			b.WriteByte('/')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'u':
			r, ok := l.hex4()
			if !ok {
				l.fail(start, l.off, "invalid \\u escape: expected 4 hex digits")
				l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
				return
			}
			b.WriteRune(r)
		default:
			l.fail(start, l.off, "invalid escape sequence \\"+string(esc))
			l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
			return
		}
	}
}

// hex4 reads 4 hex digits after \u, joining a surrogate pair when present.
func (l *lexer) hex4() (rune, bool) {
	if l.off+4 > len(l.src) {
		return 0, false
	}
	var r rune
	for i := 0; i < 4; i++ {
		d := hexVal(l.src[l.off+i])
		if d < 0 {
			return 0, false
		}
		r = r*16 + rune(d)
	}
	l.off += 4
	if r >= 0xD800 && r <= 0xDBFF && l.off+6 <= len(l.src) && l.src[l.off] == '\\' && l.src[l.off+1] == 'u' {
		var lo rune
		ok := true
		for i := 0; i < 4; i++ {
			d := hexVal(l.src[l.off+2+i])
			if d < 0 {
				ok = false
				break
			}
			lo = lo*16 + rune(d)
		}
		if ok && lo >= 0xDC00 && lo <= 0xDFFF {
			l.off += 6
			return 0x10000 + (r-0xD800)<<10 + (lo - 0xDC00), true
		}
	}
	if r >= 0xD800 && r <= 0xDFFF {
		return 0xFFFD, true // lone surrogate: replacement char, not a parse error
	}
	return r, true
}

func (l *lexer) lexColor(start int) {
	l.off++ // '#'
	hexStart := l.off
	for l.off < len(l.src) && hexVal(l.src[l.off]) >= 0 {
		l.off++
	}
	n := l.off - hexStart
	var rgba uint32
	switch n {
	case 3:
		var r, g, b uint32
		for i, p := range []*uint32{&r, &g, &b} {
			d := uint32(hexVal(l.src[hexStart+i]))
			*p = d*16 + d
		}
		rgba = r<<24 | g<<16 | b<<8 | 0xFF
	case 6, 8:
		rgba = 0
		for i := 0; i < n; i++ {
			rgba = rgba<<4 | uint32(hexVal(l.src[hexStart+i]))
		}
		if n == 6 {
			rgba = rgba<<8 | 0xFF
		}
	default:
		l.fail(start, l.off, "color must be #rgb, #rrggbb or #rrggbbaa")
		l.emit(token{kind: tokError, pos: Pos(start), end: Pos(l.off)})
		return
	}
	l.emit(token{kind: tokColor, pos: Pos(start), end: Pos(l.off), rgba: rgba})
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func quoteRune(r rune) string {
	if unicode.IsPrint(r) {
		return "'" + string(r) + "'"
	}
	return "U+" + strings.ToUpper(hexString(uint32(r)))
}

func hexString(v uint32) string {
	const digits = "0123456789abcdef"
	if v == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v&0xF]
		v >>= 4
	}
	return string(buf[i:])
}
