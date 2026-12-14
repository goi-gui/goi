package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestTextAlignsToItsParagraph: an unaligned right-to-left paragraph sits on
// the right; an explicit start/end follows the window's direction.
func TestTextAlignsToItsParagraph(t *testing.T) {
	cases := []struct {
		name      string
		direction string
		align     string
		text      string
		want      Align
	}{
		{"latin default", "ltr", "", "Hello", AlignStart},
		{"arabic default", "ltr", "", "مرحبا", AlignEnd},
		{"arabic start", "ltr", "start", "مرحبا", AlignStart},
		{"arabic end", "ltr", "end", "مرحبا", AlignEnd},
		{"rtl window latin", "rtl", "", "Hello", AlignEnd},
		{"rtl window start", "rtl", "start", "Hello", AlignEnd},
		{"rtl window end", "rtl", "end", "Hello", AlignStart},
		{"rtl window center", "rtl", "center", "Hello", AlignCenter},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			align := ""
			if c.align != "" {
				align = "align: " + c.align + " "
			}
			src := `Window { ` + "direction: " + c.direction + ` Column {
				Text { width: 200 ` + align + `text: "` + c.text + `" }
			} }`
			tr, diag := tree.BuildSource([]byte(src), nil)
			if !diag.Empty() {
				t.Fatal(diag)
			}
			layout.New(nil).Layout(tr.Root, 320, 200)
			l := &List{}
			l.Build(tr, 320, 200)
			op := labelOp(l, c.text)
			if op == nil {
				t.Fatalf("no op for %q", c.text)
			}
			if op.Align != c.want {
				t.Fatalf("align = %v, want %v", op.Align, c.want)
			}
		})
	}
}

// TestMenuItemMirrorsItsIcons: a right-to-left menu row puts the label on the
// right and the leading icon with it.
func TestMenuItemMirrorsItsIcons(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		Menu {
			width: 200
			MenuItem { id: item label: "Yeni" leadingIcon: "add" }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 200)
	l := &List{}
	l.Build(tr, 300, 200)
	op := labelOp(l, "Yeni")
	if op == nil {
		t.Fatal("no menu label")
	}
	if op.Align != AlignEnd {
		t.Fatalf("menu label align = %v, want AlignEnd", op.Align)
	}
	var icon *Op
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon && l.Ops[i].Text == "add" {
			icon = &l.Ops[i]
		}
	}
	if icon == nil {
		t.Fatal("no leading icon")
	}
	if icon.Rect[0] < op.Rect[0]+op.Rect[2] {
		t.Fatalf("the icon at %v is not right of the label box %v", icon.Rect, op.Rect)
	}
}

// TestRTLComponentsMirror: the leading side of the common components is the
// right edge once the window is right to left.
func TestRTLComponentsMirror(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		width: 320
		Button {
			id: b width: 200
			label: "Go" leadingIcon: "add" trailingIcon: "arrow_forward"
		}
		ListItem {
			width: 200
			label: "Row" leadingIcon: "star" trailingIcon: "chevron_right"
		}
		Checkbox { width: 200 label: "Check me" }
		TopAppBar { width: 200 label: "Title" leadingIcon: "menu" trailingIcon: "more_vert" }
		Accordion {
			width: 200 label: "Details" leadingIcon: "info"
			Rectangle { height: 10 }
		}
		Banner { width: 200 label: "Hi" action: "Undo" }
		Select {
			id: sel
			width: 200
			label: "Country"
			options: ["A", "B"]
			selectedIndex: 0
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 1000)
	l := &List{}
	l.Build(tr, 320, 1000)

	icons := map[string]*Op{}
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon {
			icons[l.Ops[i].Text] = &l.Ops[i]
		}
	}
	tests := []struct{ lead, trail string }{
		{"add", "arrow_forward"},
		{"star", "chevron_right"},
		{"menu", "more_vert"},
		{"info", "expand_more"},
	}
	for _, c := range tests {
		lead, trail := icons[c.lead], icons[c.trail]
		if lead == nil || trail == nil {
			t.Fatalf("%s/%s missing", c.lead, c.trail)
		}
		if lead.Rect[0] <= trail.Rect[0] {
			t.Errorf("%s at %v is not right of %s at %v", c.lead, lead.Rect, c.trail, trail.Rect)
		}
	}
	for _, label := range []string{"Row", "Check me", "A"} {
		op := labelOp(l, label)
		if op == nil {
			t.Fatalf("no label %q", label)
		}
		if op.Align != AlignEnd {
			t.Errorf("%q align = %v, want AlignEnd", label, op.Align)
		}
	}
	arrow := icons["arrow_drop_down"]
	n, _ := tr.ByID("sel")
	selBox := n.Base().Bounds()
	if arrow == nil || float64(arrow.Rect[0]) > selBox.X+selBox.W/2 {
		t.Errorf("the select arrow at %v is not on the left of %v", arrow.Rect, selBox)
	}
	banner := findNode(tr, "Banner")
	if banner == nil {
		t.Fatal("no banner")
	}
	bn := banner.(*tree.Banner)
	br := bn.Bounds()
	if bn.ActionRect.X < br.X+8 || bn.ActionRect.X > br.X+br.W/2 {
		t.Errorf("banner action at %v, want the left edge", bn.ActionRect)
	}
}

// findNode returns the first node of a kind.
func findNode(tr *tree.Tree, kind string) tree.Node {
	var out tree.Node
	tr.Walk(func(n tree.Node) {
		if out == nil && n.Kind() == kind {
			out = n
		}
	})
	return out
}

// TestRTLFieldsMirror: the value sits on the right, the leading icon and the
// search glyph move right, and the number steppers take the left edge.
func TestRTLFieldsMirror(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Column {
		width: 320
		TextField {
			width: 200
			label: "Name"
			text: "abc"
			leadingIcon: "person"
			trailingIcon: "backspace"
		}
		SearchBar {
			width: 200
			text: "query"
			trailingIcon: "cancel"
		}
		NumberField { id: nf width: 200 value: 3 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 500)
	l := &List{}
	l.Build(tr, 320, 500)
	icons := map[string]*Op{}
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon {
			icons[l.Ops[i].Text] = &l.Ops[i]
		}
	}
	for _, value := range []string{"abc", "query", "3"} {
		op := labelOp(l, value)
		if op == nil {
			t.Fatalf("no value %q", value)
		}
		if op.Align != AlignEnd {
			t.Errorf("%q align = %v, want AlignEnd", value, op.Align)
		}
	}
	if icons["person"] == nil || icons["backspace"] == nil || icons["person"].Rect[0] <= icons["backspace"].Rect[0] {
		t.Errorf("field icons: person %v, backspace %v", icons["person"], icons["backspace"])
	}
	if icons["search"] == nil || icons["cancel"] == nil || icons["search"].Rect[0] <= icons["cancel"].Rect[0] {
		t.Errorf("search icons: search %v, cancel %v", icons["search"], icons["cancel"])
	}
	n, _ := tr.ByID("nf")
	box := n.Base().Bounds()
	up := icons["keyboard_arrow_up"]
	if up == nil || float64(up.Rect[0]) > box.X+box.W/2 {
		t.Errorf("the steppers are not on the left: %v in %v", up.Rect, box)
	}
}

// TestRTLTableHeaderAndArrow: the header label aligns with the right-hand cell
// text and the sort arrow takes the left edge.
func TestRTLTableHeaderAndArrow(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	direction: rtl
	Table {
		width: 300
		sortColumn: 0
		sortAscending: true
		TableColumn { id: c1 label: "One" width: 100 sortable: true }
		TableColumn { label: "Two" width: 100 }
		TableRow {
			TableCell { Text { text: "A" } }
			TableCell { Text { text: "B" } }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 320, 300)
	l := &List{}
	l.Build(tr, 320, 300)
	one := labelOp(l, "One")
	if one == nil {
		t.Fatal("no header label")
	}
	if one.Align != AlignEnd {
		t.Fatalf("header align = %v, want AlignEnd", one.Align)
	}
	for _, cell := range []string{"A", "B"} {
		op := labelOp(l, cell)
		if op == nil || op.Align != AlignEnd {
			t.Errorf("cell %q: %+v", cell, op)
		}
	}
	var arrow *Op
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon && l.Ops[i].Text == "arrow_upward" {
			arrow = &l.Ops[i]
		}
	}
	n, _ := tr.ByID("c1")
	c1 := n.Base().Bounds()
	if arrow == nil || float64(arrow.Rect[0]) > c1.X+c1.W/2 {
		t.Errorf("sort arrow %v is not on the left of the header %v", arrow, c1)
	}
	// The divider between the two 100dp columns is at the table's 200, not at
	// the empty space left of the second cell.
	table := findNode(tr, "Table")
	want := table.Base().Bounds().X + 200
	found := false
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Kind == Fill && op.Rect[2] == 1 && op.Rect[3] > 40 {
			if float64(op.Rect[0]) != want {
				t.Errorf("column divider at %v, want %v", op.Rect, want)
			}
			found = true
		}
	}
	if !found {
		t.Error("no column divider")
	}
}
