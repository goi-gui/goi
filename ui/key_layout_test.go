package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
)

type keyLayoutRow struct {
	ID    string "goi:\"id\""
	Title string "goi:\"title\""
}

// TestKeyedOutClosesLayout: a deleted keyed row must keep its space until its
// out ends, then the rows below it move up.
func TestKeyedOutClosesLayout(t *testing.T) {
	src := "store App { rows []row }\n" +
		"type row struct { id string title string }\n" +
		"Window {\n\tColumn {\n\t\tid: list\n\t\twidth: 100%\n\t\theight: 100%\n\t\tpadding: 10\n\t\tgap: 10\n\n" +
		"\t\tfor _, r := range store.App.rows {\n" +
		"\t\t\tRow {\n\t\t\t\tkey: r.id\n\t\t\t\twidth: 100%\n\t\t\t\theight: 50\n\t\t\t\tbackground: theme.primary\n" +
		"\t\t\t\tin: fade { duration: 100ms }\n\t\t\t\tout: fade { duration: 100ms }\n\t\t\t\tflip: 100ms\n" +
		"\t\t\t\tText { text: r.title }\n\t\t\t}\n\t\t}\n\t}\n}\n"
	_, win := reloadApp(t, src)
	lay := func() { layout.New(textMeasurer{}).Layout(win.tree.Root, 400, 300) }
	store := win.Store("App")
	store.SetData("rows", []keyLayoutRow{{"a", "A"}, {"b", "B"}, {"c", "C"}})
	lay()
	win.tree.SyncEnterExit()
	list := MustByID[*Column](win, "list")
	kids := list.Base().Kids()
	if len(kids) != 3 {
		t.Fatalf("rows = %d", len(kids))
	}
	top := absoluteRect(kids[0].Node()).Y

	store.SetData("rows", []keyLayoutRow{{"a", "A"}, {"c", "C"}})
	win.tree.SyncEnterExit()
	lay()
	for i := 0; i < 20; i++ {
		win.tree.SyncEnterExit()
		win.tree.AdvanceSpace(0.05)
		lay()
		win.tree.AdvanceEnterExit(0.05)
	}
	kids = list.Base().Kids()
	if len(kids) != 2 {
		t.Fatalf("rows after out = %d", len(kids))
	}
	if got := absoluteRect(kids[0].Node()).Y; got != top {
		t.Fatalf("first row y = %v, want %v (the gap did not close)", got, top)
	}
}

// TestKeyedInOpensLayout: an inserted keyed row opens its own space over the
// effect, so the rows below slide down instead of jumping a row height.
func TestKeyedInOpensLayout(t *testing.T) {
	src := "store App { rows []row }\n" +
		"type row struct { id string title string }\n" +
		"Window {\n\tColumn {\n\t\tid: list\n\t\twidth: 100%\n\t\theight: 100%\n\t\tpadding: 10\n\t\tgap: 10\n\n" +
		"\t\tfor _, r := range store.App.rows {\n\t\t\tRow {\n\t\t\t\tkey: r.id\n\t\t\t\twidth: 100%\n\t\t\t\theight: 50\n\t\t\t\tbackground: theme.primary\n" +
		"\t\t\t\tin: fade { duration: 100ms }\n\t\t\t\tout: fade { duration: 100ms }\n\t\t\t\tflip: 100ms\n" +
		"\t\t\t\tText { text: r.title }\n\t\t\t}\n\t\t}\n\t}\n}\n"
	_, win := reloadApp(t, src)
	lay := func() { layout.New(textMeasurer{}).Layout(win.tree.Root, 400, 300) }
	store := win.Store("App")
	store.SetData("rows", []keyLayoutRow{{"a", "A"}, {"c", "C"}})
	lay()
	win.tree.SyncEnterExit()
	list := MustByID[*Column](win, "list")
	old := absoluteRect(list.Base().Kids()[1].Node()).Y

	store.SetData("rows", []keyLayoutRow{{"a", "A"}, {"b", "B"}, {"c", "C"}})
	win.tree.SyncEnterExit()
	win.tree.AdvanceSpace(0)
	lay()
	kids := list.Base().Kids()
	if len(kids) != 3 {
		t.Fatalf("rows = %d", len(kids))
	}
	if got := absoluteRect(kids[1].Node()).H; got != 0 {
		t.Fatalf("new row height = %v, want 0 at the start of the in", got)
	}
	if got := absoluteRect(kids[2].Node()).Y; got != old {
		t.Fatalf("row below moved to %v before the in opened, want %v", got, old)
	}

	for i := 0; i < 3; i++ {
		win.tree.SyncEnterExit()
		win.tree.AdvanceSpace(0.05)
		lay()
	}
	kids = list.Base().Kids()
	if got := absoluteRect(kids[1].Node()).H; got != 50 {
		t.Fatalf("new row height after the in = %v, want 50", got)
	}
	if got := absoluteRect(kids[2].Node()).Y; got != old+60 {
		t.Fatalf("row below ended at %v, want %v", got, old+60)
	}
}
