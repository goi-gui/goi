package ui

import (
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// numberFixture builds a number field with a range and a step.
func numberFixture(t *testing.T, props string) (*interactor, *tree.NumberField) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		NumberField {
			id:    n
			label: "Quantity"
			width: 240
			`+props+`
		}
	}
}`, 320, 200)
	n, ok := win.tree.ByID("n")
	if !ok {
		t.Fatal("no number field")
	}
	return in, n.(*tree.NumberField)
}

// TestNumberFieldShowsTheValue: the model writes the field text, and a design
// value is visible on the first layout.
func TestNumberFieldShowsTheValue(t *testing.T) {
	_, nf := numberFixture(t, "value: 5 min: 0 max: 10")
	if got := nf.Text.Get(); got != "5" {
		t.Fatalf("text = %q, want the design value", got)
	}
	nf.Value.Set(7)
	layout.New(nil).Layout(nf.Base().TreeRef().Root, 320, 200)
	if got := nf.Text.Get(); got != "7" {
		t.Fatalf("text after value 7 = %q", got)
	}
}

// TestNumberFieldClampsTheModel: a design value outside its range lands on the
// bound instead of showing something the model does not hold.
func TestNumberFieldClampsTheModel(t *testing.T) {
	_, nf := numberFixture(t, "value: 99 min: 0 max: 10")
	if got := nf.Value.Get(); got != 10 {
		t.Fatalf("model = %v, want the 10 ceiling", got)
	}
	if got := nf.Text.Get(); got != "10" {
		t.Fatalf("text = %q, want 10", got)
	}
}

// TestNumberFieldCommitsAndClamps: Enter parses the typed text, clamps it, and
// reports the number once.
func TestNumberFieldCommitsAndClamps(t *testing.T) {
	in, nf := numberFixture(t, "value: 5 min: 0 max: 10")
	var values []float64
	nf.Change.On(func(v float64) { values = append(values, v) })
	r := absoluteRect(nf)
	clickAt(in, r.X+40, r.Y+20)

	nf.Text.Set("12")
	in.key(tree.KeyEnter, tree.Mods{})
	if got := nf.Value.Get(); got != 10 {
		t.Fatalf("value = %v, want the clamp to 10", got)
	}
	if got := nf.Text.Get(); got != "10" {
		t.Fatalf("text = %q, want the canonical 10", got)
	}
	if len(values) != 1 || values[0] != 10 {
		t.Fatalf("Change = %v, want [10]", values)
	}

	// A value that does not parse leaves the stored number alone.
	nf.Text.Set("abc")
	in.key(tree.KeyEnter, tree.Mods{})
	if got := nf.Value.Get(); got != 10 {
		t.Fatalf("value after bad text = %v", got)
	}
	if got := nf.Text.Get(); got != "10" {
		t.Fatalf("text after bad text = %q", got)
	}
}

// TestNumberFieldArrowKeys: Up and Down step a focused field instead of moving
// its caret.
func TestNumberFieldArrowKeys(t *testing.T) {
	in, nf := numberFixture(t, "value: 5 min: 0 max: 10 step: 2")
	r := absoluteRect(nf)
	clickAt(in, r.X+40, r.Y+20)
	in.key(tree.KeyDown, tree.Mods{})
	if got := nf.Value.Get(); got != 3 {
		t.Fatalf("after Down = %v, want 3", got)
	}
	in.key(tree.KeyUp, tree.Mods{})
	if got := nf.Value.Get(); got != 5 {
		t.Fatalf("after Up = %v, want 5", got)
	}
	for i := 0; i < 5; i++ {
		in.key(tree.KeyUp, tree.Mods{})
	}
	if got := nf.Value.Get(); got != 10 {
		t.Fatalf("value clamped at the top = %v, want 10", got)
	}
}

// TestNumberFieldSteppers: a press on a stepper steps the value without
// focusing the text, and a read-only field ignores it.
func TestNumberFieldSteppers(t *testing.T) {
	in, nf := numberFixture(t, "value: 1 min: 0 max: 3 step: 0.5")
	r := paint.TextFieldBox(absoluteRect(nf), false)
	up, down := nf.Steppers(r)
	clickAt(in, up.X+up.W/2, up.Y+up.H/2)
	if got := nf.Value.Get(); got != 1.5 {
		t.Fatalf("after up = %v, want 1.5", got)
	}
	if got := nf.Text.Get(); got != "1.5" {
		t.Fatalf("text = %q, want 1.5", got)
	}
	if in.focus != nil {
		t.Fatal("a stepper press focused the text field")
	}
	clickAt(in, down.X+down.W/2, down.Y+down.H/2)
	clickAt(in, down.X+down.W/2, down.Y+down.H/2)
	clickAt(in, down.X+down.W/2, down.Y+down.H/2)
	if got := nf.Value.Get(); got != 0 {
		t.Fatalf("after three downs = %v, want the 0 floor", got)
	}

	_, win, in2 := inputFixture(t, `Window {
	Column {
		NumberField { id: n value: 1 readOnly: true width: 240 }
	}
}`, 320, 200)
	n, _ := win.tree.ByID("n")
	ro := n.(*tree.NumberField)
	ru, _ := ro.Steppers(paint.TextFieldBox(absoluteRect(ro), false))
	clickAt(in2, ru.X+ru.W/2, ru.Y+ru.H/2)
	if got := ro.Value.Get(); got != 1 {
		t.Fatalf("read-only value = %v, want 1", got)
	}
}

func TestNumberFieldSteppersShowPointer(t *testing.T) {
	in, nf := numberFixture(t, "value: 2 min: 0 max: 10")
	var got platform.Cursor
	in.setCursor = func(c platform.Cursor) { got = c }
	r := paint.TextFieldBox(absoluteRect(nf), false)
	up, down := nf.Steppers(r)
	for name, box := range map[string]tree.Rect{"up": up, "down": down} {
		got = -1
		in.MouseMove(box.X+box.W/2, box.Y+box.H/2)
		if got != platform.CursorPointer {
			t.Errorf("%s stepper cursor = %v, want pointer", name, got)
		}
	}
	got = -1
	in.MouseMove(r.X+24, r.Y+r.H/2)
	if got != platform.CursorText {
		t.Errorf("field body cursor = %v, want text", got)
	}
}

// TestNumberFieldDecimalComma: the decimal comma a phone's number pad offers
// parses like a dot, and the field writes the canonical dot back.
func TestNumberFieldDecimalComma(t *testing.T) {
	in, nf := numberFixture(t, "value: 1 step: 0.5")
	r := absoluteRect(nf)
	clickAt(in, r.X+40, r.Y+20)
	nf.Text.Set("1,5")
	in.key(tree.KeyEnter, tree.Mods{})
	if got := nf.Value.Get(); got != 1.5 {
		t.Fatalf("value = %v, want 1.5", got)
	}
	if got := nf.Text.Get(); got != "1.5" {
		t.Fatalf("text = %q, want the canonical 1.5", got)
	}
}

// TestNumberFieldBlurCommits: leaving the field writes the typed number back.
func TestNumberFieldBlurCommits(t *testing.T) {
	in, nf := numberFixture(t, "value: 2 min: 0 max: 10")
	r := absoluteRect(nf)
	clickAt(in, r.X+40, r.Y+20)
	nf.Text.Set("8")
	clickAt(in, 310, 190)
	if got := nf.Value.Get(); got != 8 {
		t.Fatalf("value after blur = %v, want 8", got)
	}
	if got := nf.Text.Get(); got != "8" {
		t.Fatalf("text after blur = %q", got)
	}
}

// TestFormatValue: no exponent, no trailing zeros, no negative zero.
func TestFormatValue(t *testing.T) {
	cases := map[float64]string{
		1:                    "1",
		1.5:                  "1.5",
		0.1 + 0.2:            "0.3",
		math.Copysign(0, -1): "0",
		-2.25:                "-2.25",
		1000000:              "1000000",
	}
	for v, want := range cases {
		if got := tree.FormatValue(v); got != want {
			t.Errorf("FormatValue(%v) = %q, want %q", v, got, want)
		}
	}
}
