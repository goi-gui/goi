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

// TestAccordionClipsTheBodyWhileOpening: halfway through the motion the body is
// laid out at its full size but only the share that is open is painted.
func TestAccordionClipsTheBodyWhileOpening(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Accordion {
			id:    a
			label: "Details"
			width: 240
			Text { text: "Hidden body" }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	n, _ := tr.ByID("a")
	acc := n.(*tree.Accordion)
	acc.Expanded.Set(true)
	tr.AdvanceAccordions(0.05)
	layout.New(nil).Layout(tr.Root, 300, 300)
	l := &List{}
	l.Build(tr, 300, 300)
	op := labelOp(l, "Hidden body")
	if op == nil {
		t.Fatal("the opening body was not painted at all")
	}
	// The glyphs keep their full box; the clip the accordion hands them is what
	// cuts them at the open edge, so only a sliver of the body is visible.
	clipTop := float64(op.Clip[1])
	clipBottom := clipTop + float64(op.Clip[3])
	textTop := float64(op.Rect[1])
	textBottom := textTop + float64(op.Rect[3])
	visible := minf(textBottom, clipBottom) - maxf(textTop, clipTop)
	if visible >= 19 {
		t.Fatalf("the body shows %v of its 19dp line while opening", visible)
	}
	if acc.Bounds().H >= tree.AccordionHeader+19 {
		t.Fatalf("the opening accordion is already %v high", acc.Bounds().H)
	}
}

// TestAccordionCollapseRemovesTheBody: after the closing motion the body paints
// nothing, including the text inside a body container whose own box is zero.
func TestAccordionCollapseRemovesTheBody(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Accordion {
			id:       a
			label:    "Details"
			expanded: true
			width:    240
			Column { Text { text: "Hidden body" } }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	n, _ := tr.ByID("a")
	acc := n.(*tree.Accordion)
	l := &List{}
	l.Build(tr, 300, 300)
	if labelOp(l, "Hidden body") == nil {
		t.Fatal("the open body is missing")
	}

	acc.Expanded.Set(false)
	for i := 0; i < 10; i++ {
		tr.AdvanceAccordions(0.05)
	}
	layout.New(nil).Layout(tr.Root, 300, 300)
	l = &List{}
	l.Build(tr, 300, 300)
	if op := labelOp(l, "Hidden body"); op != nil {
		t.Fatalf("a closed accordion still paints its body at %+v", op.Rect)
	}
}
