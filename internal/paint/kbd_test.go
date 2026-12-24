package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/m3"
)

// TestKbdPaintsSeparateKeycaps checks that a shortcut splits into one keycap
// per key with no plus between them.
func TestKbdPaintsSeparateKeycaps(t *testing.T) {
	l := m3list(t, `Window { Kbd { keys: "CTRL+ALT+DELETE" } }`)
	fills := 0
	for _, op := range l.Ops {
		if op.Kind == Fill && op.Color == m3.Light().Colors.SurfaceContainerHighest {
			fills++
			if op.Rect[2] < m3.KbdMinKeyW || op.Rect[3] != m3.KbdKeyHeight {
				t.Fatalf("keycap box = %v, want at least %v wide and %v tall", op.Rect, m3.KbdMinKeyW, m3.KbdKeyHeight)
			}
		}
	}
	if fills != 3 {
		t.Fatalf("keycaps = %d, want 3:\n%s", fills, l.Dump())
	}
	labels := map[string]int{}
	for _, op := range l.Ops {
		if op.Kind == Text {
			labels[op.Text]++
		}
	}
	if labels["+"] != 0 {
		t.Fatalf("plus separators drawn %d times, want 0", labels["+"])
	}
	if labels["DELETE"] != 1 || labels["CTRL"] != 0 || labels["ALT"] != 0 {
		t.Fatalf("labels = %v, want DELETE as text and CTRL/ALT as symbols", labels)
	}
	if labels["keyboard_control_key"] != 1 || labels["keyboard_option_key"] != 1 {
		t.Fatalf("modifier symbols missing: %v", labels)
	}
}

// TestKbdPaintsNamedSymbols checks that known key names draw as symbols.
func TestKbdPaintsNamedSymbols(t *testing.T) {
	l := m3list(t, `Window { Kbd { keys: "Command+Shift+Tab+Windows" } }`)
	texts := map[string]int{}
	panes := 0
	for _, op := range l.Ops {
		if op.Kind == Text {
			texts[op.Text]++
		}
		if op.Kind == Fill && op.Color == m3.Light().Colors.OnSurface && op.Rect[2] < m3.KbdGlyphSize {
			panes++
		}
	}
	for _, name := range []string{"keyboard_command_key", "shift", "keyboard_tab"} {
		if texts[name] != 1 {
			t.Errorf("symbol %q drawn %d times", name, texts[name])
		}
	}
	if texts["Command"] != 0 || texts["Shift"] != 0 || texts["Tab"] != 0 || texts["Windows"] != 0 {
		t.Fatalf("key names leaked as text: %v", texts)
	}
	if panes != 4 {
		t.Fatalf("Windows panes = %d, want 4", panes)
	}
}
