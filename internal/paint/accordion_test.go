package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// accordionPaint builds one accordion, open or closed, and paints it.
func accordionPaint(t *testing.T, expanded bool) *List {
	t.Helper()
	state := ""
	if expanded {
		state = "expanded: true"
	}
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Accordion {
			id:    a
			label: "Details"
			width: 240
			`+state+`
			Text { text: "Hidden body" }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	l := &List{}
	l.Build(tr, 300, 300)
	return l
}

// TestAccordionPaintsHeader: the header carries its label and the arrow, the
// arrow points the way the body moves, and a closed body paints nothing.
func TestAccordionPaintsHeader(t *testing.T) {
	l := accordionPaint(t, false)
	if labelOp(l, "Details") == nil {
		t.Fatal("no header label")
	}
	if labelOp(l, "Hidden body") != nil {
		t.Fatal("a closed accordion painted its body")
	}
	if !accordionHasIcon(l, "expand_more") {
		t.Error("no closed arrow")
	}

	l = accordionPaint(t, true)
	if labelOp(l, "Hidden body") == nil {
		t.Fatal("an open accordion did not paint its body")
	}
	if !accordionHasIcon(l, "expand_less") {
		t.Error("no open arrow")
	}
}

// accordionHasIcon reports whether an icon op with this name was painted.
func accordionHasIcon(l *List, name string) bool {
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon && l.Ops[i].Text == name {
			return true
		}
	}
	return false
}
