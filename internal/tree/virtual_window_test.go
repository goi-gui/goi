package tree_test

import (
	"sort"
	"strconv"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// virtualTree is a 400dp scroll container over 100 rows of 40dp, windowed by
// `virtual: auto`. The rows are numbered so the test can see which ones were
// actually built.
func virtualTree(t *testing.T) (*tree.Tree, *tree.NodeBase) {
	t.Helper()
	tr, diag := tree.BuildSource([]byte(`Window {
		Column {
			id:             scroller
			width:          200
			height:         400
			scroll:         true
			virtual:        auto
			for i := range 100 {
				Text { key: i text: formatf("%d", i) height: 40 }
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 400)
	n, ok := tr.ByID("scroller")
	if !ok {
		t.Fatal("no scroller")
	}
	return tr, n.Base()
}

// builtRows lists the row numbers the window has nodes for, in order.
func builtRows(s *tree.NodeBase) []int {
	var out []int
	var walk func(*tree.NodeBase)
	walk = func(b *tree.NodeBase) {
		if txt, ok := b.Node().(*tree.Text); ok {
			if n, err := strconv.Atoi(txt.Text.Get()); err == nil {
				out = append(out, n)
			}
		}
		for _, k := range b.Kids() {
			walk(k)
		}
	}
	walk(s)
	sort.Ints(out)
	return out
}

func TestVirtualBuildsOnlyTheWindow(t *testing.T) {
	_, s := virtualTree(t)
	rows := builtRows(s)
	if len(rows) == 0 || len(rows) >= 100 {
		t.Fatalf("built %d rows, want a window and not the whole list", len(rows))
	}
	if rows[0] != 0 {
		t.Fatalf("first row = %d at the top, want 0", rows[0])
	}
	for i := 1; i < len(rows); i++ {
		if rows[i] != rows[i-1]+1 {
			t.Fatalf("rows are not consecutive: %v", rows)
		}
	}
	if got := s.ScrollMax(); got < 3500 || got > 3600 {
		t.Fatalf("scroll max = %v, want the full 100-row extent", got)
	}
}

func TestVirtualWindowFollowsTheScroll(t *testing.T) {
	tr, s := virtualTree(t)
	top := builtRows(s)

	s.SetScrollOffset(1600)
	layout.New(nil).Layout(tr.Root, 400, 400)
	middle := builtRows(s)
	if len(middle) == 0 || middle[0] == top[0] {
		t.Fatalf("rows %v did not move from %v", middle, top)
	}
	// Row 40 starts at 1600, so the window is around it, not back at the top.
	if middle[0] < 35 || middle[0] > 45 {
		t.Fatalf("first built row = %d after scrolling to 1600, want around 40", middle[0])
	}

	s.SetScrollOffset(s.ScrollMax())
	layout.New(nil).Layout(tr.Root, 400, 400)
	bottom := builtRows(s)
	if len(bottom) == 0 || bottom[len(bottom)-1] != 99 {
		t.Fatalf("last built row = %v at the bottom, want 99", bottom)
	}
	if bottom[0] < 85 {
		t.Fatalf("first built row = %d at the bottom, want the last window", bottom[0])
	}
}
