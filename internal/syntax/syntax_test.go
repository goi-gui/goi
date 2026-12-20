package syntax

import (
	"strings"
	"testing"
	"time"
)

const validUI = `// a counter
Window {
    id: main
    title: "Counter"   // trailing comment
    width: 480
    height: 320.5

    /* block
       comment */
    Column {
        padding: 16
        spacing: 8

        Text   { id: label  text: "0"  fontSize: 32  color: #222222 }
        Button { id: inc    text: "Increase"  background: #3b82f6  color: #ffffff }
        TextField { id: name  placeholder: "Your name"  width: 240 }
    }
}
`

func TestParseValid(t *testing.T) {
	f, diag := Parse([]byte(validUI))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	if f.Root.Name != "Window" {
		t.Fatalf("root = %q", f.Root.Name)
	}
	if got := f.Root.Prop("title").Value.(*String).Val; got != "Counter" {
		t.Fatalf("title = %q", got)
	}
	if got := f.Root.Prop("height").Value.(*Number).Val; got != 320.5 {
		t.Fatalf("height = %v", got)
	}
	children := f.Root.Children()
	if len(children) != 1 || children[0].Name != "Column" {
		t.Fatalf("children = %v", children)
	}
	col := children[0]
	if len(col.Children()) != 3 {
		t.Fatalf("column children = %d", len(col.Children()))
	}
	text := col.Children()[0]
	if got := text.Prop("color").Value.(*Color).RGBA; got != 0x222222FF {
		t.Fatalf("color = %08x", got)
	}
}

func TestParseColors(t *testing.T) {
	cases := map[string]uint32{
		"#fff":      0xFFFFFFFF,
		"#f00":      0xFF0000FF,
		"#3b82f6":   0x3B82F6FF,
		"#12345678": 0x12345678,
	}
	for src, want := range cases {
		f, diag := Parse([]byte("A { c: " + src + " }"))
		if !diag.Empty() {
			t.Fatalf("%s: %v", src, diag)
		}
		got := f.Root.Prop("c").Value.(*Color).RGBA
		if got != want {
			t.Errorf("%s = %08x, want %08x", src, got, want)
		}
	}
	// A quoted "#rrggbb" stays a String here; the schema coerces it so that a
	// string literal is never silently reinterpreted by the lexer.
	f, diag := Parse([]byte(`A { c: "#3b82f6" }`))
	if !diag.Empty() {
		t.Fatalf("quoted color: %v", diag)
	}
	if got := f.Root.Prop("c").Value.(*String).Val; got != "#3b82f6" {
		t.Errorf("quoted color = %q", got)
	}
}

func TestParseStringEscapes(t *testing.T) {
	src := `A { s: "q\" b\\ t\t nl\n u\u00e7 emoji\uD83D\uDE00" }`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	want := "q\" b\\ t\t nl\n uç emoji😀"
	if got := f.Root.Prop("s").Value.(*String).Val; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestParseBooleansAndNegative(t *testing.T) {
	f, diag := Parse([]byte("A { a: true b: false c: -12.25 }"))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if !f.Root.Prop("a").Value.(*Bool).Val {
		t.Error("a should be true")
	}
	if f.Root.Prop("b").Value.(*Bool).Val {
		t.Error("b should be false")
	}
	if got := f.Root.Prop("c").Value.(*Number).Val; got != -12.25 {
		t.Errorf("c = %v", got)
	}
}

func TestParseSemicolons(t *testing.T) {
	f, diag := Parse([]byte("A { a: 1; b: 2; }"))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if len(f.Root.Props()) != 2 {
		t.Fatalf("props = %d", len(f.Root.Props()))
	}
}

func TestParseEnumIdent(t *testing.T) {
	f, diag := Parse([]byte("A { align: center }"))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if got := f.Root.Prop("align").Value.(*Ident).Val; got != "center" {
		t.Fatalf("align = %q", got)
	}
}

func TestParseExpressions(t *testing.T) {
	src := `A {
		w: 50%
		x: box.width / 2
		y: (a.width + 16) * 2 - 4
		z: -1
		n: a.width-8
	}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	want := `A
  w = 50%
  x = (box.width / 2)
  y = (((a.width + 16) * 2) - 4)
  z = -1
  n = (a.width - 8)
`
	if got := Dump(f); got != want {
		t.Fatalf("dump mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

func TestParseNestedFieldRef(t *testing.T) {
	src := `store Test {
	device Device
}
type Device struct {
	Name string
	Apps []App
}
type App struct { Name string }
Window {
	Column {
		Text { text: store.Test.device.Name }
		for _, app := range store.Test.device.Apps {
			Text { text: app.Name }
		}
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if got := Dump(f); !strings.Contains(got, "text = store.Test.device.Name") {
		t.Fatalf("dump lost the field path:\n%s", got)
	}
	if _, diag := Parse([]byte(`Window { Text { text: store.Test.device. } }`)); diag.Empty() {
		t.Fatal("a trailing dot was accepted")
	}
}

func TestParseIndexValue(t *testing.T) {
	src := `Window {
	Column {
		for k, v := range store.Test.Names {
			Text { text: formatf("%s %s", k, store.Test.Names[k]) }
		}
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if got := Dump(f); !strings.Contains(got, "store.Test.Names[k]") {
		t.Fatalf("dump lost the index:\n%s", got)
	}
	if _, diag := Parse([]byte(`Window { Text { text: store.Test.Names[k } }`)); diag.Empty() {
		t.Fatal("an unclosed index was accepted")
	}
}

func TestParseExpressionDiagnostics(t *testing.T) {
	for _, src := range []string{
		"A { w: box.width / }",
		"A { w: (1 + 2 }",
		"A { w: box. }",
	} {
		if _, diag := Parse([]byte(src)); diag.Empty() {
			t.Errorf("%s: expected a diagnostic", src)
		}
	}
}

func TestDiagnostics(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string // substring expected in the rendered diagnostics
	}{
		{"missing brace", "Window {", "missing '}'"},
		{"unterminated string", `A { s: "abc }`, "unterminated string"},
		{"unterminated comment", "A { /* x }", "unterminated block comment"},
		{"bad color", "A { c: #12345 }", "color must be"},
		{"bad escape", `A { s: "\q" }`, "invalid escape"},
		{"missing value", "A { s: }", "expected a value"},
		{"missing colon", "A { s \"x\" }", "expected"},
		{"two roots", "A { } B { }", "after the root element"},
		{"lone minus", "A { n: - }", "expected a value"},
		{"no root", "", "expected an element"},
		{"junk char", "A { s: 1 @ }", "unexpected character"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, diag := Parse([]byte(tc.src))
			if diag.Empty() {
				t.Fatalf("expected a diagnostic")
			}
			msg := diag.Error()
			if !strings.Contains(msg, tc.want) {
				t.Fatalf("diagnostics %q do not contain %q", msg, tc.want)
			}
		})
	}
}

func TestDiagnosticPositions(t *testing.T) {
	src := "Window {\n  width: \"x\"\n}\n"
	f, diag := Parse([]byte(src))
	if f == nil || !diag.Empty() {
		t.Fatalf("parse should succeed, diag=%v", diag)
	}
	// Position of the value literal: line 2, col 10.
	at := f.Root.Prop("width").Value.Pos()
	got := diag.Format("x.goi", nil)
	_ = got
	lines := lineStarts([]byte(src))
	line, col := lines.locate(at)
	if line != 2 || col != 10 {
		t.Fatalf("pos = %d:%d, want 2:10", line, col)
	}
}

func TestMultipleDiagnostics(t *testing.T) {
	src := "A {\n  s: \"unterminated\n  c: #zzz\n}\n"
	_, diag := Parse([]byte(src))
	if len(diag) < 2 {
		t.Fatalf("expected at least 2 diagnostics, got %d: %v", len(diag), diag)
	}
}

func TestErrorRecoveryKeepsLaterMembers(t *testing.T) {
	src := "A {\n  a: 1\n  b: @@@\n  c: 3\n}\n"
	f, diag := Parse([]byte(src))
	if diag.Empty() {
		t.Fatal("expected a diagnostic")
	}
	if f == nil {
		t.Fatal("expected a partial AST")
	}
	if f.Root.Prop("c") == nil {
		t.Fatal("recovery lost the property after the error")
	}
}

func TestSuggest(t *testing.T) {
	if got := Suggest("colr", []string{"color", "width"}); got != "color" {
		t.Errorf("suggest = %q", got)
	}
	if got := Suggest("zzzzzz", []string{"color"}); got != "" {
		t.Errorf("suggest unrelated = %q", got)
	}
}

func TestParsePreamble(t *testing.T) {
	f, diag := Parse([]byte(`import Sidebar "./Sidebar.goi"
import Card "parts/Card.goi"
props {
	Title  string
	Accent color
	Count  int
}

Column { Text { text: props.Title } }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if len(f.Imports) != 2 {
		t.Fatalf("imports = %d, want 2", len(f.Imports))
	}
	if f.Imports[0].Path != "./Sidebar.goi" || f.Imports[0].Alias != "Sidebar" {
		t.Fatalf("first import = %+v", f.Imports[0])
	}
	if len(f.Props) != 3 {
		t.Fatalf("props = %d, want 3", len(f.Props))
	}
	if f.Props[0].Name != "Title" || f.Props[0].Type.String() != "string" {
		t.Fatalf("first prop = %+v", f.Props[0])
	}
	if f.Props[2].Type.String() != "int" {
		t.Fatalf("third prop = %+v", f.Props[2])
	}
	// A fragment's root need not be a Window.
	if f.Root.Name != "Column" {
		t.Fatalf("root = %s", f.Root.Name)
	}
	// `props.Title` is an ordinary reference; asset expansion substitutes it.
	ref, ok := f.Root.Children()[0].Prop("text").Value.(*Ref)
	if !ok || ref.ID != "props" || ref.Prop != "Title" {
		t.Fatalf("value = %#v, want a props reference", f.Root.Children()[0].Prop("text").Value)
	}
}

func TestParsePreambleErrors(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"not an alias", `import 123
Window { }`, "expected an alias or a quoted path after import"},
		{"missing path", `import A
Window { }`, "expected a quoted path"},
		{"missing brace", "props Title string\nWindow { }", "expected '{' after props"},
		{"missing type", "props { Title }\nWindow { }", "expected a type"},
		{"bad slice", "props { Rows [] }\nWindow { }", "expected a type"},
		{"dollar with no name in a value", "Window { Text { text: $ } }", "expected a slot name after '$'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, diag := Parse([]byte(tc.src))
			if diag.Empty() {
				t.Fatalf("expected a diagnostic")
			}
			if !strings.Contains(diag[0].Message, tc.want) {
				t.Fatalf("message = %q, want %q", diag[0].Message, tc.want)
			}
		})
	}
}

func TestParseDumpKeepsPreamble(t *testing.T) {
	f, diag := Parse([]byte(`import S "./S.goi"
props {
	N     int
	Label string
}
store Test { Rows []S }
type S struct { Name string }
Column { }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	got := Dump(f)
	for _, want := range []string{`import S "./S.goi"`, "props N int", "props Label string", "store Test", "type S", "  Name string"} {
		if !strings.Contains(got, want) {
			t.Fatalf("dump is missing %q:\n%s", want, got)
		}
	}
}

func TestParseResponsiveMap(t *testing.T) {
	f, diag := Parse([]byte(`Window {
		width: { base: 320, md: 480, lg: 640 }
		background: { md: #123456 }
	}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	m, ok := f.Root.Prop("width").Value.(*Map)
	if !ok {
		t.Fatalf("width = %T, want *Map", f.Root.Prop("width").Value)
	}
	if len(m.Entries) != 3 {
		t.Fatalf("entries = %d", len(m.Entries))
	}
	if m.Entries[0].Key != "base" || m.Entries[0].Value.(*Number).Val != 320 {
		t.Fatalf("first entry = %+v", m.Entries[0])
	}
	if m.Entries[2].Key != "lg" || m.Entries[2].Value.(*Number).Val != 640 {
		t.Fatalf("last entry = %+v", m.Entries[2])
	}
	bg, ok := f.Root.Prop("background").Value.(*Map)
	if !ok || bg.Entries[0].Value.(*Color).RGBA != 0x123456FF {
		t.Fatalf("background = %#v", f.Root.Prop("background").Value)
	}
	if got := Dump(f); !strings.Contains(got, "width = { base: 320, md: 480, lg: 640 }") {
		t.Fatalf("dump:\n%s", got)
	}
}

func TestParseMapTrailingCommaAndSpaces(t *testing.T) {
	f, diag := Parse([]byte(`Window {
		width: {
			base: 1,
			md: 2,
		}
		height: {}
	}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if m := f.Root.Prop("width").Value.(*Map); len(m.Entries) != 2 {
		t.Fatalf("entries = %d", len(m.Entries))
	}
	if m := f.Root.Prop("height").Value.(*Map); len(m.Entries) != 0 {
		t.Fatalf("height entries = %d", len(m.Entries))
	}
}

func TestParseChildrenSlot(t *testing.T) {
	f, diag := Parse([]byte("Column {\n\tgap: 5\n\t$children\n}\n"))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	if !f.IsFragment() {
		t.Fatal("a file with $children is not a fragment")
	}
	kids := f.Root.Children()
	if len(kids) != 1 || kids[0].Name != "$children" {
		t.Fatalf("children = %v", kids)
	}

	// Any name is a slot; a bare one marks the file as a fragment.
	f, diag = Parse([]byte("Column {\n\t$header\n}\n"))
	if !diag.Empty() {
		t.Fatalf("$header was rejected as a slot: %v", diag)
	}
	if !f.IsFragment() || f.Root.Children()[0].Name != "$header" {
		t.Fatalf("$header = %v, fragment = %v", f.Root.Children(), f.Fragment)
	}

	// With a body it is how a caller passes elements, so the file is not a
	// fragment by itself.
	f, diag = Parse([]byte("Card {\n\t$header {\n\t\tText { text: \"x\" }\n\t}\n}\n"))
	if !diag.Empty() {
		t.Fatalf("a named slot body was rejected: %v", diag)
	}
	if f.IsFragment() {
		t.Fatal("a call that fills a slot makes the caller a fragment")
	}
	slot := f.Root.Children()[0]
	if slot.Name != "$header" || len(slot.Children()) != 1 {
		t.Fatalf("slot = %+v", slot)
	}
}

func TestParseIfBlock(t *testing.T) {
	src := `Window {
	Column {
		if app.dark {
			Text { text: "a" }
		} else if window.width > 900 {
			Text { text: "b" }
		} else {
			Text { text: "c" }
		}
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	blk, ok := f.Root.Children()[0].Members[0].(*Block)
	if !ok {
		t.Fatalf("first member is %T, want a block", f.Root.Children()[0].Members[0])
	}
	if blk.Kind != BlockIf || len(blk.Branches) != 3 {
		t.Fatalf("branches = %+v", blk.Branches)
	}
	if blk.Branches[0].Cond == nil || blk.Branches[1].Cond == nil {
		t.Fatal("if/else-if lost their conditions")
	}
	if blk.Branches[2].Cond != nil {
		t.Fatal("the else arm has a condition")
	}
	if len(blk.Branches[0].Members) != 1 || blk.Branches[0].Members[0].(*Element).Name != "Text" {
		t.Fatalf("arm body = %v", blk.Branches[0].Members)
	}
	if blk.Close == 0 {
		t.Fatal("block has no closing position")
	}
}

func TestParseNestedIfBlocks(t *testing.T) {
	src := `Window {
	if app.dark {
		if window.width > 900 {
			Text { text: "a" }
		}
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	outer := f.Root.Members[0].(*Block)
	inner, ok := outer.Branches[0].Members[0].(*Block)
	if !ok {
		t.Fatalf("nested member is %T, want a block", outer.Branches[0].Members[0])
	}
	if inner.Close == 0 || inner.Branches[0].Cond == nil {
		t.Fatal("the inner block was not parsed")
	}
}

func TestParseIfBlockErrors(t *testing.T) {
	cases := map[string]string{
		"if {\n\t\t\tText { text: \"a\" }\n\t\t}":           "expected '{' to open the block body",
		"{#if app.dark}\n\t\tText { text: \"a\" }\n\t{/if}": "the {#if}/{#each} form is gone",
		"for x {\n\t\t}": "expected ':=' after the loop variable",
	}
	for body, want := range cases {
		src := "Window {\n\tColumn {\n\t\t" + body + "\n\t}\n}\n"
		_, diag := Parse([]byte(src))
		if diag.Empty() {
			t.Errorf("%q was accepted", body)
			continue
		}
		if !strings.Contains(diag.Format("<src>", []byte(src)), want) {
			t.Errorf("%q gave %v, want %q", body, diag.Format("<src>", []byte(src)), want)
		}
	}
}

func TestParseDataAndFor(t *testing.T) {
	src := `store Test {
	loading bool
	tickets []ticket
}
type ticket struct {
	title  string
	unread bool
}
Window {
	for i, t := range store.Test.tickets {
		Text { text: t.title }
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	if len(f.Stores) != 1 || f.Stores[0].Name != "Test" || len(f.Stores[0].Fields) != 2 {
		t.Fatalf("stores = %+v", f.Stores)
	}
	if f := f.Stores[0].Fields[1]; f.Name != "tickets" || f.Type.Kind != TypeSlice || f.Type.Elem.Name != "ticket" {
		t.Fatalf("tickets = %+v", f)
	}
	if len(f.Shapes) != 1 || f.Shapes[0].Name != "ticket" || len(f.Shapes[0].Fields) != 2 {
		t.Fatalf("shapes = %+v", f.Shapes)
	}
	blk, ok := f.Root.Members[0].(*Block)
	if !ok || blk.Kind != BlockFor || blk.KeyVar != "i" || blk.ValVar != "t" {
		t.Fatalf("block = %+v", f.Root.Members[0])
	}
	if ref, ok := blk.Range.(*Ref); !ok || ref.ID != "store" || ref.Prop != "Test" || len(ref.Path) != 1 || ref.Path[0] != "tickets" {
		t.Fatalf("range = %#v", blk.Range)
	}
}

func TestParseForForms(t *testing.T) {
	cases := []struct {
		src        string
		key, val   string
		wantErrSub string
	}{
		{"for _, row := range store.Test.rows { }", "_", "row", ""},
		{"for row := range store.Test.rows { }", "row", "", ""},
		{"for range store.Test.rows { }", "", "", ""},
		{"for i := range 5 { }", "i", "", ""},
		{"for i, row := range store.Test.rows { }", "i", "row", ""},
	}
	for _, tc := range cases {
		src := "store Test { rows []row }\ntype row struct { a string }\nWindow { Column { " + tc.src + " } }"
		f, diag := Parse([]byte(src))
		if !diag.Empty() {
			t.Errorf("%q: %v", tc.src, diag)
			continue
		}
		blk := f.Root.Children()[0].Members[0].(*Block)
		if blk.KeyVar != tc.key || blk.ValVar != tc.val {
			t.Errorf("%q: key=%q val=%q, want %q/%q", tc.src, blk.KeyVar, blk.ValVar, tc.key, tc.val)
		}
	}
}

func TestParseShadow(t *testing.T) {
	cases := []struct {
		src    string
		layers int
		check  func(t *testing.T, l ShadowLayer)
	}{
		{"shadow: 2 2", 1, func(t *testing.T, l ShadowLayer) {
			if l.X != 2 || l.Y != 2 || l.Blur != 0 || l.Color != nil || l.Inset {
				t.Fatalf("layer = %+v", l)
			}
		}},
		{"shadow: 2 2 #FF0000", 1, func(t *testing.T, l ShadowLayer) {
			if c, ok := l.Color.(*Color); !ok || c.RGBA != 0xFF0000FF {
				t.Fatalf("color = %#v", l.Color)
			}
		}},
		{"shadow: 2 2 theme.primary", 1, func(t *testing.T, l ShadowLayer) {
			c, ok := l.Color.(*Ref)
			if !ok || c.ID != "theme" || c.Prop != "primary" {
				t.Fatalf("color = %#v", l.Color)
			}
		}},
		{"shadow: 2 2 customColor.brand", 1, func(t *testing.T, l ShadowLayer) {
			c, ok := l.Color.(*Ref)
			if !ok || c.ID != "customColor" || c.Prop != "brand" {
				t.Fatalf("color = %#v", l.Color)
			}
		}},
		{"shadow: 2 2 red", 1, func(t *testing.T, l ShadowLayer) {
			c, ok := l.Color.(*Color)
			if !ok || c.RGBA != 0xFF0000FF {
				t.Fatalf("a CSS name should be a literal: %#v", l.Color)
			}
		}},
		{"shadow: 2 2 5 #000000", 1, func(t *testing.T, l ShadowLayer) {
			if l.Blur != 5 || l.Spread != 0 {
				t.Fatalf("blur/spread = %v/%v", l.Blur, l.Spread)
			}
		}},
		{"shadow: 10 10 5 12 #FF0000", 1, func(t *testing.T, l ShadowLayer) {
			if l.Spread != 12 {
				t.Fatalf("spread = %v", l.Spread)
			}
		}},
		{"shadow: 10 10 5 #FF0000 inset", 1, func(t *testing.T, l ShadowLayer) {
			if !l.Inset || l.Blur != 5 {
				t.Fatalf("layer = %+v", l)
			}
		}},
		{"shadow: 2 2 5 #FF0000, -2 -2 5 #0000FF", 2, func(t *testing.T, l ShadowLayer) {
			if l.X != -2 || l.Y != -2 {
				t.Fatalf("second layer = %+v", l)
			}
		}},
		{"shadow: -1 0 #000000, 0 1 #000000, 1 0 #000000, 0 -1 #000000", 4, nil},
		{"shadow: none", 0, nil},
	}
	for _, tc := range cases {
		src := "Window {\n\tText { text: \"x\"\n\t" + tc.src + "\n\t}\n}"
		f, diag := Parse([]byte(src))
		if !diag.Empty() {
			t.Errorf("%q: %v", tc.src, diag)
			continue
		}
		p := f.Root.Children()[0].Prop("shadow")
		sh, ok := p.Value.(*Shadow)
		if !ok {
			t.Errorf("%q parsed as %#v", tc.src, p.Value)
			continue
		}
		if len(sh.Layers) != tc.layers {
			t.Errorf("%q: %d layers, want %d", tc.src, len(sh.Layers), tc.layers)
			continue
		}
		if tc.check != nil && len(sh.Layers) > 0 {
			tc.check(t, sh.Layers[len(sh.Layers)-1])
		}
	}
}

// TestShadowStopsAtTheLineEnd guards the one literal written as juxtaposed
// tokens: without it, the next element's name would be read as a colour.
func TestShadowStopsAtTheLineEnd(t *testing.T) {
	f, diag := Parse([]byte(`Window {
	Column {
		Column {
			shadow: 2 2
		}
		Text { text: "next" }
	}
}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	col := f.Root.Children()[0].Children()[0]
	sh := col.Prop("shadow").Value.(*Shadow)
	if len(sh.Layers) != 1 || sh.Layers[0].Color != nil {
		t.Fatalf("layers = %+v", sh.Layers)
	}
	if len(f.Root.Children()[0].Children()) != 2 {
		t.Fatal("the shadow swallowed the next element")
	}
}

func TestParseShadowErrors(t *testing.T) {
	cases := map[string]string{
		"shadow: \"2 2\"":                   "starts with two offsets",
		"shadow: 2":                         "second offset",
		"shadow: 2 2 primary":               "names its namespace",
		"shadow: 2 2 customColor":           "expected a colour name",
		"shadow: 2 2 theme.":                "expected a colour name",
		"shadow: 2 2 5 12 #000 inset extra": "",
	}
	for prop, want := range cases {
		if want == "" {
			continue
		}
		src := "Window {\n\tText { text: \"x\"\n\t" + prop + "\n\t}\n}"
		_, diag := Parse([]byte(src))
		if diag.Empty() {
			t.Errorf("%q was accepted", prop)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", prop, got, want)
		}
	}
}

func TestParseSwitchBlock(t *testing.T) {
	src := `store Test { job string }
Window {
	Column {
		switch store.Test.job {
		case "swe", "eee", "fe":
			Text { text: "engineer" }
			Text { text: "builds" }
		case "teacher":
			Text { text: "teaches" }
		default:
			Text { text: "other" }
		}
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	blk, ok := f.Root.Children()[0].Members[0].(*Block)
	if !ok || blk.Kind != BlockSwitch {
		t.Fatalf("block = %+v", f.Root.Children()[0].Members[0])
	}
	if ref, ok := blk.Subject.(*Ref); !ok || ref.ID != "store" || ref.Prop != "Test" || len(ref.Path) != 1 || ref.Path[0] != "job" {
		t.Fatalf("subject = %#v", blk.Subject)
	}
	if len(blk.Branches) != 3 {
		t.Fatalf("branches = %d", len(blk.Branches))
	}
	if first := blk.Branches[0]; len(first.Vals) != 3 || len(first.Members) != 2 {
		t.Fatalf("first arm = %+v", first)
	}
	if def := blk.Branches[2]; def.Vals != nil || len(def.Members) != 1 {
		t.Fatalf("default arm = %+v", def)
	}
}

func TestParseSwitchErrors(t *testing.T) {
	cases := map[string]string{
		`Window { Column { switch store.Test.job case "x": } }`:    "expected '{' to open the switch body",
		`Window { Column { switch store.Test.job { case "x" } } }`: "expected ':' after a case value",
		`Window { Column { switch store.Test.job { default } } }`:  "expected ':' after default",
		`Window { Column { switch store.Test.job { "x": } } }`:     "expected case, default or '}'",
	}
	for src, want := range cases {
		_, diag := Parse([]byte(src))
		if diag.Empty() {
			t.Errorf("%q was accepted", src)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", src, got, want)
		}
	}
}

func TestParseDataErrors(t *testing.T) {
	cases := map[string]string{
		"store Test { rows [] }\nWindow { }":          "expected a type",
		"store Test { rows: []row }\nWindow { }":      "expected a type",
		"data rows\nWindow { }":                       "has been replaced by 'store'",
		"type row { a string }\nWindow { }":           "expected 'struct' after the shape name",
		"type row struct\nWindow { }":                 "expected '{' after 'struct'",
		"store Test { r map[int]string }\nWindow { }": "",
	}
	for src, want := range cases {
		_, diag := Parse([]byte(src))
		if want == "" {
			if !diag.Empty() {
				t.Errorf("%q was rejected: %v", src, diag)
			}
			continue
		}
		if diag.Empty() {
			t.Errorf("%q was accepted", src)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", src, got, want)
		}
	}
}

// TestParseStringConcatenation keeps the documented `+` promise: two strings,
// or a string and a reference, concatenate.
func TestParseStringConcatenation(t *testing.T) {
	src := `Window {
	Column {
		Text { text: "Conditional: the " + app.mode + " scheme is active." }
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	prop := f.Root.Children()[0].Children()[0].Prop("text")
	if _, ok := prop.Value.(*Binary); !ok {
		t.Fatalf("value = %T, want a binary expression", prop.Value)
	}
}

func TestParseBridge(t *testing.T) {
	src := `store Test {
	Posts  []post
	OnOpen func(id string)
	OnSave func(title string, count uint)
}
type post struct { id string, title string }
Window {
	Column {
		for _, post := range store.Test.Posts {
			Button { label: post.title onClick: func() { store.Test.OnOpen(post.id) } }
		}
		Slider { onChange: func(value float64) { store.Test.OnSave("x", value) } }
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	if len(f.Stores) != 1 || len(f.Stores[0].Fields) != 3 {
		t.Fatalf("stores = %+v", f.Stores)
	}
	posts := f.Stores[0].Fields[0]
	if posts.Type.Kind != TypeSlice || posts.Type.Elem.Name != "post" {
		t.Fatalf("posts = %+v", posts)
	}
	open := f.Stores[0].Fields[1]
	if open.Type.Kind != TypeFunc || len(open.Type.Args) != 1 || open.Type.Args[0].Name != "id" || open.Type.Args[0].Type.Name != "string" {
		t.Fatalf("OnOpen = %+v", open)
	}
	save := f.Stores[0].Fields[2]
	if len(save.Type.Args) != 2 || save.Type.Args[1].Name != "count" || save.Type.Args[1].Type.Name != "uint" {
		t.Fatalf("OnSave = %+v", save)
	}
	if len(f.Shapes) != 1 || f.Shapes[0].Name != "post" || len(f.Shapes[0].Fields) != 2 {
		t.Fatalf("shapes = %+v", f.Shapes)
	}
	loop := f.Root.Members[0].(*Element).Members[0].(*Block)
	if loop.Kind != BlockFor || loop.ValVar != "post" {
		t.Fatalf("loop = %+v", loop)
	}
	btn := loop.Branches[0].Members[0].(*Element)
	lit, ok := btn.Prop("onClick").Value.(*FuncLit)
	if !ok || len(lit.Params) != 0 || !strings.Contains(lit.Body, "store.Test.OnOpen(post.id)") {
		t.Fatalf("onClick = %#v", btn.Prop("onClick").Value)
	}
}

// TestParseFormatf keeps the builtin call a value, not an event-only call.
func TestParseFormatf(t *testing.T) {
	src := "Window { Column { Text { text: formatf(\"Count is %d\", store.Test.Count) } } }"
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	call, ok := f.Root.Children()[0].Children()[0].Prop("text").Value.(*Call)
	if !ok || call.Name != "formatf" || call.Callee != nil || len(call.Args) != 2 {
		t.Fatalf("value = %#v", f.Root.Children()[0].Children()[0].Prop("text").Value)
	}
}

func TestParseBridgeErrors(t *testing.T) {
	cases := map[string]string{
		"store Test { OnOpen func }\nWindow { }":         "expected '(' after func",
		"store Test { OnOpen func(id) }\nWindow { }":     "expected a type",
		"store Test { Rows [] }\nWindow { }":             "expected a type",
		"store Test { Rows map[int]string }\nWindow { }": "",
		"store Test { N int = 0 }\nWindow { }":           "expected a field name",
	}
	for src, want := range cases {
		_, diag := Parse([]byte(src))
		if want == "" {
			if !diag.Empty() {
				t.Errorf("%q was rejected: %v", src, diag)
			}
			continue
		}
		if diag.Empty() {
			t.Errorf("%q was accepted", src)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", src, got, want)
		}
	}
}

// TestParseUnaryAndArithmeticArguments pins the two expression forms the docs
// promise: `!` in front of a reference, and arithmetic starting with a bare
// identifier inside a call's arguments. Both were parsed as a single term before.
func TestParseUnaryAndArithmeticArguments(t *testing.T) {
	src := `A {
		v: !store.Test.Loading
		t: formatf("%d. %s", i+1, row.Title)
		n: -count
	}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	want := `A
  v = !store.Test.Loading
  t = formatf("%d. %s", (i + 1), row.Title)
  n = -count
`
	if got := Dump(f); got != want {
		t.Fatalf("dump mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

// TestParseTextStyleLiterals pins the CSS spellings: weight keywords become
// numbers, and decoration joins its juxtaposed keywords into one value.
func TestParseTextStyleLiterals(t *testing.T) {
	src := `A {
		fontWeight: bold
		fontStyle: italic
		decoration: underline overline
		decorationThickness: 2
	}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	want := `A
  fontWeight = bold
  fontStyle = italic
  decoration = underline overline
  decorationThickness = 2
`
	if got := Dump(f); got != want {
		t.Fatalf("dump mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}

	src = `A { decoration: line-through }`
	f, diag = Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if got := Dump(f); got != "A\n  decoration = line-through\n" {
		t.Fatalf("line-through dump = %q", got)
	}

	// A relative weight keeps its sentinel, and an expression is left alone.
	src = `A { fontWeight: bolder decoration: data.deco }`
	if _, diag := Parse([]byte(src)); !diag.Empty() {
		t.Fatalf("%v", diag)
	}

	// A breakpoint map keeps the friendly forms too.
	src = `A { fontWeight: { base: bold, md: lighter } decoration: { md: underline overline } }`
	if _, diag := Parse([]byte(src)); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
}

// TestParseHyphenatedCursorNames covers the CSS names the lexer would otherwise
// split into a subtraction: `not-allowed` has to stay one identifier, and a
// responsive map has to keep working.
func TestParseHyphenatedCursorNames(t *testing.T) {
	for _, name := range []string{"not-allowed", "col-resize", "nwse-resize", "zoom-in", "vertical-text", "context-menu"} {
		f, diag := Parse([]byte("Window {\n\tColumn {\n\t\tcursor: " + name + "\n\t}\n}\n"))
		if !diag.Empty() {
			t.Fatalf("%s: %v", name, diag)
		}
		el := f.Root.Children()[0]
		prop := el.Members[0].(*Property)
		id, ok := prop.Value.(*Ident)
		if !ok || id.Val != name {
			t.Fatalf("%s parsed as %#v", name, prop.Value)
		}
	}

	f, diag := Parse([]byte("Window {\n\tColumn {\n\t\tcursor: { base: not-allowed, md: grab }\n\t}\n}\n"))
	if !diag.Empty() {
		t.Fatalf("map: %v", diag)
	}
	el := f.Root.Children()[0]
	m := el.Members[0].(*Property).Value.(*Map)
	if len(m.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(m.Entries))
	}
	if base, ok := m.Entries[0].Value.(*Ident); !ok || base.Val != "not-allowed" {
		t.Fatalf("base = %#v", m.Entries[0].Value)
	}
}

// TestParseModifiers covers both spellings of a modifier block: a responsive
// one keys breakpoints to values, and a conditional one pairs a value with the
// condition that picks it.
func TestParseModifiers(t *testing.T) {
	f, diag := Parse([]byte(`Window {
		Column {
			padding: responsive { base: 8 md: 16 }
			gap: responsive {
				base: 10
				sm: 20
			}
			Text {
				text: conditional {
					l == "W": "✅"
					l == "L": "❌"
				}
			}
		}
	}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	col := f.Root.Children()[0]
	rp, ok := col.Prop("padding").Value.(*Modifier)
	if !ok || rp.Form != ModifierResponsive || len(rp.Entries) != 2 {
		t.Fatalf("padding = %#v", col.Prop("padding").Value)
	}
	if rp.Entries[1].Key != "md" || rp.Entries[1].Value.(*Number).Val != 16 {
		t.Fatalf("second tier = %+v", rp.Entries[1])
	}
	text := col.Children()[0].Prop("text").Value.(*Modifier)
	if text.Form != ModifierConditional || len(text.Entries) != 2 {
		t.Fatalf("text = %#v", text)
	}
	if text.Entries[0].Value.(*String).Val != "✅" {
		t.Fatalf("first value = %#v", text.Entries[0].Value)
	}
	if b, ok := text.Entries[0].Cond.(*Binary); !ok || b.Op != "==" {
		t.Fatalf("first condition = %#v", text.Entries[0].Cond)
	}
	if got := Dump(f); !strings.Contains(got, `gap = responsive { base: 10, sm: 20 }`) {
		t.Fatalf("dump:\n%s", got)
	}
}

// TestParseSubtitleStyleLiterals covers the player's caption properties: they
// take the same CSS spellings as Text, so a design writes `bold` and a shadow
// the way it writes one on a Text.
func TestParseSubtitleStyleLiterals(t *testing.T) {
	src := `Video {
		subtitleFontWeight: bold
		subtitleShadow: 0 3 6 #00ff00
	}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	want := `Video
  subtitleFontWeight = bold
  subtitleShadow = 0 3 6 #00ff00ff
`
	if got := Dump(f); got != want {
		t.Fatalf("dump mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

// TestParseList covers the list literal: items stay ordinary values, so a
// colour list can mix a theme role with a literal, and a trailing comma is
// allowed the way Go allows it.
func TestParseList(t *testing.T) {
	f, diag := Parse([]byte(`A {
		values: [42, -2.5,]
		colors: [theme.primary, #c62828, "rgb(1, 2, 3)"]
		empty:  []
	}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	values := f.Root.Prop("values").Value.(*List)
	if len(values.Items) != 2 {
		t.Fatalf("values = %v", values.Items)
	}
	if n, ok := values.Items[0].(*Number); !ok || n.Val != 42 {
		t.Fatalf("first value = %#v", values.Items[0])
	}
	// The lexer folds a minus into the number that follows it.
	neg, ok := values.Items[1].(*Number)
	if !ok || neg.Val != -2.5 {
		t.Fatalf("second value = %#v", values.Items[1])
	}
	colors := f.Root.Prop("colors").Value.(*List)
	if len(colors.Items) != 3 {
		t.Fatalf("colors = %v", colors.Items)
	}
	if ref, ok := colors.Items[0].(*Ref); !ok || ref.ID != "theme" || ref.Prop != "primary" {
		t.Fatalf("first colour = %#v", colors.Items[0])
	}
	if _, ok := colors.Items[1].(*Color); !ok {
		t.Fatalf("second colour = %#v", colors.Items[1])
	}
	// The printer round-trips it.
	got := Dump(f)
	if !strings.Contains(got, "[theme.primary, #c62828ff, ") || !strings.Contains(got, "[42, -2.5]") {
		t.Fatalf("dump = %s", got)
	}
}

// TestParseListDiagnostics keeps an unclosed list a parse error rather than a
// silently shorter one.
func TestParseListDiagnostics(t *testing.T) {
	for _, src := range []string{`A { v: [1, 2 }`, `A { v: [1, 2`} {
		if _, diag := Parse([]byte(src)); diag.Empty() {
			t.Errorf("%s parsed", src)
		}
	}
}

// TestParseMultilineString covers `!"…"!`: the text spans lines, the block's
// own indentation is removed, extra indentation survives (a nested markdown
// list), and nothing is unescaped because the form holds a document.
func TestParseMultilineString(t *testing.T) {
	src := "A {\n" +
		"\ttext: !\"# Title\n" +
		"\n" +
		"\t\ta paragraph\n" +
		"\t\t- one\n" +
		"\t\t\t- nested\n" +
		"\t\t\"!\n" +
		"}\n"
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	want := "# Title\n\na paragraph\n- one\n\t- nested\n"
	if got := f.Root.Prop("text").Value.(*String).Val; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	// Backslashes are text here, not escapes.
	f, diag = Parse([]byte("A { text: !\"a\\nb\"! }"))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if got := f.Root.Prop("text").Value.(*String).Val; got != `a\nb` {
		t.Fatalf("raw value = %q", got)
	}
}

// TestMultilineStringDiagnostics keeps an unclosed block a parse error.
func TestMultilineStringDiagnostics(t *testing.T) {
	_, diag := Parse([]byte("A { text: !\"one\ntwo }"))
	if diag.Empty() {
		t.Fatal("an unclosed multi-line string parsed")
	}
	if !strings.Contains(diag.Error(), "multi-line string") {
		t.Fatalf("diagnostic = %v", diag)
	}
}

// TestSlotBracesAreAFill is the shape rule: a bare `$name` declares a slot in a
// fragment body, and braces always mean an instance filling it. A file with only
// the braced form has no slot, so it is not a fragment.
func TestSlotBracesAreAFill(t *testing.T) {
	f, diag := Parse([]byte(`Column { $children }`))
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if !f.IsFragment() {
		t.Fatal("a bare slot did not mark a fragment")
	}
	f, diag = Parse([]byte(`Column { $header }`))
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if !f.IsFragment() || f.Root.Children()[0].Name != "$header" {
		t.Fatalf("$header = %v, fragment = %v", f.Root.Children(), f.Fragment)
	}
	// An empty body is still a fill: the caller passes no elements.
	f, diag = Parse([]byte(`Column { $header {} }`))
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if f.IsFragment() {
		t.Fatal("a filled slot made the caller a fragment")
	}
	// A slot in a value is the len argument.
	if _, diag := Parse([]byte(`Column { gap: conditional { len($header) > 0: 10 } }`)); !diag.Empty() {
		t.Fatal(diag)
	}
}

// TestParseScale covers the CSS forms: one factor for both axes, a percentage
// as its factor, and the two- and three-value spellings.
func TestParseScale(t *testing.T) {
	cases := []struct {
		src  string
		x, y float64
		z    float64
	}{
		{"none", 1, 1, 1},
		{"2", 2, 2, 1},
		{"50%", 0.5, 0.5, 1},
		{"2 0.5", 2, 0.5, 1},
		{"200% 50% 200%", 2, 0.5, 2},
	}
	for _, tc := range cases {
		f, diag := Parse([]byte("Window { Column { scale: " + tc.src + " } }"))
		if !diag.Empty() {
			t.Fatalf("%s: %v", tc.src, diag)
		}
		sc, ok := f.Root.Children()[0].Prop("scale").Value.(*Scale)
		if !ok {
			t.Fatalf("%s did not parse as a scale", tc.src)
		}
		if sc.X != tc.x || sc.Y != tc.y || sc.Z != tc.z {
			t.Fatalf("%s = %v, %v, %v; want %v, %v, %v", tc.src, sc.X, sc.Y, sc.Z, tc.x, tc.y, tc.z)
		}
	}
	// More than three factors, or none at all, is a typo with a named form.
	for _, bad := range []string{"1 2 3 4", ""} {
		if _, diag := Parse([]byte("Window { Column { scale: " + bad + " } }")); diag.Empty() {
			t.Fatalf("%q was accepted as a scale", bad)
		}
	}
}

// TestParseModulo keeps the two meanings of % apart: a % touching the number
// is a percentage, while % between two values is the modulo operator.
func TestParseModulo(t *testing.T) {
	src := `A {
		even: 5 % 2 == 1
		wide: 50%
		spaced: 50 %
		split: 50 % 2
	}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	for _, name := range []string{"wide", "spaced"} {
		if got := f.Root.Prop(name).Value.(*Percent).Val; got != 50 {
			t.Fatalf("%s = %v, want 50", name, got)
		}
	}
	for _, name := range []string{"even", "split"} {
		top, ok := f.Root.Prop(name).Value.(*Binary)
		if !ok {
			t.Fatalf("%s = %T, want a binary expression", name, f.Root.Prop(name).Value)
		}
		mod := top
		if name == "even" {
			if top.Op != "==" {
				t.Fatalf("even op = %q, want ==", top.Op)
			}
			mod, ok = top.Left.(*Binary)
			if !ok {
				t.Fatalf("even left = %T, want a binary expression", top.Left)
			}
		}
		if mod.Op != "%" {
			t.Fatalf("%s op = %q, want %%", name, mod.Op)
		}
	}
}

// TestParseLoopControls keeps continue and break as control blocks with no
// body: only for is a braced block here.
func TestParseLoopControls(t *testing.T) {
	src := `Window {
	Column {
		for i := range 5 {
			if i == 1 {
				continue
			}
			if i == 3 {
				break
			}
			Text { text: "x" }
		}
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	loop := f.Root.Children()[0].Members[0].(*Block)
	if loop.Kind != BlockFor {
		t.Fatalf("loop kind = %v", loop.Kind)
	}
	first := loop.Branches[0].Members[0].(*Block)
	cont := first.Branches[0].Members[0].(*Block)
	if cont.Kind != BlockContinue {
		t.Fatalf("first control = %v, want continue", cont.Kind)
	}
	second := loop.Branches[0].Members[1].(*Block)
	brk := second.Branches[0].Members[0].(*Block)
	if brk.Kind != BlockBreak {
		t.Fatalf("second control = %v, want break", brk.Kind)
	}
}

func TestParseTransition(t *testing.T) {
	src := `Window {
	Rectangle {
		transition: width 500ms, height 500ms, background 1s
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr, ok := f.Root.Children()[0].Prop("transition").Value.(*Transition)
	if !ok || len(tr.Entries) != 3 {
		t.Fatalf("transition = %#v", f.Root.Children()[0].Prop("transition").Value)
	}
	if tr.Entries[0].Property != "width" || tr.Entries[0].Duration != 500*time.Millisecond {
		t.Fatalf("first entry = %+v", tr.Entries[0])
	}
	if tr.Entries[2].Property != "background" || tr.Entries[2].Duration != time.Second {
		t.Fatalf("third entry = %+v", tr.Entries[2])
	}
}

// TestParseTransitionTiming reads the optional timing function and delay after
// the duration, per entry.
func TestParseTransitionTiming(t *testing.T) {
	src := `Window {
	Rectangle {
		transition: width 500ms linear, height 500ms ease-in 100ms, opacity 1s ease-in-out -50ms, background 200ms
	}
}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr := f.Root.Children()[0].Prop("transition").Value.(*Transition)
	want := []TransitionEntry{
		{Property: "width", Duration: 500 * time.Millisecond, Timing: "linear"},
		{Property: "height", Duration: 500 * time.Millisecond, Timing: "ease-in", Delay: 100 * time.Millisecond},
		{Property: "opacity", Duration: time.Second, Timing: "ease-in-out", Delay: -50 * time.Millisecond},
		{Property: "background", Duration: 200 * time.Millisecond},
	}
	if len(tr.Entries) != len(want) {
		t.Fatalf("entries = %#v", tr.Entries)
	}
	for i := range want {
		if tr.Entries[i] != want[i] {
			t.Fatalf("entry %d = %+v, want %+v", i, tr.Entries[i], want[i])
		}
	}
}

// TestParseCrossfadeDuration reads the duration property: a unit is required
// except for the zero that turns the fade off.
func TestParseCrossfadeDuration(t *testing.T) {
	f, diag := Parse([]byte(`Window { Image { crossfadeSrc: 500ms } }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	v := f.Root.Children()[0].Prop("crossfadeSrc").Value
	d, ok := v.(*Duration)
	if !ok || d.Val != 500*time.Millisecond {
		t.Fatalf("value = %#v, want 500ms", v)
	}

	f, diag = Parse([]byte(`Window { Image { crossfadeSrc: 0 } }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if d, ok := f.Root.Children()[0].Prop("crossfadeSrc").Value.(*Duration); !ok || d.Val != 0 {
		t.Fatalf("zero value = %#v", f.Root.Children()[0].Prop("crossfadeSrc").Value)
	}

	if _, diag := Parse([]byte(`Window { Image { crossfadeSrc: 500 } }`)); diag.Empty() {
		t.Fatal("a bare duration without a unit was accepted")
	}
}

// TestParseThemeTransition reads the effect and its none spelling.
func TestParseThemeTransition(t *testing.T) {
	f, diag := Parse([]byte(`Window { themeTransition: crossfade 500ms }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	v := f.Root.Prop("themeTransition").Value
	tt, ok := v.(*ThemeTransition)
	if !ok || tt.Name != "crossfade" || tt.Duration != 500*time.Millisecond {
		t.Fatalf("value = %#v", v)
	}
	f, diag = Parse([]byte(`Window { themeTransition: wipe 500ms }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if tt, ok := f.Root.Prop("themeTransition").Value.(*ThemeTransition); !ok || tt.Name != "wipe" {
		t.Fatalf("wipe value = %#v", f.Root.Prop("themeTransition").Value)
	}
	f, diag = Parse([]byte(`Window { themeTransition: none }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if tt, ok := f.Root.Prop("themeTransition").Value.(*ThemeTransition); !ok || tt.Name != "" {
		t.Fatalf("none value = %#v", f.Root.Prop("themeTransition").Value)
	}
}

// TestParseUnquotedGradient: the stops hold percentages and numbers the
// expression grammar does not take, so the gradient is captured raw and reads
// as the same string the quoted form produces.
func TestParseUnquotedGradient(t *testing.T) {
	f, diag := Parse([]byte(`Window { Column { background: linear-gradient(90deg, 0 0%, 6 60%, 0 100%) } }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	v := f.Root.Children()[0].Prop("background").Value
	s, ok := v.(*String)
	if !ok {
		t.Fatalf("value = %#v", v)
	}
	if s.Val != "linear-gradient(90deg, 0 0%, 6 60%, 0 100%)" {
		t.Fatalf("gradient = %q", s.Val)
	}
}

// TestUnnamedImportDerivesItsAlias: the path's base name is the element name,
// and a base that is not an identifier is folded into one.
func TestUnnamedImportDerivesItsAlias(t *testing.T) {
	f, diag := Parse([]byte(`import "./Sidebar.goi"
import "./my-card.goi"
import "./123.goi"
import Named "./Named.goi"
Window { Sidebar {} }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	want := []struct {
		alias    string
		implicit bool
	}{
		{"Sidebar", true},
		{"MyCard", true},
		{"File123", true},
		{"Named", false},
	}
	if len(f.Imports) != len(want) {
		t.Fatalf("imports = %+v", f.Imports)
	}
	for i, w := range want {
		if f.Imports[i].Alias != w.alias || f.Imports[i].Implicit != w.implicit {
			t.Fatalf("import %d = %+v, want %s implicit=%v", i, f.Imports[i], w.alias, w.implicit)
		}
	}
}

// TestParseStateModifier covers the state block and a state nested in a
// responsive one: the entry keys are state names, and any entry value may be
// another modifier.
func TestParseStateModifier(t *testing.T) {
	f, diag := Parse([]byte(`Window {
		Rectangle {
			background: state {
				default: #ff0000ff
				hover:   #00ff00ff
				active:  #0000ffff
			}
			width: responsive {
				base: 10
				sm: state {
					hover: 20
					default: 10
				}
			}
		}
	}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	rect := f.Root.Children()[0]
	bg, ok := rect.Prop("background").Value.(*Modifier)
	if !ok || bg.Form != ModifierState || len(bg.Entries) != 3 {
		t.Fatalf("background = %#v", rect.Prop("background").Value)
	}
	if bg.Entries[0].Key != "default" || bg.Entries[1].Key != "hover" || bg.Entries[2].Key != "active" {
		t.Fatalf("state keys = %+v", bg.Entries)
	}
	width := rect.Prop("width").Value.(*Modifier)
	sm, ok := width.Entries[1].Value.(*Modifier)
	if !ok || sm.Form != ModifierState {
		t.Fatalf("nested value = %#v", width.Entries[1].Value)
	}
}

// TestParseStateModifierPropertyValues covers properties with their own value
// grammar: an arm parses like the property itself, not as an expression.
func TestParseStateModifierPropertyValues(t *testing.T) {
	f, diag := Parse([]byte(`Window {
		Rectangle {
			rotate: state { hover: x 45deg }
			scale:  state { hover: 200% 50% }
			shadow: state { hover: 2 2 5 #000000 }
			duration: state { hover: 250ms }
		}
	}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	rect := f.Root.Children()[0]
	for prop, want := range map[string]func(Value) bool{
		"rotate": func(v Value) bool { r, ok := v.(*Rotate); return ok && r.Axis == "x" && r.Angle == 45 },
		"scale":  func(v Value) bool { sc, ok := v.(*Scale); return ok && sc.X == 2 && sc.Y == 0.5 },
		"shadow": func(v Value) bool { sh, ok := v.(*Shadow); return ok && len(sh.Layers) == 1 && sh.Layers[0].Blur == 5 },
		"duration": func(v Value) bool {
			d, ok := v.(*Duration)
			return ok && d.Val == 250*time.Millisecond
		},
	} {
		m, ok := rect.Prop(prop).Value.(*Modifier)
		if !ok || len(m.Entries) != 1 || !want(m.Entries[0].Value) {
			t.Errorf("%s = %#v", prop, rect.Prop(prop).Value)
		}
	}
}

// TestParseConditionalDefault covers the reversed conditional form: the
// condition leads, and `default` is the fallback without one.
func TestParseConditionalDefault(t *testing.T) {
	f, diag := Parse([]byte(`Window {
		Column { gap: conditional { store.Test.wide: 20 default: 10 } }
	}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	m := f.Root.Children()[0].Prop("gap").Value.(*Modifier)
	if len(m.Entries) != 2 {
		t.Fatalf("entries = %+v", m.Entries)
	}
	if m.Entries[0].Cond == nil || m.Entries[0].Value.(*Number).Val != 20 {
		t.Fatalf("first = %+v", m.Entries[0])
	}
	if m.Entries[1].Cond != nil || m.Entries[1].Key != "default" || m.Entries[1].Value.(*Number).Val != 10 {
		t.Fatalf("default = %+v", m.Entries[1])
	}
}

func TestDeepNestingReportsDiagnostic(t *testing.T) {
	n := maxNesting + 500
	src := "Window {\n" + strings.Repeat("Column {\n", n) + strings.Repeat("}\n", n+1)
	// Parse still returns the part it managed to read, so only the diagnostic
	// says the file was refused.
	_, diag := Parse([]byte(src))
	if diag.Empty() {
		t.Fatal("no diagnostic for a design past the nesting limit")
	}
	if !strings.Contains(diag[0].Message, "nested too deeply") {
		t.Fatalf("diagnostic = %q, want a nesting message", diag[0].Message)
	}
	// Formatting must not rescan the source once per diagnostic: the guard
	// leaves a diagnostic for every token of the rest of the file.
	if out := diag.Format("deep.goi", []byte(src)); !strings.Contains(out, "nested too deeply") {
		t.Fatalf("formatted diagnostics lost the message: %.200s", out)
	}
}

func TestDeepValueNestingReportsDiagnostic(t *testing.T) {
	// Parentheses, lists and maps recurse as well, so the guard covers values.
	n := maxNesting + 500
	for name, expr := range map[string]string{
		"parens": strings.Repeat("(", n) + "1" + strings.Repeat(")", n),
		"lists":  strings.Repeat("[", n) + "1" + strings.Repeat("]", n),
		"maps":   strings.Repeat("{a: ", n) + "1" + strings.Repeat("}", n),
	} {
		src := "Window {\n\tText {\n\t\tpadding: " + expr + "\n\t}\n}"
		_, diag := Parse([]byte(src))
		if diag.Empty() || !strings.Contains(diag[0].Message, "nested too deeply") {
			t.Fatalf("%s: diagnostics = %v, want a nesting message", name, diag)
		}
	}
}

// TestParseColorOpacity covers the `/ 0-100` suffix on every colour spelling.
func TestParseColorOpacity(t *testing.T) {
	src := `A {
		hex:    #411f89 / 50
		name:   red / 25
		role:   theme.primary / 40
		custom: customColor.brand / 0
		quoted: "rgb(0 0 0)" / 80
		shadow: 0 0 5 #000 / 50
		math:   count / 2
	}`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("unexpected diagnostics: %v", diag)
	}
	if got := f.Root.Prop("hex").Value.(*Color).RGBA; got != 0x411F8980 {
		t.Errorf("hex = %08x", got)
	}
	if got := f.Root.Prop("name").Value.(*Color).RGBA; got != 0xFF000040 {
		t.Errorf("name = %08x", got)
	}
	role := f.Root.Prop("role").Value.(*Ref)
	if !role.HasAlpha || role.Alpha != 40 || role.ID != "theme" || role.Prop != "primary" {
		t.Errorf("role = %+v", role)
	}
	custom := f.Root.Prop("custom").Value.(*Ref)
	if !custom.HasAlpha || custom.Alpha != 0 || custom.ID != "customColor" {
		t.Errorf("custom = %+v", custom)
	}
	if got := f.Root.Prop("quoted").Value.(*Color).RGBA; got != 0x000000CC {
		t.Errorf("quoted = %08x", got)
	}
	shadow := f.Root.Prop("shadow").Value.(*Shadow)
	if got := shadow.Layers[0].Color.(*Color).RGBA; got != 0x00000080 {
		t.Errorf("shadow = %08x", got)
	}
	if _, ok := f.Root.Prop("math").Value.(*Binary); !ok {
		t.Errorf("count / 2 = %T, want an expression", f.Root.Prop("math").Value)
	}
}

func TestParseColorOpacityRange(t *testing.T) {
	for _, src := range []string{
		`A { c: red / 101 }`,
		`A { c: red / -1 }`,
		`A { shadow: 0 0 5 #000 / 101 }`,
	} {
		if _, diag := Parse([]byte(src)); diag.Empty() {
			t.Errorf("%s was accepted", src)
		}
	}
}

// TestParseRawSetup keeps Go's braces, strings and comments out of the .goi
// lexer: the setup body is one raw token, not an element body.
func TestParseRawSetup(t *testing.T) {
	src := `setup {
	var quoted = "}"
	var raw = "` + "`{`" + `"
	func brace() string { return "}" }
	// a comment with }
	/* and a block } */
}

Window { Text { text: brace() } }`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if len(f.Setups) != 1 {
		t.Fatalf("setups = %d", len(f.Setups))
	}
	st := f.Setups[0]
	for _, want := range []string{`var quoted = "}"`, "`{`", "func brace()", "/* and a block } */"} {
		if !strings.Contains(st.Code, want) {
			t.Errorf("setup code lost %q:\n%s", want, st.Code)
		}
	}
	if f.Root == nil || f.Root.Name != "Window" {
		t.Fatalf("root = %v", f.Root)
	}
}

// TestParseFuncLit: an inline Go function is a value, with its body captured as
// raw source so .goi operators in it are not tokenized.
func TestParseFuncLit(t *testing.T) {
	src := `Window { Button { onClick: func(value string) string {
	return store.Auth.save(value) + "!"
} } }`
	f, diag := Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	btn := f.Root.Members[0].(*Element)
	lit, ok := btn.Prop("onClick").Value.(*FuncLit)
	if !ok {
		t.Fatalf("value = %#v", btn.Prop("onClick").Value)
	}
	if len(lit.Params) != 1 || lit.Params[0].Name != "value" || lit.Params[0].Type.Name != "string" {
		t.Fatalf("params = %+v", lit.Params)
	}
	if lit.Result == nil || lit.Result.Name != "string" {
		t.Fatalf("result = %+v", lit.Result)
	}
	if !strings.Contains(lit.Body, "store.Auth.save(value)") {
		t.Fatalf("body = %q", lit.Body)
	}
}

// TestParseSubtractionAfterIndex: `items[0]-1` is subtraction, not a negative
// number stuck to the index.
func TestParseSubtractionAfterIndex(t *testing.T) {
	f, diag := Parse([]byte(`A { width: items[0]-1 }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	v, ok := f.Root.Prop("width").Value.(*Binary)
	if !ok || v.Op != "-" {
		t.Fatalf("width value = %T %+v, want a subtraction", f.Root.Prop("width").Value, f.Root.Prop("width").Value)
	}
	if _, ok := v.Right.(*Number); !ok || v.Right.(*Number).Val != 1 {
		t.Fatalf("right operand = %#v, want 1", v.Right)
	}
}
