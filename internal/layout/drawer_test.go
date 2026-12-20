package layout

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

// drawerTree builds a 400x300 drawer with a 200dp leading panel and a content
// column, returning the drawer so a test can open it.
func drawerTree(t *testing.T, mode, extra, windowExtra string) (*tree.Tree, *tree.DrawerWrapper) {
	t.Helper()
	tr := build(t, `Window {
		`+windowExtra+`
		DrawerWrapper {
			id:   d
			mode: `+mode+`
			`+extra+`
			$leading { Column { id: panel width: 200 height: 100% } }
			Column { id: main }
		}
	}`)
	New(nil).Layout(tr.Root, 400, 300)
	n, ok := tr.ByID("d")
	if !ok {
		t.Fatal("no drawer")
	}
	return tr, n.(*tree.DrawerWrapper)
}

func openDrawer(t *testing.T, tr *tree.Tree, d *tree.DrawerWrapper) {
	t.Helper()
	d.OpenLeading()
	tr.AdvanceDrawers(1)
	if !d.IsOpen() || d.Progress != 1 {
		t.Fatalf("drawer open = %v at progress %v", d.IsOpen(), d.Progress)
	}
	New(nil).Layout(tr.Root, 400, 300)
}

// TestDrawerMeasuresItsPanel: layout reports the panel width even while the
// drawer is closed, which is what the open animation and hit-testing need.
func TestDrawerMeasuresItsPanel(t *testing.T) {
	_, d := drawerTree(t, "overlay", "", "")
	if got := d.PanelWidth(tree.DrawerSideLeading); got != 200 {
		t.Fatalf("panel width = %v, want 200", got)
	}
	if d.IsOpen() {
		t.Fatal("the drawer starts open")
	}
}

// TestDrawerOverlayCoversTheContent: in overlay mode the content keeps its box
// and the panel slides over it.
func TestDrawerOverlayCoversTheContent(t *testing.T) {
	tr, d := drawerTree(t, "overlay", "", "")
	closed := bounds(t, tr, "main")
	openDrawer(t, tr, d)
	if got := bounds(t, tr, "main"); got != closed {
		t.Fatalf("content moved from %+v to %+v in overlay mode", closed, got)
	}
	if got := bounds(t, tr, "panel"); got.W != 200 {
		t.Fatalf("panel = %+v, want its 200dp", got)
	}
}

// TestDrawerResizeNarrowsTheContent: resize mode gives the visible panel width
// to the drawer and takes it from the content.
func TestDrawerResizeNarrowsTheContent(t *testing.T) {
	tr, d := drawerTree(t, "resize", "", "")
	closed := bounds(t, tr, "main")
	if closed.W != 400 {
		t.Fatalf("closed content = %+v, want the full width", closed)
	}
	openDrawer(t, tr, d)
	open := bounds(t, tr, "main")
	if open.W != 200 {
		t.Fatalf("open content width = %v, want 400-200", open.W)
	}
	if open.X != 200 {
		t.Fatalf("open content x = %v, want it after the leading panel", open.X)
	}

	d.Close()
	tr.AdvanceDrawers(1)
	New(nil).Layout(tr.Root, 400, 300)
	if got := bounds(t, tr, "main"); got != closed {
		t.Fatalf("content = %+v after closing, want %+v", got, closed)
	}
}

// TestDrawerPushLeavesTheLayoutBox: push is painted as a translation, so only
// resize changes where layout puts the content.
func TestDrawerPushLeavesTheLayoutBox(t *testing.T) {
	tr, d := drawerTree(t, "push", "", "")
	closed := bounds(t, tr, "main")
	openDrawer(t, tr, d)
	if got := bounds(t, tr, "main"); got != closed {
		t.Fatalf("content = %+v in push mode, want the layout box %+v", got, closed)
	}
}

// TestDrawerReverseAndRTLSwapSides: reverse and a right-to-left window each put
// the leading panel on the other physical edge.
func TestDrawerReverseAndRTLSwapSides(t *testing.T) {
	for _, tc := range []struct {
		name       string
		drawerProp string
		windowProp string
		onLeft     bool
	}{
		{"ltr", "", "", true},
		{"reverse", "reverse: true", "", false},
		{"rtl", "", "direction: rtl", false},
		{"rtl reversed", "reverse: true", "direction: rtl", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr, d := drawerTree(t, "resize", tc.drawerProp, tc.windowProp)
			openDrawer(t, tr, d)
			if got := d.PanelOnLeft(tree.DrawerSideLeading); got != tc.onLeft {
				t.Fatalf("leading on left = %v, want %v", got, tc.onLeft)
			}
			main := bounds(t, tr, "main")
			if tc.onLeft && main.X != 200 {
				t.Fatalf("content x = %v, want it right of the panel", main.X)
			}
			if !tc.onLeft && main.X != 0 {
				t.Fatalf("content x = %v, want it left of the panel", main.X)
			}
		})
	}
}
