package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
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
