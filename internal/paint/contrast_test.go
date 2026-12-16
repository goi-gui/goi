package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func themeList(t *testing.T, theme *m3.Theme, src string, w, h float64) *List {
	t.Helper()
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(nil).Layout(tr.Root, w, h)
	l := &List{Theme: theme}
	l.Build(tr, w, h)
	return l
}

func textOp(l *List, text string) *Op {
	for i := range l.Ops {
		if l.Ops[i].Kind == Text && l.Ops[i].Text == text && !l.Ops[i].Icon {
			return &l.Ops[i]
		}
	}
	return nil
}

func assertReadable(t *testing.T, l *List, op *Op) {
	t.Helper()
	idx := -1
	for i := range l.Ops {
		if &l.Ops[i] == op {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("text op is not in the list")
	}
	x := float64(op.Rect[0] + op.Rect[2]/2)
	y := float64(op.Rect[1] + op.Rect[3]/2)
	bg := l.backdropAt(0, idx, x, y, l.Theme.Colors.Surface)
	if ratio := contrastRatio(overColor(bg, op.Color), bg); ratio < 4.5 {
		t.Fatalf("text %q contrast %.2f (%08x on %08x)", op.Text, ratio, op.Color, bg)
	}
}

func TestTextBackgroundGetsContrastingDefaultForeground(t *testing.T) {
	for _, tc := range []struct {
		name  string
		theme *m3.Theme
		bg    string
		want  uint32
	}{
		{"dark box light theme", m3.Light(), "#101010", 0xFFFFFFFF},
		{"light box dark theme", m3.Dark(), "#f5f5f5", 0x000000FF},
		{"primary-like dark dark theme", m3.Dark(), "#6750a4", 0xE6E0E9FF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := themeList(t, tc.theme, "Window { Text { text: \"Hi\" width: 160 height: 40 background: "+tc.bg+" } }", 200, 100)
			op := textOp(l, "Hi")
			if op == nil {
				t.Fatal("no text op")
			}
			if op.Color != tc.want {
				t.Fatalf("text colour = %08x, want %08x", op.Color, tc.want)
			}
			assertReadable(t, l, op)
		})
	}
}

func TestExplicitTextColorIsNotOverridden(t *testing.T) {
	l := themeList(t, m3.Light(), "Window { Text { text: \"Hi\" width: 160 height: 40 background: #101010 color: #303030 } }", 200, 100)
	op := textOp(l, "Hi")
	if op == nil {
		t.Fatal("no text op")
	}
	if op.Color != 0x303030FF {
		t.Fatalf("explicit colour changed to %08x", op.Color)
	}
}

func TestInheritedBackgroundContrastsChildText(t *testing.T) {
	for _, theme := range []*m3.Theme{m3.Light(), m3.Dark()} {
		l := themeList(t, theme, "Window { Column { background: #101010 Text { text: \"Inside\" } } }", 220, 120)
		op := textOp(l, "Inside")
		if op == nil {
			t.Fatal("no text op")
		}
		want := uint32(0xFFFFFFFF)
		if theme.Dark {
			want = 0xE6E0E9FF
		}
		if op.Color != want {
			t.Fatalf("dark theme %v: child text = %08x, want %08x", theme.Dark, op.Color, want)
		}
		assertReadable(t, l, op)
	}
}

func TestComponentBackgroundContrastsDefaultsButKeepsExplicitColor(t *testing.T) {
	l := themeList(t, m3.Light(), "Window { Column { Button { label: \"Auto\" background: #101010 } Button { label: \"Manual\" background: #101010 color: #222222 } } }", 240, 180)
	auto := textOp(l, "Auto")
	if auto == nil {
		t.Fatal("no automatic button label")
	}
	if auto.Color != 0xFFFFFFFF {
		t.Fatalf("auto button label = %08x, want white", auto.Color)
	}
	assertReadable(t, l, auto)
	manual := textOp(l, "Manual")
	if manual == nil {
		t.Fatal("no manual button label")
	}
	if manual.Color != 0x222222FF {
		t.Fatalf("explicit button label = %08x, want #222222", manual.Color)
	}
}

func TestChartsChooseReadableLabelsInBothThemes(t *testing.T) {
	designs := map[string]string{
		"funnel":  "Window { FunnelChart { width: 520 height: 280 values: true categories: [\"Visited\", \"Signed up\", \"Activated\", \"Subscribed\"] ChartSeries { label: \"This month\" values: [4200, 1850, 760, 290] } } }",
		"treemap": "Window { TreemapChart { width: 520 height: 280 values: true categories: [\"Media\", \"Documents\", \"Apps\", \"Cache\"] ChartSeries { label: \"Storage\" values: [48, 22, 18, 12] colors: [theme.primary, theme.tertiary, theme.secondary, theme.primaryContainer] } } }",
		"heatmap": "Window { HeatmapChart { width: 520 height: 280 values: true axis: true categories: [\"Mon\", \"Tue\", \"Wed\", \"Thu\", \"Fri\"] ChartSeries { label: \"Morning\" values: [2, 4, 3, 5, 4] } ChartSeries { label: \"Afternoon\" values: [5, 6, 4, 3, 2] } ChartSeries { label: \"Evening\" values: [1, 2, 3, 4, 5] } } }",
	}
	for name, src := range designs {
		for _, tc := range []struct {
			mode  string
			theme *m3.Theme
		}{{"light", m3.Light()}, {"dark", m3.Dark()}} {
			t.Run(name+"/"+tc.mode, func(t *testing.T) {
				l := themeList(t, tc.theme, src, 560, 320)
				checked := 0
				for i := range l.Ops {
					op := &l.Ops[i]
					if op.Kind != Text || op.Icon {
						continue
					}
					x := float64(op.Rect[0] + op.Rect[2]/2)
					y := float64(op.Rect[1] + op.Rect[3]/2)
					bg := l.backdropAt(0, i, x, y, l.Theme.Colors.Surface)
					if ratio := contrastRatio(overColor(bg, op.Color), bg); ratio < 4.5 {
						t.Fatalf("label %q contrast %.2f (%08x on %08x)", op.Text, ratio, op.Color, bg)
					}
					checked++
				}
				if checked == 0 {
					t.Fatal("no chart labels checked")
				}
			})
		}
	}
}
