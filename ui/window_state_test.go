package ui

import "testing"

func TestFitWindowState(t *testing.T) {
	screens := []screenRect{{X: 0, Y: 0, W: 1920, H: 1080}, {X: 1920, Y: 0, W: 1280, H: 1024}}
	cases := []struct {
		name string
		in   savedWindowState
		want savedWindowState
	}{
		{"visible", savedWindowState{100, 80, 800, 600, false}, savedWindowState{100, 80, 800, 600, false}},
		{"second monitor", savedWindowState{2200, 100, 900, 700, true}, savedWindowState{2200, 100, 900, 700, true}},
		{"offscreen recentres", savedWindowState{5000, 5000, 800, 600, false}, savedWindowState{560, 240, 800, 600, false}},
		{"oversize clamps", savedWindowState{0, 0, 3000, 2000, false}, savedWindowState{0, 0, 1920, 1080, false}},
		{"partly visible keeps", savedWindowState{-700, 0, 800, 600, false}, savedWindowState{-700, 0, 800, 600, false}},
	}
	for _, c := range cases {
		if got := fitWindowState(c.in, screens); got != c.want {
			t.Errorf("%s: fitWindowState = %+v, want %+v", c.name, got, c.want)
		}
	}
	if got := fitWindowState(savedWindowState{1, 2, 3, 4, false}, nil); got != (savedWindowState{1, 2, 3, 4, false}) {
		t.Fatal("no screens should leave state untouched")
	}
}

func TestSafeWindowStateName(t *testing.T) {
	cases := map[string]string{
		"main":              "main",
		"com.example.notes": "com.example.notes",
		"../evil/path":      "_evil_path",
		"   ":               "___",
		"..":                "window",
		"a b":               "a_b",
	}
	for in, want := range cases {
		if got := safeWindowStateName(in); got != want {
			t.Errorf("safeWindowStateName(%q) = %q, want %q", in, got, want)
		}
	}
}
