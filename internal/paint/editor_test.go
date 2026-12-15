package paint

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// TestEditorsPaint: the rich text editor and editable code block both paint
// their text without a separate view layer.
func TestEditorsPaint(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		RichTextEditor { id: note text: "hello" width: 280 height: 100 }
		Code { language: go editable: true text: "package main" width: 280 height: 100 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	l := &List{}
	l.Build(tr, 400, 300)
	if labelOp(l, "hello") == nil {
		t.Fatal("the rich text editor did not paint its text")
	}
	found := false
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && stringsHas(l.Ops[i].Text, "package") {
			found = true
		}
	}
	if !found {
		t.Fatal("the editable code block did not paint its source")
	}
}

func stringsHas(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestCodeLineNumbersAndCurrentLine: the gutter shifts the text box right,
// paints visible line numbers, and highlights the caret's line when enabled.
func TestCodeLineNumbersAndCurrentLine(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Code {
			id:       code
			editable: true
			language: text
			text:     "one\ntwo\nthree"
			width:    300
			height:   140
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("code")
	code := n.(*tree.Code)
	code.LineNumbers.Set(true)
	code.HighlightCurrentLine.Set(true)
	code.Focused = true
	code.Caret = 5 // second line
	l := &List{}
	l.Build(tr, 400, 300)
	outer := CodeBox(absolute(code))
	inner := CodeTextRect(code.M3(), absolute(code))
	if inner.X <= outer.X {
		t.Fatalf("text box did not move right for the gutter: outer %v inner %v", outer, inner)
	}
	st := CodeStyle()
	wantLineY := inner.Y + st.LineHeight
	wantHL := withAlpha(m3.Light().Colors.OnSurface, 0.08)
	hasHighlight, hasNumbers := false, 0
	for _, op := range l.Ops {
		if op.Kind == Text {
			switch op.Text {
			case "1", "2", "3":
				hasNumbers++
			case "two":
				if float64(op.Rect[0]) < inner.X {
					t.Fatalf("code text painted inside the gutter: x=%v gutter x=%v", op.Rect[0], inner.X)
				}
			}
		}
		if op.Kind == Fill && op.Color == wantHL &&
			math.Abs(float64(op.Rect[1])-wantLineY) < 0.6 {
			hasHighlight = true
		}
	}
	if hasNumbers != 3 {
		t.Fatalf("line numbers painted = %d, want 3", hasNumbers)
	}
	if !hasHighlight {
		t.Fatalf("current line highlight missing at y %.2f", wantLineY)
	}
}

// TestCodeBracketMatching: the matching pair around the caret gets a tint.
func TestCodeBracketMatching(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Code { id: code editable: true language: text text: "a (b) c" width: 300 height: 120 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("code")
	code := n.(*tree.Code)
	code.Focused = true
	code.Caret = 3
	l := &List{}
	l.Build(tr, 400, 300)
	want := withAlpha(m3.Light().Colors.Primary, 0.28)
	count := 0
	for _, op := range l.Ops {
		if op.Kind == Fill && op.Color == want {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("bracket highlights = %d, want 2", count)
	}
}

// TestCodeWordWrapAndFontZoom: long lines split into visual rows that rejoin
// to the source, and fontSize scales the glyph op.
func TestCodeWordWrapAndFontZoom(t *testing.T) {
	const long = "one two three four five six seven eight nine ten"
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Code {
			id:       code
			editable: true
			showCopy: false
			language: text
			wordWrap: true
			fontSize: 22
			text:     "`+long+`"
			width:    160
			height:   240
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("code")
	code := n.(*tree.Code)
	box := CodeTextRect(code.M3(), absolute(code))
	rows := CodeWrapRows(code.M3(), CodeLines(long), box.W, func(s string) float64 { return float64(len(s)) * 13 })
	if len(rows) < 2 {
		t.Fatalf("wrapped rows = %+v, want at least 2", rows)
	}
	l := &List{}
	l.Build(tr, 400, 300)
	var joined strings.Builder
	glyphSize := float32(0)
	for _, op := range l.Ops {
		if op.Kind != Text {
			continue
		}
		joined.WriteString(op.Text)
		if strings.Contains(op.Text, "one") {
			glyphSize = op.FontSize
		}
	}
	if joined.String() != long {
		t.Fatalf("wrapped text = %q, want %q", joined.String(), long)
	}
	if glyphSize != 22 {
		t.Fatalf("glyph fontSize = %v, want 22", glyphSize)
	}
}

// TestEditableCodeSelectionMapsRawOffsetsToExpandedLines: the editable
// selection lives in raw byte offsets while paint draws tab-expanded lines, so
// a selection on a tab-indented line must still highlight that line.
func TestEditableCodeSelectionMapsRawOffsetsToExpandedLines(t *testing.T) {
	text := "a\n\tb\n\tc\n\td\ne"
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Code { id: code editable: true language: text width: 300 height: 200 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("code")
	code := n.(*tree.Code)
	code.Text.Set(text)
	code.SelAnchor = strings.Index(text, "c")
	code.Caret = code.SelAnchor + 1
	l := &List{}
	l.Build(tr, 400, 300)
	st := CodeStyle()
	box := CodeBox(absolute(code))
	wantY := box.Y + 2*st.LineHeight + st.LineHeight*0.1
	wantColor := withAlpha(m3.Light().Colors.Primary, m3.SelectionOpacity)
	found := false
	for _, op := range l.Ops {
		if op.Kind != Fill || op.Color != wantColor {
			continue
		}
		if math.Abs(float64(op.Rect[1])-wantY) > 0.5 {
			t.Fatalf("selection highlight y = %v, want line 2 y = %v", op.Rect[1], wantY)
		}
		found = true
	}
	if !found {
		t.Fatal("no selection highlight painted")
	}
}

// TestCodeScrollbarThumbIsProportional: a scrolled Code block draws a thumb
// whose length equals the visible share of the document and whose offset
// follows TextScroll.
func TestCodeScrollbarThumbIsProportional(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "line %02d\n", i)
	}
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Code { id: code editable: true language: text width: 300 height: 200 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 400, 300)
	n, _ := tr.ByID("code")
	code := n.(*tree.Code)
	code.Text.Set(strings.TrimSuffix(b.String(), "\n"))
	st := CodeStyle()
	box := CodeBox(absolute(code))
	visible := int(box.H / st.LineHeight)
	if visible < 1 {
		visible = 1
	}
	maxScroll := float64(40-visible) * st.LineHeight
	view := box.H
	wantH := view * view / (view + maxScroll)
	if wantH < tree.ScrollbarMinLength {
		wantH = tree.ScrollbarMinLength
	}
	code.TextScroll = 0
	top, ok := codeScrollbarThumb(code.M3(), absolute(code), maxScroll)
	if !ok {
		t.Fatal("no scrollbar thumb")
	}
	if math.Abs(top.H-wantH) > 0.01 {
		t.Fatalf("thumb height = %v, want %v (view %v, max %v)", top.H, wantH, view, maxScroll)
	}
	if math.Abs(top.Y-box.Y) > 0.01 {
		t.Fatalf("thumb at top = %v, want %v", top.Y, box.Y)
	}
	code.TextScroll = maxScroll
	bottom, _ := codeScrollbarThumb(code.M3(), absolute(code), maxScroll)
	if math.Abs(bottom.Y-(box.Y+view-bottom.H)) > 0.01 {
		t.Fatalf("thumb at bottom = %v, want %v", bottom.Y, box.Y+view-bottom.H)
	}
	wantColor := withAlpha(m3.Light().Colors.OnSurfaceVariant, 0.4)
	hasBar := func() bool {
		l := &List{}
		l.Build(tr, 400, 300)
		for _, op := range l.Ops {
			if op.Kind == Fill && op.Color == wantColor &&
				math.Abs(float64(op.Rect[1])-bottom.Y) < 0.6 && math.Abs(float64(op.Rect[3])-bottom.H) < 0.6 {
				return true
			}
		}
		return false
	}
	if hasBar() {
		t.Fatal("the auto-hiding Code scrollbar painted without hover or scroll")
	}
	code.Base().SetScrollbarHover(true)
	if !hasBar() {
		t.Fatal("the Code scrollbar thumb was not painted while hovered")
	}
}
