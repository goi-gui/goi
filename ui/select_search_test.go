package ui

import (
	"fmt"
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// searchSelectFixture builds a closed searchable select.
func searchSelectFixture(t *testing.T, extra string) (*interactor, *tree.Select) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Row {
		Select {
			id:         s
			label:      "Country"
			options:    ["Türkiye", "Deutschland", "France", "Finland"]
			searchable: true
			width:      220
			`+extra+`
		}
		Button { id: other label: "Other" width: 120 height: 56 }
	}
}`, 400, 400)
	n, ok := win.tree.ByID("s")
	if !ok {
		t.Fatal("no select")
	}
	return in, n.(*tree.Select)
}

// TestSelectSearchFilters: typing narrows the list, Enter picks the highlighted
// match, and the query is gone once the field closes again.
func TestSelectSearchFilters(t *testing.T) {
	in, sel := searchSelectFixture(t, "")
	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	if !sel.Shown.Get() {
		t.Fatal("the list did not open")
	}
	if got := len(sel.Matches()); got != 4 {
		t.Fatalf("matches = %d, want 4", got)
	}
	in.Char('f')
	if got := sel.Query(); got != "f" {
		t.Fatalf("query = %q", got)
	}
	if got := fmt.Sprint(sel.Matches()); got != "[2 3]" {
		t.Fatalf("matches = %s", got)
	}
	in.Char('i')
	if got := fmt.Sprint(sel.Matches()); got != "[3]" {
		t.Fatalf("matches after fi = %s", got)
	}
	in.key(tree.KeyEnter, tree.Mods{})
	if sel.Shown.Get() {
		t.Fatal("Enter left the list open")
	}
	if got := int(sel.SelectedIndex.Get()); got != 3 {
		t.Fatalf("selectedIndex = %d, want Finland", got)
	}
	if got := sel.Query(); got != "" {
		t.Fatalf("stale query = %q", got)
	}
	if got := sel.Selected(); got != "Finland" {
		t.Fatalf("selected = %q", got)
	}
}

// TestSelectSearchReopensFocused: picking a row leaves the field ready to type
// again on the next click without needing a click outside first.
func TestSelectSearchReopensFocused(t *testing.T) {
	in, sel := searchSelectFixture(t, "")
	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	in.Char('f')
	panel, _ := sel.Panel(field, tree.Rect{W: 400, H: 400})
	clickAt(in, panel.X+60, panel.Y+tree.SelectPanelPad+tree.SelectRowHeight*0.5)
	if sel.Shown.Get() {
		t.Fatal("picking a row left the list open")
	}
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	if !sel.Shown.Get() {
		t.Fatal("the list did not reopen")
	}
	in.Char('f')
	if got := sel.Query(); got != "f" {
		t.Fatalf("query after reopen = %q, want f", got)
	}
}

// TestSelectSearchFuzzy: non-contiguous subsequences match, score ahead of
// scattered letters, and ties keep option order.
func TestSelectSearchFuzzy(t *testing.T) {
	_, sel := searchSelectFixture(t, "")
	sel.SetOpen(true)
	sel.Text.Set("dtsch")
	if got := fmt.Sprint(sel.Matches()); got != "[1]" {
		t.Fatalf("dtsch = %s, want Deutschland", got)
	}
	sel.Text.Set("trky")
	if got := fmt.Sprint(sel.Matches()); got != "[0]" {
		t.Fatalf("trky = %s, want Türkiye", got)
	}
	sel.Text.Set("n")
	if got := fmt.Sprint(sel.Matches()); got != "[3 2 1]" {
		t.Fatalf("n = %s, want Finland, France, Deutschland", got)
	}
}

// TestSelectSearchKeyboard: arrows walk the matches, Backspace widens them,
// Escape closes and typing again opens the list fresh.
func TestSelectSearchKeyboard(t *testing.T) {
	in, sel := searchSelectFixture(t, "")
	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	in.Char('f')
	in.key(tree.KeyDown, tree.Mods{})
	if got := sel.ActiveOption(); got != 3 {
		t.Fatalf("active = %d, want Finland", got)
	}
	in.key(tree.KeyBackspace, tree.Mods{})
	if got := sel.Query(); got != "" {
		t.Fatalf("query = %q", got)
	}
	if got := len(sel.Matches()); got != 4 {
		t.Fatalf("matches = %d after backspace", got)
	}
	in.key(tree.KeyEscape, tree.Mods{})
	if sel.Shown.Get() {
		t.Fatal("Escape left the list open")
	}
	in.Char('d')
	if !sel.Shown.Get() {
		t.Fatal("typing did not reopen the list")
	}
	if got := fmt.Sprint(sel.Matches()); got != "[1 3]" {
		t.Fatalf("matches = %s", got)
	}
	in.Char('e')
	if got := fmt.Sprint(sel.Matches()); got != "[1]" {
		t.Fatalf("matches after de = %s", got)
	}
	if got := int(sel.SelectedIndex.Get()); got != -1 {
		t.Fatalf("typing picked index %d", got)
	}
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	if sel.Shown.Get() {
		t.Fatal("a second field press did not close the list")
	}
}

// TestSelectSearchAccessibility: a searchable field is editable and reads the
// query as its value, so a screen reader follows what is typed.
func TestSelectSearchAccessibility(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Select {
		id:         s
		label:      "Country"
		options:    ["Türkiye", "Deutschland", "France"]
		searchable: true
	}
}`, 320, 200)
	n, _ := win.tree.ByID("s")
	sel := n.(*tree.Select)
	refreshA11y(win)
	node := a11yFind(AccessibilityTree(win), "Country")
	if node == nil {
		t.Fatal("no combobox in the accessibility tree")
	}
	if node.Role != "combobox" || !node.Editable {
		t.Fatalf("role = %q editable = %v", node.Role, node.Editable)
	}
	sel.Text.Set("lan")
	refreshA11y(win)
	node = a11yFind(AccessibilityTree(win), "Country")
	if node == nil || node.Value != "lan" {
		t.Fatalf("value = %v", node)
	}
}

// TestSelectSearchMultiple: filtering and toggling work together, and a press
// on a filtered row maps back to its option.
func TestSelectSearchMultiple(t *testing.T) {
	in, sel := searchSelectFixture(t, "multiple: true")
	field := absoluteRect(sel.Node())
	clickAt(in, field.X+field.W/2, field.Y+field.H/2)
	in.Char('f')
	panel, rows := sel.Panel(field, tree.Rect{W: 400, H: 400})
	if rows != 2 {
		t.Fatalf("rows = %d, want 2", rows)
	}
	clickAt(in, panel.X+60, panel.Y+tree.SelectPanelPad+tree.SelectRowHeight*1.5)
	if got := fmt.Sprint(sel.SelectedIndices()); got != "[3]" {
		t.Fatalf("indices = %s, want Finland", got)
	}
	if !sel.Shown.Get() {
		t.Fatal("a multiple select closed after a row press")
	}
	clickAt(in, panel.X+60, panel.Y+tree.SelectPanelPad+tree.SelectRowHeight*0.5)
	if got := fmt.Sprint(sel.SelectedIndices()); got != "[2 3]" {
		t.Fatalf("indices = %s", got)
	}
	if got := sel.Selected(); got != "France, Finland" {
		t.Fatalf("selected = %q", got)
	}
}
