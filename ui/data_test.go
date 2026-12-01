package ui

import (
	"strings"
	"testing"
)

const dataUI = `store Test {
	count float64
	rows []row
}
type row struct { title string, unread bool }
Window {
	Column {
		id: list
		Text { id: count text: store.Test.count }
		for _, r := range store.Test.rows {
			ListItem {
				id: rowTitle
				label: r.title
				selected: r.unread
			}
		}
	}
}`

type dataRow struct {
	Title  string `goi:"title"`
	Unread bool   `goi:"unread"`
}

func labels(w *Window) []string {
	list := MustByID[*Column](w, "list")
	var out []string
	for _, c := range list.Base().Children() {
		if item, ok := c.(*ListItem); ok {
			out = append(out, item.Label.Get())
		}
	}
	return out
}

// SetData builds the rows from a slice, and OnEach hands each row the item it
// was built from, which is how a click reaches the right element.
func TestSetDataFillsRowsAndHooksEach(t *testing.T) {
	_, w := reloadApp(t, dataUI)

	w.Store("Test").SetData("count", 2)
	w.Store("Test").SetData("rows", []dataRow{{Title: "a", Unread: true}, {Title: "b"}})
	w.tree.ApplyExpressions() // the frame loop does this before drawing

	if got := strings.Join(labels(w), ","); got != "a,b" {
		t.Fatalf("rows = %q", got)
	}
	if got := MustByID[*Text](w, "count").Text.Get(); got != "2" {
		t.Fatalf("count = %q", got)
	}

	var clicked []string
	OnEachStore[*ListItem, dataRow](w.Store("Test"), "rows", func(row *ListItem, it dataRow) {
		row.OnClick(func(ClickEvent) { clicked = append(clicked, it.Title) })
	})

	// Rows rebuilt later are hooked too.
	w.Store("Test").SetData("rows", []dataRow{{Title: "c"}})
	w.tree.ApplyExpressions()
	list := MustByID[*Column](w, "list")
	var row *ListItem
	for _, c := range list.Base().Children() {
		if item, ok := c.(*ListItem); ok {
			row = item
		}
	}
	if row == nil {
		t.Fatal("no row built")
	}
	row.Click.Emit(ClickEvent{})
	if strings.Join(clicked, ",") != "c" {
		t.Fatalf("clicked = %v, want the rebuilt row", clicked)
	}

	// An empty list removes every row.
	w.Store("Test").SetData("rows", nil)
	if got := len(labels(w)); got != 0 {
		t.Fatalf("%d rows after an empty list", got)
	}
}

// TestSetDataReachesACondition covers the other half of the API: a bool variable
// switches an if without any per-element wiring.
func TestSetDataReachesACondition(t *testing.T) {
	_, w := reloadApp(t, `store Test { loading bool }
Window {
	Column {
		if store.Test.loading {
			Text { id: spinner text: "wait" }
		} else {
			Text { id: ready text: "done" }
		}
	}
}`)
	spinner := MustByID[*Text](w, "spinner")
	ready := MustByID[*Text](w, "ready")

	w.Store("Test").SetData("loading", true)
	w.tree.ApplyExpressions()
	if !spinner.Base().Visible() || ready.Base().Visible() {
		t.Fatal("loading did not pick the spinner arm")
	}
	w.Store("Test").SetData("loading", false)
	w.tree.ApplyExpressions()
	if spinner.Base().Visible() || !ready.Base().Visible() {
		t.Fatal("the else arm did not come back")
	}
}
