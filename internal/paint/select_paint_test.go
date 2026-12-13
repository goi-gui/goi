package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func selectPaint(t *testing.T, open bool) (*List, *tree.Select) {
	t.Helper()
	tr, diag := tree.BuildSource([]byte(`
Window {
	Column {
		Select {
			id:            s
			label:         "Country"
			options:       ["Türkiye", "Deutschland", "France"]
			selectedIndex: 1
			width:         300
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 400)
	n, _ := tr.ByID("s")
	sel := n.(*tree.Select)
	sel.Shown.Set(open)
	l := &List{}
	l.Build(tr, 400, 400)
	return l, sel
}

func textOpNamed(l *List, s string) *Op {
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Text == s && !l.Ops[i].Icon {
			return &l.Ops[i]
		}
	}
	return nil
}

// TestSelectPaintsTheChoice: the field shows the chosen option, a closed list
// paints nothing, and the open list carries every option with a check on the
// chosen one.
func TestSelectPaintsTheChoice(t *testing.T) {
	l, sel := selectPaint(t, false)
	if textOpNamed(l, "Deutschland") == nil {
		t.Fatalf("the field does not show the chosen option: options=%q index=%v texts=%v",
			sel.Options.Get(), sel.SelectedIndex.Get(), selectTextOps(l))
	}
	if textOpNamed(l, "Country") == nil {
		t.Fatal("the label is missing")
	}
	if textOpNamed(l, "France") != nil {
		t.Fatal("a closed select painted its options")
	}
	if sel.PanelRect.W != 0 {
		t.Fatalf("a closed select has a panel rect: %+v", sel.PanelRect)
	}

	l, sel = selectPaint(t, true)
	if textOpNamed(l, "Türkiye") == nil || textOpNamed(l, "France") == nil {
		t.Fatal("the open list does not show every option")
	}
	wantH := 3*tree.SelectRowHeight + 2*tree.SelectPanelPad
	if sel.PanelRect.H != wantH {
		t.Fatalf("panel height = %v, want %v", sel.PanelRect.H, wantH)
	}
	check := false
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon && l.Ops[i].Text == "check" {
			check = true
		}
	}
	if !check {
		t.Error("the chosen option has no check")
	}
	// The chosen row takes the container-high fill.
	rowY := sel.PanelRect.Y + tree.SelectPanelPad + tree.SelectRowHeight
	filled := false
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Kind == Fill && op.Color == l.Theme.Colors.SurfaceContainerHighest &&
			float64(op.Rect[1]) == rowY {
			filled = true
		}
	}
	if !filled {
		t.Error("the chosen row is not highlighted")
	}
}

// selectTextOps lists the text ops, for a failure message.
func selectTextOps(l *List) []string {
	var out []string
	for i := range l.Ops {
		if l.Ops[i].Kind == Text {
			out = append(out, l.Ops[i].Text)
		}
	}
	return out
}

// TestSelectWithoutAChoice: an unwritten selectedIndex is none, so the field
// shows the placeholder, not the first option.
func TestSelectWithoutAChoice(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Select {
			id:      s
			label:   "Country"
			options: ["Türkiye", "Deutschland"]
			width:   300
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 400)
	n, _ := tr.ByID("s")
	sel := n.(*tree.Select)
	if got := sel.SelectedIndex.Get(); got != -1 {
		t.Fatalf("default selectedIndex = %v, want -1", got)
	}
	if got := sel.Selected(); got != "" {
		t.Fatalf("Selected() = %q, want none", got)
	}
}
