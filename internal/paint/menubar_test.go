package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestMenubarPaintsTitlesAndPanel: the bar paints its titles, a closed menu
// paints none of its items, and opening it puts the item under the title.
func TestMenubarPaintsTitlesAndPanel(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Menubar {
			width: 300
			MenuButton {
				id:    file
				label: "File"
				$menu {
					Menu {
						MenuItem { label: "New" }
					}
				}
			}
			MenuButton { label: "Edit" }
		}

		Rectangle { height: 200 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 300)
	l := &List{}
	l.Build(tr, 320, 300)
	if labelOp(l, "File") == nil || labelOp(l, "Edit") == nil {
		t.Fatal("the bar titles are missing")
	}
	if labelOp(l, "New") != nil {
		t.Fatal("a closed menu painted its items")
	}

	n, _ := tr.ByID("file")
	mb := n.(*tree.MenuButton)
	mb.Open.Set(true)
	layout.New(nil).Layout(tr.Root, 320, 300)
	l = &List{}
	l.Build(tr, 320, 300)
	op := labelOp(l, "New")
	if op == nil {
		t.Fatal("the open menu did not paint its item")
	}
	if op.Rect[1] < 40 {
		t.Fatalf("the item is at y %v, want it under the 40dp bar", op.Rect[1])
	}
}

// TestContextMenuPaintsInsideTheWindow: a menu opened at the bottom-right
// corner is drawn inside the window.
func TestContextMenuPaintsInsideTheWindow(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	ContextMenu {
		id:     cm
		width:  300
		height: 200
		Text { text: "Content" }
		$menu {
			Menu {
				MenuItem { label: "Deep item" }
			}
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("cm")
	cm := n.(*tree.ContextMenu)
	cm.OpenAt(310, 190)
	layout.New(nil).Layout(tr.Root, 320, 200)
	l := &List{}
	l.Build(tr, 320, 200)
	op := labelOp(l, "Deep item")
	if op == nil {
		t.Fatal("the context menu did not paint")
	}
	if op.Rect[0]+op.Rect[2] > 320 || op.Rect[1]+op.Rect[3] > 200 {
		t.Fatalf("the menu item is drawn at %v, outside the 320x200 window", op.Rect)
	}
}

// TestMenuItemSubmenuPaintsChevron: a row with a $menu shows a trailing
// chevron, and opening it paints its items beside the row.
func TestMenuItemSubmenuPaintsChevron(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Menubar {
			width: 300
			MenuButton {
				id:    file
				label: "File"
				$menu {
					Menu {
						MenuItem {
							id:    export
							label: "Export"
							$menu {
								Menu { MenuItem { label: "PDF" } }
							}
						}
					}
				}
			}
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	fileNode, _ := tr.ByID("file")
	exportNode, _ := tr.ByID("export")
	fileNode.(*tree.MenuButton).Open.Set(true)
	exportNode.(*tree.MenuItem).Open.Set(true)
	layout.New(nil).Layout(tr.Root, 500, 400)
	layout.New(nil).Layout(tr.Root, 500, 400)
	l := &List{}
	l.Build(tr, 500, 400)
	var chevron, label *Op
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon && l.Ops[i].Text == "chevron_right" {
			chevron = &l.Ops[i]
		}
		if l.Ops[i].Kind == Text && l.Ops[i].Text == "Export" {
			label = &l.Ops[i]
		}
	}
	if chevron == nil {
		t.Fatal("the submenu row has no chevron")
	}
	if label == nil {
		t.Fatal("the submenu row label is missing")
	}
	if chevron.Rect[0] <= label.Rect[0] {
		t.Fatalf("chevron at %v is not trailing the label at %v", chevron.Rect, label.Rect)
	}
	pdf := labelOp(l, "PDF")
	if pdf == nil {
		t.Fatal("the open submenu did not paint its item")
	}
	if pdf.Rect[0] < label.Rect[0] {
		t.Fatalf("PDF at %v is not beside the Export row at %v", pdf.Rect, label.Rect)
	}
}
