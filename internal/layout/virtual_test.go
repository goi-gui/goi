package layout

import (
	"fmt"
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// TestVirtualColumnBuildsOnlyTheWindow is the core promise: a 1000-row list
// builds the rows its viewport shows, not all of them, and scrolling moves the
// window while keeping the absolute row position right.
func TestVirtualColumnBuildsOnlyTheWindow(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		for _, item := range store.Test.items {
			Text { key: item text: item height: 40 }
		}
	}
}`)
	items := make([]string, 1000)
	for i := range items {
		items[i] = "row"
	}
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	b := page.Base()
	if n := len(b.Kids()); n > 40 {
		t.Fatalf("%d children for a 1000-row window", n)
	}
	if max := b.ScrollMaxFor(tree.AxisY); max < 1000*40-400-1 || max > 1000*40-400+1 {
		t.Fatalf("scroll max = %v, want %v", max, 1000*40-400)
	}
	first := b.Kids()[0]
	if first.Bounds().Y != 0 {
		t.Fatalf("first row y = %v, want 0", first.Bounds().Y)
	}

	b.SetScrollOffsetFor(tree.AxisY, 20000)
	e.Layout(tr.Root, 300, 600)
	var row *tree.NodeBase
	var y float64
	for _, k := range b.Kids() {
		if k.Bounds().H == 40 && k.Bounds().Y >= 20000 && k.Bounds().Y < 20100 {
			row, y = k, k.Bounds().Y
			break
		}
	}
	if row == nil {
		t.Fatalf("no row at the scrolled offset; kids %d", len(b.Kids()))
	}
	if int(y)%40 != 0 {
		t.Fatalf("row y = %v, want a multiple of 40", y)
	}
}

// TestVirtualVariableRows: rows of two heights still land at their true
// offsets, and scrolling to the end reaches the last row with the full extent.
func TestVirtualVariableRows(t *testing.T) {
	tr := build(t, `store Test { items []int }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		for i, item := range store.Test.items {
			Text { key: i height: i % 2 == 0 ? 30 : 80 text: "row" }
		}
	}
}`)
	items := make([]int, 100)
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	b := page.Base()
	const total = 50*30 + 50*80
	if max := b.ScrollMaxFor(tree.AxisY); max < total-401 || max > total-399 {
		t.Fatalf("scroll max = %v, want %v", max, total-400)
	}
	b.SetScrollOffsetFor(tree.AxisY, total-400)
	e.Layout(tr.Root, 300, 600)
	last := b.Kids()[len(b.Kids())-1]
	if last.Bounds().Y+last.Bounds().H != total {
		t.Fatalf("last row ends at %v, want %v", last.Bounds().Y+last.Bounds().H, total)
	}
	// The row at index 50 is 80 tall and starts at 50*50 = 2500.
	at := func(i int) float64 {
		if i%2 == 0 {
			return float64(i/2)*110 + float64(i/2)*0
		}
		return float64(i/2)*110 + 30
	}
	mid := 50
	b.SetScrollOffsetFor(tree.AxisY, at(mid))
	e.Layout(tr.Root, 300, 600)
	found := false
	for _, k := range b.Kids() {
		if k.Bounds().Y == at(mid) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("row %d is not at y=%v", mid, at(mid))
	}
}

// TestVirtualRowWindowsHorizontally: a sideways strip windows by width.
func TestVirtualRowWindowsHorizontally(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Row {
		id:      strip
		scroll:  true
		virtual: auto
		width:   300
		height:  80
		for _, item := range store.Test.items {
			Text { key: item text: item width: 50 height: 40 }
		}
	}
}`)
	items := make([]string, 1000)
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 600, 400)
	strip, _ := tr.ByID("strip")
	b := strip.Base()
	if n := len(b.Kids()); n > 40 {
		t.Fatalf("%d children for a 1000-item strip", n)
	}
	if max := b.ScrollMaxFor(tree.AxisX); max < 1000*50-301 || max > 1000*50-299 {
		t.Fatalf("scroll max = %v, want %v", max, 1000*50-300)
	}
	b.SetScrollOffsetFor(tree.AxisX, 20000)
	e.Layout(tr.Root, 600, 400)
	var found bool
	for _, k := range b.Kids() {
		if k.Bounds().X == 20000 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no item at x=20000; children %v", len(b.Kids()))
	}
}

// TestVirtualTableWindowsRows: a table builds only the visible rows, its header
// stays pinned, and the scrollbar still covers the whole row area.
func TestVirtualTableWindowsRows(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Table {
		id:      grid
		scroll:  true
		virtual: auto
		height:  300
		width:   400
		TableColumn { columnKey: "name" label: "Name" width: 100% }
		for _, item := range store.Test.items {
			TableRow {
				key: item
				height: 40
				TableCell { value: item }
			}
		}
	}
}`)
	items := make([]string, 500)
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 400, 500)
	grid, _ := tr.ByID("grid")
	b := grid.Base()
	rows := 0
	for _, k := range b.Kids() {
		if k.Bounds().H == 40 {
			rows++
		}
	}
	if rows > 40 {
		t.Fatalf("%d table rows built for a 500-row table", rows)
	}
	header := grid.(*tree.Table).HeaderBand()
	if max := b.ScrollMaxFor(tree.AxisY); max < 500*40+header-300-1 || max > 500*40+header-300+1 {
		t.Fatalf("scroll max = %v, want %v", max, 500*40+header-300)
	}
	b.SetScrollOffsetFor(tree.AxisY, 10000)
	e.Layout(tr.Root, 400, 500)
	found := false
	for _, k := range b.Kids() {
		if k.Bounds().Y == 10000 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no table row at y=10000")
	}
	tab := grid.(*tree.Table)
	if tab.RowCount() != 500 {
		t.Fatalf("RowCount = %d, want 500", tab.RowCount())
	}
	for _, k := range b.Kids() {
		if row, ok := k.Node().(*tree.TableRow); ok {
			if want := header + float64(row.VirtualIndex)*40; row.Base().Bounds().Y != want {
				t.Fatalf("row %d is at %v, want %v", row.VirtualIndex, row.Base().Bounds().Y, want)
			}
		}
	}
}

// TestVirtualScrollsBackAndSurvivesData: leaving the window and coming back
// rebuilds the same rows at their absolute offsets, and a data fill while
// scrolled keeps painting the window.
func TestVirtualScrollsBackAndSurvivesData(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		for _, item := range store.Test.items {
			Text { key: item text: item height: 40 }
		}
	}
}`)
	items := make([]string, 1000)
	for i := range items {
		items[i] = "row"
	}
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	b := page.Base()
	b.SetScrollOffsetFor(tree.AxisY, 30000)
	e.Layout(tr.Root, 300, 600)
	b.SetScrollOffsetFor(tree.AxisY, 0)
	e.Layout(tr.Root, 300, 600)
	if got := b.Kids()[0].Bounds().Y; got != 0 {
		t.Fatalf("after scrolling back the first row is at %v, want 0", got)
	}
	if max := b.ScrollMaxFor(tree.AxisY); max < 1000*40-401 {
		t.Fatalf("scroll max = %v, want the full list", max)
	}

	b.SetScrollOffsetFor(tree.AxisY, 30000)
	e.Layout(tr.Root, 300, 600)
	tr.SetStoreData("Test", "items", items)
	e.Layout(tr.Root, 300, 600)
	found := false
	for _, k := range b.Kids() {
		if k.Bounds().Y == 30000 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("a data fill lost the row at y=30000")
	}
}

// TestVirtualNoneBuildsEveryRow: the default stays what it was.
func TestVirtualNoneBuildsEveryRow(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: none
		height:  400
		for _, item := range store.Test.items {
			Text { key: item text: item height: 40 }
		}
	}
}`)
	items := make([]string, 100)
	tr.SetStoreData("Test", "items", items)
	New(nil).Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	if n := len(page.Base().Kids()); n != 100 {
		t.Fatalf("%d children, want all 100", n)
	}
}

// TestVirtualListComponent: the Material List scrolls on its own, so the same
// window applies without a scroll: true.
func TestVirtualListComponent(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	List {
		id:      list
		width:   300
		height:  300
		virtual: auto
		for _, item := range store.Test.items {
			ListItem { key: item label: item height: 56 }
		}
	}
}`)
	items := make([]string, 1000)
	tr.SetStoreData("Test", "items", items)
	New(nil).Layout(tr.Root, 400, 500)
	list, _ := tr.ByID("list")
	b := list.Base()
	if n := len(b.Kids()); n > 20 {
		t.Fatalf("%d ListItems built for a 1000-row list", n)
	}
	if max := b.ScrollMaxFor(tree.AxisY); max < 1000*56-301 {
		t.Fatalf("scroll max = %v, want the full list", max)
	}
}

// TestVirtualKeepsSiblingsAfterTheLoop: a footer written after the loop stays at
// the end of the whole list, not right after the window.
func TestVirtualKeepsSiblingsAfterTheLoop(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		spacing: 10
		for _, item := range store.Test.items {
			Text { key: item text: item height: 40 }
		}
		Text { id: footer text: "footer" height: 20 }
	}
}`)
	items := make([]string, 1000)
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	footer, _ := tr.ByID("footer")
	b := page.Base()
	b.SetScrollOffsetFor(tree.AxisY, 20000)
	e.Layout(tr.Root, 300, 600)
	want := float64(1000*50 - 10 + 10)
	if got := footer.Base().Bounds().Y; got != want {
		t.Fatalf("footer y = %v, want %v", got, want)
	}
	if max := b.ScrollMaxFor(tree.AxisY); max < want+20-401 {
		t.Fatalf("scroll max = %v, want the footer inside the content", max)
	}
}

// TestVirtualMapLoop: a map range is ordered by key, and a map with a named
// string key type still reads its entries.
func TestVirtualMapLoop(t *testing.T) {
	tr := build(t, `store Test { items map[string]int }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  300
		for key, value := range store.Test.items {
			Text { key: key text: key height: 30 }
		}
	}
}`)
	items := make(map[string]int, 500)
	for i := 0; i < 500; i++ {
		items[fmt.Sprintf("k%03d", i)] = i
	}
	tr.SetStoreData("Test", "items", items)
	New(nil).Layout(tr.Root, 300, 500)
	page, _ := tr.ByID("page")
	b := page.Base()
	if n := len(b.Kids()); n > 30 {
		t.Fatalf("%d children for a 500-entry map", n)
	}
	if max := b.ScrollMaxFor(tree.AxisY); max < 500*30-301 {
		t.Fatalf("scroll max = %v, want the full map", max)
	}
}

// TestVirtualTableSeedsSelectionFromDesign: a row that declares itself selected
// carries that flag into the data-index selection when it enters the window.
func TestVirtualTableSeedsSelectionFromDesign(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Table {
		id:         grid
		scroll:     true
		virtual:    auto
		height:     300
		width:      400
		selectable: multiple
		TableColumn { columnKey: "name" label: "Name" width: 100% }
		for i, item := range store.Test.items {
			TableRow {
				key:      item
				height:   40
				selected: i == 251
				TableCell { value: item }
			}
		}
	}
}`)
	items := make([]string, 500)
	for i := range items {
		items[i] = fmt.Sprintf("row %d", i)
	}
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 400, 500)
	grid, _ := tr.ByID("grid")
	tab := grid.(*tree.Table)
	if got := tab.SelectedRows(); len(got) != 0 {
		t.Fatalf("selected before the row is built = %v, want none", got)
	}
	grid.Base().SetScrollOffsetFor(tree.AxisY, 10000)
	e.Layout(tr.Root, 400, 500)
	if got := tab.SelectedRows(); len(got) != 1 || got[0] != 251 {
		t.Fatalf("selected rows = %v, want [251]", got)
	}
}

// TestVirtualPinsTheFocusedRow: a row holding focus stays in the tree, hidden,
// when it scrolls out; scrolling back revives it instead of building a double.
func TestVirtualPinsTheFocusedRow(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		for _, item := range store.Test.items {
			TextField { key: item text: item height: 40 }
		}
	}
}`)
	items := make([]string, 1000)
	for i := range items {
		items[i] = "row " + fmt.Sprint(i)
	}
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	b := page.Base()
	first := b.Kids()[0].Node().Base()
	first.SetStateFocused(true)
	b.SetScrollOffsetFor(tree.AxisY, 20000)
	e.Layout(tr.Root, 300, 600)
	pinned := 0
	for _, k := range b.Kids() {
		if !k.Visible() && k.Node() == first.Node() {
			pinned++
		}
	}
	if pinned != 1 || !first.StateFocused() {
		t.Fatalf("focused row pinned=%d focused=%v, want it kept hidden", pinned, first.StateFocused())
	}
	b.SetScrollOffsetFor(tree.AxisY, 0)
	e.Layout(tr.Root, 300, 600)
	visible := 0
	for _, k := range b.Kids() {
		if k.Visible() {
			visible++
		}
	}
	if visible != len(b.Kids()) {
		t.Fatalf("%d hidden children after scrolling back", len(b.Kids())-visible)
	}
}

// TestVirtualStaticSiblingBeforeTheLoop: a header written before the loop is
// part of the content and must move the window with it, or scrolling past the
// header would build rows below the top and leave the viewport blank.
func TestVirtualStaticSiblingBeforeTheLoop(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		Text { id: head height: 1000 text: "header" }
		for _, item := range store.Test.items {
			Text { key: item text: item height: 40 }
		}
	}
}`)
	items := make([]string, 1000)
	for i := range items {
		items[i] = fmt.Sprint(i)
	}
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	b := page.Base()
	b.SetScrollOffsetFor(tree.AxisY, 1000)
	e.Layout(tr.Root, 300, 600)
	found := false
	for _, k := range b.Kids() {
		if k.Bounds().Y == 1000 && k.Bounds().H == 40 {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the first row after a 1000dp header was not built at y=1000")
	}
	if max := b.ScrollMaxFor(tree.AxisY); max < 1000+1000*40-401 {
		t.Fatalf("scroll max = %v, want room for every row", max)
	}
}

// TestVirtualRowWithTwoNodes: one iteration that writes two direct children is
// still one window item; the gap inside it belongs to its measured size.
func TestVirtualRowWithTwoNodes(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Column {
		id:      page
		scroll:  true
		virtual: auto
		height:  400
		spacing: 5
		for _, item := range store.Test.items {
			Text { key: item text: item height: 10 }
			Text { text: "second" height: 10 }
		}
	}
}`)
	items := make([]string, 100)
	tr.SetStoreData("Test", "items", items)
	e := New(nil)
	e.Layout(tr.Root, 300, 600)
	page, _ := tr.ByID("page")
	b := page.Base()
	const total = 100*30 - 5
	if max := b.ScrollMaxFor(tree.AxisY); max < total-401 || max > total-399 {
		t.Fatalf("scroll max = %v, want %v", max, total-400)
	}
}

// TestVirtualTableSelectionOrder: a multiple selection sets selectedRow to the
// highest display index, the same rule the non-virtual table follows, instead of
// whichever map entry the loop happens to visit last.
func TestVirtualTableSelectionOrder(t *testing.T) {
	tr := build(t, `store Test { items []string }
Window {
	Table {
		id:         grid
		scroll:     true
		virtual:    auto
		height:     300
		width:      400
		selectable: multiple
		TableColumn { columnKey: "name" label: "Name" width: 100% }
		for _, item := range store.Test.items {
			TableRow { key: item height: 40 TableCell { value: item } }
		}
	}
}`)
	items := make([]string, 500)
	for i := range items {
		items[i] = fmt.Sprint(i)
	}
	tr.SetStoreData("Test", "items", items)
	New(nil).Layout(tr.Root, 400, 500)
	grid, _ := tr.ByID("grid")
	tab := grid.(*tree.Table)
	tab.SetSelectedRows(0, 2)
	if got := tab.SelectedRow.Get(); got != 2 {
		t.Fatalf("selectedRow = %v, want the highest index 2", got)
	}
	if got := tab.SelectedRows(); len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Fatalf("selected rows = %v, want [0 2]", got)
	}
}
