package paint

import (
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestDismissiblePaintsRevealAndMovesChild: a swipe moves the child, paints the
// error surface at the edge it leaves and puts a delete glyph there.
func TestDismissiblePaintsRevealAndMovesChild(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Dismissible {
		id: d
		width: 300 height: 80
		Button { label: "Row" width: 100% height: 80 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	l := &List{}
	l.Build(tr, 400, 300)
	before := labelOp(l, "Row")
	if before == nil {
		t.Fatal("the row was not painted")
	}
	n, _ := tr.ByID("d")
	d := n.(*tree.Dismissible)
	d.OffsetX = -80
	l = &List{}
	l.Build(tr, 400, 300)
	after := labelOp(l, "Row")
	if after == nil {
		t.Fatal("the moving row disappeared")
	}
	if after.Rect[0] != before.Rect[0]-80 {
		t.Fatalf("row x = %v, want %v", after.Rect[0], before.Rect[0]-80)
	}
	var icon bool
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Icon && l.Ops[i].Text == "delete" {
			icon = true
		}
	}
	if !icon {
		t.Fatal("the revealed edge has no delete glyph")
	}
}

// TestRefreshIndicatorPaintsProgress: a pull paints an arc and a refresh keeps
// painting it while the spinner runs.
func TestRefreshIndicatorPaintsProgress(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	RefreshIndicator {
		id: r
		width: 300 height: 300
		Column {
			width: 300 height: 300
			scroll: true
			Text { text: "one" height: 700 }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("r")
	ri := n.(*tree.RefreshIndicator)
	layout.New(nil).Layout(tr.Root, 300, 300)
	l := &List{}
	l.Build(tr, 300, 300)
	if countArcs(l) != 0 {
		t.Fatal("a resting refresh indicator painted an arc")
	}
	ri.Pull = tree.RefreshThreshold
	l = &List{}
	l.Build(tr, 300, 300)
	if countArcs(l) == 0 {
		t.Fatal("a pulled indicator painted no arc")
	}
	ri.Pull = 0
	ri.Refreshing.Set(true)
	l = &List{}
	l.Clock = 200 * time.Millisecond
	l.Build(tr, 300, 300)
	if countArcs(l) == 0 {
		t.Fatal("a refreshing indicator painted no spinner")
	}
	if !l.Animating {
		t.Fatal("a spinning indicator did not ask for the next frame")
	}
	l = &List{}
	l.ReducedMotion = true
	l.Build(tr, 300, 300)
	if l.Animating {
		t.Fatal("reduced motion kept the spinner animating")
	}
}

func countArcs(l *List) int {
	n := 0
	for i := range l.Ops {
		if l.Ops[i].Shape == Arc {
			n++
		}
	}
	return n
}
