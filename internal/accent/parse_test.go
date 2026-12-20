package accent

import (
	"encoding/json"
	"testing"
)

func TestUnit(t *testing.T) {
	cases := []struct {
		in   float64
		want uint8
	}{
		{0, 0}, {1, 255}, {0.5, 128}, {0.999, 255}, {-1, 0}, {2, 255},
	}
	for _, c := range cases {
		if got := unit(c.in); got != c.want {
			t.Errorf("unit(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestColorSeed(t *testing.T) {
	if got := (Color{0x12, 0x34, 0x56}).Seed(); got != 0x123456FF {
		t.Fatalf("Seed = %#x", got)
	}
}

func TestParseHex(t *testing.T) {
	for _, s := range []string{"#d0bcff", "d0bcff", " #D0BCFF "} {
		if c, ok := parseHex(s); !ok || c != (Color{0xd0, 0xbc, 0xff}) {
			t.Errorf("parseHex(%q) = %v, %v", s, c, ok)
		}
	}
	for _, s := range []string{"#fff", "#gggggg", "", "#1234567"} {
		if _, ok := parseHex(s); ok {
			t.Errorf("parseHex(%q) accepted", s)
		}
	}
}

func TestParseDMS(t *testing.T) {
	data := []byte(`{"mode":"dark","colors":{"dark":{"primary":"#d0bcff"},"light":{"primary":"#6750a4"}}}`)
	if c, ok := parseDMS(data); !ok || c != (Color{0xd0, 0xbc, 0xff}) {
		t.Fatalf("parseDMS = %v, %v", c, ok)
	}
	for _, bad := range []string{``, `{}`, `{"mode":"missing","colors":{}}`, `{"mode":"dark","colors":{"dark":{"primary":"oops"}}}`} {
		if _, ok := parseDMS([]byte(bad)); ok {
			t.Errorf("parseDMS(%q) accepted", bad)
		}
	}
}

func TestParseKDE(t *testing.T) {
	good := []byte("[Other]\nAccentColor=1,2,3\n[General]\nAccentColor=53,132,228\n")
	if c, ok := parseKDE(good); !ok || c != (Color{53, 132, 228}) {
		t.Fatalf("parseKDE = %v, %v", c, ok)
	}
	for _, bad := range []string{
		"[Other]\nAccentColor=1,2,3\n",
		"[General]\nAccentColor=1,2\n",
		"[General]\nAccentColor=1,2,256\n",
		"[General]\nAccentColor=-1,2,3\n",
	} {
		if _, ok := parseKDE([]byte(bad)); ok {
			t.Errorf("parseKDE(%q) accepted", bad)
		}
	}
}

func TestParseGsettings(t *testing.T) {
	for name, want := range gnomeAccents {
		if c, ok := parseGsettings([]byte("'" + name + "'\n")); !ok || c != want {
			t.Errorf("parseGsettings(%q) = %v, %v", name, c, ok)
		}
	}
	for _, s := range []string{"", "'mauve'", "'blue extra'"} {
		if _, ok := parseGsettings([]byte(s)); ok {
			t.Errorf("parseGsettings(%q) accepted", s)
		}
	}
}

func TestParsePortalValue(t *testing.T) {
	good := []any{0.0, 0.5, 1.0}
	if c, ok := parsePortalValue(good); !ok || c != (Color{0, 128, 255}) {
		t.Fatalf("parsePortalValue = %v, %v", c, ok)
	}
	for _, bad := range []any{
		[]any{0.2, 0.3},
		[]any{0.2, 0.3, 1.1},
		[]any{0.2, -0.1, 0.4},
		[]any{"a", 0.2, 0.3},
		"blue",
	} {
		if _, ok := parsePortalValue(bad); ok {
			t.Errorf("parsePortalValue(%v) accepted", bad)
		}
	}
}

func TestParseDMSPalette(t *testing.T) {
	colors := map[string]map[string]string{}
	for _, mode := range []string{"light", "dark"} {
		m := map[string]string{}
		for i, key := range paletteKeys {
			m[key] = "#" + []string{"112233", "445566"}[i%2]
		}
		colors[mode] = m
	}
	data, _ := json.Marshal(map[string]any{"mode": "dark", "colors": colors})
	p, ok := parseDMSPalette(data)
	if !ok || p.Mode != "dark" || len(p.Light) != len(paletteKeys) || p.Dark["primary"] != 0x112233FF {
		t.Fatalf("parseDMSPalette = %+v, %v", p, ok)
	}
	delete(colors["dark"], "surface")
	data, _ = json.Marshal(map[string]any{"mode": "dark", "colors": colors})
	if _, ok := parseDMSPalette(data); ok {
		t.Fatal("incomplete palette accepted")
	}
}

func TestSetPlatformSignalsWatcher(t *testing.T) {
	for len(PlatformChanged()) > 0 {
		<-PlatformChanged()
	}
	SetPlatform(1, 2, 3)
	select {
	case <-PlatformChanged():
	default:
		t.Fatal("SetPlatform did not signal")
	}
	if v := platformColor.Load(); v != (1<<24 | 1<<16 | 2<<8 | 3) {
		t.Fatalf("platformColor = %#x", v)
	}
	SetPlatform(-1, 0, 0) // ignored, no signal
	select {
	case <-PlatformChanged():
		t.Fatal("invalid colour signalled")
	default:
	}
}
