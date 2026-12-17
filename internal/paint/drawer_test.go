package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func TestDrawerPaintsOffsetAndScrim(t *testing.T) {
	src := `Window {
	DrawerWrapper {
		id: d
		$leading {
			Column {
				width: 200
				height: 100%
				paddingLeft: 100
				Text { text: "Menu" }
			}
		}
		Column {
			width: 100%
			height: 100%
			paddingLeft: 250
			Text { text: "Content" }
		}
	}
}`
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("d")
	d := n.(*tree.DrawerWrapper)
	d.Open()
	tr.AdvanceDrawers(1)

	open := &List{}
	open.Build(tr, 400, 300)
	openMenu := labelOp(open, "Menu")
	if openMenu == nil {
		t.Fatal("open drawer painted no menu label")
	}
	content := labelOp(open, "Content")
	if content == nil {
		t.Fatal("content disappeared under the drawer")
	}
	// The scrim only exists while the drawer is open.
	var scrim bool
	for i := range open.Ops {
		if open.Ops[i].Kind == Fill && open.Ops[i].Color == withAlpha(open.Theme.Colors.Scrim, 0.32) {
			scrim = true
			break
		}
	}
	if !scrim {
		t.Fatal("open drawer painted no scrim")
	}

	d.DragTo(0.5)
	half := &List{}
	half.Build(tr, 400, 300)
	moved := labelOp(half, "Menu")
	if moved == nil {
		t.Fatal("half-open drawer painted no menu label")
	}
	if moved.Rect[0] != openMenu.Rect[0]-100 {
		t.Fatalf("half-open menu x = %v, want %v", moved.Rect[0], openMenu.Rect[0]-100)
	}
	if moved.Rect[0] >= content.Rect[0] {
		t.Fatalf("drawer menu x = %v, content x = %v", moved.Rect[0], content.Rect[0])
	}
	halfScrim := false
	for i := range half.Ops {
		if half.Ops[i].Kind == Fill && half.Ops[i].Color == withAlpha(half.Theme.Colors.Scrim, 0.16) {
			halfScrim = true
			break
		}
	}
	if !halfScrim {
		t.Fatal("half-open drawer did not fade its scrim")
	}
}

func TestDrawerPushPaintsContentShiftedWithoutScrim(t *testing.T) {
	src := `Window {
	DrawerWrapper {
		id:    d
		mode:  push
		scrim: false
		$leading {
			Column {
				width: 200
				height: 100%
				Text { text: "Menu" }
			}
		}
		Column {
			width: 100%
			height: 100%
			Text { text: "Content" }
		}
	}
}`
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("d")
	d := n.(*tree.DrawerWrapper)
	d.Open()
	tr.AdvanceDrawers(1)
	l := &List{}
	l.Build(tr, 400, 300)
	content := labelOp(l, "Content")
	if content == nil {
		t.Fatal("pushed content label missing")
	}
	if content.Rect[0] != 200 {
		t.Fatalf("pushed content label x = %v, want 200", content.Rect[0])
	}
	for i := range l.Ops {
		if l.Ops[i].Kind == Fill && l.Ops[i].Color == withAlpha(l.Theme.Colors.Scrim, 0.32) {
			t.Fatal("push mode painted an overlay scrim")
		}
	}
}

func TestNavigationDrawerTitleScrollsWithContent(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	NavigationDrawer {
		id: nav
		label: "Categories"
		width: 220
		height: 140
		NavigationItem { label: "One" }
		NavigationItem { label: "Two" }
		NavigationItem { label: "Three" }
		NavigationItem { label: "Four" }
		NavigationItem { label: "Five" }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("nav")
	base := n.Base()
	if base.ScrollMax() <= 0 {
		t.Fatalf("drawer does not overflow: max=%v", base.ScrollMax())
	}
	titleY := func() float32 {
		l := &List{}
		l.Build(tr, 400, 300)
		op := labelOp(l, "Categories")
		if op == nil {
			t.Fatal("navigation drawer painted no title")
		}
		return op.Rect[1]
	}
	rest := titleY()
	base.SetScrollOffset(40)
	scrolled := titleY()
	if rest-scrolled != 40 {
		t.Fatalf("title moved %v, want 40", rest-scrolled)
	}
}

func TestDrawerNavigationIndicatorFollowsPanelOffset(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	DrawerWrapper {
		id: d
		open: true
		mode: overlay
		$leading {
			NavigationDrawer {
				id: nav
				width: 200
				NavigationItem { id: a label: "A" selected: true }
				NavigationItem { id: b label: "B" }
			}
		}
		Column { width: 100% height: 100% }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("d")
	d := n.(*tree.DrawerWrapper)
	navNode, _ := tr.ByID("nav")
	nav := navNode.(*tree.NavigationDrawer).M3()
	bNode, _ := tr.ByID("b")
	// An indicator transition targeting item B while the drawer is half open.
	nav.NavFrom, nav.NavTo = bNode, bNode
	nav.NavActive = true
	nav.NavPosed = true
	nav.NavStart = 0
	nav.Animation.Set("slide")
	d.BeginDrag(tree.DrawerSideLeading)
	d.DragTo(0.5)
	l := &List{}
	l.Build(tr, 400, 300)
	want := windowRect(bNode.Base())
	if want.X >= bNode.Base().Bounds().X {
		t.Fatalf("drawer panel did not shift the item: box x=%v, window x=%v", bNode.Base().Bounds().X, want.X)
	}
	col := m3.Light().Colors.SecondaryContainer
	var got *Op
	for i := range l.Ops {
		if l.Ops[i].Kind == Fill && l.Ops[i].Color == col {
			got = &l.Ops[i]
			break
		}
	}
	if got == nil {
		t.Fatal("no moving navigation indicator painted")
	}
	if float64(got.Rect[0]) != want.X {
		t.Fatalf("indicator x = %v, want %v (item box x=%v)", got.Rect[0], want.X, bNode.Base().Bounds().X)
	}
}
