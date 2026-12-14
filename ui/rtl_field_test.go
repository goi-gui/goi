package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

// rtlFieldFixture builds a text field in a right-to-left window.
func rtlFieldFixture(t *testing.T, text string) (*interactor, *tree.TextField) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column {
		TextField { id: f width: 240 text: "`+text+`" }
	}
}`, 320, 200)
	n, ok := win.tree.ByID("f")
	if !ok {
		t.Fatal("no field")
	}
	return in, n.(*tree.TextField)
}

// TestRTLTextFieldCaret: the empty caret sits at the right edge of a field;
// clicking near the right puts it after the value and near the left before it.
func TestRTLTextFieldCaret(t *testing.T) {
	in, f := rtlFieldFixture(t, "abc")
	box := paint.TextFieldBox(absoluteRect(f), false)
	clickAt(in, box.Right()-20, box.Y+20)
	in.Char('X')
	if got := f.Text.Get(); got != "abcX" {
		t.Fatalf("text = %q, want abcX", got)
	}
	clickAt(in, box.X+20, box.Y+20)
	in.Char('Y')
	if got := f.Text.Get(); got != "YabcX" {
		t.Fatalf("text = %q, want YabcX", got)
	}
}

// TestRTLTextFieldCaretOnArabic: a right-to-left value starts at the right, so
// a press there puts the caret before the first character.
func TestRTLTextFieldCaretOnArabic(t *testing.T) {
	in, f := rtlFieldFixture(t, "مرحبا")
	box := paint.TextFieldBox(absoluteRect(f), false)
	clickAt(in, box.Right()-10, box.Y+20)
	in.Char('X')
	if got := f.Text.Get(); got != "Xمرحبا" {
		t.Fatalf("text = %q, want X before the Arabic value", got)
	}
	// The Latin X makes the paragraph left to right, but the visual right edge
	// is now the logical start of the Arabic run, so a press there puts the
	// caret between X and the Arabic text. The lower row is far enough away to
	// not read as a double click.
	clickAt(in, box.Right()-2, box.Y+40)
	in.Char('Y')
	if got := f.Text.Get(); got != "XYمرحبا" {
		t.Fatalf("text = %q, want Y after X before the Arabic value", got)
	}
}

// TestRTLNumberFieldSteppers: the stepper column lives on the left.
func TestRTLNumberFieldSteppers(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column {
		NumberField { id: n width: 240 value: 1 min: 0 max: 10 }
	}
}`, 320, 200)
	n, _ := win.tree.ByID("n")
	nf := n.(*tree.NumberField)
	r := paint.TextFieldBox(absoluteRect(nf), false)
	up, _ := nf.SteppersDir(r, true)
	if up.X >= r.X+r.W/2 {
		t.Fatalf("up stepper at %v is not on the left half of %v", up, r)
	}
	clickAt(in, up.X+up.W/2, up.Y+up.H/2)
	if got := nf.Value.Get(); got != 2 {
		t.Fatalf("value after the left stepper = %v, want 2", got)
	}
}

// TestRTLTextAreaCaret: a multiline field right-aligns its lines; clicks map
// to the logical start at the right and the end at the left of an RTL line.
func TestRTLTextAreaCaret(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column {
		TextArea { id: f width: 240 height: 140 text: "abc" }
	}
}`, 320, 220)
	n, _ := win.tree.ByID("f")
	f := n.(*tree.TextArea)
	box := paint.TextAreaBox(absoluteRect(f), false, areaFilled(f.M3()))
	clickAt(in, box.Right()-2, box.Y+10)
	in.Char('X')
	if got := f.Text.Get(); got != "abcX" {
		t.Fatalf("text = %q, want abcX", got)
	}
	clickAt(in, box.X+10, box.Y+10)
	in.Char('Y')
	if got := f.Text.Get(); got != "YabcX" {
		t.Fatalf("text = %q, want YabcX", got)
	}
}

// TestRTLTextAreaArabic: an Arabic line begins at the right, so the first
// press there puts the caret before the value.
func TestRTLTextAreaArabic(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column {
		TextArea { id: f width: 240 height: 140 text: "مرحبا" }
	}
}`, 320, 220)
	n, _ := win.tree.ByID("f")
	f := n.(*tree.TextArea)
	box := paint.TextAreaBox(absoluteRect(f), false, areaFilled(f.M3()))
	clickAt(in, box.Right()-2, box.Y+10)
	in.Char('X')
	if got := f.Text.Get(); got != "Xمرحبا" {
		t.Fatalf("text = %q, want X before the Arabic value", got)
	}
}
