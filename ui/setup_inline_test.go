//go:build setup || all

package ui

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
	"testing/fstest"
)

func TestInlineHandlerRuns(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`store S { logout func() }
Window {
	Button {
		id: b
		onClick: func() {
			store.S.logout()
		}
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	got := 0
	if err := tr.SetStoreHandler("S.logout", func() { got++ }); err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no b")
	}
	n.Base().Click.Emit(tree.ClickEvent{})
	if got != 1 {
		t.Fatalf("got %d", got)
	}
}

func TestInlineHandlerCapturesLoop(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`store S { pick func(i int) }
Window {
	Column {
		for i := range 2 {
			Button {
				onClick: func() {
					store.S.pick(i)
				}
			}
		}
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	var got []int
	if err := tr.SetStoreHandler("S.pick", func(i int) { got = append(got, i) }); err != nil {
		t.Fatal(err)
	}
	for _, n := range tr.All() {
		if n.Kind() == "Button" {
			n.Base().Click.Emit(tree.ClickEvent{})
		}
	}
	if err := scopes.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestInlineHandlerCapturesRow(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`type Post struct { title string }
store S { posts []Post open func(title string) }
Window {
	Column {
		for _, post := range store.S.posts {
			Button {
				onClick: func() {
					store.S.open(post.title)
				}
			}
		}
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	tr.SetStoreData("S", "posts", []any{
		map[string]any{"title": "a"},
		map[string]any{"title": "b"},
	})
	var got []string
	if err := tr.SetStoreHandler("S.open", func(title string) { got = append(got, title) }); err != nil {
		t.Fatal(err)
	}
	for _, n := range tr.All() {
		if n.Kind() == "Button" {
			n.Base().Click.Emit(tree.ClickEvent{})
		}
	}
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("got %v", got)
	}
}

func TestInlineHandlerAsProp(t *testing.T) {
	fsys := fstest.MapFS{
		"Main.goi": {Data: []byte(`import Child "./Child.goi"

setup {
	var got = ""

	func save(v string) {
		got = v
	}
}

Window {
	Child {
		onSave: func(value string) {
			save(value)
		}
	}
}`)},
		"Child.goi": {Data: []byte(`props {
	onSave func(value string)
}
TextField {
	onSubmit: props.onSave
}`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	for _, n := range tr.All() {
		if m, ok := n.(interface{ M3() *tree.Component }); ok && n.Kind() == "TextField" {
			m.M3().Submit.Emit("hi")
		}
	}
	if err := tr.Err(); err != nil {
		t.Fatal(err)
	}
	got, _ := scopes.For("Main.goi", "").Value("got")
	if got != "hi" {
		t.Fatalf("got %v", got)
	}
}

func TestInlineHandlerAsPropCapturesLoop(t *testing.T) {
	fsys := fstest.MapFS{
		"Main.goi": {Data: []byte(`import Child "./Child.goi"

store Data { rows []row }
type row struct { title string }

setup {
	var got = ""

	func save(v string) {
		got = v
	}
}

Window {
	Column {
		for _, row := range store.Data.rows {
			Child {
				onSave: func(value string) {
					save(row.title + value)
				}
			}
		}
	}
}`)},
		"Child.goi": {Data: []byte(`props {
	onSave func(value string)
}
TextField {
	onSubmit: props.onSave
}`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	tr.SetStoreData("Data", "rows", []any{map[string]any{"title": "a"}})
	for _, n := range tr.All() {
		if m, ok := n.(interface{ M3() *tree.Component }); ok && n.Kind() == "TextField" {
			m.M3().Submit.Emit("!")
		}
	}
	if err := tr.Err(); err != nil {
		t.Fatal(err)
	}
	got, _ := scopes.For("Main.goi", "").Value("got")
	if got != "a!" {
		t.Fatalf("got %v", got)
	}
}

func TestSetupMethodReadsProps(t *testing.T) {
	fsys := fstest.MapFS{
		"Main.goi": {Data: []byte(`import Part "./Part.goi"
Window {
	Column {
		Part { title: "one" }
		Part { title: "two" }
	}
}`)},
		"Part.goi": {Data: []byte(`props { title string }
setup {
	type Label struct{}
	func (Label) Text() string { return props.title }
	func label() string { var l Label; return l.Text() }
}
Text { text: label() }`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	tr.ApplyExpressions()
	var got []string
	for _, n := range tr.All() {
		if n.Kind() == "Text" {
			if v, _ := n.Base().PropValue("text"); v != "" {
				got = append(got, v.(string))
			}
		}
	}
	if len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("texts = %v", got)
	}
}

type todoRow struct {
	ID    int    `goi:"id"`
	Title string `goi:"title"`
}

// TestInlineHandlerReadsInstanceProps runs an inline handler that touches
// props, the way a todo row deletes itself by id. The fragment's props are set
// after the setup instance is created, so the handler has to refresh them when
// it fires instead of reading the zero-valued copy from build time.
func TestInlineHandlerReadsInstanceProps(t *testing.T) {
	fsys := fstest.MapFS{
		"stores/S.store.goi": {Data: []byte(`store S {
	rows     []todo
	onDelete func(id int)
}
type todo struct {
	id    int
	title string
}
`)},
		"Main.goi": {Data: []byte(`import Child "./Child.goi"

Window {
	Column {
		for _, t := range store.S.rows {
			Child {
				key:  t.id
				todo: t
			}
		}
	}
}
`)},
		"Child.goi": {Data: []byte(`props {
	todo todo
}

setup {}

Row {
	Button {
		label:   "delete"
		onClick: func() {
			store.S.onDelete(props.todo.id)
		}
	}
}
`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	var got []int
	if err := tr.SetStoreHandler("S.onDelete", func(id int) { got = append(got, id) }); err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("S", "rows", []todoRow{
		{ID: 1, Title: "a"},
		{ID: 2, Title: "b"},
		{ID: 3, Title: "c"},
	})
	var clicks int
	for _, n := range tr.All() {
		if n.Kind() == "Button" {
			n.Base().Click.Emit(tree.ClickEvent{})
			clicks++
		}
	}
	if err := tr.Err(); err != nil {
		t.Fatal(err)
	}
	if clicks != 3 {
		t.Fatalf("clicked %d buttons, want 3", clicks)
	}
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("deleted ids = %v, want [1 2 3]", got)
	}
}

type rowItem struct {
	ID   int    `goi:"id"`
	Text string `goi:"text"`
}

// TestFragmentSetupStateIsPerRow mirrors a todo item: a props-taking fragment
// with an edit flag in setup, used inside a store loop. Opening one row must
// not open the others.
func TestFragmentSetupStateIsPerRow(t *testing.T) {
	fsys := fstest.MapFS{
		"stores/S.store.goi": {Data: []byte(`store S { rows []item }
type item struct {
	id   int
	text string
}
`)},
		"Main.goi": {Data: []byte(`import Child "./Child.goi"

Window {
	Column {
		for _, r := range store.S.rows {
			Child {
				key:  r.id
				item: r
			}
		}
	}
}
`)},
		"Child.goi": {Data: []byte(`props {
	item item
}

setup {
	var edit = false
}

Row {
	if edit {
		TextField {
			flex: 1
		}
	} else {
		Row {
			onClick: func() {
				edit = true
			}

			Text { text: "idle" }
		}
	}
}
`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(b.File); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	tr.SetStoreData("S", "rows", []rowItem{{1, "a"}, {2, "b"}, {3, "c"}})
	tr.ApplyExpressions()
	// Open one row: click the inner Row that holds the idle text.
	clicked := false
	for _, n := range tr.All() {
		if n.Kind() != "Text" {
			continue
		}
		if v, _ := n.Base().PropValue("text"); v != "idle" {
			continue
		}
		if p := n.Base().Parent(); p != nil {
			p.Base().Click.Emit(tree.ClickEvent{})
			clicked = true
			break
		}
	}
	if !clicked {
		t.Fatal("no idle row to click")
	}
	tr.ApplyExpressions()
	fields := 0
	for _, n := range tr.All() {
		if n.Kind() == "TextField" && n.Base().Visible() {
			fields++
		}
	}
	if fields != 1 {
		t.Fatalf("%d text fields, want 1 (setup state is per row)", fields)
	}
}

// TestLoadBundleRejectsBrokenInlineBody: an inline handler body is type-checked
// with its setup before the window opens, so a typo is a load error instead of a
// dead button that reports on click.
func TestLoadBundleRejectsBrokenInlineBody(t *testing.T) {
	fsys := fstest.MapFS{
		"Main.goi": {Data: []byte(`setup { var n = 1 }
Window { Button { label: "x" onClick: func() { missing() } } }`)},
	}
	_, err := loadBundle(fsys, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), "undefined: missing") {
		t.Fatalf("err = %v, want the inline body error", err)
	}
}

// TestLoadBundleChecksInlineBodyWithoutSetup: a file with no setup block still
// gets a synthetic setup at runtime, so its inline body is type-checked too.
func TestLoadBundleChecksInlineBodyWithoutSetup(t *testing.T) {
	fsys := fstest.MapFS{
		"Main.goi": {Data: []byte(`Window { Button { label: "x" onClick: func() { missing() } } }`)},
	}
	_, err := loadBundle(fsys, "Main.goi")
	if err == nil || !strings.Contains(err.Error(), "undefined: missing") {
		t.Fatalf("err = %v, want the inline body error", err)
	}
}
