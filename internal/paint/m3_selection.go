package paint

import (
	"math"
	"strconv"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func (l *List) paintCheckbox(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	box := minf(r.H, 18)
	if box <= 0 {
		box = 18
	}
	// The box hugs the leading edge; the label follows immediately.
	br := tree.Rect{X: r.X, Y: r.Y + (r.H-box)/2, W: box, H: box}
	if l.RTL {
		br.X = r.Right() - box
	}
	if c.Checked.Get() {
		bg := col.Primary
		mark := col.OnPrimary
		if c.Disabled.Get() {
			bg = withAlpha(bg, m3.DisabledContainerOpacity)
			mark = withAlpha(mark, m3.DisabledOpacity)
		}
		l.fillRect(br, bg, 2, 0, 0, clip)
		l.iconIn("check", box, mark, br.X+box/2, br.Y+box/2, clip)
	} else {
		border := col.OnSurfaceVariant
		if c.Disabled.Get() {
			border = withAlpha(border, m3.DisabledOpacity)
		}
		l.fillRect(br, 0, 2, border, 2, clip)
	}
	if c.Label.Get() != "" {
		box, align := tree.Rect{X: br.Right() + 12, Y: r.Y, W: r.Right() - br.Right() - 12, H: r.H}, AlignStart
		if l.RTL {
			box = tree.Rect{X: r.X, Y: r.Y, W: br.X - 12 - r.X, H: r.H}
			align = AlignEnd
		}
		l.textIn(c.Label.Get(), l.style("bodyLarge"), disabledAlpha(c, col.OnSurface), box, align, clip)
	}
}

func (l *List) paintRadio(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	size := minf(r.H, 20)
	if size <= 0 {
		size = 20
	}
	br := tree.Rect{X: r.X, Y: r.Y + (r.H-size)/2, W: size, H: size}
	if l.RTL {
		br.X = r.Right() - size
	}
	cx, cy := br.X+size/2, br.Y+size/2
	if c.Checked.Get() {
		l.Ops = append(l.Ops, Op{Kind: Fill, Shape: Circle, Rect: rectArr(br), Color: col.Primary, Clip: clipArr(clip)})
		dot := size * 0.5
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: Circle,
			Rect:  [4]float32{float32(cx - dot/2), float32(cy - dot/2), float32(dot), float32(dot)},
			Color: col.OnPrimary, Clip: clipArr(clip),
		})
	} else {
		l.fillRect(br, 0, size/2, col.OnSurfaceVariant, 2, clip)
	}
	if c.Label.Get() != "" {
		box, align := tree.Rect{X: br.Right() + 12, Y: r.Y, W: r.Right() - br.Right() - 12, H: r.H}, AlignStart
		if l.RTL {
			box = tree.Rect{X: r.X, Y: r.Y, W: br.X - 12 - r.X, H: r.H}
			align = AlignEnd
		}
		l.textIn(c.Label.Get(), l.style("bodyLarge"), disabledAlpha(c, col.OnSurface), box, align, clip)
	}
}

// thumbIconColor is the glyph on the thumb: Primary on the checked OnPrimary
// thumb, Surface (white in the light scheme) on the unchecked Outline thumb, so
// the glyph reads as a cut-out of the track at both ends.
func thumbIconColor(c *tree.Component, on bool, col m3.Colors) uint32 {
	if c.Disabled.Get() {
		return withAlpha(col.OnSurfaceVariant, m3.DisabledOpacity)
	}
	if on {
		return col.Primary
	}
	return col.Surface
}

func (l *List) paintSwitch(c *tree.Component, r tree.Rect, clip tree.Rect) {
	sw, _ := c.Node().(*tree.Switch)
	col := l.Theme.Colors
	// Track is 52x32, the whole row may be taller.
	trackW, trackH := 52.0, 32.0
	tr := tree.Rect{X: r.X, Y: r.Y + (r.H-trackH)/2, W: trackW, H: trackH}
	if l.RTL {
		tr.X = r.Right() - trackW
	}
	on := c.Checked.Get()
	// pos is where the handle is drawn: 0 off, 1 on, and anything between while
	// the ui layer is animating a toggle.
	pos := 0.0
	if on {
		pos = 1
	}
	if c.TogglePosed {
		pos = c.TogglePos
	}

	track := blend(col.SurfaceContainerHighest, col.Primary, pos)
	thumb := blend(col.Outline, col.OnPrimary, pos)
	if c.Disabled.Get() {
		track = withAlpha(track, m3.DisabledContainerOpacity)
		thumb = withAlpha(thumb, m3.DisabledOpacity)
	}
	l.fillRect(tr, track, trackH/2, 0, 0, clip)
	if pos < 1 && !c.Disabled.Get() {
		// The outline fades as the track fills in.
		l.fillRect(tr, 0, trackH/2, col.Outline, 2*(1-pos), clip)
	}

	// A glyph in the thumb needs room, so a switch with an icon keeps the
	// checked thumb size in both states and draws the icon at 16dp inside it.
	icon := c.Icon.Get()
	if pos >= 0.5 {
		if v := c.IconOn.Get(); v != "" {
			icon = v
		}
	} else if v := c.IconOff.Get(); v != "" {
		icon = v
	}
	hasGlyph := c.Icon.Get() != "" || c.IconOn.Get() != "" || c.IconOff.Get() != ""
	// The thumb grows from 16 to 24dp as it travels, with 8dp of inset when it
	// is small and 4dp when it is large; a glyph needs the large size in both
	// states. Since inset+thumbD/2 is 16 at either end, the centre only depends
	// on how far along the travel is.
	thumbD := 16 + 8*pos
	if hasGlyph {
		thumbD = 24
	}
	cx := tr.X + 16 + (trackW-32)*pos
	if l.RTL {
		cx = tr.Right() - 16 - (trackW-32)*pos
	}
	l.stateLayer(c, tr, trackH/2, thumb, clip)
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: Circle,
		Rect:  [4]float32{float32(cx - thumbD/2), float32(tr.Y + (trackH-thumbD)/2), float32(thumbD), float32(thumbD)},
		Color: thumb, Clip: clipArr(clip),
	})
	if icon != "" {
		// The glyph belongs to one side, so it fades out and back in as the
		// handle crosses the middle instead of swapping abruptly.
		alpha := 1.0
		if c.TogglePosed {
			alpha = math.Abs(2*pos - 1)
		}
		l.iconIn(icon, 16, withAlpha(thumbIconColor(c, on, col), alpha), cx, tr.Y+trackH/2, clip)
	}

	if c.Label.Get() != "" {
		labelColor := col.OnSurface
		if sw != nil && sw.LabelColor.Get() != 0 {
			labelColor = sw.LabelColor.Get()
		}
		box, align := tree.Rect{X: tr.Right() + 12, Y: r.Y, W: r.Right() - tr.Right() - 12, H: r.H}, AlignStart
		if l.RTL {
			box = tree.Rect{X: r.X, Y: r.Y, W: tr.X - 12 - r.X, H: r.H}
			align = AlignEnd
		}
		if sw != nil && sw.LabelText != nil {
			lt := sw.LabelText
			lt.Text.Set(c.Label.Get())
			lt.Color.Set(disabledAlpha(c, labelColor))
			l.paintText(lt, box, clip)
		} else {
			l.textIn(c.Label.Get(), l.style("bodyLarge"), disabledAlpha(c, labelColor), box, align, clip)
		}
	}
}

func (l *List) paintSlider(c *tree.Component, r tree.Rect, clip tree.Rect) {
	s, _ := c.Node().(*tree.Slider)
	vertical := s != nil && s.Orientation.Get() == "vertical"
	col := l.Theme.Colors
	const (
		inset       = 2.0 // half the handle, so the handle touches the bounds
		handleMain  = 4.0
		handleCross = 44.0
		gap         = 6.0
		stopSize    = 4.0
		iconPad     = 6.0
		iconMax     = 28.0
		thinTrack   = 16.0
		iconTrack   = 40.0
	)
	leading, trailing := c.Icon.Get(), c.Trailing.Get()
	hasIcon := leading != "" || trailing != ""
	cross, main := r.H, r.W
	if vertical {
		cross, main = r.W, r.H
	}
	if cross <= 0 || main <= 2*inset {
		return
	}
	trackCross := thinTrack
	if hasIcon {
		// The track grows only when there is a glyph to hold, so a slider
		// without icons keeps the M3 XS shape.
		trackCross = math.Min(iconTrack, cross)
	}
	trackMain := main - 2*inset
	var track tree.Rect
	if vertical {
		track = tree.Rect{X: r.X + (r.W-trackCross)/2, Y: r.Y + inset, W: trackCross, H: trackMain}
	} else {
		track = tree.Rect{X: r.X + inset, Y: r.Y + (r.H-trackCross)/2, W: trackMain, H: trackCross}
	}
	crossCenter := track.Y + track.H/2
	if vertical {
		crossCenter = track.X + track.W/2
	}
	// pos maps a distance from the leading end (left or bottom) to the screen.
	pos := func(p float64) float64 {
		if vertical {
			return track.Bottom() - p
		}
		if l.RTL {
			return track.Right() - p
		}
		return track.X + p
	}
	point := func(p float64) (float64, float64) {
		if vertical {
			return crossCenter, pos(p)
		}
		return pos(p), crossCenter
	}

	// The outer corners follow the track's shape. Without icons the track is a
	// capsule; with icons it keeps a small radius, or the design's own.
	outer := [4]float64{}
	if c.Base().RadiusSet() {
		outer = c.Base().Radii()
	} else if !hasIcon {
		rad := trackCross / 2
		outer = [4]float64{rad, rad, rad, rad}
	} else {
		rad := math.Min(8, trackCross/2)
		outer = [4]float64{rad, rad, rad, rad}
	}
	seam := [4]float64{2, 2, 2, 2}
	active := col.Primary
	inactive := col.SecondaryContainer
	handle := col.Primary
	stopColor := active
	if c.Disabled.Get() {
		active = withAlpha(col.OnSurface, m3.DisabledOpacity)
		inactive = withAlpha(col.OnSurface, m3.DisabledContainerOpacity)
		handle = withAlpha(col.OnSurface, m3.DisabledOpacity)
		stopColor = active
	}
	bar := func(lo, hi float64, color uint32) {
		if hi-lo <= 0 {
			return
		}
		radii := seam
		if lo <= 0.01 {
			if vertical {
				radii[2], radii[3] = outer[2], outer[3]
			} else {
				radii[0], radii[3] = outer[0], outer[3]
			}
		}
		if hi >= trackMain-0.01 {
			if vertical {
				radii[0], radii[1] = outer[0], outer[1]
			} else {
				radii[1], radii[2] = outer[1], outer[2]
			}
		}
		var box tree.Rect
		if vertical {
			box = tree.Rect{X: track.X, Y: pos(hi), W: track.W, H: pos(lo) - pos(hi)}
		} else {
			x0, x1 := pos(lo), pos(hi)
			if x0 > x1 {
				x0, x1 = x1, x0
			}
			box = tree.Rect{X: x0, Y: track.Y, W: x1 - x0, H: track.H}
		}
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect: rectArr(box), Radius: radiusArr(radii, box),
			Color: color, Clip: clipArr(clip),
		})
	}
	dot := func(leadingEnd bool) {
		p := trackCross / 2
		if !leadingEnd {
			p = trackMain - p
		}
		x, y := point(p)
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: Circle,
			Rect: [4]float32{
				float32(x - stopSize/2), float32(y - stopSize/2),
				stopSize, stopSize,
			},
			Color: stopColor, Clip: clipArr(clip),
		})
	}

	lo, hi := c.Min.Get(), c.Max.Get()
	fracOf := func(v float64) float64 {
		if hi <= lo {
			return 0
		}
		return clamp01((v - lo) / (hi - lo))
	}
	frac := fracOf(c.Value.Get())

	handleAt := func(p float64, grabbed bool) {
		if c.ReadOnly.Get() {
			return // a read-only slider shows the value, not a thumb to drag
		}
		thick := handleMain
		if c.Focused || (c.Pressed && grabbed) {
			thick = 2
		}
		x, y := point(p)
		var box tree.Rect
		if vertical {
			box = tree.Rect{X: x - handleCross/2, Y: y - thick/2, W: handleCross, H: thick}
		} else {
			box = tree.Rect{X: x - thick/2, Y: y - handleCross/2, W: thick, H: handleCross}
		}
		rad := float32(thick / 2)
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect: rectArr(box), Radius: [4]float32{rad, rad, rad, rad},
			Color: handle, Clip: clipArr(clip),
		})
	}
	pressed := func(i int) bool { return s != nil && s.Grab == i }
	// Every segment stops `gap` away from the handle edge, so the handle has
	// clear space around it. A read-only slider has no handle, so the track is
	// one continuous bar.
	edge := handleMain/2 + gap
	if c.ReadOnly.Get() {
		edge = 0
	}

	// aStart/aEnd are the active segment in main-axis distance. iLeftEnd and
	// iRightStart are the inactive segments at the two ends; the icons sit in
	// those caps until a thumb leaves too little room, then move into the fill.
	var aStart, aEnd, iLeftEnd, iRightStart float64
	tipP, tipV := math.NaN(), 0.0
	showTip := s != nil && s.ShowTooltip.Get() && !c.Disabled.Get() && !c.ReadOnly.Get() && (c.Hover || c.Pressed)

	switch variant(c, "standard") {
	case "range":
		if s == nil {
			return
		}
		loV, hiV := s.Range()
		a, b := fracOf(loV)*trackMain, fracOf(hiV)*trackMain
		iLeftEnd, iRightStart = a-edge, b+edge
		aStart, aEnd = a+edge, b-edge
		bar(0, a-edge, inactive)
		bar(a+edge, b-edge, active)
		bar(b+edge, trackMain, inactive)
		if leading == "" {
			dot(true)
		}
		if trailing == "" {
			dot(false)
		}
		handleAt(a, pressed(0))
		handleAt(b, pressed(1))
		if showTip {
			high := s.HoverGrab == 1
			if c.Pressed {
				high = s.Grab == 1
			}
			if high {
				tipP, tipV = b, hiV
			} else {
				tipP, tipV = a, loV
			}
		}

	case "centered":
		cf := 0.5
		if s != nil && !math.IsNaN(s.Center.Get()) {
			cf = fracOf(s.Center.Get())
		}
		cP, hP := cf*trackMain, frac*trackMain
		if hP > cP {
			iLeftEnd, iRightStart = cP, hP+edge
			aStart, aEnd = cP, hP-edge
			bar(0, cP, inactive)
			bar(aStart, aEnd, active)
			bar(hP+edge, trackMain, inactive)
		} else {
			iLeftEnd, iRightStart = hP-edge, cP
			aStart, aEnd = hP+edge, cP
			bar(0, hP-edge, inactive)
			bar(aStart, aEnd, active)
			bar(cP, trackMain, inactive)
		}
		if leading == "" {
			dot(true)
		}
		if trailing == "" {
			dot(false)
		}
		handleAt(hP, pressed(0))
		if showTip {
			tipP, tipV = hP, c.Value.Get()
		}

	default:
		hP := frac * trackMain
		iLeftEnd, iRightStart = 0, hP+edge
		aStart, aEnd = 0, hP-edge
		bar(0, aEnd, active)
		bar(hP+edge, trackMain, inactive)
		if trailing == "" {
			dot(false)
		}
		handleAt(hP, pressed(0))
		if showTip {
			tipP, tipV = hP, c.Value.Get()
		}
	}

	if hasIcon {
		size := math.Max(4, math.Min(iconMax, trackCross-2*iconPad))
		iconOnInactive := col.OnSecondaryContainer
		iconOnActive := col.OnPrimary
		if c.Disabled.Get() {
			iconOnInactive = withAlpha(col.OnSurface, m3.DisabledOpacity)
			iconOnActive = iconOnInactive
		}
		place := func(name string, leadingEnd bool) {
			if name == "" {
				return
			}
			var center float64
			if leadingEnd {
				if iLeftEnd >= size+2*iconPad {
					center = iconPad + size/2
				} else {
					center = aStart + iconPad + size/2
				}
			} else {
				if trackMain-iRightStart >= size+2*iconPad {
					center = trackMain - iconPad - size/2
				} else {
					center = aEnd - iconPad - size/2
				}
			}
			center = math.Max(size/2, math.Min(trackMain-size/2, center))
			// A moved icon is on the fill only when there is a fill under it;
			// at a standard slider's minimum the active interval is empty.
			onActive := aEnd > aStart && center >= aStart && center <= aEnd
			color := iconOnInactive
			if onActive {
				color = iconOnActive
			}
			x, y := point(center)
			if leadingEnd {
				l.leadingIconIn(name, size, color, x, y, clip)
			} else {
				l.trailingIconIn(name, size, color, x, y, clip)
			}
		}
		place(leading, true)
		place(trailing, false)
	}

	if showTip && !math.IsNaN(tipP) {
		x, y := point(tipP)
		l.paintSliderTooltip(x, y, vertical, tipV, clip)
	}
}

// paintSliderTooltip draws the M3 value indicator: a rounded bubble above a
// horizontal handle or beside a vertical one, kept inside the clip.
func (l *List) paintSliderTooltip(cx, cy float64, vertical bool, v float64, clip tree.Rect) {
	col := l.Theme.Colors
	st := l.style("labelLarge")
	const padX, h, gap, half = 12.0, 32.0, 6.0, 22.0
	txt := sliderValueText(v)
	w := math.Max(textWidth(l, txt, st)+padX*2, h)
	var box tree.Rect
	if vertical {
		box = tree.Rect{X: cx + half + gap, Y: cy - h/2, W: w, H: h}
		if box.Right() > clip.Right()-2 {
			box.X = cx - half - gap - w
		}
		if box.X < clip.X+2 {
			box.X = clip.X + 2
		}
		if box.Y < clip.Y+2 {
			box.Y = clip.Y + 2
		}
		if box.Bottom() > clip.Bottom()-2 {
			box.Y = clip.Bottom() - h - 2
		}
	} else {
		x := cx - w/2
		if lo := clip.X + 2; x < lo {
			x = lo
		}
		if hi := clip.X + clip.W - w - 2; x > hi && hi > clip.X {
			x = hi
		}
		box = tree.Rect{X: x, Y: cy - half - gap - h, W: w, H: h}
	}
	l.fillRect(box, col.InverseSurface, h/2, 0, 0, clip)
	l.textIn(txt, st, col.InverseOnSurface, box, AlignCenter, clip)
}

// sliderValueText shows a slider number without float noise: the shortest
// spelling, rounded to four decimals.
func sliderValueText(v float64) string {
	if v == 0 {
		v = 0 // -0 prints as "-0"
	}
	return strconv.FormatFloat(math.Round(v*1e4)/1e4, 'f', -1, 64)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
