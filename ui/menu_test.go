package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// menuFixture builds a menu bar with two menus and a context-menu row.
func menuFixture(t *testing.T) (*interactor, *tree.MenuButton, *tree.MenuButton, *tree.ContextMenu) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		Menubar {
			id:    bar
			width: 300
			MenuButton {
				id:    file
				label: "File"
				$menu {
					Menu {
						MenuItem { id: newItem label: "New" }
					}
				}
			}
			MenuButton {
				id:    edit
				label: "Edit"
				$menu {
					Menu {
						MenuItem { label: "Copy" }
					}
				}
			}
		}

		ContextMenu {
			id:     cm
			width:  300
			height: 120
			Text {
				id:   content
				text: "Right click here"
			}
			$menu {
				Menu {
					MenuItem { id: copyItem label: "Copy" }
				}
			}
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
	return in, get("file").(*tree.MenuButton), get("edit").(*tree.MenuButton), get("cm").(*tree.ContextMenu)
}

// TestMenubarOpensOneMenu: a title opens its panel, another title closes it and
// opens its own, and a press outside closes the open one.
func TestMenubarOpensOneMenu(t *testing.T) {
	in, file, edit, _ := menuFixture(t)
	if file.Bounds().H != tree.MenuBarHeight || edit.Bounds().Y != 0 {
		t.Fatalf("titles: file %+v, edit %+v", file.Bounds(), edit.Bounds())
	}
	if file.Panel == nil || file.Panel.Base().Visible() {
		t.Fatal("a closed menu button shows its panel")
	}

	rf := absoluteRect(file)
	clickAt(in, rf.X+rf.W/2, rf.Y+rf.H/2)
	if !file.Open.Get() {
		t.Fatal("the title press did not open the menu")
	}
	layout.New(nil).Layout(in.tree.Root, 320, 300)
	if !file.Panel.Base().Visible() {
		t.Fatal("the open panel stays hidden after layout")
	}

	re := absoluteRect(edit)
	clickAt(in, re.X+re.W/2, re.Y+re.H/2)
	if file.Open.Get() || !edit.Open.Get() {
		t.Fatalf("switching titles: file=%v edit=%v", file.Open.Get(), edit.Open.Get())
	}

	// A press in the page closes the menu.
	layout.New(nil).Layout(in.tree.Root, 320, 300)
	clickAt(in, 10, 200)
	if edit.Open.Get() {
		t.Fatal("a press outside did not close the menu")
	}
}

// TestMenuItemPicksAndCloses: pressing an item fires its click once and closes
// the menu it came from.
func TestMenuItemPicksAndCloses(t *testing.T) {
	in, file, _, _ := menuFixture(t)
	rf := absoluteRect(file)
	clickAt(in, rf.X+rf.W/2, rf.Y+rf.H/2)
	layout.New(nil).Layout(in.tree.Root, 320, 300)

	n, _ := in.tree.ByID("newItem")
	item := n.(*tree.MenuItem)
	var clicks int
	item.Click.On(func(tree.ClickEvent) { clicks++ })
	ri := absoluteRect(item)
	clickAt(in, ri.X+ri.W/2, ri.Y+ri.H/2)
	if clicks != 1 {
		t.Fatalf("item clicks = %d, want 1", clicks)
	}
	if file.Open.Get() {
		t.Fatal("picking an item left the menu open")
	}
}

// TestContextMenuOpensAtThePress: a right press places the menu under the
// pointer without clicking the content; a left press on the content closes it
// and clicks through.
func TestContextMenuOpensAtThePress(t *testing.T) {
	in, _, _, cm := menuFixture(t)
	n, _ := in.tree.ByID("content")
	content := n.(*tree.Text)
	var clicks int
	content.Click.On(func(tree.ClickEvent) { clicks++ })

	in.MouseDown(200, 120, 2, false)
	in.MouseUp(200, 120, 2)
	if !cm.Open.Get() {
		t.Fatal("the right press did not open the context menu")
	}
	if clicks != 0 {
		t.Fatal("the right press clicked the content")
	}
	if cm.Panel == nil {
		t.Fatal("no panel")
	}
	ox, oy := cm.OpenPoint()
	r := unshiftedAbsoluteRect(cm)
	if ox != 200-r.X || oy != 120-r.Y {
		t.Fatalf("open point = (%v,%v), want (%v,%v)", ox, oy, 200-r.X, 120-r.Y)
	}

	layout.New(nil).Layout(in.tree.Root, 320, 300)
	if !cm.Panel.Base().Visible() {
		t.Fatal("the open panel stayed hidden")
	}
	// Left press on the content: the menu closes and the content's click runs.
	rc := absoluteRect(content)
	clickAt(in, rc.X+20, rc.Y+10)
	if cm.Open.Get() {
		t.Fatal("a press on the content did not close the context menu")
	}
	if clicks != 1 {
		t.Fatalf("content clicks = %d, want 1", clicks)
	}
}

// TestContextMenuLongPress: the long press opens the menu and the release does
// not also click the content; a press that moved is not a long press.
func TestContextMenuLongPress(t *testing.T) {
	in, _, _, cm := menuFixture(t)
	n, _ := in.tree.ByID("content")
	content := n.(*tree.Text)
	var clicks int
	content.Click.On(func(tree.ClickEvent) { clicks++ })

	in.MouseDown(60, 90, 0, false)
	in.fireContextMenu()
	in.MouseUp(60, 90, 0)
	if !cm.Open.Get() {
		t.Fatal("the long press did not open the context menu")
	}
	if clicks != 0 {
		t.Fatalf("the release clicked the content %d times", clicks)
	}

	// Move before the timer: the menu stays closed.
	in.MouseDown(60, 90, 0, false)
	in.MouseUp(60, 90, 0)
	in.MouseDown(60, 90, 0, false)
	in.cursorX = 100
	in.fireContextMenu()
	in.MouseUp(100, 90, 0)
	if cm.Open.Get() {
		t.Fatal("a press that moved opened the context menu")
	}
}

// TestContextMenuClipsToTheWindow: a menu opened near the bottom-right corner
// is drawn inside the window, and its item is clickable where it is drawn.
func TestContextMenuClipsToTheWindow(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	ContextMenu {
		id:     cm
		width:  300
		height: 200
		$menu {
			Menu {
				MenuItem { id: deep label: "Deep" }
			}
		}
	}
}`, 320, 200)
	n, _ := win.tree.ByID("cm")
	cm := n.(*tree.ContextMenu)
	cm.OpenAt(300, 190)
	layout.New(nil).Layout(win.tree.Root, 320, 200)

	n, _ = win.tree.ByID("deep")
	item := n.(*tree.MenuItem)
	var clicks int
	item.Click.On(func(tree.ClickEvent) { clicks++ })
	r := absoluteRect(item)
	if r.Right() > 320 || r.Bottom() > 200 {
		t.Fatalf("the panel item is at %+v, outside the 320x200 window", r)
	}
	in.tree.SetViewport(320, 200)
	clickAt(in, r.X+r.W/2, r.Y+r.H/2)
	if clicks != 1 {
		t.Fatalf("clicking the drawn item at %+v fired %d times", r, clicks)
	}
}

// submenuFixture builds File > Export > {PDF, SVG} inside a menubar.
func submenuFixture(t *testing.T) (*interactor, *tree.MenuButton, *tree.MenuItem, *tree.MenuItem) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		Menubar {
			width: 400
			MenuButton {
				id:    file
				label: "File"
				$menu {
					Menu {
						MenuItem {
							id:    export
							label: "Export"
							$menu {
								Menu {
									MenuItem { id: pdf label: "PDF" }
									MenuItem { id: svg label: "SVG" }
								}
							}
						}
						MenuItem { id: quit label: "Quit" }
					}
				}
			}
		}
	}
}`, 500, 400)
	get := func(id string) tree.Node {
		n, ok := win.tree.ByID(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		return n
	}
	return in, get("file").(*tree.MenuButton), get("export").(*tree.MenuItem), get("pdf").(*tree.MenuItem)
}

// TestSubmenuHoverAndPick: hovering a submenu row opens its branch, picking a
// nested item fires its click and closes the whole menu.
func TestSubmenuHoverAndPick(t *testing.T) {
	in, file, export, pdf := submenuFixture(t)
	rf := absoluteRect(file)
	clickAt(in, rf.X+rf.W/2, rf.Y+rf.H/2)
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	if export.Panel == nil || export.Panel.Base().Visible() {
		t.Fatal("a submenu starts open or has no panel")
	}
	re := absoluteRect(export)
	in.MouseMove(re.X+re.W/2, re.Y+re.H/2)
	if !export.Open.Get() {
		t.Fatal("hovering the row did not open the submenu")
	}
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	if !export.Panel.Base().Visible() {
		t.Fatal("the open submenu stayed hidden after layout")
	}
	rp := absoluteRect(pdf)
	if rp.X < re.Right() {
		t.Fatalf("the submenu is at x=%v, not beside the row ending at %v", rp.X, re.Right())
	}
	var clicks int
	pdf.Click.On(func(tree.ClickEvent) { clicks++ })
	clickAt(in, rp.X+rp.W/2, rp.Y+rp.H/2)
	if clicks != 1 {
		t.Fatalf("PDF clicks = %d, want 1", clicks)
	}
	if file.Open.Get() || export.Open.Get() {
		t.Fatalf("picking a submenu item left menus open: file=%v export=%v", file.Open.Get(), export.Open.Get())
	}
}

// TestSubmenuPickAndOutsideClose: a press on the parent row opens its branch
// on touch, and a press outside closes the menu and its branch.
func TestSubmenuPickAndOutsideClose(t *testing.T) {
	in, file, export, _ := submenuFixture(t)
	rf := absoluteRect(file)
	clickAt(in, rf.X+rf.W/2, rf.Y+rf.H/2)
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	re := absoluteRect(export)
	clickAt(in, re.X+re.W/2, re.Y+re.H/2)
	if !export.Open.Get() {
		t.Fatal("a press on the row did not open the submenu")
	}
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	clickAt(in, 10, 380)
	if file.Open.Get() || export.Open.Get() {
		t.Fatalf("a press outside left menus open: file=%v export=%v", file.Open.Get(), export.Open.Get())
	}
	// Reopening the bar starts with the branch closed.
	clickAt(in, rf.X+rf.W/2, rf.Y+rf.H/2)
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	if export.Open.Get() {
		t.Fatal("reopening the menu restored the old submenu branch")
	}
}

// TestSubmenuSemantics: a submenu row reports whether its branch is open.
func TestSubmenuSemantics(t *testing.T) {
	_, _, export, _ := submenuFixture(t)
	s, ok := export.Node().Base().Semantic()
	if !ok || s.Role != "menuitem" || s.Label != "Export" || s.Expanded {
		t.Fatalf("closed semantic = %+v, ok=%v", s, ok)
	}
	export.Open.Set(true)
	s, _ = export.Node().Base().Semantic()
	if !s.Expanded {
		t.Fatal("an open submenu row did not report expanded")
	}
}

// TestSubmenuHoverAwayCloses: leaving a submenu row for a plain sibling closes
// its branch while the bar menu stays open.
func TestSubmenuHoverAwayCloses(t *testing.T) {
	in, file, export, _ := submenuFixture(t)
	rf := absoluteRect(file)
	clickAt(in, rf.X+rf.W/2, rf.Y+rf.H/2)
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	re := absoluteRect(export)
	in.MouseMove(re.X+re.W/2, re.Y+re.H/2)
	if !export.Open.Get() {
		t.Fatal("hovering the row did not open the submenu")
	}
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	quit, _ := in.tree.ByID("quit")
	rq := absoluteRect(quit)
	in.MouseMove(rq.X+rq.W/2, rq.Y+rq.H/2)
	if export.Open.Get() {
		t.Fatal("moving to a plain sibling left the submenu open")
	}
	if !file.Open.Get() {
		t.Fatal("moving to a sibling closed the whole bar menu")
	}
}

// TestSubmenuRTL: a right-to-left window opens the submenu on the left side of
// the row.
func TestSubmenuRTL(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column {
		width: 100% height: 100%
		MenuButton {
			id:    file
			label: "File"
			$menu {
				Menu {
					MenuItem {
						id:    export
						label: "Export"
						$menu {
							Menu { MenuItem { id: pdf label: "PDF" } }
						}
					}
				}
			}
		}
	}
}`, 500, 400)
	file := MustByID[*MenuButton](win, "file")
	export := MustByID[*MenuItem](win, "export")
	pdf := MustByID[*MenuItem](win, "pdf")
	file.Open.Set(true)
	export.Open.Set(true)
	layout.New(nil).Layout(win.tree.Root, 500, 400)
	layout.New(nil).Layout(win.tree.Root, 500, 400)
	re, rp := absoluteRect(export), absoluteRect(pdf)
	if rp.Right() > re.X+0.5 {
		t.Fatalf("RTL submenu is at %+v, not left of the row at %+v", rp, re)
	}
	_ = in
}
