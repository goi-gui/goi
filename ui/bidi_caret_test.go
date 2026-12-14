package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

func bidiFieldFixture(t *testing.T) (*interactor, *tree.Component, tree.Node) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
		Column {
			TextField { id: f width: 320 height: 56 }
		}
	}`, 400, 140)
	n, ok := win.tree.ByID("f")
	if !ok {
		t.Fatal("no field")
	}
	return in, n.(*tree.TextField).M3(), n
}

func TestMixedBidiFieldClickAndArrows(t *testing.T) {
	in, c, node := bidiFieldFixture(t)
	s := "abc مرحبا"
	c.Text.Set(s)
	box := fieldTextBox(node)
	lineLeft := fieldTextStart(node)
	y := box.Y + box.H/2

	// Click inside the second logical Arabic rune (byte 6).
	cx, _ := text.CaretX(s, 6, in.textWidth)
	clickAt(in, lineLeft+cx, y)
	if c.Caret != 6 {
		t.Fatalf("click inside RTL run = caret %d, want 6", c.Caret)
	}
	// Click at the run's logical start (right edge) puts the caret before it;
	// clicking at the left edge lands at the logical end.
	cx, _ = text.CaretX(s, 4, in.textWidth)
	clickAt(in, lineLeft+cx, y)
	if c.Caret != 4 {
		t.Fatalf("click at RTL run start = caret %d, want 4", c.Caret)
	}
	cx, _ = text.CaretX(s, len(s), in.textWidth)
	clickAt(in, lineLeft+cx, y)
	if c.Caret != len(s) {
		t.Fatalf("click at RTL run left edge = caret %d, want %d", c.Caret, len(s))
	}

	// Right arrow walks visual stops: LTR letters, then into the RTL run from
	// its left edge in visual order.
	clickAt(in, lineLeft, y)
	if c.Caret != 0 {
		t.Fatalf("start click caret = %d", c.Caret)
	}
	for _, want := range []int{1, 2, 3, 14, 12} {
		in.key(tree.KeyRight, tree.Mods{})
		if c.Caret != want {
			t.Fatalf("Right caret = %d, want %d", c.Caret, want)
		}
	}
	in.key(tree.KeyLeft, tree.Mods{})
	if c.Caret != 14 {
		t.Fatalf("Left caret = %d, want 14", c.Caret)
	}

	// Pure RTL text: Right at the logical start (visual right edge) stays put,
	// while Left moves visually left = logically forward.
	ar := "مرحبا"
	c.Text.Set(ar)
	c.Caret = 0
	c.SelAnchor = -1
	in.key(tree.KeyRight, tree.Mods{})
	if c.Caret != 0 {
		t.Fatalf("RTL Right at start moved to %d", c.Caret)
	}
	in.key(tree.KeyLeft, tree.Mods{})
	if c.Caret != 2 {
		t.Fatalf("RTL Left from start = %d, want 2 (first rune end)", c.Caret)
	}
}

func TestMixedBidiTextAreaClick(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
		Column {
			TextArea { id: a width: 320 height: 120 }
		}
	}`, 400, 200)
	n, _ := win.tree.ByID("a")
	ta := n.(*tree.TextArea)
	s := "abc مرحبا"
	ta.Text.Set(s)
	layout.New(textMeasurer{}).Layout(win.tree.Root, 400, 200)
	box := paint.TextAreaBox(absoluteRect(n), ta.Supporting.Get() != "", ta.Variant.Get() != "outlined")
	lineLeft := box.X
	y := box.Y + 12
	cx, _ := text.CaretX(s, 6, in.textWidth)
	clickAt(in, lineLeft+cx, y)
	if ta.Caret != 6 {
		t.Fatalf("textarea click inside RTL run = %d, want 6", ta.Caret)
	}
}
