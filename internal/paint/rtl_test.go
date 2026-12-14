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
