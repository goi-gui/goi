package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/accent"
	"github.com/goi-gui/goi/internal/tree"
)

func TestDefaultThemeFollowsAccentAndMode(t *testing.T) {
	_, win := reloadApp(t, `Window { Column { Text { text: "x" } } }`)
	win.tree.SetSystemMode(tree.ModeLight)
	if got := themeFor(win).Name; got != "baseline-light" {
		t.Fatalf("no accent resolved to %q", got)
	}
	win.app.accentColor = accent.Color{R: 0x12, G: 0x34, B: 0x56}
	win.app.accentOK = true
	if got := themeFor(win); got.Name != "os-light" || got.Dark {
		t.Fatalf("light accent theme = %q dark=%v", got.Name, got.Dark)
	}
	win.tree.SetSystemMode(tree.ModeDark)
	if got := themeFor(win); got.Name != "os-dark" || !got.Dark {
		t.Fatalf("dark accent theme = %q dark=%v", got.Name, got.Dark)
	}
}

func TestExplicitThemeWinsOverAccent(t *testing.T) {
	_, win := reloadApp(t, `Window { theme: dark Column { Text { text: "x" } } }`)
	win.tree.SetSystemMode(tree.ModeLight)
	win.app.accentColor = accent.Color{R: 0x12, G: 0x34, B: 0x56}
	win.app.accentOK = true
	if got := themeFor(win); got.Name != "baseline-dark" {
		t.Fatalf("explicit theme resolved to %q", got.Name)
	}
}

func TestAccentRefreshKeepsCustomSeed(t *testing.T) {
	_, win := reloadApp(t, `Window { Column { Text { text: "x" } } }`)
	custom := brandTheme()
	win.DefineTheme(custom)
	win.DefineTheme(systemTheme(accent.Color{R: 1, G: 2, B: 3}, false))
	win.app.applySystemAccent(accent.Color{R: 0x11, G: 0x22, B: 0x33})
	if win.app.themes["brand"] != custom {
		t.Fatal("custom theme was replaced")
	}
	os := win.app.themes["os-light"]
	if os == nil || os.Name != "os-light" {
		t.Fatal("registered OS theme was not refreshed")
	}
}

func TestDMSPaletteIsUsedDirectly(t *testing.T) {
	p := accent.Palette{
		Mode:  "dark",
		Light: map[string]uint32{"primary": 0x112233FF, "surface": 0xFFFFFF7F},
		Dark:  map[string]uint32{"primary": 0x445566FF, "surface": 0x010203FF},
	}
	th := paletteTheme(p, true)
	if th.Name != "os-dark" || th.Colors.Primary != 0x445566FF || th.Colors.Surface != 0x010203FF {
		t.Fatalf("dark palette theme = %q primary=%#x surface=%#x", th.Name, th.Colors.Primary, th.Colors.Surface)
	}
	light := paletteTheme(p, false)
	if light.Name != "os-light" || light.Colors.Primary != 0x112233FF {
		t.Fatalf("light palette theme = %q primary=%#x", light.Name, light.Colors.Primary)
	}
}
