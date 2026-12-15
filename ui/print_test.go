package ui

import (
	"errors"
	"testing"
)

func TestPrintNeedsWindow(t *testing.T) {
	var nilWin *Window
	if err := nilWin.Print(PDFOptions{}); err == nil {
		t.Error("nil window Print succeeded")
	}
	if !errors.Is((&Window{}).Print(PDFOptions{}), ErrPrintUnsupported) {
		t.Error("empty window Print did not report unsupported")
	}
}
