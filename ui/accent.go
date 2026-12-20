package ui

import (
	"time"

	"github.com/goi-gui/goi/internal/accent"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func systemTheme(c accent.Color, dark bool) *m3.Theme {
	t := m3.FromSeed(c.Seed(), dark)
	if dark {
		t.Name = "os-dark"
	} else {
		t.Name = "os-light"
	}
	return t
}

func paletteColors(c map[string]uint32) m3.Colors {
	return m3.Colors{
		Primary: c["primary"], OnPrimary: c["on_primary"],
		PrimaryContainer: c["primary_container"], OnPrimaryContainer: c["on_primary_container"],
		Secondary: c["secondary"], OnSecondary: c["on_secondary"],
		SecondaryContainer: c["secondary_container"], OnSecondaryContainer: c["on_secondary_container"],
		Tertiary: c["tertiary"], OnTertiary: c["on_tertiary"],
		TertiaryContainer: c["tertiary_container"], OnTertiaryContainer: c["on_tertiary_container"],
		Error: c["error"], OnError: c["on_error"],
		ErrorContainer: c["error_container"], OnErrorContainer: c["on_error_container"],
		Surface: c["surface"], OnSurface: c["on_surface"],
		SurfaceVariant: c["surface_variant"], OnSurfaceVariant: c["on_surface_variant"],
		SurfaceDim: c["surface_dim"], SurfaceBright: c["surface_bright"],
		SurfaceContainerLowest: c["surface_container_lowest"], SurfaceContainerLow: c["surface_container_low"],
		SurfaceContainer: c["surface_container"], SurfaceContainerHigh: c["surface_container_high"],
		SurfaceContainerHighest: c["surface_container_highest"],
		Outline:                 c["outline"], OutlineVariant: c["outline_variant"],
		InverseSurface: c["inverse_surface"], InverseOnSurface: c["inverse_on_surface"],
		InversePrimary: c["inverse_primary"], Shadow: c["shadow"], Scrim: c["scrim"],
	}
}

func paletteTheme(p accent.Palette, dark bool) *m3.Theme {
	var t *m3.Theme
	roles := p.Light
	if dark {
		t = m3.Dark()
		roles = p.Dark
		t.Name = "os-dark"
	} else {
		t = m3.Light()
		t.Name = "os-light"
	}
	t.Colors = paletteColors(roles)
	return t
}

func samePalette(a, b accent.Palette) bool {
	if a.Mode != b.Mode || len(a.Light) != len(b.Light) || len(a.Dark) != len(b.Dark) {
		return false
	}
	for k, v := range a.Light {
		if b.Light[k] != v {
			return false
		}
	}
	for k, v := range a.Dark {
		if b.Dark[k] != v {
			return false
		}
	}
	return true
}

type appearance struct {
	palette   accent.Palette
	paletteOK bool
	color     accent.Color
	colorOK   bool
}

func activeColor(p accent.Palette) accent.Color {
	roles := p.Dark
	if p.Mode == "light" {
		roles = p.Light
	}
	c := roles["primary"]
	return accent.Color{R: uint8(c >> 24), G: uint8(c >> 16), B: uint8(c >> 8)}
}

// readAppearance prefers DMS's full generated palette, then a single accent.
func readAppearance() appearance {
	if p, ok := accent.ReadPalette(); ok {
		return appearance{palette: p, paletteOK: true, color: activeColor(p), colorOK: true}
	}
	if c, err := accent.Read(); err == nil {
		return appearance{color: c, colorOK: true}
	}
	return appearance{}
}

func osThemeFor(p accent.Palette, paletteOK bool, c accent.Color, colorOK bool, dark bool) *m3.Theme {
	if paletteOK {
		return paletteTheme(p, dark)
	}
	if colorOK {
		return systemTheme(c, dark)
	}
	if dark {
		return m3.Dark()
	}
	return m3.Light()
}

func osThemeNow(dark bool) *Theme {
	s := readAppearance()
	return osThemeFor(s.palette, s.paletteOK, s.color, s.colorOK, dark)
}

func (a *App) defaultTheme(dark bool) *m3.Theme {
	if a.paletteOK || a.accentOK {
		return osThemeFor(a.palette, a.paletteOK, a.accentColor, a.accentOK, dark)
	}
	if dark {
		return m3.Dark()
	}
	return m3.Light()
}

// startSystemAccent reads the appearance once before the first frame and
// starts the watcher.
func (a *App) startSystemAccent() {
	if a == nil || a.accentRead {
		return
	}
	a.accentRead = true
	last := readAppearance()
	a.applyAppearance(last, false)
	stop := make(chan struct{})
	a.accentStop = stop
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		refresh := func() {
			cur := readAppearance()
			if !cur.colorOK && !cur.paletteOK {
				return
			}
			if sameAppearance(last, cur) {
				return
			}
			last = cur
			a.Post(func() { a.applyAppearance(cur, true) })
		}
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				refresh()
			case <-accent.PlatformChanged():
				refresh()
			}
		}
	}()
}

func sameAppearance(a, b appearance) bool {
	return a.paletteOK == b.paletteOK && a.colorOK == b.colorOK &&
		a.color == b.color && (!a.paletteOK || samePalette(a.palette, b.palette))
}

func (a *App) applyAppearance(s appearance, repaint bool) {
	if a.closed {
		return
	}
	a.eachApp(func(app *App) {
		app.palette, app.paletteOK = s.palette, s.paletteOK
		app.accentColor, app.accentOK = s.color, s.colorOK
		// Only OS-backed names are refreshed; custom seeds and M3 stay put.
		for name, dark := range map[string]bool{"os-light": false, "os-dark": true} {
			if _, ok := app.themes[name]; ok {
				app.themes[name] = osThemeFor(s.palette, s.paletteOK, s.color, s.colorOK, dark)
			}
		}
		if !repaint {
			return
		}
		app.markDirty(tree.DirtyPaint)
		if app.driver != nil {
			app.driver.wake()
		}
	})
}

// applySystemAccent is kept for callers and tests that only have a colour.
func (a *App) applySystemAccent(c accent.Color) {
	a.applyAppearance(appearance{color: c, colorOK: true}, true)
}

// SetPlatformAccent lets a native bridge hand the system accent to the UI.
func SetPlatformAccent(r, g, b int) { accent.SetPlatform(r, g, b) }
