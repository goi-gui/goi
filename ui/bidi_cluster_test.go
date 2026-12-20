package ui

import (
	"math"
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

func realFaceHelpers(t *testing.T) (*text.Library, func(string, float64, int) float64, func(float64, int, string) *text.Face) {
	t.Helper()
	lib := text.NewLibrary()
	meas := func(s string, size float64, weight int) float64 {
		f := lib.Face(size, text.Weight(weight))
		if f == nil {
			return float64(len([]rune(s))) * size * 0.55
		}
		w, _ := f.Measure(s, -1)
		return w
	}
	face := func(size float64, weight int, family string) *text.Face {
		if family != "" {
			return lib.FamilyFace(size, text.Weight(weight), family)
		}
		return lib.Face(size, text.Weight(weight))
	}
	return lib, meas, face
}

func fieldRectForClick(t *testing.T, in *interactor, n tree.Node) (box tree.Rect, lineLeft, cy float64) {
	t.Helper()
	box = fieldTextBox(n)
	lineLeft = fieldTextStart(n)
	cy = box.Y + box.H/2
	return
}

func TestBidiShapedClusterClickAndTextArea(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	_, win, in := inputFixture(t, `Window { Column { TextField { id: f width: 360 height: 56 } } }`, 420, 140)
	in.measure, in.caretFace = meas, face
	n, _ := win.tree.ByID("f")
	tf := n.(*tree.TextField)
	c := tf.M3()
	s := "abc مرحبا"
	if lib.HasEmoji() {
		s = "abc 😀 مرحبا"
	}
	c.Text.Set(s)
	box, lineLeft, cy := fieldRectForClick(t, in, n)
	f := lib.Face(16, text.Weight(400))
	cmap := f.CaretMap(s)
	stops := cmap.Stops()
	// Click each visual stop's x and verify the returned caret is a stop at the
	// same position (cluster-exact shaping, not run approximation).
	for _, stop := range stops {
		in.lastField = nil
		in.lastClick = time.Time{}
		clickAt(in, lineLeft+stop.X, cy)
		xGot := cmap.CaretX(c.Caret)
		if math.Abs(xGot-stop.X) > 0.75 {
			t.Errorf("stop %+v click x %.2f -> caret %d (x %.2f)", stop, lineLeft+stop.X, c.Caret, xGot)
		}
	}
	// Arrow navigation walks the same shaped stops.
	c.MoveCaret(0, false)
	for i := 0; i < 3; i++ {
		in.key(tree.KeyRight, tree.Mods{})
	}
	if c.Caret != 3 {
		t.Errorf("3 right arrows caret = %d, want 3", c.Caret)
	}
	_ = box

	// Multiline TextArea with mixed RTL/Hebrew uses the same cluster map.
	_, win2, in2 := inputFixture(t, `Window { Column { TextArea { id: a width: 360 height: 140 } } }`, 420, 220)
	in2.measure, in2.caretFace = meas, face
	n2, _ := win2.tree.ByID("a")
	ta := n2.(*tree.TextArea)
	s2 := "line one\nabc שלום"
	ta.Text.Set(s2)
	layout.New(textMeasurer{lib: lib}).Layout(win2.tree.Root, 420, 220)
	box2 := paint.TextAreaBox(absoluteRect(n2), ta.Supporting.Get() != "", ta.Variant.Get() != "outlined")
	line2 := "abc שלום"
	cm2 := f.CaretMap(line2)
	lineW := cm2.LineWidth()
	// second visual line y: first line height + half
	lh := textAreaLineHeight()
	clickAt(in2, box2.X+cm2.CaretX(len(line2)), box2.Y+lh+12)
	if ta.Caret != len(s2) && math.Abs(cm2.CaretX(ta.Caret-len("line one\n"))-cm2.CaretX(len(line2))) > 0.75 {
		t.Errorf("textarea second line caret = %d text=%q width=%v", ta.Caret, line2, lineW)
	}
}

func TestBidiDoubleClickDragCopyPasteLogicalOrder(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	_, win, in := inputFixture(t, `Window { Column { TextField { id: f width: 420 height: 56 } } }`, 480, 140)
	in.measure, in.caretFace = meas, face
	n, _ := win.tree.ByID("f")
	tf := n.(*tree.TextField)
	c := tf.M3()
	s := "hello مرحبا world"
	c.Text.Set(s)
	_, lineLeft, cy := fieldRectForClick(t, in, n)
	f := lib.Face(16, text.Weight(400))
	cm := f.CaretMap(s)
	// Double click inside the Arabic word selects that logical word.
	clickAt(in, lineLeft+cm.CaretX(8), cy)
	clickAt(in, lineLeft+cm.CaretX(8), cy)
	a, b, ok := c.Selection()
	if !ok || s[a:b] != "مرحبا" {
		t.Fatalf("double click selection = %q [%d,%d] ok=%v", s[a:b], a, b, ok)
	}
	// Drag from inside "hello" to inside "world" selects logical range in order.
	in.lastField = nil
	in.lastClick = time.Time{}
	clickAt(in, lineLeft+cm.CaretX(1), cy)
	in.lastField = nil
	in.lastClick = time.Time{}
	in.MouseDown(lineLeft+cm.CaretX(1), cy, 0, false)
	in.MouseMove(lineLeft+cm.CaretX(len(s)-1), cy)
	in.MouseUp(lineLeft+cm.CaretX(len(s)-1), cy, 0)
	a, b, ok = c.Selection()
	if !ok || a != 1 || b != len(s)-1 {
		t.Errorf("drag selection = [%d,%d] %q ok=%v", a, b, s[a:b], ok)
	}
	// Clipboard preserves logical order even for mixed bidi text.
	var clip string
	in.getClipboard = func() string { return clip }
	in.setClipboard = func(v string) { clip = v }
	c.MoveCaret(0, false)
	c.SelAnchor = 0
	c.Caret = len(s)
	in.key(tree.KeyC, tree.Mods{Ctrl: true})
	if clip != s {
		t.Errorf("copied logical text = %q, want %q", clip, s)
	}
	// Paste at the end preserves the logical string too.
	c.MoveCaret(len(s), false)
	in.key(tree.KeyV, tree.Mods{Ctrl: true})
	if got := c.Text.Get(); got != s+s {
		t.Errorf("pasted text = %q", got)
	}
}

func TestBidiRichTextStyleCaretAndPreeditOrder(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	_, win, in := inputFixture(t, `Window {
	RichTextEditor { id: note width: 360 height: 140 }
	TextField { id: pre width: 320 height: 56 }
}`, 420, 300)
	in.measure, in.caretFace = meas, face
	ed := MustByID[*RichTextEditor](win, "note")
	plain := lib.Face(16, text.Weight(400))
	bold := lib.Face(16, text.Weight(text.StepWeight(400, true)))
	ed.SetSpans([]Span{{Text: "abc "}, {Text: "مرحبا", Bold: true}})
	textAll := ed.Text.Get()
	// The styled caret map uses the bold face's wider clusters for the Arabic run.
	expected := text.StyledCaretMap([]text.StyledRun{
		{Text: "abc ", Face: plain},
		{Text: "مرحبا", Face: bold},
	})
	if expected.LineWidth() <= plain.CaretMap("abc ").LineWidth()+plain.CaretMap("مرحبا").LineWidth()-0.01 {
		t.Log("bold metrics may match regular at this weight")
	}
	r := absoluteRect(ed)
	box := paint.RichEditorBox(r)
	// Click at the logical end of Arabic run (visually its left edge).
	clickAt(in, box.X+expected.CaretX(len(textAll)), box.Y+14)
	if ed.Caret != len(textAll) && math.Abs(expected.CaretX(ed.Caret)-expected.CaretX(len(textAll))) > 0.75 {
		t.Errorf("rich editor caret = %d, x=%v want x=%v", ed.Caret, expected.CaretX(ed.Caret), expected.CaretX(len(textAll)))
	}
	// IME preedit: composition caret follows the shaped visual order (RTL start
	// is on the right of the composition box), including in a RTL window.
	_, win2, in2 := inputFixture(t, `Window {
	TextField { id: pre width: 320 height: 56 }
}`, 420, 120)
	in2.measure, in2.caretFace = meas, face
	pre := MustByID[*TextField](win2, "pre")
	pre.M3().Text.Set("abc")
	rect := absoluteRect(pre)
	clickAt(in2, rect.X+30, rect.Y+28)
	in2.Preedit("مر", 0)
	if pre.M3().Preedit != "مر" || pre.M3().PreeditCaret != 0 {
		t.Fatalf("preedit state = %q %d", pre.M3().Preedit, pre.M3().PreeditCaret)
	}
	list := &paint.List{Theme: M3LightTheme(), Measure: meas, CaretFace: face}
	list.Build(win2.T(), 420, 120)
	var preeditLeft, preeditW, caretX float64
	foundPre, foundCaret := false, false
	for _, op := range list.Ops {
		if op.Kind == paint.Text && op.Text == "مر" {
			preeditLeft = float64(op.Rect[0])
			preeditW = float64(op.Rect[2])
			foundPre = true
		}
	}
	// Find the caret fill (2dp wide Primary rounded rect) on the value line.
	for _, op := range list.Ops {
		if op.Kind == paint.Fill && math.Abs(float64(op.Rect[2])-2) < 0.01 && op.Color == M3LightTheme().Colors.Primary {
			caretX = float64(op.Rect[0])
			foundCaret = true
		}
	}
	if !foundPre || !foundCaret {
		t.Fatalf("preedit op=%v caret op=%v", foundPre, foundCaret)
	}
	// Composition drawn at line left; RTL caret at logical start should be near
	// the composition's right edge.
	if preeditW <= 0 || caretX < preeditLeft+preeditW*0.5 {
		t.Errorf("RTL preedit caret x %.2f not at right edge (left %.2f width %.2f)", caretX, preeditLeft, preeditW)
	}
	// Change preedit caret to its logical end (visually left edge).
	in2.Preedit("مر", len("مر"))
	list.Build(win2.T(), 420, 120)
	for _, op := range list.Ops {
		if op.Kind == paint.Fill && math.Abs(float64(op.Rect[2])-2) < 0.01 && op.Color == M3LightTheme().Colors.Primary {
			caretX = float64(op.Rect[0])
		}
	}
	if caretX > preeditLeft+preeditW*0.5 {
		t.Errorf("RTL preedit end caret x %.2f not at left edge (left %.2f width %.2f)", caretX, preeditLeft, preeditW)
	}
}

func TestBidiRTLWindowShapedField(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	Column { TextField { id: f width: 360 height: 56 } }
}`, 420, 140)
	in.measure, in.caretFace = meas, face
	n, _ := win.tree.ByID("f")
	c := n.(*tree.TextField).M3()
	s := "abc مرحبا"
	c.Text.Set(s)
	box := fieldTextBox(n)
	cy := box.Y + box.H/2
	f := lib.Face(16, text.Weight(400))
	cm := f.CaretMap(s)
	// Lines are right-aligned in a RTL window: left edge = box.Right() - lineW.
	lineLeft := box.Right() - cm.LineWidth()
	for _, stop := range cm.Stops() {
		in.lastField = nil
		in.lastClick = time.Time{}
		x := lineLeft + stop.X
		clickAt(in, x, cy)
		if got := math.Abs(cm.CaretX(c.Caret) - stop.X); got > 0.75 {
			t.Errorf("RTL window stop %+v click %.2f -> caret %d x %.2f", stop, x, c.Caret, cm.CaretX(c.Caret))
		}
	}
}
