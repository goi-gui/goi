package goifmt

import (
	"fmt"
	"go/format"
	"math"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/syntax"
)

// Precedence levels, matching the parser: a child needs parentheses only when
// it binds more loosely than its parent.
const (
	precTernary = iota + 1
	precOr
	precAnd
	precEquality
	precCompare
	precSum
	precTerm
	precUnary
	precPrimary
)

// printValue writes a value back as source.
func printValue(v syntax.Value) string {
	return printPrec(v, precTernary)
}

// printProperty prints a property value, keeping the friendly spellings the
// parser accepts: a fontWeight keyword and a decoration's bare keywords. The
// formatter must not turn `bold` into 700 or add quotes around `underline`,
// because the next read would be a different file. depth is the property's own
// indentation, so a multi-line value block lines up with the file.
func printProperty(name string, v syntax.Value, depth, valueCol int) string {
	switch m := v.(type) {
	case *syntax.FuncLit:
		return printFuncLit(m, depth)
	case *syntax.Map:
		return printResponsive(m, depth)
	case *syntax.Modifier:
		return printModifier(m, depth)
	case *syntax.Effect:
		return printEffect(m, depth)
	case *syntax.String:
		// A string with a line break goes back out in the form it was written
		// in: one line per source line, indented under the property. Text that
		// itself contains the closing delimiter stays quoted: rewriting it as a
		// block would end it early and leave the file unparseable.
		if strings.Contains(m.Val, "\n") && !strings.Contains(m.Val, "\"!") {
			return printMultiline(m.Val, depth, valueCol)
		}
		if csscolor.IsGradient(m.Val) {
			return m.Val
		}
	}
	switch name {
	case "fontWeight", "subtitleFontWeight":
		if n, ok := v.(*syntax.Number); ok {
			switch n.Val {
			case 400:
				return "normal"
			case 700:
				return "bold"
			case syntax.FontWeightBolder:
				return "bolder"
			case syntax.FontWeightLighter:
				return "lighter"
			}
		}
	case "decoration":
		if s, ok := v.(*syntax.String); ok && isDecorationText(s.Val) {
			return s.Val
		}
	}
	return printValue(v)
}

// printMultiline writes a string that spans lines as `!"…"!`, one line per
// source line. Every line but the first is indented to the column the first
// line's text starts at — the property's own line, after `name: !"` — so the
// whole block reads as one column instead of hanging left of its first word.
// The closing delimiter rides on the last line, so reading the file back strips
// exactly the indentation this added. A blank line is written blank, except the
// last one: it carries the indentation the reader needs to find the block's base.
func printMultiline(val string, depth, valueCol int) string {
	// +2 for the `!"` the first line's text starts behind.
	pad := strings.Repeat("\t", depth) + strings.Repeat(" ", valueCol+2)
	lines := strings.Split(val, "\n")
	var b strings.Builder
	b.WriteString(`!"`)
	b.WriteString(lines[0])
	for i, line := range lines[1:] {
		b.WriteString("\n")
		if line == "" && i < len(lines)-2 {
			continue // a blank line inside the block stays blank
		}
		b.WriteString(pad)
		b.WriteString(line)
	}
	b.WriteString(`"!`)
	return b.String()
}

// printResponsive writes the old brace map in the modifier spelling, one entry
// per line: `responsive {` reads as a word, and the rows keep a long breakpoint
// list from running past the margin.
func printResponsive(m *syntax.Map, depth int) string {
	if len(m.Entries) == 0 {
		return "responsive {}"
	}
	pad := strings.Repeat("\t", depth+1)
	var b strings.Builder
	b.WriteString("responsive {\n")
	for _, e := range m.Entries {
		b.WriteString(pad + e.Key + ": " + printEntryValue(e.Value, depth+1) + "\n")
	}
	b.WriteString(strings.Repeat("\t", depth) + "}")
	return b.String()
}

// printModifier writes a responsive or conditional block, one entry per line.
func printModifier(m *syntax.Modifier, depth int) string {
	if len(m.Entries) == 0 {
		return m.Form.String() + " {}"
	}
	pad := strings.Repeat("\t", depth+1)
	var b strings.Builder
	b.WriteString(m.Form.String() + " {\n")
	for _, e := range m.Entries {
		b.WriteString(pad)
		if m.Form == syntax.ModifierConditional && e.Cond != nil {
			b.WriteString(printValue(e.Cond) + ": " + printEntryValue(e.Value, depth+1))
		} else {
			b.WriteString(e.Key + ": " + printEntryValue(e.Value, depth+1))
		}
		b.WriteString("\n")
	}
	b.WriteString(strings.Repeat("\t", depth) + "}")
	return b.String()
}

// printEntryValue keeps a nested modifier block readable: the opening brace
// stays on the entry line, the entries below it are indented one more level.
func printEntryValue(v syntax.Value, depth int) string {
	switch x := v.(type) {
	case *syntax.Modifier:
		return printModifier(x, depth)
	case *syntax.Map:
		return printResponsive(x, depth)
	case *syntax.Effect:
		return printEffect(x, depth)
	case *syntax.FuncLit:
		return printFuncLit(x, depth)
	}
	return printValue(v)
}

// printEffect writes `fade {\n\tdelay: 200ms\n}` with the entries one level
// under the property, the same shape a state block takes.
func printEffect(e *syntax.Effect, depth int) string {
	if e.Name == "none" || len(e.Entries) == 0 {
		if e.Name == "none" {
			return "none"
		}
		return e.Name + " {}"
	}
	pad := strings.Repeat("\t", depth+1)
	var b strings.Builder
	b.WriteString(e.Name + " {")
	for _, en := range e.Entries {
		b.WriteString("\n" + pad + en.Key + ": " + printEntryValue(en.Value, depth+1))
	}
	b.WriteString("\n" + strings.Repeat("\t", depth) + "}")
	return b.String()
}

// isDecorationText reports whether a string is only the keywords `decoration`
// writes bare, so printing it unquoted round-trips.
func isDecorationText(s string) bool {
	if s == "" {
		return false
	}
	for _, w := range strings.Fields(s) {
		switch w {
		case "none", "underline", "overline", "line-through":
		default:
			return false
		}
	}
	return true
}

func precOf(v syntax.Value) int {
	switch x := v.(type) {
	case *syntax.Ternary:
		return precTernary
	case *syntax.Binary:
		switch x.Op {
		case "||":
			return precOr
		case "&&":
			return precAnd
		case "==", "!=":
			return precEquality
		case "<", "<=", ">", ">=":
			return precCompare
		case "+", "-":
			return precSum
		}
		return precTerm
	case *syntax.Unary:
		return precUnary
	}
	return precPrimary
}

func printPrec(v syntax.Value, parent int) string {
	s := printInner(v)
	if precOf(v) < parent {
		return "(" + s + ")"
	}
	return s
}

// numberText writes a number without an exponent: a token such as 652664832
// must stay that, not 6.52664832e+08 or 1e-05, which the lexer cannot read
// back. The shortest round-trip digits keep 0.1 as 0.1.
func numberText(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// numberTextPrec is numberText rounded to prec significant digits, which is
// what a converted rotate angle needs: 1.57rad becomes 89.95437deg, not the
// full binary expansion.
func numberTextPrec(v float64, prec int) string {
	if v == 0 {
		return "0"
	}
	exp := int(math.Floor(math.Log10(math.Abs(v))))
	places := prec - 1 - exp
	if places < 0 {
		places = 0
	}
	if places > 100 {
		places = 100
	}
	s := strconv.FormatFloat(v, 'f', places, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	if s == "-0" {
		s = "0"
	}
	return s
}

func printInner(v syntax.Value) string {
	switch x := v.(type) {
	case nil:
		return ""
	case *syntax.String:
		return quote(x.Val)
	case *syntax.Number:
		return numberText(x.Val)
	case *syntax.Bool:
		return strconv.FormatBool(x.Val)
	case *syntax.Color:
		if x.Name != "" {
			s := x.Name
			if x.NameQuoted {
				s = quote(x.Name)
			}
			if x.HasOpacity {
				s += " / " + numberText(x.Opacity)
			}
			return s
		}
		if x.HasOpacity {
			return fmt.Sprintf("#%06x / %s", x.RGBA>>8, numberText(x.Opacity))
		}
		if x.RGBA&0xFF == 0xFF {
			return fmt.Sprintf("#%06x", x.RGBA>>8)
		}
		return fmt.Sprintf("#%08x", x.RGBA)
	case *syntax.Ident:
		return x.Val
	case *syntax.Nil:
		return "nil"
	case *syntax.Percent:
		return numberText(x.Val) + "%"
	case *syntax.Index:
		return printInner(x.Base) + "[" + printInner(x.Key) + "]"
	case *syntax.Ref:
		s := x.ID
		if x.Prop != "" {
			s += "." + x.Prop
		}
		for _, f := range x.Path {
			s += "." + f
		}
		if x.HasAlpha {
			s += " / " + numberText(x.Alpha)
		}
		return s
	case *syntax.SlotRef:
		return x.Name
	case *syntax.FuncLit:
		return printFuncLit(x, 0)
	case *syntax.Effect:
		return printEffect(x, 0)
	case *syntax.Call:
		parts := make([]string, len(x.Args))
		for i, a := range x.Args {
			parts[i] = printPrec(a, precTernary)
		}
		name := x.Name
		if name == "" && x.Callee != nil {
			name = printInner(x.Callee)
		}
		return name + "(" + strings.Join(parts, ", ") + ")"
	case *syntax.List:
		parts := make([]string, len(x.Items))
		for i, it := range x.Items {
			parts[i] = printValue(it)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *syntax.Map:
		if len(x.Entries) == 0 {
			return "{}"
		}
		parts := make([]string, len(x.Entries))
		for i, e := range x.Entries {
			parts[i] = e.Key + ": " + printPrec(e.Value, precTernary)
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	case *syntax.Modifier:
		parts := make([]string, len(x.Entries))
		for i, e := range x.Entries {
			if x.Form == syntax.ModifierConditional && e.Cond != nil {
				parts[i] = printValue(e.Cond) + ": " + printValue(e.Value)
			} else {
				parts[i] = e.Key + ": " + printValue(e.Value)
			}
		}
		return x.Form.String() + " { " + strings.Join(parts, ", ") + " }"
	case *syntax.Binary:
		prec := precOf(x)
		// A same-precedence right operand of a left-associative operator needs
		// parentheses; `a - (b - c)` is not `a - b - c`.
		right := printPrec(x.Right, prec+1)
		return printPrec(x.Left, prec) + " " + x.Op + " " + right
	case *syntax.Unary:
		return x.Op + printPrec(x.X, precUnary)
	case *syntax.Ternary:
		return printPrec(x.Cond, precOr) + " ? " + printPrec(x.Then, precTernary) + " : " + printPrec(x.Else, precTernary)
	case *syntax.ThemeTransition:
		if x.Name == "" || x.Name == "none" {
			return "none"
		}
		return x.Name + " " + x.Duration.String()
	case *syntax.Duration:
		if x.Val == 0 {
			return "0"
		}
		return x.Val.String()
	case *syntax.Transition:
		if len(x.Entries) == 0 {
			return "none"
		}
		parts := make([]string, len(x.Entries))
		for i, e := range x.Entries {
			parts[i] = transitionEntryText(e)
		}
		return strings.Join(parts, ", ")
	case *syntax.Scale:
		if x.X == 1 && x.Y == 1 && x.Z == 1 {
			return "none"
		}
		num := numberText
		if x.Z != 1 {
			return num(x.X) + " " + num(x.Y) + " " + num(x.Z)
		}
		if x.X == x.Y {
			return num(x.X)
		}
		return num(x.X) + " " + num(x.Y)
	case *syntax.Rotate:
		// The angle is degrees, so a turn or rad becomes the equivalent degree
		// value. Seven significant digits is as fine as the radians the painter
		// stores can resolve, and it keeps `1.57rad` from becoming
		// `89.95437383553926deg`.
		num := func(v float64) string { return numberTextPrec(v, 7) }
		if x.Axis == "" && x.Vector == [3]float64{} && x.Angle == 0 {
			return "none"
		}
		parts := make([]string, 0, 5)
		if x.Axis != "" {
			parts = append(parts, x.Axis)
		} else if x.Vector != [3]float64{} {
			for _, v := range x.Vector {
				parts = append(parts, num(v))
			}
		}
		parts = append(parts, num(x.Angle)+"deg")
		return strings.Join(parts, " ")
	case *syntax.Shadow:
		if len(x.Layers) == 0 {
			return "none"
		}
		parts := make([]string, len(x.Layers))
		for i, l := range x.Layers {
			parts[i] = printShadowLayer(l)
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

// quote writes a Go double-quoted string literal.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// printShadowLayer writes one shadow the way CSS writes it, omitting the parts
// the design left out.
func printShadowLayer(l syntax.ShadowLayer) string {
	num := numberText
	parts := []string{num(l.X), num(l.Y)}
	if l.Blur != 0 || l.Spread != 0 {
		parts = append(parts, num(l.Blur))
		if l.Spread != 0 {
			parts = append(parts, num(l.Spread))
		}
	}
	if l.Color != nil {
		parts = append(parts, printInner(l.Color))
	}
	if l.Inset {
		parts = append(parts, "inset")
	}
	return strings.Join(parts, " ")
}

// transitionEntryText writes one transition entry, omitting the optional
// timing function and delay when the design left them out.
func transitionEntryText(e syntax.TransitionEntry) string {
	s := e.Property + " " + e.Duration.String()
	if e.Timing != "" {
		s += " " + e.Timing
	}
	if e.Delay != 0 {
		s += " " + e.Delay.String()
	}
	return s
}

// printFuncLit writes an inline function: the signature stays on the property
// line, the body is gofmt-formatted and indented one level, and the closing
// brace returns to the property's column.
func printFuncLit(l *syntax.FuncLit, depth int) string {
	if l == nil {
		return "func() {}"
	}
	sig := funcLitSignature(l)
	body := formatInlineBody(l.Body)
	if body == "" {
		return sig + " {}"
	}
	pad := strings.Repeat("\t", depth+1)
	close := strings.Repeat("\t", depth)
	var b strings.Builder
	b.WriteString(sig)
	b.WriteString(" {\n")
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(pad)
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString(close)
	b.WriteString("}")
	return b.String()
}

// funcLitSignature writes the parameter list and result of an inline function.
func funcLitSignature(l *syntax.FuncLit) string {
	parts := make([]string, len(l.Params))
	for i, p := range l.Params {
		name := p.Name
		if name == "" {
			name = "_"
		}
		parts[i] = name + " " + p.Type.String()
	}
	sig := "func(" + strings.Join(parts, ", ") + ")"
	if l.Result != nil {
		sig += " " + l.Result.String()
	}
	return sig
}

// formatInlineBody formats a raw Go body with gofmt. A body with a syntax error
// is left as written, so goifmt never destroys a half-typed handler.
func formatInlineBody(code string) string {
	body := dedent(code)
	if body == "" {
		return ""
	}
	out, err := format.Source([]byte("package p\n\nfunc goiInline() {\n" + body + "\n}\n"))
	if err != nil {
		return strings.Trim(dedent(code), "\n")
	}
	text := string(out)
	open := strings.IndexByte(text, '{')
	close := strings.LastIndexByte(text, '}')
	if open < 0 || close <= open {
		return body
	}
	return strings.TrimSpace(dedent(text[open+1 : close]))
}

// dedent removes the common indentation gofmt preserved from a body written at
// the property's own depth, so the printer can indent it once.
func dedent(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			lines[i] = ""
		}
	}
	min := -1
	for _, line := range lines {
		if line == "" {
			continue
		}
		n := 0
		for n < len(line) && (line[n] == '\t' || line[n] == ' ') {
			n++
		}
		if min < 0 || n < min {
			min = n
		}
	}
	if min > 0 {
		for i, line := range lines {
			if len(line) >= min {
				lines[i] = line[min:]
			}
		}
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}
