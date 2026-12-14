package ui

import (
	"reflect"
	"time"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// displayTheme resolves the window's scheme and blends from the previous one
// while the crossfade transition runs. Role colours are resolved with the blend and the
// painter gets it as its scheme, so the whole window moves together.
func (a *App) displayTheme(w *Window) *m3.Theme {
	target := themeFor(w)
	if a.themeTo == nil {
		a.themeFrom, a.themeTo, a.themeDisplay = target, target, target
		return target
	}
	// Compare the scheme values, not the name or pointer: DefineTheme may
	// replace a seed under the same name, and built-in schemes may be fresh
	// values on each call in a headless test.
	if *target != *a.themeTo {
		tt := tree.ThemeTransition{}
		if w != nil && w.tree != nil && w.tree.Root != nil {
			tt = w.tree.Root.ThemeTransition.Get()
		}
		from := a.themeDisplay
		if from == nil {
			from = a.themeTo
		}
		a.themeFrom, a.themeTo = from, target
		if a.reducedMotion {
			a.themeFading, a.themeWipe, a.themeDisplay = false, false, target
			return target
		}
		switch {
		case tt.Name == "crossfade" && tt.Dur > 0:
			a.themeStart, a.themeDur, a.themeFading = time.Now(), tt.Dur, true
			a.themeWipe = false
			a.themeDisplay = blendTheme(from, target, 0)
			a.needsFrame = true
			return a.themeDisplay
		case tt.Name == "wipe" && tt.Dur > 0:
			a.themeStart, a.themeDur = time.Now(), tt.Dur
			a.themeFading, a.themeWipe, a.themeWipeP = false, true, 0
			a.themeDisplay = target
			a.needsFrame = true
			return target
		}
		a.themeFading, a.themeWipe, a.themeDisplay = false, false, target
		return target
	}
	if a.themeWipe {
		p := float64(time.Since(a.themeStart)) / float64(a.themeDur)
		if p >= 1 {
			a.themeWipe, a.themeDisplay = false, a.themeTo
			a.needsFrame = true
			return a.themeTo
		}
		a.themeWipeP = p
		a.needsFrame = true
		return a.themeDisplay
	}
	if !a.themeFading {
		return a.themeDisplay
	}
	p := float64(time.Since(a.themeStart)) / float64(a.themeDur)
	if p >= 1 {
		a.themeFading, a.themeDisplay = false, a.themeTo
		a.needsFrame = true
		return a.themeTo
	}
	a.themeDisplay = blendTheme(a.themeFrom, a.themeTo, p)
	// A design with no role colours still needs frames while the scheme fades.
	a.needsFrame = true
	return a.themeDisplay
}

// blendTheme mixes every colour role between two schemes. The type scale and
// the mood follow the target, so text metrics and conditionals do not wobble
// during the fade.
func blendTheme(from, to *m3.Theme, p float64) *m3.Theme {
	if from == nil || to == nil || p <= 0 {
		return from
	}
	if p >= 1 {
		return to
	}
	out := *to
	va, vb := reflect.ValueOf(from.Colors), reflect.ValueOf(to.Colors)
	vo := reflect.ValueOf(&out.Colors).Elem()
	for i := 0; i < va.NumField(); i++ {
		x, y := uint32(va.Field(i).Uint()), uint32(vb.Field(i).Uint())
		vo.Field(i).SetUint(uint64(blendColor(x, y, p)))
	}
	return &out
}

// blendColor mixes two 0xRRGGBBAA roles channel by channel. The alpha is kept
// exact at the ends, so a fully transparent role stays transparent.
func blendColor(a, b uint32, p float64) uint32 {
	mix := func(x, y uint32) uint32 {
		return uint32(float64(x) + (float64(y)-float64(x))*p + 0.5)
	}
	return mix((a>>24)&0xFF, (b>>24)&0xFF)<<24 |
		mix((a>>16)&0xFF, (b>>16)&0xFF)<<16 |
		mix((a>>8)&0xFF, (b>>8)&0xFF)<<8 |
		mix(a&0xFF, b&0xFF)
}
