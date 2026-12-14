package platform

import "testing"

func TestParseMenuShortcut(t *testing.T) {
	cases := []struct {
		in   string
		key  string
		mods uint8
		ok   bool
	}{
		{"Mod+N", "N", MenuModMod, true},
		{"Ctrl+Shift+S", "S", MenuModCtrl | MenuModShift, true},
		{"Alt+Enter", "Enter", MenuModAlt, true},
		{"Mod+F5", "F5", MenuModMod, true},
		{"CmdOrCtrl+1", "1", MenuModMod, true},
		{"Space", "Space", 0, true},
		{"", "", 0, false},
		{"Mod+", "", 0, false},
		{"Hyper+X", "", 0, false},
		{"F13", "", 0, false},
		{"Mod+Shift", "", 0, false},
	}
	for _, c := range cases {
		key, mods, ok := ParseMenuShortcut(c.in)
		if key != c.key || mods != c.mods || ok != c.ok {
			t.Errorf("ParseMenuShortcut(%q) = %q, %d, %v; want %q, %d, %v",
				c.in, key, mods, ok, c.key, c.mods, c.ok)
		}
	}
}

func TestMenuUnsupportedWithoutBackend(t *testing.T) {
	if SetAppMenu(nil, nil, nil) == nil {
		t.Fatal("SetAppMenu with no window succeeded")
	}
}
