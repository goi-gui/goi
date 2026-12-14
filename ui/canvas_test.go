package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/paint"
)

func TestCanvasPublicPainter(t *testing.T) {
	_, win := reloadApp(t, `Window {
		Canvas { id: board width: 80 height: 50 background: #101010ff radius: 6 }
	}`)
	layout.New(textMeasurer{}).Layout(win.tree.Root, 200, 200)
	board := MustByID[*Canvas](win, "board")
	calls := 0
	board.SetPainter(func(p Painter) {
		calls++
		if p.Width() != 80 || p.Height() != 50 {
			t.Errorf("canvas size = %v x %v", p.Width(), p.Height())
		}
		path := NewDrawPath().MoveTo(0, 0).LineTo(20, 0).LineTo(10, 20).Close()
		p.FillPath(path, p.Color("primary"))
		p.StrokePath(path, 2, p.Color("primary"))
		board.Invalidate()
	})
	l := &paint.List{}
	l.Build(win.tree, 200, 200)
	if calls != 1 {
		t.Fatalf("painter calls = %d", calls)
	}
	if len(l.Ops) < 3 {
		t.Fatalf("ops = %d, want background plus fill and stroke", len(l.Ops))
	}
}
