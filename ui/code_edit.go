package ui

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

func codeLineBounds(s string, line int) (start, end int, ok bool) {
	if line < 0 {
		return 0, 0, false
	}
	start = 0
	for l := 0; l < line; l++ {
		n := strings.IndexByte(s[start:], '\n')
		if n < 0 {
			return 0, 0, false
		}
		start += n + 1
	}
	end = len(s)
	if n := strings.IndexByte(s[start:], '\n'); n >= 0 {
		end = start + n
	}
	return start, end, true
}

func codeLineCount(s string) int { return strings.Count(s, "\n") + 1 }

// codeCopyLine returns the line under pos, including its trailing newline when
// it has one, for Ctrl+C with no selection.
func codeCopyLine(s string, pos int) string {
	if s == "" {
		return ""
	}
	if pos < 0 {
		pos = 0
	}
	if pos > len(s) {
		pos = len(s)
	}
	start := strings.LastIndexByte(s[:pos], '\n') + 1
	if start >= len(s) {
		return ""
	}
	end := len(s)
	if n := strings.IndexByte(s[start:], '\n'); n >= 0 {
		end = start + n + 1
	}
	return s[start:end]
}

// codeCutLine removes the line under pos and returns its clipboard text, the
// new text and the caret offset for Ctrl+X with no selection.
func codeCutLine(s string, pos int) (line, out string, caret int, ok bool) {
	if s == "" {
		return "", s, 0, false
	}
	if pos < 0 {
		pos = 0
	}
	if pos > len(s) {
		pos = len(s)
	}
	start := strings.LastIndexByte(s[:pos], '\n') + 1
	if start >= len(s) {
		// Caret is on the empty line after a final newline: remove that newline.
		if start > 0 {
			return "", s[:start-1], start - 1, true
		}
		return "", s, 0, false
	}
	end := len(s)
	hasNL := false
	if n := strings.IndexByte(s[start:], '\n'); n >= 0 {
		end = start + n + 1
		hasNL = true
	}
	line = s[start:end]
	cutStart, cutEnd := start, end
	if !hasNL && start > 0 {
		cutStart = start - 1
	}
	out = s[:cutStart] + s[cutEnd:]
	caret = cutStart
	if caret > len(out) {
		caret = len(out)
	}
	return line, out, caret, true
}

func codeCaretLineCol(s string, caret, tabs int) (line, col int) {
	if caret < 0 {
		caret = 0
	}
	if caret > len(s) {
		caret = len(s)
	}
	lineStart := 0
	for i := 0; i < caret; i++ {
		if s[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	expanded := paint.CodeExpandLine(s[lineStart:caret], tabs)
	return line, len([]rune(expanded))
}

func codeCaretOffset(s string, line, col, tabs int) (int, bool) {
	start, end, ok := codeLineBounds(s, line)
	if !ok {
		return 0, false
	}
	raw := s[start:end]
	expanded := paint.CodeExpandLine(raw, tabs)
	runes := []rune(expanded)
	if col < 0 {
		col = 0
	}
	if col > len(runes) {
		col = len(runes)
	}
	display := len(string(runes[:col]))
	return start + paint.CodeRawIndex(raw, display, tabs), true
}

func uniqueCaretPositions(primary int, extras []int, n int) []int {
	raw := append([]int{primary}, extras...)
	sort.Ints(raw)
	out := make([]int, 0, len(raw))
	for _, p := range raw {
		if p < 0 {
			p = 0
		}
		if p > n {
			p = n
		}
		if len(out) == 0 || out[len(out)-1] != p {
			out = append(out, p)
		}
	}
	return out
}

func (i *interactor) addCodeCursorVertical(f *tree.Component, code *tree.Code, dir int) {
	s := f.Text.Get()
	tabs := paint.CodeTabSize(f)
	line, col := codeCaretLineCol(s, f.Caret, tabs)
	next := line + dir
	if next < 0 || next >= codeLineCount(s) {
		return
	}
	off, ok := codeCaretOffset(s, next, col, tabs)
	if !ok {
		return
	}
	seen := map[int]bool{off: true}
	var extras []int
	for _, p := range append([]int{f.Caret}, code.ExtraCarets...) {
		if p != f.Caret && p == off || seen[p] {
			continue
		}
		if p == f.Caret && p == off {
			continue
		}
		seen[p] = true
		extras = append(extras, p)
	}
	code.ExtraCarets = extras
	code.BoxSelect = false
	f.MoveCaret(off, false)
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
}

func (i *interactor) extendCodeBox(f *tree.Component, code *tree.Code, k tree.Key) bool {
	s := f.Text.Get()
	tabs := paint.CodeTabSize(f)
	lines := codeLineCount(s)
	if !code.BoxSelect {
		line, col := codeCaretLineCol(s, f.Caret, tabs)
		code.BoxSelect = true
		code.BoxAnchorLine, code.BoxAnchorCol = line, col
		code.BoxCaretLine, code.BoxCaretCol = line, col
	}
	switch k {
	case tree.KeyUp:
		if code.BoxCaretLine > 0 {
			code.BoxCaretLine--
		}
	case tree.KeyDown:
		if code.BoxCaretLine < lines-1 {
			code.BoxCaretLine++
		}
	case tree.KeyLeft:
		if code.BoxCaretCol > 0 {
			code.BoxCaretCol--
		}
	case tree.KeyRight:
		code.BoxCaretCol++
	default:
		return false
	}
	code.ExtraCarets = nil
	if off, ok := codeCaretOffset(s, code.BoxCaretLine, code.BoxCaretCol, tabs); ok {
		f.Caret = off
		f.SelAnchor = -1
		f.ResetCaretBlink()
		code.CaretChange.Emit(off)
	}
	f.ScrollFree = false
	f.Base().MarkDirty(tree.DirtyPaint)
	i.markDirty()
	return true
}

func (i *interactor) insertCodeMulti(f *tree.Component, code *tree.Code, s, text string) bool {
	if text == "" || len(code.ExtraCarets) == 0 {
		return false
	}
	positions := uniqueCaretPositions(f.Caret, code.ExtraCarets, len(s))
	if len(positions) <= 1 {
		return false
	}
	var b strings.Builder
	last := 0
	newFor := make(map[int]int, len(positions))
	for _, p := range positions {
		b.WriteString(s[last:p])
		b.WriteString(text)
		newFor[p] = b.Len()
		last = p
	}
	b.WriteString(s[last:])
	primary, ok := newFor[f.Caret]
	if !ok {
		primary = minInt(f.Caret, b.Len())
	}
	var extras []int
	for _, p := range positions {
		if p == f.Caret {
			continue
		}
		if np, ok := newFor[p]; ok {
			extras = append(extras, np)
		}
	}
	code.BoxSelect = false
	code.ExtraCarets = extras
	i.applyEdit(f, b.String(), primary)
	return true
}

func (i *interactor) deleteCodeMulti(f *tree.Component, code *tree.Code, s string, before bool) bool {
	if len(code.ExtraCarets) == 0 {
		return false
	}
	positions := uniqueCaretPositions(f.Caret, code.ExtraCarets, len(s))
	type delRange struct{ a, b int }
	var ranges []delRange
	for _, p := range positions {
		if before {
			if p <= 0 {
				continue
			}
			ranges = append(ranges, delRange{prevRune(s, p), p})
		} else {
			if p >= len(s) {
				continue
			}
			ranges = append(ranges, delRange{p, nextRune(s, p)})
		}
	}
	if len(ranges) == 0 {
		code.ExtraCarets = nil
		return true
	}
	sort.Slice(ranges, func(a, b int) bool { return ranges[a].a < ranges[b].a })
	merged := ranges[:0]
	for _, r := range ranges {
		if len(merged) > 0 && r.a <= merged[len(merged)-1].b {
			if r.b > merged[len(merged)-1].b {
				merged[len(merged)-1].b = r.b
			}
			continue
		}
		merged = append(merged, r)
	}
	var b strings.Builder
	last := 0
	for _, r := range merged {
		if r.a < last {
			continue
		}
		b.WriteString(s[last:r.a])
		last = r.b
	}
	b.WriteString(s[last:])
	mapPos := func(c int) int {
		removed := 0
		for _, r := range merged {
			if r.b <= c {
				if r.b == c && before {
					return r.a - removed
				}
				removed += r.b - r.a
				continue
			}
			if r.a <= c && c < r.b {
				return r.a - removed
			}
			break
		}
		return c - removed
	}
	primary := mapPos(f.Caret)
	var extras []int
	seen := map[int]bool{primary: true}
	for _, p := range positions {
		if p == f.Caret {
			continue
		}
		np := mapPos(p)
		if !seen[np] {
			seen[np] = true
			extras = append(extras, np)
		}
	}
	code.BoxSelect = false
	code.ExtraCarets = extras
	i.applyEdit(f, b.String(), primary)
	return true
}

func (i *interactor) editCodeBox(f *tree.Component, code *tree.Code, s, text string, before, after bool) bool {
	if !code.BoxSelect || (text == "" && !before && !after) {
		return false
	}
	tabs := paint.CodeTabSize(f)
	aLine, bLine := code.BoxAnchorLine, code.BoxCaretLine
	if aLine > bLine {
		aLine, bLine = bLine, aLine
	}
	aCol, bCol := code.BoxAnchorCol, code.BoxCaretCol
	if aCol > bCol {
		aCol, bCol = bCol, aCol
	}
	lines := codeLineCount(s)
	if aLine < 0 {
		aLine = 0
	}
	if bLine >= lines {
		bLine = lines - 1
	}
	type boxRange struct {
		start, end int
		row        int
		insert     string
	}
	var ranges []boxRange
	for row := aLine; row <= bLine; row++ {
		lineStart, lineEnd, ok := codeLineBounds(s, row)
		if !ok {
			continue
		}
		if aCol < bCol {
			posA, _ := codeCaretOffset(s, row, aCol, tabs)
			posB, _ := codeCaretOffset(s, row, bCol, tabs)
			if posA < lineStart {
				posA = lineStart
			}
			if posB > lineEnd {
				posB = lineEnd
			}
			if posA > posB {
				posA = posB
			}
			ins := text
			if before || after {
				ins = ""
			}
			ranges = append(ranges, boxRange{posA, posB, row, ins})
			continue
		}
		pos, _ := codeCaretOffset(s, row, aCol, tabs)
		if pos < lineStart {
			pos = lineStart
		}
		if pos > lineEnd {
			pos = lineEnd
		}
		switch {
		case text != "":
			ranges = append(ranges, boxRange{pos, pos, row, text})
		case before:
			if pos > lineStart {
				p := prevRune(s, pos)
				if p < lineStart {
					p = lineStart
				}
				ranges = append(ranges, boxRange{p, pos, row, ""})
			}
		case after:
			if pos < lineEnd {
				n := nextRune(s, pos)
				if n > lineEnd {
					n = lineEnd
				}
				ranges = append(ranges, boxRange{pos, n, row, ""})
			}
		}
	}
	if len(ranges) == 0 {
		code.BoxSelect = false
		code.ExtraCarets = nil
		f.Base().MarkDirty(tree.DirtyPaint)
		i.markDirty()
		return true
	}
	sort.Slice(ranges, func(a, b int) bool { return ranges[a].start < ranges[b].start })
	var b strings.Builder
	last := 0
	primaryRow := code.BoxCaretLine
	caretOut := -1
	for _, r := range ranges {
		if r.start < last {
			continue
		}
		b.WriteString(s[last:r.start])
		b.WriteString(r.insert)
		if r.row == primaryRow && caretOut < 0 {
			caretOut = b.Len()
		}
		last = r.end
	}
	b.WriteString(s[last:])
	if caretOut < 0 {
		caretOut = minInt(f.Caret, b.Len())
	}
	code.BoxSelect = false
	code.ExtraCarets = nil
	i.applyEdit(f, b.String(), caretOut)
	return true
}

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
	if code, ok := f.Base().Node().(*tree.Code); ok {
		if code.BoxSelect && i.editCodeBox(f, code, s, "\n", false, false) {
			return
		}
		if len(code.ExtraCarets) > 0 && a == b && i.insertCodeMulti(f, code, s, "\n") {
			return
		}
	}
	unit := codeIndentUnit
	if code, ok := f.Base().Node().(*tree.Code); ok {
		unit = codeIndentFor(code)
	}
	ins, off := codeNewlineInsert(s, a, unit)
	ns := s[:a] + ins + s[b:]
	i.applyEdit(f, ns, a+off)
}
