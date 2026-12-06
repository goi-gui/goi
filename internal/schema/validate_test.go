package schema

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/syntax"
)

func validate(t *testing.T, src string) (*Result, syntax.Diagnostics) {
	t.Helper()
	f, diag := syntax.Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("parse: %v", diag)
	}
	return Validate(f)
}

func TestValidFile(t *testing.T) {
	src := `Window {
		id: main
		title: "Counter"
		width: 480
		Column {
			padding: 16
			spacing: 8
			crossAxisAlign: center
			Text { id: label text: "0" fontSize: 32 color: #222222 }
		}
	}`
	res, diag := validate(t, src)
	if !diag.Empty() {
		t.Fatalf("unexpected: %v", diag)
	}
	if len(res.IDs) != 2 {
		t.Fatalf("ids = %v", res.IDs)
	}
}

func TestStringsNeedQuotes(t *testing.T) {
	good := []string{
		`Window { title: "Counter" }`,
		`setup { var greeting = "hi" }
Window { Text { text: greeting } }`,
		`store Test { labels []string }
Window { Column { for _, label := range store.Test.labels { Text { text: label } } } }`,
		`Window { Icon { icon: home } }`,
		`Window { Icon { icon: "home" } }`,
		`Window { theme: dark }`,
		`Window { Code { language: go text: "x" } }`,
		`Window { TextField { type: numeric } }`,
		`Window { TextField { type: "ABC123" } }`,
		`Window { Text { decoration: underline overline } }`,
		`Window { Breadcrumb { separator: chevron_right } }`,
		`Window { BarChart { categories: ["Direct", "Search"] } }`,
		`store Test { onPick func(name string) }
Window { Button { onClick: func() { store.Test.onPick("x") } } }`,
		`store Test { onPick func(name string) }
setup { var name = "x" }
Window { Button { onClick: func() { store.Test.onPick(name) } } }`,
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("valid string rejected: %v\n%s", diag.Format("x", []byte(src)), src)
		}
	}
	bad := map[string]string{
		`Window { title: Counter }`:                              "not a variable",
		`Window { Text { text: Kaan } }`:                         "not a variable",
		`Window { Button { label: Save } }`:                      "not a variable",
		`Window { Image { src: cover } }`:                        "not a variable",
		`Window { Text { fontFamily: Roboto } }`:                 "not a variable",
		`Window { BarChart { categories: ["Direct", Search] } }`: "not a variable",
		`Window { Table { TableColumn { columnKey: name } } }`:   "not a variable",
		`Window { Map { center: Paris } }`:                       "not a variable",
	}
	for src, want := range bad {
		_, diag := validate(t, src)
		if diag.Empty() || !strings.Contains(diag.Format("x", []byte(src)), want) {
			t.Errorf("got %v, want %q\n%s", diag, want, src)
		}
	}
}

func TestCarouselShrinkIsNumber(t *testing.T) {
	if _, diag := validate(t, `Window { Carousel { shrink: 0.5 } }`); !diag.Empty() {
		t.Fatalf("a numeric shrink was rejected: %v", diag.Format("x", []byte(`Window { Carousel { shrink: 0.5 } }`)))
	}
	if _, diag := validate(t, `Window { Carousel { shrink: "0.5" } }`); diag.Empty() {
		t.Fatal("a quoted shrink was accepted as a number")
	}
}

func TestQuotedColor(t *testing.T) {
	_, diag := validate(t, `Window { background: "#3b82f6" }`)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	_, diag = validate(t, `Window { background: "#xyz" }`)
	if diag.Empty() {
		t.Fatal("expected a color error")
	}
}

// TestFragmentRootCanBeAnyElement is the composition rule: a fragment is a piece
// of a design, so its root is whatever element it draws. Only an entry point must
// be a Window.
func TestFragmentRootCanBeAnyElement(t *testing.T) {
	f, diag := syntax.Parse([]byte(`props { title string }
Column {
	Text { text: props.title }
}`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	// `props.name` is legal in a fragment: the declaration is the type witness.
	if _, diag := Validate(f); !diag.Empty() {
		t.Fatalf("fragment prop rejected: %v", diag)
	}
	if _, diag := ValidateEntry(f); diag.Empty() {
		t.Fatal("an entry point cannot read unbound props")
	}

	f, diag = syntax.Parse([]byte(`Column { Text { text: "x" } }`))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := Validate(f); !diag.Empty() {
		t.Fatalf("fragment root rejected: %v", diag)
	}
	if _, diag := ValidateEntry(f); diag.Empty() {
		t.Fatal("an entry point must be a Window")
	}
}

func TestDiagnosticCases(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
		hint string
	}{
		{"unknown element", `Window { Colum { } }`, "unknown element", "Column"},
		{"unknown property", `Window { titl: "x" }`, "unknown property", "title"},
		{"wrong type", `Window { width: "wide" }`, "expects a number", ""},
		{"wrong bool", `Window { visible: 1 }`, "expects true or false", ""},
		{"unknown enum", `Window { Column { crossAxisAlign: centr } }`, "no value", "center"},
		{"duplicate id", `Window { Text { id: a } Text { id: a } }`, "duplicate id", ""},
		{"bad id", `Window { Text { id: A } }`, "invalid id", ""},
		{"duplicate prop", `Window { width: 1 width: 2 }`, "duplicate property", ""},

		{"leaf with child", `Window { Rectangle { Text { } } }`, "cannot contain", ""},
		{"bad color literal", `Window { background: #12345 }`, "color must be", ""},
		{"bad enum type", `Window { Column { crossAxisAlign: 3 } }`, "expects an identifier", ""},
		{"unknown breakpoint", `Window { width: { md: 1, xxl: 2 } }`, "no breakpoint", "xl"},
		{"unknown responsive breakpoint", `Window { width: responsive { md: 1 xxl: 2 } }`, "no breakpoint", "xl"},
		{"conditional id", `Window { Text { id: conditional { true: a } } }`, "cannot be conditional", ""},
		{"conditional condition not bool", `Window { width: conditional { 1: "x" } }`, "must be a bool", ""},

		{"bad breakpoint value", `Window { width: { md: "wide" } }`, "expects a number", ""},

		{"responsive id", `Window { Text { id: { md: a } } }`, "cannot be responsive", ""},
		{"repeated breakpoint", `Window { width: { md: 1, md: 2 } }`, "repeats the breakpoint", ""},
		{"positioned outside stack", `Window { Column { Positioned { left: 1 } } }`, "direct child of Stack", ""},
		{"slot outside its component", `Window { Column { $popover { } } }`, "slot of Popover", ""},
		{"slot with a property", `Window { Popover { $popover { width: 1 } } }`, "takes elements only", ""},
		{"percent on padding", `Window { padding: 50% }`, "only supported for width, height, size and opacity", ""},
		{"unknown ref id", `Window { Text { id: a width: b.width } }`, "unknown id", ""},
		{"unknown ref prop", `Window { Text { id: a width: a.nope } }`, "has no property", ""},
		{"ref not a number", `Window { Text { id: a text: "x" } Text { width: a.text } }`, "not number", ""},
		{"ref to percent", `Window { Text { id: a width: 50% } Text { width: a.width } }`, "cannot be referenced", ""},
		{"nil on spacing", `Window { Column { spacing: nil } }`, "cannot be nil", ""},
		{"parent on root", `Window { width: parent.width }`, "has no parent", ""},
		{"parent unknown prop", `Window { Column { Text { width: parent.nope } } }`, "has no property", ""},
		{"parent before property", `Window { Column { Text { width: parent.text.width } } }`, "only `parent` can stand", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, diag := syntax.Parse([]byte(tc.src))
			if f != nil && !diag.Empty() {
				// Parser-level rejection is also acceptable for malformed literals.
				if !strings.Contains(diag.Error(), tc.want) {
					t.Fatalf("parse diag %q missing %q", diag.Error(), tc.want)
				}
				return
			}
			_, diag = ValidateEntry(f)
			if diag.Empty() {
				t.Fatalf("expected a diagnostic")
			}
			msg := diag.Error()
			if !strings.Contains(msg, tc.want) {
				t.Fatalf("diagnostics %q missing %q", msg, tc.want)
			}
			if tc.hint != "" && !strings.Contains(msg, tc.hint) {
				t.Fatalf("diagnostics %q missing hint %q", msg, tc.hint)
			}
		})
	}
}

func TestPositionedInStack(t *testing.T) {
	_, diag := validate(t, `Window {
		Stack {
			Positioned { left: 8 top: 8 width: 40 height: 20 }
			Positioned { right: 0 bottom: 0 Text { text: "hi" } }
		}
	}`)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
}

func TestResponsiveValues(t *testing.T) {
	_, diag := validate(t, `Window {
		width: { base: 320, md: 480, lg: 640 }
		background: { md: #123456 }
		Column { padding: { sm: 8 } crossAxisAlign: { lg: center } }
	}`)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
}

func TestExpressionValues(t *testing.T) {
	_, diag := validate(t, `Window {
		width: 400
		Column {
			Rectangle { id: a width: 120 height: 40 }
			Rectangle { id: b width: a.width / 2 height: 25% }
			Rectangle { id: c width: (a.width + b.width) * 0.5 - 4 }
			Rectangle { id: d width: { base: 50%, md: a.width - 8 } }
			Rectangle { id: e width: a.width-8 }
			Rectangle { id: f width: parent.width / 2 marginTop: -10 marginLeft: nil }
			Rectangle { id: nils width: nil height: nil size: nil minWidth: nil maxWidth: nil }
			Column {
				width: 50%
				Rectangle { id: pct width: parent.width / 2 }
				Rectangle { id: g width: parent.parent.width / 3 }
				Rectangle { id: h width: f.parent.width / 4 }
			}
		}
	}`)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
}

// TestColorRoles checks the names a .goi file can use for a color. A bare word
// may be a theme role or a name the app defines with ui.SetCustomColor, which
// the schema cannot see, so both pass validation; the runtime warns about a
// name nobody defined.
func TestColorRoles(t *testing.T) {
	_, diag := validate(t, `Window {
		background: theme.surface
		Column {
			Rectangle { id: a background: theme.surfaceContainerHigh borderColor: theme.outlineVariant }
			Text { text: "hi" color: theme.onSurfaceVariant }
			Text { text: "custom" color: customColor.myBrand }
		}
	}`)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
}

func TestVisibleOnComponents(t *testing.T) {
	_, diag := validate(t, `Window {
		Column {
			Button { label: "hidden" visible: false }
			Card { label: "responsive" visible: { base: true, md: false } }
			IconButton { icon: home visible: true }
		}
	}`)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
}

// TestEveryPropertyAcceptsPlainAndResponsive pins the rule that a property
// which takes a breakpoint map always takes its plain literal too.
func TestEveryPropertyAcceptsPlainAndResponsive(t *testing.T) {
	for _, name := range ElementNames() {
		def, _ := Lookup(name)
		for _, pd := range def.Attrs {
			if pd.Type == TypeID || pd.Type == TypeTransition || pd.Type == TypeEffect {
				// An id names a node, a transition and an effect are blocks that
				// describe motion rather than a value a breakpoint can swap.
				continue
			}
			val := plainValue(pd)
			v := &validator{
				ids:   map[*syntax.Element]string{},
				elems: map[string]*syntax.Element{},
				seen:  map[string]syntax.Pos{},
			}
			e := &syntax.Element{Name: name}
			v.checkLiteral(e, &pd, val)
			v.checkMap(e, &pd, &syntax.Map{Entries: []syntax.MapEntry{{Key: "md", Value: val}}})
			if !v.diag.Empty() {
				t.Errorf("%s.%s rejects a plain or responsive value: %v", name, pd.Name, v.diag)
			}
		}
	}
}

func plainValue(pd Prop) syntax.Value {
	switch pd.Type {
	case TypeString:
		if pd.Name == "decoration" {
			return &syntax.String{Val: "underline"}
		}
		if pd.Name == "values" {
			return &syntax.String{Val: "1, 2"}
		}
		return &syntax.String{Val: "x"}
	case TypeNumber:
		return &syntax.Number{Val: 1}
	case TypeBool:
		return &syntax.Bool{Val: true}
	case TypeColor:
		return &syntax.Color{RGBA: 0x112233FF}
	case TypeEnum:
		if len(pd.Enum) > 0 {
			return &syntax.Ident{Val: pd.Enum[0]}
		}
	case TypeShadow:
		return &syntax.Shadow{Layers: []syntax.ShadowLayer{{X: 1, Y: 1}}}
	case TypeList:
		item := plainValue(Prop{Type: pd.Elem})
		return &syntax.List{Items: []syntax.Value{item}}
	case TypeCoords:
		return &syntax.List{Items: []syntax.Value{
			&syntax.Number{Val: 28}, &syntax.Number{Val: 41},
		}}
	case TypeScalar:
		return &syntax.String{Val: "x"}
	case TypeRotate:
		return &syntax.Rotate{Angle: 90}
	case TypeScale:
		return &syntax.Scale{X: 2, Y: 1, Z: 1}
	case TypeDuration:
		return &syntax.Duration{Val: 500 * time.Millisecond}
	case TypeThemeTransition:
		return &syntax.ThemeTransition{Name: "crossfade", Duration: 500 * time.Millisecond}
	case TypeBackdropBlur:
		return &syntax.Number{Val: 6}
	}
	return &syntax.Ident{Val: "start"}
}

func TestAllDiagnosticsReported(t *testing.T) {
	src := `Window {
		width: "a"
		height: "b"
		Colum { }
	}`
	f, _ := syntax.Parse([]byte(src))
	_, diag := Validate(f)
	if len(diag) < 3 {
		t.Fatalf("expected 3+ diagnostics, got %d: %v", len(diag), diag)
	}
}

func TestDiagnosticHasPosition(t *testing.T) {
	f, _ := syntax.Parse([]byte("Window {\n  width: \"x\"\n}\n"))
	_, diag := Validate(f)
	if len(diag) != 1 {
		t.Fatalf("got %d", len(diag))
	}
	got := diag.Format("app.goi", []byte("Window {\n  width: \"x\"\n}\n"))
	if !strings.Contains(got, "app.goi:2:10:") {
		t.Fatalf("missing position: %s", got)
	}
	if !strings.Contains(got, "width: \"x\"") || !strings.Contains(got, "^") {
		t.Fatalf("missing snippet: %s", got)
	}
}

func TestSchemaDefaultsAreTyped(t *testing.T) {
	win, ok := Lookup("Window")
	if !ok {
		t.Fatal("no Window")
	}
	for _, p := range win.Attrs {
		switch p.Type {
		case TypeNumber:
			if _, ok := p.Default.(float64); !ok {
				t.Errorf("%s default is %T, want float64", p.Name, p.Default)
			}
		case TypeBool:
			if _, ok := p.Default.(bool); !ok {
				t.Errorf("%s default is %T, want bool", p.Name, p.Default)
			}
		case TypeColor:
			if _, ok := p.Default.(uint32); !ok {
				t.Errorf("%s default is %T, want uint32", p.Name, p.Default)
			}
		case TypeString:
			if _, ok := p.Default.(string); !ok {
				t.Errorf("%s default is %T, want string", p.Name, p.Default)
			}
		}
	}
}

func TestCommonPropsOnEveryElement(t *testing.T) {
	for _, name := range ElementNames() {
		e, _ := Lookup(name)
		for _, want := range []string{"id", "width", "padding", "background", "visible"} {
			if e.Prop(want) == nil {
				t.Errorf("%s is missing common property %s", name, want)
			}
		}
	}
}

// TestIfBlockValidation keeps the block honest: a condition must be a bool, a
// leaf cannot hold one, and an arm holds elements, not properties.
func TestIfBlockValidation(t *testing.T) {
	bad := map[string]string{
		"Window {\n\tColumn {\n\t\tif 5 {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}":                                              "must be a bool",
		"Window {\n\tColumn {\n\t\tif \"x\" {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}":                                          "must be a bool",
		"Window {\n\tColumn {\n\t\tif loading {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}":                                        "must be a bool",
		"Window {\n\tText {\n\t\tif app.dark {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}":                                         "cannot contain child elements",
		"Window {\n\tColumn {\n\t\tif app.dark {\n\t\t\ttext: \"a\"\n\t\t}\n\t}\n}":                                                "cannot declare the property",
		"Window {\n\tColumn {\n\t\tif box.checked {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}":                                    "references unknown id",
		"Window {\n\tColumn {\n\t\tText { id: label text: \"x\" }\n\t\tif label.text {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}": "is string, not bool",
	}
	for src, want := range bad {
		_, diag := validate(t, src)
		if diag.Empty() {
			t.Errorf("%q was accepted", src)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", src, got, want)
		}
	}

	good := []string{
		"Window {\n\tColumn {\n\t\tif app.dark {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}",
		"Window {\n\tColumn {\n\t\tif window.width > 900 {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}",
		"Window {\n\tColumn {\n\t\tCheckbox { id: box checked: true }\n\t\tif box.checked {\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}",
		"Window {\n\tColumn {\n\t\tif app.dark {\n\t\t\tText { text: \"a\" }\n\t\t} else {\n\t\t\tRow { }\n\t\t}\n\t}\n}",
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("%s: %v", src, diag.Format("<src>", []byte(src)))
		}
	}
}

// TestSwitchBlockValidation checks what Go rejects about a switch: an arm holds
// elements, and there is at most one default.
func TestSwitchBlockValidation(t *testing.T) {
	bad := map[string]string{
		"Window {\n\tColumn {\n\t\tswitch app.os {\n\t\tdefault:\n\t\t\tText { text: \"a\" }\n\t\tdefault:\n\t\t\tText { text: \"b\" }\n\t\t}\n\t}\n}": "at most one default",
		"Window {\n\tColumn {\n\t\tswitch app.os {\n\t\tcase \"x\":\n\t\t\ttext: \"a\"\n\t\t}\n\t}\n}":                                                 "cannot declare the property",
		"Window {\n\tText {\n\t\tswitch app.os {\n\t\tcase \"x\":\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}":                                          "cannot contain child elements",
	}
	for src, want := range bad {
		_, diag := validate(t, src)
		if diag.Empty() {
			t.Errorf("%q was accepted", src)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", src, got, want)
		}
	}

	good := []string{
		"Window {\n\tColumn {\n\t\tswitch app.os {\n\t\tcase \"linux\", \"darwin\":\n\t\t\tText { text: \"unix\" }\n\t\tdefault:\n\t\t\tText { text: \"other\" }\n\t\t}\n\t}\n}",
		"Window {\n\tColumn {\n\t\tswitch window.width > 900 ? \"wide\" : \"narrow\" {\n\t\tcase \"wide\":\n\t\t\tText { text: \"a\" }\n\t\t}\n\t}\n}",
		"Window {\n\tColumn {\n\t\tfor _, row := range store.Test.rows {\n\t\t\tswitch row.title {\n\t\t\tcase \"a\":\n\t\t\t\tText { text: row.title }\n\t\t\t}\n\t\t}\n\t}\n}",
	}
	for _, src := range good {
		full := "store Test { rows []row }\ntype row struct { title string }\n"
		if !strings.Contains(src, "store.Test.rows") {
			full = ""
		}
		if _, diag := validate(t, full+src); !diag.Empty() {
			t.Errorf("%s: %v", src, diag.Format("<src>", []byte(full+src)))
		}
	}
}

// TestBuiltinCallInANumberProperty is the docs bug: `width: max(120, …)` is a
// number at runtime, so the validator must not call it a handler call.
func TestBuiltinCallInANumberProperty(t *testing.T) {
	for _, src := range []string{
		"Window {\n\tRectangle { width: max(120, min(window.width / 3, 480)) }\n}",
		"Window {\n\tRectangle { height: min(80, window.height) }\n}",
	} {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("%s: %v", src, diag.Format("<src>", []byte(src)))
		}
	}
	// A handler call is still not a number.
	src := "store Test {\nonOpen func()\n}\nWindow {\n\tRectangle { width: store.Test.onOpen() }\n}"
	if _, diag := validate(t, src); diag.Empty() {
		t.Error("a handler call was accepted as a width")
	}
}

// TestBlockSamplesAreTheShippedDocs guards the examples in the docs site's
// syntax page: they are what a reader copies, so they must validate. A snippet
// may be a fragment of a file (the `data` block alone, a Window alone), so the
// page's own declarations are read once and prepended when the snippet needs
// them. The docs live in the sibling goi-gui/docs repository, so CI without
// that checkout skips the test.
func TestBlockSamplesAreTheShippedDocs(t *testing.T) {
	pagePath := "../../../docs/src/content/docs/syntax.md"
	if _, err := os.Stat(pagePath); err != nil {
		if os.IsNotExist(err) {
			t.Skip("docs site is not checked out next to the repo")
		}
		t.Fatal(err)
	}
	body, err := os.ReadFile(pagePath)
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)
	blocks := regexp.MustCompile("(?s)```goi\n(.*?)```").FindAllStringSubmatch(page, -1)
	// The declarations live in their own snippet; a Window snippet that uses
	// them is checked with them prepended.
	var prelude string
	for _, b := range blocks {
		if strings.HasPrefix(strings.TrimSpace(b[1]), "store ") {
			prelude = b[1]
			break
		}
	}
	for _, block := range blocks {
		src := block[1]
		if !strings.Contains(src, "if ") && !strings.Contains(src, "for ") && !strings.Contains(src, "switch ") {
			continue
		}
		if !strings.Contains(src, "Window") {
			continue // a declaration snippet, checked below
		}
		full := prelude + src
		if strings.Contains(src, "bridge ") || strings.Contains(src, "data ") {
			full = src
		}
		if _, diag := validate(t, full); !diag.Empty() {
			t.Errorf("../docs/src/content/docs/syntax.md block:\n%s\n%v", src, diag.Format("doc", []byte(full)))
		}
	}
}

// TestSetupCallArity reports a setup call with the wrong argument count, so the
// editor shows it instead of only the interpreter at run time.
func TestSetupCallArity(t *testing.T) {
	good := `setup {
	func pair(a, b uint) uint { return a + b }
}

Window { Column { gap: pair(1, 2) } }`
	if _, diag := validate(t, good); !diag.Empty() {
		t.Fatalf("a valid setup call was rejected: %v", diag.Format("<src>", []byte(good)))
	}

	bad := `setup {
	func pair(a, b uint) uint { return a + b }
}

Window { Column { gap: pair(1) } }`
	_, diag := validate(t, bad)
	if diag.Empty() {
		t.Fatal("a setup call with one argument for two parameters was accepted")
	}
	if got := diag.Format("<src>", []byte(bad)); !strings.Contains(got, "pair takes 2 argument(s), got 1") {
		t.Fatalf("diagnostic = %s", got)
	}
}

// TestSetupFunctionCallFeedsANumber lets a setup function's declared result
// type decide whether its call can feed a number property. The call is not a
// handler just because it is a call.
func TestSetupFunctionCallFeedsANumber(t *testing.T) {
	good := `store Test {
	usage    uint
	capacity uint
}

setup {
	func percent(usage, capacity uint) float64 {
		return float64(usage) / float64(capacity) * 100
	}
}

Window { Column { LinearProgress { value: percent(store.Test.usage, store.Test.capacity) } } }`
	if _, diag := validate(t, good); !diag.Empty() {
		t.Fatalf("a float64 setup result was rejected: %v", diag.Format("<src>", []byte(good)))
	}

	bad := `setup {
	func label() string { return "" }
}

Window { Column { LinearProgress { value: label() } } }`
	if _, diag := validate(t, bad); diag.Empty() {
		t.Fatal("a string setup result fed a number property")
	}
}

// TestDataValidation checks the declarations and the two references a design can
// make: `store.Test.name` and a loop variable's field.
func TestDataValidation(t *testing.T) {
	bad := map[string]string{
		"store Test { rows []nope }\nWindow { }":                                     "unknown type",
		"store Test { rows list }\nWindow { }":                                       "unknown type",
		"store Test { data bool }\nWindow { }":                                       "is a reserved name",
		"store Test { rows []row }\ntype row struct { a string, a int }\nWindow { }": "repeats the field",
		"store Test { rows []row }\ntype row struct { a string }\nWindow {\n\tColumn {\n\t\tfor _, r := range store.Test.rows {\n\t\t\tText { text: r.nope }\n\t\t}\n\t}\n}":                           "has no field",
		"store Test { rows []row }\ntype row struct { a string }\nWindow {\n\tColumn {\n\t\tfor _, r := range store.Test.rows {\n\t\t\tCheckbox { checked: r.a }\n\t\t}\n\t}\n}":                       "is string, not bool",
		"store Test { rows []row }\ntype row struct { a string }\nWindow {\n\tColumn {\n\t\tfor _, r := range store.Test.missing {\n\t\t\tText { text: r.a }\n\t\t}\n\t}\n}":                           "has no field",
		"store Test { rows bool }\nWindow {\n\tColumn {\n\t\tfor _, r := range store.Test.rows {\n\t\t\tText { text: \"x\" }\n\t\t}\n\t}\n}":                                                           "cannot range over",
		"store Test { rows []row }\ntype row struct { a string }\nWindow {\n\tColumn {\n\t\tText { text: store.Test.rows }\n\t}\n}":                                                                    "walk it with for",
		"store Test { flag bool }\nWindow {\n\tColumn {\n\t\tText { text: store.Test.flag }\n\t}\n}":                                                                                                   "is bool, not string",
		"store Test { rows []row }\ntype row struct { a string }\nWindow {\n\tColumn {\n\t\tfor _, r := range store.Test.rows {\n\t\t\tif r.a {\n\t\t\t\tText { text: \"x\" }\n\t\t\t}\n\t\t}\n\t}\n}": "is string, not bool",
		"store Test { device Row }\ntype Row struct { name string }\nWindow {\n\tColumn {\n\t\tText { text: store.Test.device.Nope }\n\t}\n}":                                                          "has no field",
		"store Test { device Row }\ntype Row struct { name string }\nWindow {\n\tColumn {\n\t\tfor _, x := range store.Test.device.name {\n\t\t\tText { text: x }\n\t\t}\n\t}\n}":                      "cannot range over",
		"store Test { rows []row }\ntype row struct { a string }\nWindow {\n\tColumn {\n\t\tfor _, app := range store.Test.rows {\n\t\t\tText { text: app.a }\n\t\t}\n\t}\n}":                          "reserved name",
	}
	for src, want := range bad {
		_, diag := validate(t, src)
		if diag.Empty() {
			t.Errorf("%q was accepted", src)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", src, got, want)
		}
	}

	good := []string{
		"store Test { rows []row }\ntype row struct { a string }\nWindow {\n\tColumn {\n\t\tfor i, r := range store.Test.rows {\n\t\t\tText { text: r.a }\n\t\t\tText { text: formatf(\"%d\", i) }\n\t\t}\n\t}\n}",
		"store Test { flag bool }\nWindow {\n\tColumn {\n\t\tif store.Test.flag {\n\t\t\tText { text: \"on\" }\n\t\t}\n\t}\n}",
		"store Test { count int }\nWindow {\n\tColumn {\n\t\tText { text: formatf(\"%d items\", store.Test.count) }\n\t}\n}",
		"store Test { temps map[string]float64 }\nWindow {\n\tColumn {\n\t\tText { text: formatf(\"%.1f\", store.Test.temps[\"cpu\"]) }\n\t\tLinearProgress { value: store.Test.temps[\"cpu\"] }\n\t}\n}",
		"store Test { device Row }\ntype Row struct { name string\n apps []App }\ntype App struct { name string }\nWindow {\n\tColumn {\n\t\tText { text: store.Test.device.name }\n\t\tText { text: formatf(\"%d\", len(store.Test.device.apps)) }\n\t\tfor _, installed := range store.Test.device.apps {\n\t\t\tText { text: installed.name }\n\t\t}\n\t}\n}",
		"props { device Row }\ntype Row struct { name string\n apps []App }\ntype App struct { name string }\nColumn {\n\tText { text: props.device.name }\n\tText { text: formatf(\"%d\", len(props.device.apps)) }\n\tfor _, installed := range props.device.apps {\n\t\tText { text: installed.name }\n\t}\n}",
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("%s: %v", src, diag.Format("<src>", []byte(src)))
		}
	}
}

// TestBridgeEvents
// the handler calls an event property accepts.
func TestBridgeEvents(t *testing.T) {
	good := []string{
		"store Test { rows []row\n onOpen func(id string) }\ntype row struct { id string }\nWindow {\n\tColumn {\n\t\tfor _, row := range store.Test.rows {\n\t\t\tButton { label: \"x\" onClick: func() { store.Test.onOpen(row.id) } }\n\t\t}\n\t}\n}",
		"store Test { onToggle func(on bool) }\nWindow {\n\tColumn {\n\t\tCheckbox { label: \"x\" onToggle: store.Test.onToggle }\n\t}\n}",
		"store Test { onVolume func(v float64) }\nWindow {\n\tColumn {\n\t\tSlider { onChange: store.Test.onVolume }\n\t}\n}",
		"store Test { onOpen func(id string) }\nWindow {\n\tColumn {\n\t\tButton { label: \"x\" onClick: func() { store.Test.onOpen(\"42\") } }\n\t}\n}",
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("%s: %v", src, diag.Format("<src>", []byte(src)))
		}
	}

	bad := map[string]string{
		"store Test { onOpen func(id string) }\nWindow {\n\tButton { label: \"x\" onClick: store.Test.nope }\n}":      "no handler",
		"store Test { onOpen func(id string) }\nWindow {\n\tButton { label: \"x\" onClick: store.Test.onOpen }\n}":    "signature",
		"store Test { onOpen func(id string) }\nWindow {\n\tButton { label: \"x\" onClick: \"x\" }\n}":                "expects a function value",
		"store Test { count int }\nWindow {\n\tButton { label: \"x\" onClick: store.Test.count }\n}":                  "is a value, not a handler",
		"store Test { onOpen func(id string) }\nWindow {\n\tCheckbox { label: \"x\" onToggle: store.Test.onOpen }\n}": "signature",
	}
	for src, want := range bad {
		if want == "" {
			continue
		}
		_, diag := validate(t, src)
		if diag.Empty() {
			t.Errorf("%q was accepted", src)
			continue
		}
		if got := diag.Format("<src>", []byte(src)); !strings.Contains(got, want) {
			t.Errorf("%q gave %s, want %q", src, got, want)
		}
	}
}

// TestPropsAreTyped is the contract of the props block: the declared type is
// what the reference is checked against, a default must fit that type, and an
// undeclared prop is a typo, not a silent zero value.
func TestPropsAreTyped(t *testing.T) {
	ok := `props {
	title string
	width float64
	accent color
	on bool
}
Column {
	spacing: props.width
	Text { text: props.title color: props.accent visible: props.on }
}`
	f, diag := syntax.Parse([]byte(ok))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := Validate(f); !diag.Empty() {
		t.Fatalf("a well-typed fragment was rejected: %v", diag)
	}

	cases := []struct{ name, src, want string }{
		{"wrong consuming type", `props { count float64 }
Column { Text { visible: props.count } }`, `prop "count" is number, not bool`},
		{"stray default", `props { title float64 = 1 }
Column { }`, "has no default"},
		{"not a type", `props { title text }
Column { }`, `unknown type "text"`},
		{"undeclared", `props { a string }
Column { Text { text: props.b } }`, `no prop "b"`},
		{"duplicate", `props { a string, a float64 }
Column { }`, `duplicate prop "a"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, diag := syntax.Parse([]byte(tc.src))
			if !diag.Empty() {
				// Some of these are rejected before validation.
				if !strings.Contains(diag[0].Message, tc.want) {
					t.Fatalf("parse message = %q, want %q", diag[0].Message, tc.want)
				}
				return
			}
			_, diag = Validate(f)
			if diag.Empty() {
				t.Fatal("expected a diagnostic")
			}
			if !strings.Contains(diag[0].Message, tc.want) {
				t.Fatalf("message = %q, want %q", diag[0].Message, tc.want)
			}
		})
	}
}

// TestPropsCarryListsAndHandlers pins the two composite prop forms and the
// mistakes around them.
func TestPropsCarryListsAndHandlers(t *testing.T) {
	ok := `props {
	rows []ticket
	onOpen func(id string)
	count float64
}
type ticket struct { title string }
Column {
	for _, row := range props.rows {
		Text { text: row.title onClick: func() { props.onOpen(row.title) } }
	}
	Text { text: formatf("%d items", props.count) }
}`
	f, diag := syntax.Parse([]byte(ok))
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := Validate(f); !diag.Empty() {
		t.Fatalf("a well-formed fragment was rejected: %v", diag)
	}

	cases := []struct{ name, src, want string }{
		{"unknown shape", `props { rows []nope }
Column { }`, `unknown type "nope"`},
		{"list prop in a value", `type t struct { a string }
props { rows []t }
Column { Text { text: props.rows } }`, "walk it with for"},
		{"handler prop in a value", `props { onOpen func(id string) }
Column { Text { text: props.onOpen } }`, "is a handler; call it"},
		{"handler default", `props { onOpen func(id string) = nil }
Column { }`, "has no default"},
		{"shape field default", `type t struct { a string = "x" }
Column { }`, "has no default"},
		{"formatf on a number", `Column { Rectangle { width: formatf("%d", 1) } }`, "returns string, not number"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, diag := syntax.Parse([]byte(tc.src))
			if !diag.Empty() {
				// Some of these are rejected before validation.
				if !strings.Contains(diag[0].Message, tc.want) {
					t.Fatalf("parse message = %q, want %q", diag[0].Message, tc.want)
				}
				return
			}
			_, diag = Validate(f)
			if diag.Empty() {
				t.Fatal("expected a diagnostic")
			}
			if !strings.Contains(diag[0].Message, tc.want) {
				t.Fatalf("message = %q, want %q", diag[0].Message, tc.want)
			}
		})
	}
}

// TestRichTextChildrenAreText is the guard on the one element whose children
// are data: a run is a Text, so anything else is rejected at the file.
func TestRichTextChildrenAreText(t *testing.T) {
	_, diag := validate(t, `Window {
		RichText {
			Text { text: "one" }
			Text { text: "two" fontWeight: bold }
			Text { text: "three" fontStyle: italic decoration: underline }
		}
	}`)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	_, diag = validate(t, `Window {
		RichText {
			Button { label: "no" }
		}
	}`)
	if diag.Empty() {
		t.Fatal("a Button inside a RichText passed validation")
	}
	if !strings.Contains(diag.Error(), "each one is a Text") {
		t.Fatalf("diagnostic = %v", diag)
	}
}

// TestChartChildrenAreSeries checks the two rules a chart's data has: only a
// ChartSeries goes inside one, and a ChartSeries belongs to a chart.
func TestChartChildrenAreSeries(t *testing.T) {
	for _, kind := range []string{"LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart", "GaugeChart"} {
		cats := `categories: ["Jan", "Feb"]`
		if kind == "GaugeChart" {
			// A gauge is one value against its range, so it has no categories.
			cats = ""
		}
		src := `Window { ` + kind + ` {
			` + cats + `
			ChartSeries { label: "2026" values: [12, 18] }
			ChartSeries { values: [1] color: theme.tertiary }
		} }`
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("%s: %v", kind, diag)
		}
		bad := `Window { ` + kind + ` { Text { text: "no" } } }`
		_, diag := validate(t, bad)
		if diag.Empty() {
			t.Fatalf("%s accepted a Text child", kind)
		}
		if !strings.Contains(diag.Error(), "each one is a ChartSeries") {
			t.Errorf("%s diagnostic = %v", kind, diag)
		}
	}
	_, diag := validate(t, `Window { Column { ChartSeries { values: [1] } } }`)
	if diag.Empty() || !strings.Contains(diag.Error(), "direct child of a chart") {
		t.Fatalf("a ChartSeries outside a chart: %v", diag)
	}
}

// TestChartListsAreLists keeps the list properties honest: a number list takes
// numbers, a colour list takes literals and namespaced roles, and a bare role
// name is rejected with the form to write instead.
func TestChartListsAreLists(t *testing.T) {
	ok := []string{
		`Window { LineChart { ChartSeries { values: [12, 18, 9] } } }`,
		`Window { LineChart { ChartSeries { values: [0, -2.5, 4000] } } }`,
		`Window { LineChart { ChartSeries { values: [] } } }`,
		`Window { PieChart { ChartSeries { colors: [theme.primary, theme.tertiary, #c62828] } } }`,
		`Window { PieChart { ChartSeries { colors: ["rgb(198, 40, 40)", red] } } }`,
		`Window { BarChart { categories: ["Direct", "Search"] } }`,
	}
	for _, src := range ok {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("%s: %v", src, diag)
		}
	}
	bad := map[string]string{
		`Window { LineChart { ChartSeries { values: "12, 18" } } }`: "a list like",
		`Window { LineChart { ChartSeries { values: [12, x] } } }`:  "expected a number",
		`Window { PieChart { ChartSeries { colors: [primary] } } }`: "theme.primary",
		`Window { PieChart { ChartSeries { colors: ["#zz"] } } }`:   "not a colour",
		`Window { BarChart { categories: "Direct" } }`:              "a list like",
	}
	for src, want := range bad {
		_, diag := validate(t, src)
		if diag.Empty() {
			t.Errorf("%s passed", src)
			continue
		}
		if !strings.Contains(diag.Error(), want) {
			t.Errorf("%s diagnostic = %v, want %q", src, diag, want)
		}
	}
}

// TestLoopControlsNeedALoop rejects a continue or break that is not inside a for
// body, and accepts both in one.
func TestLoopControlsNeedALoop(t *testing.T) {
	for _, stmt := range []string{"continue", "break"} {
		if _, diag := validate(t, "Window { Column { "+stmt+" } }"); diag.Empty() {
			t.Fatalf("%s outside a loop was accepted", stmt)
		}
	}
	src := `Window {
	Column {
		for i := range 3 {
			if i == 1 { continue }
			if i == 2 { break }
			Text { text: "x" }
		}
	}
}`
	if _, diag := validate(t, src); !diag.Empty() {
		t.Fatalf("loop controls rejected: %v", diag)
	}
}

// TestBackdropBlurGradient accepts the old radius and both gradient spellings,
// and rejects a gradient whose stops are colours instead of radii.
func TestBackdropBlurGradient(t *testing.T) {
	for _, src := range []string{
		`Window { Column { backdropBlur: 6 } }`,
		`Window { Column { backdropBlur: linear-gradient(90deg, 0 0%, 6 60%, 0 100%) } }`,
		`Window { Column { backdropBlur: radial-gradient(circle, 0 0, 6 100, 0 260) } }`,
		`Window { Column { backdropBlur: max(2, 4) } }`,
	} {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Fatalf("%s: %v", src, diag)
		}
	}
	if _, diag := validate(t, `Window { Column { backdropBlur: linear-gradient(90deg, red 0%, blue 100%) } }`); diag.Empty() {
		t.Fatal("a colour gradient passed as a blur gradient")
	}
}

// TestHeroValidates checks the shared-element wrapper and its duration.
func TestHeroValidates(t *testing.T) {
	if _, diag := validate(t, `Window { Hero { tag: "pic" duration: 300ms Rectangle { width: 10 height: 10 } } }`); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := validate(t, `Window { Hero { tag: "pic" Rectangle { width: 10 height: 10 } } }`); !diag.Empty() {
		t.Fatalf("default duration: %v", diag)
	}
}

// TestScrollMethodsValidate covers the six scroll shortcuts, their numeric and
// duration arguments, and a wrong duration.
func TestScrollMethodsValidate(t *testing.T) {
	ok := `Window { Column {
		id: page
		Button { onClick: func() { page.scrollTo(200) } }
		Button { onClick: func() { page.scrollToSmooth(200, 500000000) } }
		Button { onClick: func() { page.scrollToNthChild(5) } }
		Button { onClick: func() { page.scrollToNthChild(5, "center") } }
		Button { onClick: func() { page.scrollToNthChildSmooth(5, 500000000) } }
		Button { onClick: func() { page.scrollToChild("row") } }
		Button { onClick: func() { page.scrollToChild("row", "end") } }
	} }`
	if _, diag := validate(t, ok); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	// A method that needs arguments is not a bare value.
	for _, src := range []string{
		`Window { Column { id: page Button { onClick: page.scrollTo } } }`,
		`Window { Column { id: page Button { onClick: page.scrollToChild } } }`,
	} {
		if _, diag := validate(t, src); diag.Empty() {
			t.Fatalf("%s passed", src)
		}
	}
}

// TestStateRefValidation checks the state a design can read from another
// element: the same keys a state modifier matches, and always a bool.
func TestStateRefValidation(t *testing.T) {
	good := []string{
		`Window { Column { Text { id: t visible: parent.state.hover } } }`,
		`Window { Column { id: card Text { visible: card.state.focus } } }`,
		`Window { Column { id: card Text { visible: card.parent.state.hover } } }`,
		`Window { Column { Text { text: conditional { parent.state.hover: "over" default: "off" } } } }`,
		`Window { Column { id: card Text { visible: conditional { card.state.pressed: true } } } }`,
		`store Test { onHover func(hover bool) }
Window { Column { Button { onClick: func() { store.Test.onHover(parent.state.hover) } } } }`,
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("valid state reference rejected: %v\n%s", diag.Format("x", []byte(src)), src)
		}
	}
	bad := []struct {
		name, src, want string
	}{
		{"unknown state", `Window { Column { Text { visible: parent.state.hovr } } }`, "no state"},
		{"default state", `Window { Column { Text { visible: parent.state.default } } }`, "no state"},
		{"not a bool", `Window { Column { Text { width: parent.state.hover } } }`, "is a bool"},
		{"only parent steps", `Window { Column { Text { visible: parent.foo.state.hover } } }`, "only `parent`"},
		{"unknown id", `Window { Column { Text { visible: ghost.state.hover } } }`, "unknown id"},
	}
	for _, c := range bad {
		if _, diag := validate(t, c.src); diag.Empty() || !strings.Contains(diag.Format("x", []byte(c.src)), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, diag, c.want)
		}
	}
}

func TestStateModifierValidation(t *testing.T) {
	bad := []struct {
		name, src, want string
	}{
		{"unknown state", `Window { Rectangle { background: state { hovr: red } } }`, "no state"},
		{"repeated state", `Window { Rectangle { background: state { hover: red hover: blue } } }`, "repeats the state"},
		{"state id", `Window { Text { id: state { hover: a } } }`, "cannot be state"},
		{"state type", `Window { Text { background: state { hover: 1 } } }`, "expects a color"},
		{"conditional default repeated", `Window { Column { gap: conditional { default: 1 default: 2 } } }`, "repeats the default"},
	}
	for _, c := range bad {
		if _, diag := validate(t, c.src); diag.Empty() || !strings.Contains(diag.Format("x", []byte(c.src)), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, diag, c.want)
		}
	}
	good := []string{
		`Window { Rectangle { background: state { default: red hover: blue active: green } } }`,
		`Window { Column { gap: responsive { base: 4 sm: state { hover: 8 } } } }`,
		`store Test { wide bool }
Window { Column { gap: conditional { store.Test.wide: state { default: 8 hover: 12 } default: 4 } } }`,
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("valid modifier rejected: %v\n%s", diag, src)
		}
	}
}

// TestScrollEventFields checks the three scroll handlers: the payload fields
// feed the declared handler parameters, and a typo is a diagnostic.
func TestScrollEventFields(t *testing.T) {
	good := `store Test {
		onMoved func(x float64, y float64, maxX float64, maxY float64, byUser bool)
		onEnd func()
		onStart func()
	}
	Window {
		Column {
			id:              page
			scroll:          true
			onScroll:        func(x float64, y float64, maxX float64, maxY float64, byUser bool) { store.Test.onMoved(x, y, maxX, maxY, byUser) }
			onScrollToEnd:   store.Test.onEnd
			onScrollToStart: store.Test.onStart
		}
	}`
	if _, diag := validate(t, good); !diag.Empty() {
		t.Fatalf("scroll handlers rejected: %v", diag)
	}
	bad := `store Test { onMoved func(x float64) }
	Window { Column { scroll: true onScroll: func(x float64) {} } }`
	if _, diag := validate(t, bad); diag.Empty() || !strings.Contains(diag.Format("x", []byte(bad)), "signature") {
		t.Fatalf("wrong signature: %v", diag)
	}
	// Any element can scroll, so Text takes the events too.
	if _, diag := validate(t, `store Test { onEnd func() }
Window { Text { text: "x" onScrollToEnd: store.Test.onEnd } }`); !diag.Empty() {
		t.Fatalf("Text scroll event: %v", diag)
	}
}

// TestConditionalBareBool: a conditional key can be a setup bool by its bare
// name, which is how a toggle reads, but a non-bool name is still an error.
func TestConditionalBareBool(t *testing.T) {
	good := `setup {
	var open = false
	func toggle() { open = !open }
}

Window { Column { height: conditional { open: 120 !open: 0 } } }`
	if _, diag := validate(t, good); !diag.Empty() {
		t.Fatalf("a setup bool condition was rejected: %v", diag.Format("<src>", []byte(good)))
	}

	bad := `setup {
	var name = "x"
}

Window { Column { height: conditional { name: 10 } } }`
	_, diag := validate(t, bad)
	if diag.Empty() {
		t.Fatal("a string setup value was accepted as a condition")
	}
	if got := diag.Format("<src>", []byte(bad)); !strings.Contains(got, "a condition must be a bool") {
		t.Fatalf("diagnostic = %s", got)
	}
}

// TestCallPositions checks where a setup, bridge or props call can stand and
// what its result may feed. A boolean position needs a bool result; any other
// type has to be compared into one.
func TestCallPositions(t *testing.T) {
	good := []string{
		`setup { func s() string { return "x" } }
Window { Text { text: s() } }`,
		`setup { func n() int { return 1 } }
Window { Text { text: n() } }`,
		`setup { func ok() bool { return true } }
Window { Column { if ok() { Text { text: "x" } } } }`,
		`setup { func n() int { return 1 } }
Window { Column { if n() == 1 { Text { text: "x" } } } }`,
		`setup { func rows() []string { return []string{"a"} } }
Window { Column { for _, v := range rows() { Text { text: v } } } }`,
		`setup { func count() int { return 2 } }
Window { Column { for i := range count() { Text { text: formatf("%d", i) } } } }`,
		`setup { func fire() {} }
Window { Button { onClick: fire } }`,
		`setup { var f = func(n int) int { return n } }
Window { Text { text: f(1) } }`,
		`store Test { s() string }
Window { Text { text: store.Test.s() } }`,
		`store Test { ok() bool }
Window { Column { if store.Test.ok() { Text { text: "x" } } } }`,
		`store Test { ok() bool }
Window { Column { height: conditional { store.Test.ok(): 10 default: 20 } } }`,
		`store Test { rows() []string }
Window { Column { for _, v := range store.Test.rows() { Text { text: v } } } }`,
		`store Test { fire() }
Window { Button { onClick: store.Test.fire } }`,
		`store Test { status() string }
Window { Column { scroll: store.Test.status() == "active" } }`,
		`store Test { list []string take(xs []string) }
Window { Button { onClick: func() { store.Test.take(store.Test.list) } } }`,
		`type Row struct { Name string }
store Test { rows []Row take(row Row) }
Window { Column { for _, row := range store.Test.rows { Button { onClick: func() { store.Test.take(row) } } } } }`,
		`store Test { all(ids ...string) }
Window { Button { onClick: func() { store.Test.all("a", "b") } } }`,
		`props { s() string }
Window { Text { text: props.s() } }`,
		`props { ok() bool }
Window { Column { if props.ok() { Text { text: "x" } } } }`,
		`props { rows() []string }
Window { Column { for _, v := range props.rows() { Text { text: v } } } }`,
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("rejected:\n%s\n%v", src, diag.Format("<src>", []byte(src)))
		}
	}

	bad := []struct{ src, want string }{
		{`setup { func ok() bool { return true } }
Window { Text { text: ok() } }`, "returns bool, not string"},
		{`setup { func n() int { return 1 } }
Window { Column { if n() { Text { text: "x" } } } }`, "not bool; compare it"},
		{`setup { func s() string { return "x" } }
Window { Column { height: conditional { s(): 10 } } }`, "not bool"},
		{`setup { func n() int { return 1 } }
Window { Button { onClick: n } }`, "event needs a function that returns nothing"},
		{`setup { func s() string { return "x" } }
Window { Column { for _, v := range s() { Text { text: v } } } }`, "ranges over"},
		{`store Test { ok() bool }
Window { Text { text: store.Test.ok() } }`, "returns bool, not string"},
		{`store Test { s() string }
Window { Column { if store.Test.s() { Text { text: "x" } } } }`, "not bool; compare it"},
		{`store Test { s() string }
Window { Column { height: conditional { store.Test.s(): 10 } } }`, "not bool"},
		{`store Test { s() string }
Window { Button { onClick: store.Test.s } }`, "event needs a function that returns nothing"},
		{`store Test { name string }
Window { Button { onClick: store.Test.name } }`, "is a value, not a handler"},
		{`store Test { s() string }
Window { Column { for _, v := range store.Test.s() { Text { text: v } } } }`, "ranges over"},
		{`props { ok() bool }
Window { Text { text: props.ok() } }`, "returns bool, not string"},
		{`props { s() string }
Window { Column { if props.s() { Text { text: "x" } } } }`, "not bool; compare it"},
		{`props { s() string }
Window { Button { onClick: props.s } }`, "event needs a function that returns nothing"},
		{`props { name string }
Window { Button { onClick: props.name } }`, "not a handler"},
		{`setup { var name = "x" }
Window { Column { gap: name } }`, "is string, not number"},
		{`setup { func s() string { return "x" } }
Window { Text { text: s } }`, "is a setup function; call it"},
	}
	for _, tc := range bad {
		_, diag := validate(t, tc.src)
		if diag.Empty() {
			t.Errorf("accepted:\n%s", tc.src)
			continue
		}
		if got := diag.Format("<src>", []byte(tc.src)); !strings.Contains(got, tc.want) {
			t.Errorf("%s:\n%s", tc.want, got)
		}
	}
}

func TestSizeTakesPercentage(t *testing.T) {
	if _, diag := validate(t, `Window { Rectangle { size: 50% } }`); !diag.Empty() {
		t.Fatalf("size percentage rejected: %v", diag.Format("x", []byte(`Window { Rectangle { size: 50% } }`)))
	}
}

// TestVariantIsNarrowedPerKind: a variant the painter does not implement is a
// diagnostic, not a silent fallback to the default look.
func TestVariantIsNarrowedPerKind(t *testing.T) {
	good := []string{
		`Window { Button { variant: outlined } }`,
		`Window { Divider { variant: vertical } }`,
		`Window { Code { variant: filled } }`,
		`Window { FAB { variant: small } }`,
		`Window { TextField { variant: outlined } }`,
	}
	for _, src := range good {
		if _, diag := validate(t, src); !diag.Empty() {
			t.Errorf("valid variant rejected: %v\n%s", diag.Format("x", []byte(src)), src)
		}
	}
	bad := []string{
		`Window { Button { variant: primary } }`,
		`Window { Divider { variant: outlined } }`,
		`Window { Code { variant: tonal } }`,
		`Window { TextField { variant: assist } }`,
	}
	for _, src := range bad {
		if _, diag := validate(t, src); diag.Empty() {
			t.Errorf("invalid variant accepted: %s", src)
		}
	}
}

// TestValidateEffect checks the effect language: an unknown name and a
// parameter that belongs to another effect are both diagnosed, and blur says
// it is not drawn yet.
func TestValidateEffect(t *testing.T) {
	_, diag := validate(t, `Window {
	Column {
		in: fade {
			duration: 100ms
			x: 10
		}

		out: nope {
			duration: 1s
		}
	}

	Column {
		in: blur {
			amount: 4
		}
	}
}`)
	if diag.Empty() {
		t.Fatal("the bad effects validated")
	}
	text := diag[0].Message
	for _, d := range diag {
		text += "\n" + d.Message
	}
	for _, want := range []string{
		"fade has no parameter x",
		"unknown effect nope",
		"blur is not drawn yet",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("diagnostics = %v, want %q", diag, want)
		}
	}
}

// TestKeyOnlyOnLoopRows checks where a key can be written.
func TestKeyOnlyOnLoopRows(t *testing.T) {
	ok, diag := validate(t, `store App { rows []row }
type row struct { id string }
Window {
	Column {
		for _, r := range store.App.rows {
			Text { key: r.id text: r.id }
		}
	}
}`)
	if ok == nil || !diag.Empty() {
		t.Fatalf("a keyed row did not validate: %v", diag)
	}
	_, diag = validate(t, `Window {
	Column {
		Text { key: "stray" }
		for _, r := range store.App.rows {
			Row {
				Text { key: r.id }
			}
		}
	}
}`)
	if diag.Empty() {
		t.Fatal("keys outside the row root validated")
	}
}

func TestVirtualNeedsADirectLoop(t *testing.T) {
	src := `Window {
		Column { scroll: true virtual: auto Text { text: "static" } }
	}`
	_, diag := validate(t, src)
	if diag.Empty() || !strings.Contains(diag[0].Message, "virtual: auto needs a for loop") {
		t.Fatalf("diag = %v, want a virtual loop message", diag)
	}

	ok := `store Test { items []string }
Window {
	Column {
		scroll: true
		virtual: auto
		for _, item := range store.Test.items {
			Text { key: item text: item }
		}
	}
}`
	if _, diag := validate(t, ok); !diag.Empty() {
		t.Fatalf("a windowed loop should validate: %v", diag)
	}
}

func TestVirtualWindowsOneLoop(t *testing.T) {
	src := `Window {
		Column {
			scroll: true
			virtual: auto
			for i := range 3 { Text { text: "a" } }
			for i := range 3 { Text { text: "b" } }
		}
	}`
	_, diag := validate(t, src)
	if diag.Empty() || !strings.Contains(diag[0].Message, "windows one for loop") {
		t.Fatalf("diag = %v, want the one-loop message", diag)
	}
}

// TestInlineCapturesNestedSelectorBase: a loop variable read through a nested
// selector (`row.meta.title`) is still a capture; the selected field names are
// not.
func TestInlineCapturesNestedSelectorBase(t *testing.T) {
	f, diag := syntax.Parse([]byte(`store App {
	rows []item
	open(title string)
}

type meta struct {
	title string
}

type item struct {
	meta meta
}

Window {
	Column {
		for _, row := range store.App.rows {
			Button {
				label: "x"
				onClick: func() { store.App.open(row.meta.title) }
			}
		}
	}
}`))
	if !diag.Empty() {
		t.Fatalf("parse: %v", diag)
	}
	if _, diag := Validate(f); !diag.Empty() {
		t.Fatalf("validate: %v", diag)
	}
	found := false
	for _, lit := range syntax.FuncLits(f) {
		for _, c := range lit.Captures {
			if c.Name == "row" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("row was not captured from row.meta.title")
	}
}

// TestInlineCaptureIgnoresNestedShadow: a local row inside a nested block must
// not hide the outer row used before it.
func TestInlineCaptureIgnoresNestedShadow(t *testing.T) {
	f, diag := syntax.Parse([]byte(`store App {
	rows []item
	open(title string)
}
type item struct { title string }
Window {
	Column {
		for _, row := range store.App.rows {
			Button {
				label: "x"
				onClick: func() {
					store.App.open(row.title)
					if true {
						row := 1
						_ = row
					}
				}
			}
		}
	}
}`))
	if !diag.Empty() {
		t.Fatalf("parse: %v", diag)
	}
	if _, diag := Validate(f); !diag.Empty() {
		t.Fatalf("validate: %v", diag)
	}
	found := false
	for _, lit := range syntax.FuncLits(f) {
		for _, c := range lit.Captures {
			if c.Name == "row" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("the outer row was hidden by a nested shadow")
	}
}
