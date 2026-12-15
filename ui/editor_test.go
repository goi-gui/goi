package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// TestCodeEditing: an editable Code block takes focus, accepts typing, newlines
// and Tab indentation, and reports edits like any text field.
func TestCodeEditing(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Code {
		id:       code
		language: go
		editable: true
		text:     "package main"
		width:    320
		height:   140
	}
}`, 400, 300)
	code := MustByID[*Code](win, "code")
	var edits []string
	var carets []int
	code.OnEdit(func(s string) { edits = append(edits, s) })
	code.OnCaretChange(func(pos int) { carets = append(carets, pos) })
	box := paint.CodeBox(absoluteRect(code))
	clickAt(in, box.X+200, box.Y+10)
	if in.focus != code.M3() {
		t.Fatal("the code editor did not take focus")
	}
	in.Char('!')
	if code.Text.Get() != "package main!" {
		t.Fatalf("after typing: %q", code.Text.Get())
	}
	in.key(tree.KeyEnter, Mods{})
	in.Char('x')
	in.key(tree.KeyTab, Mods{})
	in.Char('y')
	if code.Text.Get() != "package main!\nx    y" {
		t.Fatalf("after newline/tab: %q", code.Text.Get())
	}
	if len(edits) < 3 {
		t.Fatalf("edits = %v", edits)
	}
	if len(carets) == 0 {
		t.Fatal("caret movement did not fire OnCaretChange")
	}
}

// TestCodeClickCaretMatchesGlyphs: a click in an editable Code block lands on
// the rune boundary under the painted glyphs, measured at the code font size.
func TestCodeClickCaretMatchesGlyphs(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	_, win, in := inputFixture(t, `Window {
	Column {
		Code {
			id:       code
			language: go
			editable: true
			text:     "package main\nfunc hello() {}"
			width:    480
			height:   160
		}
	}
}`, 500, 200)
	in.measure, in.caretFace = meas, face
	layout.New(textMeasurer{lib: lib}).Layout(win.tree.Root, 500, 200)
	code := MustByID[*Code](win, "code")
	box := paint.CodeBox(absoluteRect(code))
	st := paint.CodeStyle()
	line := "func hello() {}"
	cm := lib.Face(st.Size, text.Weight(st.Weight)).CaretMap(line)
	y := box.Y + st.LineHeight + st.LineHeight/2
	for _, stop := range cm.Stops() {
		in.lastField, in.lastClick = nil, time.Time{}
		clickAt(in, box.X+stop.X, y)
		want := len("package main\n") + stop.Index
		if code.Caret != want {
			t.Fatalf("click at x %.2f (stop %d) placed caret at %d, want %d", stop.X, stop.Index, code.Caret, want)
		}
	}
}

// TestCodeTabSizeAndInsertSpaces: tabSize sets the visual tab columns and Tab
// inserts that many spaces or one tab character depending on insertSpaces.
func TestCodeTabSizeAndInsertSpaces(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		Code { id: code language: go editable: true text: "" width: 320 height: 140 tabSize: 2 }
	}
}`, 400, 220)
	code := MustByID[*Code](win, "code")
	in.focus = code.M3()
	in.kbd = code
	code.Text.Set("if x {")
	code.MoveCaret(len(code.Text.Get()), false)
	in.key(tree.KeyEnter, Mods{})
	if got := code.Text.Get(); got != "if x {\n  " {
		t.Fatalf("auto-indent with tabSize 2 = %q", got)
	}
	code.InsertSpaces.Set(false)
	code.Text.Set("a")
	code.MoveCaret(1, false)
	in.key(tree.KeyTab, Mods{})
	if got := code.Text.Get(); got != "a\t" {
		t.Fatalf("Tab with insertSpaces off = %q", got)
	}
	if got := code.Source(); got != "a  " {
		t.Fatalf("Source with tabSize 2 = %q, want %q", got, "a  ")
	}
	code.TabSize.Set(4)
	if got := code.Source(); got != "a    " {
		t.Fatalf("Source with tabSize 4 = %q", got)
	}
}

// TestCodeAutoIndentAndPairs: Enter copies indentation and opens a block, and
// typing brackets/quotes auto-closes, skips closers and deletes empty pairs.
func TestCodeAutoIndentAndPairs(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		Code { id: code language: go editable: true text: "" width: 320 height: 140 }
	}
}`, 400, 220)
	code := MustByID[*Code](win, "code")
	in.focus = code.M3()
	in.kbd = code
	code.Text.Set("if x {")
	code.MoveCaret(len(code.Text.Get()), false)
	in.key(tree.KeyEnter, Mods{})
	if got := code.Text.Get(); got != "if x {\n    " {
		t.Fatalf("auto-indent = %q", got)
	}
	if code.Caret != len("if x {\n    ") {
		t.Fatalf("caret after indent = %d", code.Caret)
	}

	code.Text.Set("{}")
	code.MoveCaret(1, false)
	in.key(tree.KeyEnter, Mods{})
	if got := code.Text.Get(); got != "{\n    \n}" {
		t.Fatalf("enter between braces = %q", got)
	}
	if code.Caret != 6 {
		t.Fatalf("caret between braces = %d, want 6", code.Caret)
	}

	code.Text.Set("")
	code.MoveCaret(0, false)
	in.Char('(')
	if got := code.Text.Get(); got != "()" || code.Caret != 1 {
		t.Fatalf("auto pair = %q caret %d", got, code.Caret)
	}
	in.Char(')')
	if got := code.Text.Get(); got != "()" || code.Caret != 2 {
		t.Fatalf("skip closer = %q caret %d", got, code.Caret)
	}
	in.CommitText("\"")
	if got := code.Text.Get(); got != "()\"\"" || code.Caret != 3 {
		t.Fatalf("commit auto pair = %q caret %d", got, code.Caret)
	}
	in.key(tree.KeyBackspace, Mods{})
	if got := code.Text.Get(); got != "()" {
		t.Fatalf("backspace pair = %q", got)
	}
}

// TestCodeMultiCursorAndColumnSelection: Ctrl+Alt+Up/Down adds carets on other
// lines, Alt+Shift+arrows builds a column box, and edits apply to every caret.
func TestCodeMultiCursorAndColumnSelection(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		Code { id: code language: text editable: true text: "" width: 320 height: 160 }
	}
}`, 400, 220)
	code := MustByID[*Code](win, "code")
	in.focus = code.M3()
	in.kbd = code
	code.Text.Set("a\nb\nc")
	code.MoveCaret(1, false)
	in.key(tree.KeyDown, Mods{Ctrl: true, Alt: true})
	if len(code.ExtraCarets) != 1 || code.Caret != 3 {
		t.Fatalf("multi-cursor add: caret=%d extras=%v", code.Caret, code.ExtraCarets)
	}
	in.Char('!')
	if got := code.Text.Get(); got != "a!\nb!\nc" {
		t.Fatalf("multi insert = %q", got)
	}
	if code.Caret != 5 || len(code.ExtraCarets) != 1 || code.ExtraCarets[0] != 2 {
		t.Fatalf("after multi insert caret=%d extras=%v", code.Caret, code.ExtraCarets)
	}
	in.key(tree.KeyBackspace, Mods{})
	if got := code.Text.Get(); got != "a\nb\nc" {
		t.Fatalf("multi delete = %q", got)
	}

	code.Text.Set("abc\ndef\nghi")
	code.MoveCaret(1, false)
	code.ExtraCarets = nil
	in.key(tree.KeyDown, Mods{Alt: true, Shift: true})
	in.key(tree.KeyRight, Mods{Alt: true, Shift: true})
	if !code.BoxSelect || code.BoxAnchorLine != 0 || code.BoxCaretLine != 1 ||
		code.BoxAnchorCol != 1 || code.BoxCaretCol != 2 {
		t.Fatalf("box selection = %+v", code)
	}
	in.Char('X')
	if got := code.Text.Get(); got != "aXc\ndXf\nghi" {
		t.Fatalf("column replace = %q", got)
	}
	if code.BoxSelect {
		t.Fatal("box selection stayed active after editing")
	}
}

// TestCodeWordWrapAndZoomInput: pointer mapping follows wrapped rows and a
// larger fontSize line height.
func TestCodeWordWrapAndZoomInput(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	_, win, in := inputFixture(t, `Window {
	Column {
		Code {
			id:       code
			language: text
			editable: true
			wordWrap: true
			text:     "aaaa bbbb cccc dddd eeee"
			width:    150
			height:   260
		}
	}
}`, 420, 320)
	in.measure, in.caretFace = meas, face
	layout.New(textMeasurer{lib: lib}).Layout(win.tree.Root, 420, 320)
	code := MustByID[*Code](win, "code")
	box := paint.CodeTextRect(code.M3(), absoluteRect(code))
	st := paint.CodeStyleFor(code.M3())
	rows := paint.CodeWrapRows(code.M3(), paint.CodeLines(code.Text.Get()), box.W, func(s string) float64 {
		return meas(s, st.Size, 400)
	})
	if len(rows) < 2 {
		t.Fatalf("rows = %+v, want wrap", rows)
	}
	second := rows[1]
	seg := paint.CodeExpandLine(code.Text.Get(), paint.CodeTabSize(code.M3()))
	seg = seg[second.From:second.To]
	x := box.X + meas(seg[:2], st.Size, 400)
	y := box.Y + 1*st.LineHeight + st.LineHeight/2
	clickAt(in, x, y)
	if code.Caret != 2 && code.Caret != second.From+2 {
		t.Fatalf("wrapped click caret = %d, want %d or 2", code.Caret, second.From+2)
	}

	_, win2, in2 := inputFixture(t, `Window {
	Column {
		Code {
			id:       code
			language: text
			editable: true
			fontSize: 26
			text:     "one\ntwo"
			width:    360
			height:   220
		}
	}
}`, 420, 300)
	in2.measure, in2.caretFace = meas, face
	layout.New(textMeasurer{lib: lib}).Layout(win2.tree.Root, 420, 300)
	code2 := MustByID[*Code](win2, "code")
	box2 := paint.CodeTextRect(code2.M3(), absoluteRect(code2))
	st2 := paint.CodeStyleFor(code2.M3())
	if st2.LineHeight <= 26 {
		t.Fatalf("zoom line height = %v", st2.LineHeight)
	}
	clickAt(in2, box2.X+meas("tw", 26, 400), box2.Y+st2.LineHeight+st2.LineHeight/2)
	if code2.Caret != 6 {
		t.Fatalf("zoomed click caret = %d, want 6", code2.Caret)
	}
}

// TestCodeLineNumbersClickMapping: with the numbered gutter enabled a click on
// the code text still maps to the rune under the pointer, not to the gutter.
func TestCodeLineNumbersClickMapping(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	_, win, in := inputFixture(t, `Window {
	Column {
		Code {
			id:                   code
			language:             text
			editable:             true
			lineNumbers:          true
			highlightCurrentLine: true
			text:                 "one\ntwo\nthree"
			width:                320
			height:               160
		}
	}
}`, 400, 220)
	in.measure, in.caretFace = meas, face
	layout.New(textMeasurer{lib: lib}).Layout(win.tree.Root, 400, 220)
	code := MustByID[*Code](win, "code")
	box := paint.CodeTextRect(code.M3(), absoluteRect(code))
	outer := paint.CodeBox(absoluteRect(code))
	if box.X <= outer.X {
		t.Fatal("CodeTextRect ignored the line-number gutter")
	}
	st := paint.CodeStyle()
	lineW := meas("tw", st.Size, 400)
	y := box.Y + st.LineHeight + st.LineHeight/2
	clickAt(in, box.X+lineW, y)
	if code.Caret != 6 {
		t.Fatalf("click after 'tw' placed caret at %d, want 6", code.Caret)
	}
}

// TestCodeWheelScrollsView: the wheel scrolls an editable Code block, the
// caret staying put does not snap the view back, and moving the caret does.
func TestCodeWheelScrollsView(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "line %02d\n", i)
	}
	_, win, in := inputFixture(t, fmt.Sprintf(`Window {
	Column {
		Code {
			id:       code
			language: text
			editable: true
			width:    300
			height:   120
			text:     %q
		}
	}
}`, b.String()), 360, 200)
	code := MustByID[*Code](win, "code")
	box := paint.CodeBox(absoluteRect(code))
	clickAt(in, box.X+20, box.Y+20)
	in.MouseMove(box.X+20, box.Y+20)
	if !code.Base().ScrollbarHover() {
		t.Fatal("hovering the Code block did not mark its scrollbar area")
	}
	in.Scroll(0, -1, false)
	if code.TextScroll <= 0 {
		t.Fatalf("wheel down over the editor left TextScroll = %v", code.TextScroll)
	}
	scrolled := code.TextScroll
	l := &paint.List{}
	l.Build(win.tree, 360, 200)
	if code.TextScroll != scrolled {
		t.Fatalf("paint pulled the view back from %v to %v", scrolled, code.TextScroll)
	}
	// Clicking a visible line must not snap a wheel-scrolled view to a line.
	clickAt(in, box.X+20, box.Y+box.H/2)
	l = &paint.List{}
	l.Build(win.tree, 360, 200)
	if code.TextScroll != scrolled {
		t.Fatalf("click shifted the scrolled view from %v to %v", scrolled, code.TextScroll)
	}
	code.MoveCaret(len(code.Text.Get()), false)
	l = &paint.List{}
	l.Build(win.tree, 360, 200)
	if code.TextScroll <= scrolled {
		t.Fatalf("moving the caret did not bring it into view: scroll %v, was %v", code.TextScroll, scrolled)
	}
	in.MouseMove(350, 190)
	if code.Base().ScrollbarHover() {
		t.Fatal("moving off the Code block kept its scrollbar hovered")
	}
}

// TestEditableCodeClickAndDragWithTabs: clicks and drags on tab-indented lines
// map to raw byte offsets even after the view has been wheel-scrolled.
func TestEditableCodeClickAndDragWithTabs(t *testing.T) {
	lib, meas, face := realFaceHelpers(t)
	lines := make([]string, 40)
	for i := range lines {
		lines[i] = fmt.Sprintf("\tline%02d", i)
	}
	text := strings.Join(lines, "\n")
	_, win, in := inputFixture(t, fmt.Sprintf(`Window {
	Column {
		Code {
			id:       code
			language: text
			editable: true
			width:    420
			height:   160
			text:     %q
		}
	}
}`, text), 460, 220)
	in.measure, in.caretFace = meas, face
	layout.New(textMeasurer{lib: lib}).Layout(win.tree.Root, 460, 220)
	code := MustByID[*Code](win, "code")
	box := paint.CodeBox(absoluteRect(code))
	st := paint.CodeStyle()
	lh := st.LineHeight
	in.MouseMove(box.X+20, box.Y+20)
	for i := 0; i < 5; i++ {
		in.Scroll(0, -1, false)
	}
	if code.TextScroll <= 0 {
		t.Fatalf("did not scroll: TextScroll = %v", code.TextScroll)
	}
	lineAt := func(i int) float64 {
		return box.Y + float64(i+1)*lh - code.TextScroll - lh/2
	}
	first := int((code.TextScroll + lh/2) / lh)
	clickLine := first + 2
	clickAt(in, box.X+meas("    line", st.Size, 400), lineAt(clickLine))
	lineStart := 0
	for i := 0; i < clickLine; i++ {
		lineStart += len(lines[i]) + 1
	}
	if want := lineStart + 5; code.Caret != want {
		t.Fatalf("click caret = %d, want %d", code.Caret, want)
	}
	dragEnd := clickLine + 2
	in.lastField, in.lastClick = nil, time.Time{}
	dragX := box.X + meas("    line", st.Size, 400)
	in.MouseDown(box.X+1, lineAt(clickLine), 0, false)
	in.MouseMove(dragX, lineAt(dragEnd))
	in.MouseUp(dragX, lineAt(dragEnd), 0)
	a, b, ok := code.Selection()
	if !ok {
		t.Fatal("drag did not select text")
	}
	endStart := lineStart
	for i := clickLine; i < dragEnd; i++ {
		endStart += len(lines[i]) + 1
	}
	want := strings.Join(lines[clickLine:dragEnd], "\n") + "\n\tline"
	if got := text[a:b]; got != want {
		t.Fatalf("selected %q, want %q (from line %d to %d)", got, want, clickLine, dragEnd)
	}
}

// TestRichTextEditorFormatting: Ctrl+B/I/U style the selected range, typing
// keeps the run it starts in, and Spans reports the coalesced runs.
func TestRichTextEditorFormatting(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	RichTextEditor {
		id:    note
		text:  "hello world"
		width: 320
		height: 160
	}
}`, 400, 300)
	ed := MustByID[*RichTextEditor](win, "note")
	r := absoluteRect(ed)
	clickAt(in, r.X+40, r.Y+20)
	if in.focus != ed.M3() {
		t.Fatal("the editor did not take focus")
	}
	ed.SelAnchor, ed.Caret = 0, 5
	in.key(tree.KeyB, Mods{Ctrl: true})
	spans := ed.Spans()
	if len(spans) != 2 || spans[0].Text != "hello" || !spans[0].Bold || spans[1].Text != " world" || spans[1].Bold {
		t.Fatalf("spans after bold = %+v", spans)
	}
	ed.SelAnchor, ed.Caret = 0, 5
	in.key(tree.KeyI, Mods{Ctrl: true})
	ed.SelAnchor, ed.Caret = 6, 11
	in.key(tree.KeyU, Mods{Ctrl: true})
	spans = ed.Spans()
	if len(spans) != 3 || !spans[0].Bold || !spans[0].Italic || spans[1].Text != " " ||
		spans[2].Text != "world" || !spans[2].Underline {
		t.Fatalf("spans after italic/underline = %+v", spans)
	}
	// Typing at the end keeps the plain style and preserves the earlier runs.
	ed.MoveCaret(len(ed.Text.Get()), false)
	in.Char('!')
	if ed.Text.Get() != "hello world!" {
		t.Fatalf("text = %q", ed.Text.Get())
	}
	if s := ed.Spans(); len(s) != 3 || !s[0].Bold || !s[0].Italic || !s[2].Underline {
		t.Fatalf("styles lost after typing: %+v", s)
	}
	// An insertion inside the bold word inherits its style.
	ed.MoveCaret(2, false)
	in.Char('X')
	spans = ed.Spans()
	if spans[0].Text != "heXllo" || !spans[0].Bold {
		t.Fatalf("insertion style = %+v", spans)
	}
}

// TestRichTextEditorSetSpans: spans are the round-trip API.
func TestRichTextEditorSetSpans(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	RichTextEditor { id: note width: 300 height: 120 }
}`, 400, 300)
	ed := MustByID[*RichTextEditor](win, "note")
	ed.SetSpans([]Span{
		{Text: "plain "},
		{Text: "bold", Bold: true},
		{Text: " "},
		{Text: "code", Code: true},
	})
	if ed.Text.Get() != "plain bold code" {
		t.Fatalf("text = %q", ed.Text.Get())
	}
	spans := ed.Spans()
	if len(spans) != 4 || spans[1].Text != "bold" || !spans[1].Bold || !spans[3].Code {
		t.Fatalf("spans = %+v", spans)
	}
}

func TestCodeLineClipboardShortcuts(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		Code {
			id:       code
			language: go
			editable: true
			text:     "one\ntwo\nthree"
			width:    320
			height:   140
		}
	}
}`, 400, 300)
	code := MustByID[*Code](win, "code")
	box := paint.CodeBox(absoluteRect(code))
	clickAt(in, box.X+200, box.Y+10)
	var clip string
	in.setClipboard = func(s string) { clip = s }
	in.getClipboard = func() string { return clip }
	code.MoveCaret(len("one\nt"), false)
	in.key(tree.KeyC, Mods{Ctrl: true})
	if clip != "two\n" {
		t.Fatalf("Ctrl+C without selection copied %q, want line", clip)
	}
	code.MoveCaret(len("one\nt"), false)
	in.key(tree.KeyX, Mods{Ctrl: true})
	if clip != "two\n" || code.Text.Get() != "one\nthree" {
		t.Fatalf("Ctrl+X without selection clip=%q text=%q", clip, code.Text.Get())
	}
}

func TestCodeHoverEvent(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Code {
		id:       code
		language: go
		editable: true
		text:     "package main\nfunc main() {}"
		width:    320
		height:   140
	}
}`, 400, 300)
	code := MustByID[*Code](win, "code")
	var events []CodeHoverEvent
	code.OnHover(func(e CodeHoverEvent) { events = append(events, e) })
	box := paint.CodeTextRect(code.M3(), absoluteRect(code))
	in.MouseMove(box.X+8, box.Y+10)
	if len(events) == 0 {
		t.Fatal("mouse move over Code did not fire OnHover")
	}
	last := events[len(events)-1]
	if !last.Inside || last.Offset < 0 {
		t.Fatalf("hover event = %+v, want inside with offset", last)
	}
	in.MouseLeave()
	if len(events) < 2 || events[len(events)-1].Inside {
		t.Fatalf("MouseLeave did not end Code hover: %+v", events)
	}
}

func TestCaptureKeyRunsBeforeField(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Code {
		id:       code
		language: go
		editable: true
		text:     "a"
		width:    320
		height:   140
	}
}`, 400, 300)
	code := MustByID[*Code](win, "code")
	box := paint.CodeBox(absoluteRect(code))
	clickAt(in, box.X+8, box.Y+10)
	fired := false
	win.CaptureKey(func(e KeyEvent) bool {
		if e.Key == tree.KeyEnter {
			fired = true
			return true
		}
		return false
	})
	in.key(tree.KeyEnter, Mods{})
	if !fired {
		t.Fatal("CaptureKey handler did not run")
	}
	if code.Text.Get() != "a" {
		t.Fatalf("captured Enter still edited Code: %q", code.Text.Get())
	}
}

func TestCodeCaretPoint(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Code {
		id:       code
		language: go
		editable: true
		text:     "ab\ncd\n"
		width:    320
		height:   140
	}
}`, 400, 300)
	code := MustByID[*Code](win, "code")
	code.MoveCaret(0, false)
	x0, y0, lh, ok := win.CodeCaretPoint(code)
	if !ok || lh <= 0 {
		t.Fatalf("CodeCaretPoint ok=%v lh=%v", ok, lh)
	}
	code.MoveCaret(2, false)
	x1, y1, _, _ := win.CodeCaretPoint(code)
	if x1 <= x0 || y1 != y0 {
		t.Fatalf("same-line caret moved from (%v,%v) to (%v,%v)", x0, y0, x1, y1)
	}
	code.MoveCaret(3, false)
	_, y2, _, _ := win.CodeCaretPoint(code)
	if y2 <= y0 {
		t.Fatalf("next-line caret y=%v, first line y=%v", y2, y0)
	}
}
