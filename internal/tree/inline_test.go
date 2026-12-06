package tree_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

// buildInline builds a design with the setup runtime, which inline handlers
// need for their interpreter.
func buildInline(t *testing.T, src string, hooks *tree.Hooks) *tree.Tree {
	t.Helper()
	f, diag := syntax.Parse([]byte(src))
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
	if hooks == nil {
		hooks = &tree.Hooks{}
	}
	hooks.Setup = scopes.For
	hooks.SetupHas = scopes.Has
	tr, err := tree.Build(f, hooks)
	if err != nil {
		t.Fatal(err)
	}
	scopes.Bind(tr)
	return tr
}

type inlineRow struct {
	ID    string `goi:"id"`
	Title string `goi:"title"`
}

func TestInlineClickUsesTheRowAtFireTime(t *testing.T) {
	const src = `store Test {
	rows []inlineRow
	onOpen func(id string)
}
type inlineRow struct { id string, title string }
Window {
	Column {
		for _, row := range store.Test.rows {
			Text { id: card text: row.title onClick: func() { store.Test.onOpen(row.id) } }
		}
	}
}`
	var errs []error
	tr := buildInline(t, src, &tree.Hooks{Error: func(err error) { errs = append(errs, err) }})
	var opened []string
	if err := tr.SetStoreHandler("Test.onOpen", func(id string) { opened = append(opened, id) }); err != nil {
		t.Fatal(err)
	}
	var card tree.Node
	tr.OnEach("Test.rows", func(n tree.Node, _ any) { card = n })
	tr.SetStoreData("Test", "rows", []inlineRow{{ID: "a", Title: "A"}})
	if card == nil {
		t.Fatal("no card row")
	}
	card.Base().Click.Emit(tree.ClickEvent{})
	if len(opened) != 1 || opened[0] != "a" {
		t.Fatalf("opened = %v, want [a]", opened)
	}
	tr.SetStoreData("Test", "rows", []inlineRow{{ID: "b", Title: "B"}})
	card.Base().Click.Emit(tree.ClickEvent{})
	if len(opened) != 2 || opened[1] != "b" {
		t.Fatalf("opened = %v, want the new row b", opened)
	}
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
}

func TestInlineSetObscureText(t *testing.T) {
	var errs []error
	tr := buildInline(t, `Window { Column {
		TextField { id: password label: "Password" obscureText: true }
		Button { id: reveal label: "Show" onClick: func() { password.setObscureText(false) } }
	} }`, &tree.Hooks{Error: func(err error) { errs = append(errs, err) }})
	password, _ := tr.ByID("password")
	reveal, _ := tr.ByID("reveal")
	if !password.(*tree.TextField).Obscure.Get() {
		t.Fatal("obscureText: true was not applied")
	}
	reveal.Base().Click.Emit(tree.ClickEvent{})
	if password.(*tree.TextField).Obscure.Get() {
		t.Fatal("setObscureText(false) kept the value hidden")
	}
	if len(errs) != 0 {
		t.Fatalf("%v", errs)
	}
}

func TestInlineExpand(t *testing.T) {
	var errs []error
	tr := buildInline(t, `Window { Column {
		SplitButton { id: open label: "Open" onClick: func() { open.expand(true) } }
		SplitButton { id: close label: "Close" expanded: true onClick: func() { close.expand(false) } }
		SplitButton { id: flip label: "Flip" onClick: flip.expand }
	} }`, &tree.Hooks{Error: func(err error) { errs = append(errs, err) }})
	open, _ := tr.ByID("open")
	closeBtn, _ := tr.ByID("close")
	flip, _ := tr.ByID("flip")
	open.Base().Click.Emit(tree.ClickEvent{})
	if !open.(*tree.SplitButton).Expanded.Get() {
		t.Fatal("expand(true) did not open")
	}
	closeBtn.Base().Click.Emit(tree.ClickEvent{})
	if closeBtn.(*tree.SplitButton).Expanded.Get() {
		t.Fatal("expand(false) did not close")
	}
	flip.Base().Click.Emit(tree.ClickEvent{})
	if !flip.(*tree.SplitButton).Expanded.Get() {
		t.Fatal("expand() did not toggle")
	}
	if len(errs) != 0 {
		t.Fatalf("%v", errs)
	}
}

type inlineChannel struct {
	Name string `goi:"name"`
}

func TestInlineLoopIndexIsAValue(t *testing.T) {
	tr := buildInline(t, `store Test {
	channels []inlineChannel
	onPick   func(index int)
}
type inlineChannel struct { name string }
Window {
	Column {
		for i, channel := range store.Test.channels {
			Text { text: channel.name onClick: func() { store.Test.onPick(i) } }
		}
	}
}`, nil)
	var picked []int
	if err := tr.SetStoreHandler("Test.onPick", func(index int) { picked = append(picked, index) }); err != nil {
		t.Fatal(err)
	}
	var rows []tree.Node
	tr.OnEach("Test.channels", func(n tree.Node, _ any) { rows = append(rows, n) })
	tr.SetStoreData("Test", "channels", []inlineChannel{{Name: "a"}, {Name: "b"}, {Name: "c"}})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	for _, row := range rows {
		row.Base().Click.Emit(tree.ClickEvent{})
	}
	if len(picked) != 3 || picked[0] != 0 || picked[1] != 1 || picked[2] != 2 {
		t.Fatalf("picked = %v, want 0, 1, 2", picked)
	}
}

func TestInlineWindowControls(t *testing.T) {
	const src = `Window {
		Column {
			Button { id: max label: "Max" onClick: func() { window.maximize(true) } }
			Button { id: min label: "Min" onClick: window.minimize }
			Button { id: full label: "Full" onClick: func() { window.fullscreen(true) } }
			Button { id: toggle label: "Toggle" onClick: window.toggleMaximize }
		}
	}`
	var method string
	var args []any
	tr := buildInline(t, src, &tree.Hooks{Window: func(m string, a []any) bool {
		method, args = m, a
		return true
	}})
	btn, _ := tr.ByID("max")
	btn.Base().Click.Emit(tree.ClickEvent{})
	if method != "maximize" || len(args) != 1 || args[0] != true {
		t.Fatalf("hook got %s %v", method, args)
	}
	tr = buildInline(t, src, nil)
	click := func(id string) {
		n, _ := tr.ByID(id)
		n.Base().Click.Emit(tree.ClickEvent{})
	}
	click("max")
	if !tr.Root.Maximized.Get() {
		t.Fatal("window.maximize(true) did not maximize the root state")
	}
	click("toggle")
	if tr.Root.Maximized.Get() {
		t.Fatal("window.toggleMaximize() did not restore")
	}
	click("min")
	if !tr.Root.Minimized.Get() {
		t.Fatal("window.minimize() did not minimize")
	}
	click("full")
	if !tr.Root.Fullscreen.Get() {
		t.Fatal("window.fullscreen(true) did not set fullscreen")
	}
}

func TestInlinePopoverShowAndToggle(t *testing.T) {
	tr := buildInline(t, `Window {
		Popover {
			id: pop
			show: true
			Button { id: flipper label: "Flip" onClick: pop.toggle }
			Button { id: hider label: "Hide" onClick: func() { pop.show(false) } }
			$popover { Card { label: "Panel" width: 100 height: 60 } }
		}
	}`, nil)
	n, _ := tr.ByID("pop")
	p := n.(*tree.Popover)
	if !p.Shown.Get() || p.Panel == nil || !p.Panel.Base().Visible() {
		t.Fatal("show: true did not show the panel")
	}
	btn, _ := tr.ByID("flipper")
	btn.Base().Click.Emit(tree.ClickEvent{})
	if p.Shown.Get() || p.Panel.Base().Visible() {
		t.Fatal("pop.toggle did not hide the panel")
	}
	btn.Base().Click.Emit(tree.ClickEvent{})
	if !p.Shown.Get() || !p.Panel.Base().Visible() {
		t.Fatal("pop.toggle did not show the panel")
	}
	hider, _ := tr.ByID("hider")
	hider.Base().Click.Emit(tree.ClickEvent{})
	if p.Shown.Get() || p.Panel.Base().Visible() {
		t.Fatal("pop.show(false) did not hide the panel")
	}
}

func TestInlineScrollPayload(t *testing.T) {
	tr := buildInline(t, `store Test {
	moved func(x float64, y float64, maxX float64, maxY float64, byUser bool)
}
Window {
	Column {
		id: page
		scroll: true
		onScroll: func(x float64, y float64, maxX float64, maxY float64, byUser bool) {
			store.Test.moved(x, y, maxX, maxY, byUser)
		}
	}
}`, nil)
	var got []any
	if err := tr.SetStoreHandler("Test.moved", func(x, y, maxX, maxY float64, byUser bool) {
		got = []any{x, y, maxX, maxY, byUser}
	}); err != nil {
		t.Fatal(err)
	}
	n, _ := tr.ByID("page")
	n.Base().Scroll.Emit(tree.ScrollEvent{X: 1, Y: 2, MaxX: 3, MaxY: 4, ByUser: true})
	if len(got) != 5 || got[0] != 1.0 || got[1] != 2.0 || got[2] != 3.0 || got[3] != 4.0 || got[4] != true {
		t.Fatalf("scroll payload = %v", got)
	}
}

type inlineMeta struct {
	Title string `goi:"title"`
}

type inlineNestedRow struct {
	Meta inlineMeta `goi:"meta"`
}

// TestInlineNestedSelectorCapture: a row read through row.meta.title is still
// captured; the selected field names are not mistaken for loop variables.
func TestInlineNestedSelectorCapture(t *testing.T) {
	var errs []error
	tr := buildInline(t, `store Test {
	rows []inlineNestedRow
	onOpen func(title string)
}
type meta struct { title string }
type inlineNestedRow struct { meta meta }
Window {
	Column {
		for _, row := range store.Test.rows {
			Text { text: row.meta.title onClick: func() { store.Test.onOpen(row.meta.title) } }
		}
	}
}`, &tree.Hooks{Error: func(err error) { errs = append(errs, err) }})
	var opened []string
	if err := tr.SetStoreHandler("Test.onOpen", func(title string) { opened = append(opened, title) }); err != nil {
		t.Fatal(err)
	}
	var row tree.Node
	tr.OnEach("Test.rows", func(n tree.Node, _ any) { row = n })
	tr.SetStoreData("Test", "rows", []inlineNestedRow{{Meta: inlineMeta{Title: "A"}}})
	if row == nil {
		t.Fatal("no row")
	}
	row.Base().Click.Emit(tree.ClickEvent{})
	tr.SetStoreData("Test", "rows", []inlineNestedRow{{Meta: inlineMeta{Title: "B"}}})
	row.Base().Click.Emit(tree.ClickEvent{})
	if len(opened) != 2 || opened[0] != "A" || opened[1] != "B" {
		t.Fatalf("opened = %v, want [A B]", opened)
	}
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
}
