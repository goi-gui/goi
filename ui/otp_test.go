package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

// otpFixture builds a four-cell code field at a known value.
func otpFixture(t *testing.T, props string) (*interactor, *tree.OTPField) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		OTPField {
			id:    code
			length: 4
			width:  240
			`+props+`
		}
	}
}`, 320, 200)
	n, ok := win.tree.ByID("code")
	if !ok {
		t.Fatal("no OTP field")
	}
	return in, n.(*tree.OTPField)
}

func otpCells(nf *tree.OTPField) []tree.Rect {
	return nf.Cells(paint.TextFieldBox(absoluteRect(nf), nf.Supporting.Get() != ""))
}

// TestOTPShowsTheValue: the design's value reaches the cells, longer codes are
// cut to the length, and the natural size follows the cell count.
func TestOTPShowsTheValue(t *testing.T) {
	_, nf := otpFixture(t, `value: "12"`)
	if got := nf.Text.Get(); got != "12" {
		t.Fatalf("text = %q, want 12", got)
	}
	w, h := nf.Natural()
	if w != 4*tree.OTPCellSize+3*tree.OTPGap || h != tree.OTPCellMaxH {
		t.Fatalf("natural = %v x %v", w, h)
	}

	_, long := otpFixture(t, `value: "123456"`)
	if got := long.Text.Get(); got != "1234" {
		t.Fatalf("long code = %q, want 1234", got)
	}
	if got := long.Value.Get(); got != "1234" {
		t.Fatalf("long model = %q, want 1234", got)
	}
}

// TestOTPTypesDigits: typing fills the next cell, a typed digit replaces the
// cell under the caret, non-digits are ignored, and the code stops at length.
func TestOTPTypesDigits(t *testing.T) {
	in, nf := otpFixture(t, `value: "12"`)
	var edits []string
	nf.Edit.On(func(s string) { edits = append(edits, s) })
	cells := otpCells(nf)
	// The first empty cell is index 2, so typing appends there.
	clickAt(in, cells[2].X+cells[2].W/2, cells[2].Y+cells[2].H/2)
	in.Char('7')
	if got := nf.Value.Get(); got != "127" {
		t.Fatalf("value = %q, want 127", got)
	}
	in.Char('8')
	in.Char('9')
	if got := nf.Value.Get(); got != "1278" {
		t.Fatalf("value past the length = %q, want 1278", got)
	}
	if len(edits) != 2 || edits[1] != "1278" {
		t.Fatalf("edits = %v", edits)
	}
	in.Char('a')
	if got := nf.Value.Get(); got != "1278" {
		t.Fatalf("a letter edited the code: %q", got)
	}

	// Pressing a filled cell and typing replaces that digit.
	clickAt(in, cells[1].X+cells[1].W/2, cells[1].Y+cells[1].H/2)
	in.Char('5')
	if got := nf.Value.Get(); got != "1578" {
		t.Fatalf("replace value = %q, want 1578", got)
	}
	if got := nf.ActiveCell(); got != 2 {
		t.Fatalf("active cell after replacing = %d, want the caret at 2", got)
	}

	// Backspace removes the digit before the caret.
	in.key(tree.KeyBackspace, tree.Mods{})
	if got := nf.Value.Get(); got != "178" {
		t.Fatalf("after backspace = %q, want 178", got)
	}
}

// TestOTPPasteAndSubmit: a pasted code is cut to the cells, and Enter reports
// the code through Submit.
func TestOTPPasteAndSubmit(t *testing.T) {
	in, nf := otpFixture(t, "")
	var submitted string
	nf.Submit.On(func(s string) { submitted = s })
	cells := otpCells(nf)
	clickAt(in, cells[0].X+cells[0].W/2, cells[0].Y+cells[0].H/2)
	in.CommitText("987654")
	if got := nf.Value.Get(); got != "9876" {
		t.Fatalf("pasted value = %q, want 9876", got)
	}
	in.key(tree.KeyEnter, tree.Mods{})
	if submitted != "9876" {
		t.Fatalf("Submit = %q, want 9876", submitted)
	}
}

// TestOTPReadOnly: a read-only field keeps its code.
func TestOTPReadOnly(t *testing.T) {
	in, nf := otpFixture(t, `value: "12" readOnly: true`)
	cells := otpCells(nf)
	clickAt(in, cells[0].X+cells[0].W/2, cells[0].Y+cells[0].H/2)
	in.Char('7')
	if got := nf.Value.Get(); got != "12" {
		t.Fatalf("read-only value = %q, want 12", got)
	}
}

// TestOTPLengthChanges: a shorter length re-lays the row and cuts the code.
func TestOTPLengthChanges(t *testing.T) {
	_, nf := otpFixture(t, `value: "1234"`)
	nf.Length.Set(2)
	layout.New(nil).Layout(nf.Base().TreeRef().Root, 320, 200)
	if got := nf.Text.Get(); got != "12" {
		t.Fatalf("text after length 2 = %q", got)
	}
	if w, _ := nf.Natural(); w != 2*tree.OTPCellSize+tree.OTPGap {
		t.Fatalf("width after length 2 = %v", w)
	}
}
