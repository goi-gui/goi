package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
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
