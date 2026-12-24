package m3

import (
	"testing"

	"github.com/goi-gui/goi/internal/componentdef"
)

func metricsMeasurer(s string, size float64, weight int) (w, h float64) {
	return float64(len([]rune(s))) * size * 0.55, size * 1.2
}

func checkMetrics(t *testing.T, kind string, m Metrics) {
	t.Helper()
	if m.W < 0 || m.H < 0 || m.Top < 0 || m.Right < 0 || m.Bottom < 0 || m.Left < 0 {
		t.Fatalf("%s: negative metrics %+v", kind, m)
	}
}

// TestMetricsForEveryKind walks the component list so a new kind cannot panic
// or report a negative size, and the result is stable for the same input.
func TestMetricsForEveryKind(t *testing.T) {
	view := &ComponentView{
		Label: "Label", Supporting: "Support", Text: "Text", Placeholder: "Hint",
		Action: "Action", Page: 1, Pages: 3, Stars: 2.5, Icon: "check", Trailing: "close",
		Variant: "filled", Thickness: 4, Value: 3, Min: 0, Max: 10, Step: 1,
		Spacing: 8, Orientation: "horizontal",
	}
	for _, k := range componentdef.Kinds {
		first := MetricsFor(k.Name, view, metricsMeasurer)
		checkMetrics(t, k.Name, first)
		if k.Name == "" {
			t.Fatal("empty kind name")
		}
		if again := MetricsFor(k.Name, view, metricsMeasurer); again != first {
			t.Fatalf("%s: not deterministic: %+v vs %+v", k.Name, first, again)
		}
	}
}

// TestMetricsNilMeasurerEstimates: a headless caller gets a usable box instead
// of a zero one.
func TestMetricsNilMeasurerEstimates(t *testing.T) {
	empty := MetricsFor("Button", &ComponentView{}, nil)
	labelled := MetricsFor("Button", &ComponentView{Label: "Hello"}, nil)
	checkMetrics(t, "Button", empty)
	if labelled.W <= empty.W {
		t.Fatalf("label width %v, want more than %v", labelled.W, empty.W)
	}
	if labelled.H != empty.H {
		t.Fatalf("label changed the height: %v vs %v", labelled.H, empty.H)
	}
}

func TestMetricsLabelAndIconGrow(t *testing.T) {
	m := metricsMeasurer
	plain := MetricsFor("Button", &ComponentView{Label: "OK"}, m)
	longer := MetricsFor("Button", &ComponentView{Label: "OK, but much longer"}, m)
	if longer.W <= plain.W {
		t.Fatalf("longer label = %v, want more than %v", longer.W, plain.W)
	}
	icon := MetricsFor("Button", &ComponentView{Label: "OK", Icon: "check"}, m)
	if icon.W <= plain.W {
		t.Fatalf("icon button = %v, want more than %v", icon.W, plain.W)
	}
	text := MetricsFor("Button", &ComponentView{Label: "OK", Variant: "text"}, m)
	if text.W >= plain.W {
		t.Fatalf("text button = %v, want less padding than %v", text.W, plain.W)
	}
}

func TestMetricsVariants(t *testing.T) {
	m := metricsMeasurer
	divH := MetricsFor("Divider", &ComponentView{}, m)
	divV := MetricsFor("Divider", &ComponentView{Variant: "vertical"}, m)
	if !divH.FillW || divH.H != 1 {
		t.Fatalf("horizontal divider = %+v", divH)
	}
	if !divV.FillH || divV.W != 1 {
		t.Fatalf("vertical divider = %+v", divV)
	}
	if s := MetricsFor("Slider", &ComponentView{Orientation: "vertical"}, m); s.H <= s.W {
		t.Fatalf("vertical slider = %+v, want it taller than wide", s)
	}
	if s := MetricsFor("Slider", &ComponentView{}, m); s.W <= s.H {
		t.Fatalf("horizontal slider = %+v, want it wider than tall", s)
	}
	field := MetricsFor("TextField", &ComponentView{}, m)
	withSupport := MetricsFor("TextField", &ComponentView{Supporting: "error"}, m)
	if withSupport.H <= field.H {
		t.Fatalf("supporting text height = %v, want more than %v", withSupport.H, field.H)
	}
	if b := MetricsFor("Badge", &ComponentView{}, m); b.W != 6 || b.H != 6 {
		t.Fatalf("empty badge = %+v, want a 6dp dot", b)
	}
	if b := MetricsFor("Tooltip", &ComponentView{Label: "tip"}, m); b != (Metrics{}) {
		t.Fatalf("tooltip = %+v, want no flow size", b)
	}
	if d := MetricsFor("Dialog", &ComponentView{Label: "Title", Supporting: "body"}, m); d.Top <= MetricsFor("Dialog", &ComponentView{}, m).Top {
		t.Fatalf("dialog top inset %v did not grow with a title", d.Top)
	}
	if c := MetricsFor("Checkbox", &ComponentView{}, m); c.W != 18 || c.H != 18 {
		t.Fatalf("bare checkbox = %+v", c)
	}
	if c := MetricsFor("Checkbox", &ComponentView{Label: "x"}, m); c.W <= 18 {
		t.Fatalf("labelled checkbox = %+v, want the label width", c)
	}
}

func TestStrokeHelpers(t *testing.T) {
	if got := strokeOr(0, 3); got != 3 {
		t.Fatalf("strokeOr(0, 3) = %v", got)
	}
	if got := strokeOr(5, 3); got != 5 {
		t.Fatalf("strokeOr(5, 3) = %v", got)
	}
	if got := waveHeight(0, 4); got != 7 {
		t.Fatalf("waveHeight(0, 4) = %v, want 1.75 * 4", got)
	}
	if got := maxf(2, 7); got != 7 {
		t.Fatalf("maxf(2, 7) = %v", got)
	}
}

func TestKbdMetricsAndKeys(t *testing.T) {
	keys := KbdKeys(" CTRL + ALT+DELETE ")
	if len(keys) != 3 || keys[0] != "CTRL" || keys[1] != "ALT" || keys[2] != "DELETE" {
		t.Fatalf("KbdKeys = %q", keys)
	}
	if got := KbdKeys("CTRL+PLUS+\\+"); len(got) != 3 || got[1] != "+" || got[2] != "+" {
		t.Fatalf("KbdKeys plus = %q", got)
	}
	one := MetricsFor("Kbd", &ComponentView{Keys: "A"}, metricsMeasurer)
	three := MetricsFor("Kbd", &ComponentView{Keys: "CTRL+ALT+DELETE"}, metricsMeasurer)
	if one.H != KbdKeyHeight || one.W < KbdMinKeyW {
		t.Fatalf("single key = %+v", one)
	}
	if three.W <= one.W || three.H != KbdKeyHeight {
		t.Fatalf("three keys = %+v, want wider than %+v", three, one)
	}
	if empty := MetricsFor("Kbd", &ComponentView{}, metricsMeasurer); empty != (Metrics{}) {
		t.Fatalf("empty Kbd = %+v", empty)
	}
	for name, want := range map[string]string{
		"Command": "keyboard_command_key", "Option": "keyboard_option_key",
		"CTRL": "keyboard_control_key", "Shift": "shift", "Tab": "keyboard_tab",
		"Windows": KbdWindowsGlyph, "Meta": "keyboard_command_key", "Super": "keyboard_command_key",
	} {
		if got := KbdGlyph(name); got != want {
			t.Errorf("KbdGlyph(%q) = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{
		"cmd": "Command", "ALT": "Alt", "Option": "Option", "windows": "Windows", "meta": "Meta", "super": "Super",
		"⌘": "Command", "caps lock": "Caps Lock",
	} {
		if got := KbdName(name); got != want {
			t.Errorf("KbdName(%q) = %q, want %q", name, got, want)
		}
	}
}
