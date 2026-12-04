package tree

import (
	"strings"
	"testing"
)

// TestVirtualWarnsWhenItCannotWindow: the fallback is a warning and the normal
// full build, never rows in the wrong place.
func TestVirtualWarnsWhenItCannotWindow(t *testing.T) {
	var warns []string
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Column {
				virtual: auto
				for i := range 3 { Text { text: "row" } }
			}
		}
	}`), &Hooks{Warn: func(msg string) { warns = append(warns, msg) }})
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if len(warns) == 0 || !strings.Contains(warns[0], "not scrolling") {
		t.Fatalf("warnings = %v, want a not-scrolling warning", warns)
	}
	inner := tr.Root.Kids()[0].Kids()[0]
	if n := len(inner.Kids()); n != 3 {
		t.Fatalf("%d rows, want the normal full build", n)
	}
}

// TestVirtualFallsBackWithScrollSnap: a snap point names a child edge, and a
// window has no nodes for the rows outside it, so virtualization stays off
// instead of snapping to the wrong row.
func TestVirtualFallsBackWithScrollSnap(t *testing.T) {
	var warns []string
	tr, diag := BuildSource([]byte(`Window {
		Column {
			height:         400
			scroll:         true
			virtual:        auto
			scrollSnapType: mandatory
			for i := range 100 {
				Text { key: i text: "row" height: 40 }
			}
		}
	}`), &Hooks{Warn: func(msg string) { warns = append(warns, msg) }})
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if len(warns) == 0 || !strings.Contains(warns[0], "scroll snap") {
		t.Fatalf("warnings = %v, want a scroll-snap warning", warns)
	}
	if n := len(tr.Root.Kids()[0].Kids()); n != 100 {
		t.Fatalf("%d rows, want the normal full build", n)
	}
}
