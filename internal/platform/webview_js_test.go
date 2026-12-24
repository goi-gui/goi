//go:build js

package platform

import (
	"strings"
	"testing"
)

func TestWrapWebviewHTML(t *testing.T) {
	got := wrapWebviewHTML("<p>hi</p>", "https://example.com/a?b=1")
	if !strings.Contains(got, `<base href="https://example.com/a?b=1">`) ||
		!strings.Contains(got, "window.webkit.messageHandlers.goi") ||
		!strings.Contains(got, "<p>hi</p>") {
		t.Fatalf("wrapped snippet = %q", got)
	}
	full := wrapWebviewHTML("<html><head><title>x</title></head><body>y</body></html>", "")
	if !strings.HasPrefix(full, "<html><head>") || strings.Count(full, "<head>") != 1 {
		t.Fatalf("full document head = %q", full)
	}
}
