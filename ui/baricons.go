package ui

import (
	"math"
	"time"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/platform"
)

// barIconInterval is how often the automatic icon colour is re-read. A phone
// repaints on every scroll step, and following each one would flicker the icons
// under a picture that moves.
const barIconInterval = 150 * time.Millisecond

// The band where both choices read well: below it the backdrop is dark and light
// icons win, above it the icons go dark, and in between the previous choice is
// kept.
const (
	barDarkBelow   = 0.45
	barLightAbove  = 0.55
	barIconsUnread = -1
)

// updateBarIcons picks the status and navigation bar icon colour for the frame
// that is about to be drawn: the colour behind each bar decides, unless the
// design named one with `barIcons`. It runs after the display list is built and
// before the frame is drawn, so the decision matches the pixels that land.
func (d *gpuDriver) updateBarIcons(w, h float64) {
	root := d.app.win.tree.Root
	if root == nil {
		return
	}
	_, top, _, bottom := root.Insets()
	if top <= 0 && bottom <= 0 {
		// No system bars over this window, so there is nothing to choose.
		return
	}

	var lightStatus, lightNav bool
	switch mode := root.BarIcons.Get(); mode {
	case "light":
		lightStatus, lightNav = true, true
	case "dark":
		lightStatus, lightNav = false, false
	default:
		now := time.Now()
		if !d.barIconsAt.IsZero() && now.Sub(d.barIconsAt) < barIconInterval {
			return
		}
		d.barIconsAt = now
		dark := d.app.win.tree.Dark()
		lightStatus = d.barIconsLight(0, top, d.barStatusLight, dark)
		lightNav = d.barIconsLight(h-bottom, h, d.barNavLight, dark)
	}
	d.barStatusLight = barIconsFlag(lightStatus)
	d.barNavLight = barIconsFlag(lightNav)
	platform.SetBarIconStyle(lightStatus, lightNav)
}

// barIconsLight decides one bar: light icons over a dark backdrop. A band with
// nothing drawn shows the scheme's surface, which is what `themeDark` says.
func (d *gpuDriver) barIconsLight(y0, y1 float64, prev int, themeDark bool) bool {
	if y1 <= y0 {
		return themeDark
	}
	r, g, b, ok := paint.Strip(&d.list, y0, y1)
	if !ok {
		return themeDark
	}
	l := relativeLuminance(r, g, b)
	switch {
	case l <= barDarkBelow:
		return true
	case l >= barLightAbove:
		return false
	}
	if prev == barIconsUnread {
		return l < (barDarkBelow+barLightAbove)/2
	}
	return prev == 1
}

func barIconsFlag(light bool) int {
	if light {
		return 1
	}
	return 0
}

// relativeLuminance is WCAG's: the sRGB channels are linearised first, because a
// mid grey looks much darker than its byte value suggests.
func relativeLuminance(r, g, b float64) float64 {
	lin := func(c float64) float64 {
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}
