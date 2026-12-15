package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/goi-gui/goi/internal/tree"
)

// codeIndentUnit is the indentation one level adds in an editable Code block.
const codeIndentUnit = "    "

func codeIndentFor(code *tree.Code) string {
	tabs := int(code.TabSize.Get())
	if tabs < 1 {
		tabs = 4
	}
	if code.InsertSpaces.Get() {
		return strings.Repeat(" ", tabs)
	}
	return "\t"
}

func codeOpenCloser(r rune) (rune, bool) {
	switch r {
	case '(':
		return ')', true
	case '[':
		return ']', true
	case '{':
		return '}', true
	case '"':
		return '"', true
	case '\'':
		return '\'', true
	case '`':
		return '`', true
	}
	return 0, false
}

func codeCloserOf(open rune) (rune, bool) {
	switch open {
	case '(':
		return ')', true
	case '[':
		return ']', true
	case '{':
		return '}', true
	case '"', '\'', '`':
		return open, true
	}
	return 0, false
}

// codeNewlineInsert computes auto-indent for Enter: the new line copies the
// current line's leading whitespace, adds one unit after an opening bracket or
// colon, and splits a pair when the caret sits between matching brackets.
func codeNewlineInsert(s string, pos int, unit string) (string, int) {
	lineStart := strings.LastIndexByte(s[:pos], '\n') + 1
	prefix := s[lineStart:pos]
	indent := prefix[:len(prefix)-len(strings.TrimLeft(prefix, " \t"))]
	trimmed := strings.TrimRight(prefix, " \t")
	extra := ""
	if len(trimmed) > 0 {
		switch trimmed[len(trimmed)-1] {
		case '{', '[', '(', ':':
			extra = unit
		}
	}
	if extra != "" && pos < len(s) {
		switch s[pos] {
		case '}', ']', ')':
			first := "\n" + indent + extra
			second := "\n" + indent
			return first + second, len(first)
		}
	}
	ins := "\n" + indent + extra
	return ins, len(ins)
}

// codePairDelete reports the byte range to remove when Backspace sits between
// a just-inserted pair like ().
func codePairDelete(s string, caret int) (start, end int, ok bool) {
	if caret <= 0 || caret >= len(s) {
		return 0, 0, false
	}
	prev, psize := utf8.DecodeLastRuneInString(s[:caret])
	if psize == 0 {
		return 0, 0, false
	}
	closer, ok := codeCloserOf(prev)
	if !ok {
		return 0, 0, false
	}
	next, nsize := utf8.DecodeRuneInString(s[caret:])
	if next != closer {
		return 0, 0, false
	}
	return caret - psize, caret + nsize, true
}

// insertCodeRune adds auto-closing pairs and skips over a closer the caret is
// already in front of.
func (i *interactor) insertCodeRune(f *tree.Component, s string, a, b int, r rune) bool {
	if a != b {
		return false
	}
	if a < len(s) {
		next, size := utf8.DecodeRuneInString(s[a:])
		if next == r {
			if _, isPair := codeCloserOf(r); isPair || r == ')' || r == ']' || r == '}' {
				f.MoveCaret(a+size, false)
				f.Base().MarkDirty(tree.DirtyPaint)
				i.markDirty()
				return true
			}
		}
	}
	closer, pair := codeOpenCloser(r)
	if !pair {
		return false
	}
	if a < len(s) {
		next, _ := utf8.DecodeRuneInString(s[a:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' {
			return false
		}
	}
	ns := s[:a] + string(r) + string(closer) + s[a:]
	i.applyEdit(f, ns, a+len(string(r)))
	return true
}

func (i *interactor) insertCodeNewline(f *tree.Component) {
	s := f.Text.Get()
	a := clampRune(s, f.Caret)
	b := a
	if x, y, ok := f.Selection(); ok {
		a, b = x, y
	}
	unit := codeIndentUnit
	if code, ok := f.Base().Node().(*tree.Code); ok {
		unit = codeIndentFor(code)
	}
	ins, off := codeNewlineInsert(s, a, unit)
	ns := s[:a] + ins + s[b:]
	i.applyEdit(f, ns, a+off)
}
