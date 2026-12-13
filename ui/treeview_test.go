package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestTreeViewNestsAndIndents: a nested row sits under its parent, indented by
// one level, and a closed parent hides the whole subtree.
func TestTreeViewNestsAndIndents(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	TreeView {
		id:    tv
		width: 300
		TreeItem {
			id:       a
			label:    "Documents"
			expanded: true
			TreeItem { id: a1 label: "Report.pdf" }
			TreeItem { id: a2 label: "Photo.png" }
		}
		TreeItem { id: b label: "Music" }
	}
}`, 320, 300)
	get := func(id string) tree.Node {
		n, ok := win.tree.ByID(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		return n
	}
	a, b := get("a"), get("b")
	a1, a2 := get("a1"), get("a2")
	if got := absoluteRect(a).H; got != 120 {
		t.Fatalf("parent height = %v, want 120", got)
	}
	if got := absoluteRect(b).Y; got != 120 {
		t.Fatalf("second row at %v, want 120", got)
	}
	if got := absoluteRect(a1).X; got != absoluteRect(a).X+tree.TreeIndent {
		t.Fatalf("child x = %v, want %v", got, absoluteRect(a).X+tree.TreeIndent)
	}
	if got := absoluteRect(a1).Y; got != absoluteRect(a).Y+tree.TreeItemHeader {
		t.Fatalf("child y = %v, want %v", got, absoluteRect(a).Y+tree.TreeItemHeader)
	}
	if got := absoluteRect(a2).Y; got != absoluteRect(a1).Y+tree.TreeItemHeader {
		t.Fatalf("second child y = %v, want %v", got, absoluteRect(a1).Y+tree.TreeItemHeader)
	}

	// Closing the parent clears the subtree from layout and from paint.
	a.(*tree.TreeItem).Expanded.Set(false)
	layout.New(nil).Layout(win.tree.Root, 320, 300)
	if got := absoluteRect(a).H; got != tree.TreeItemHeader {
		t.Fatalf("closed parent height = %v, want %v", got, tree.TreeItemHeader)
	}
	if got := absoluteRect(b).Y; got != tree.TreeItemHeader {
		t.Fatalf("the row after a closed parent is at %v, want %v", got, tree.TreeItemHeader)
	}
	if got := absoluteRect(a1).H; got != 0 {
		t.Fatalf("a hidden child still has height %v", got)
	}
}

// TestTreeViewClickTogglesAndSelects: the arrow toggles, the row selects and
// clears the previous choice, and a nested row is selectable on its own.
func TestTreeViewClickTogglesAndSelects(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	TreeView {
		id:    tv
		width: 300
		TreeItem {
			id:       a
			label:    "Documents"
			expanded: true
			TreeItem { id: a1 label: "Report.pdf" }
		}
		TreeItem { id: b label: "Music" }
	}
}`, 320, 300)
	get := func(id string) *tree.TreeItem {
		n, _ := win.tree.ByID(id)
		return n.(*tree.TreeItem)
	}
	a, b, a1 := get("a"), get("b"), get("a1")

	// The arrow area toggles without selecting.
	ra := absoluteRect(a)
	clickAt(in, ra.X+20, ra.Y+20)
	if a.Expanded.Get() {
		t.Fatal("the arrow did not close the row")
	}
	if a.Selected.Get() {
		t.Fatal("the arrow selected the row")
	}
	clickAt(in, ra.X+20, ra.Y+20) // open again

	// The label selects, one row at a time.
	clickAt(in, ra.X+150, ra.Y+20)
	if !a.Selected.Get() {
		t.Fatal("the row press did not select it")
	}
	rb := absoluteRect(b)
	clickAt(in, rb.X+150, rb.Y+20)
	if a.Selected.Get() || !b.Selected.Get() {
		t.Fatal("selecting another row did not clear the first")
	}
	ra1 := absoluteRect(a1)
	clickAt(in, ra1.X+150, ra1.Y+20)
	if a.Selected.Get() || b.Selected.Get() || !a1.Selected.Get() {
		t.Fatal("a nested row did not become the only selection")
	}
}

// TestTreeItemSlots: a $leading and $trailing body sit in the 40dp header
// columns on either side of the label, and an explicit icon keeps the slot
// off the row.
func TestTreeItemSlots(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	TreeView {
		width: 300
		TreeItem {
			id:       a
			label:    "Documents"
			expanded: true
			$leading { Button { id: lead label: "L" width: 24 height: 24 } }
			$trailing { Button { id: trail label: "T" width: 24 height: 24 } }
			TreeItem { id: a1 label: "Report.pdf" }
		}
	}
}`, 320, 300)
	get := func(id string) tree.Node {
		n, ok := win.tree.ByID(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		return n
	}
	a := get("a").(*tree.TreeItem)
	if a.LeadingNode == nil || a.TrailingNode == nil {
		t.Fatal("the slots did not build")
	}
	lead, trail := absoluteRect(a.LeadingNode), absoluteRect(a.TrailingNode)
	if lead.X != 40 || lead.Y != 0 || lead.W != 40 || lead.H != 40 {
		t.Fatalf("leading slot = %+v, want the 40dp column at 40", lead)
	}
	if trail.X != 260 || trail.Y != 0 {
		t.Fatalf("trailing slot = %+v, want the right column", trail)
	}
	if got := absoluteRect(get("lead")); got.W != 24 || got.X < 40 || got.Right() > 80 {
		t.Fatalf("the leading body = %+v, want it centred in its slot", got)
	}
	// The slot does not count as a nested row.
	if got := absoluteRect(get("a")).H; got != 80 {
		t.Fatalf("row height = %v, want the header plus one nested row", got)
	}
}

// TestTreeItemIconBeatsSlot: an explicit icon takes the slot's place.
func TestTreeItemIconBeatsSlot(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	TreeView {
		width: 300
		TreeItem {
			id:          a
			label:       "Documents"
			leadingIcon: "folder"
			$leading { Button { label: "L" width: 24 height: 24 } }
		}
	}
}`, 320, 300)
	n, _ := win.tree.ByID("a")
	a := n.(*tree.TreeItem)
	if a.LeadingNode == nil {
		t.Fatal("the slot did not build")
	}
	if got := absoluteRect(a.LeadingNode); got.W != 0 || got.H != 0 {
		t.Fatalf("the slot keeps bounds %+v under an icon", got)
	}
}
