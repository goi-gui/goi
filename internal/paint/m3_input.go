package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func (l *List) paintTextField(c *tree.Component, r tree.Rect, clip tree.Rect) {
	r = TextFieldBox(r, c.Supporting.Get() != "")
	col := l.Theme.Colors
	filled := variant(c, "filled") == "filled"
	fg := disabledAlpha(c, col.OnSurface)
	hint := disabledAlpha(c, col.OnSurfaceVariant)
	container := col.SurfaceContainerHighest
	border := col.Outline
	bw := 1.0
	// A field in its error state takes the error role for the outline and the
	// label; the message is the design's supporting text. A disabled field
	// keeps its disabled look, error or not.
	errState := c.Error.Get() && !c.Disabled.Get()
	if c.Disabled.Get() {
		container = withAlpha(container, m3.DisabledContainerOpacity)
		border = withAlpha(border, m3.DisabledContainerOpacity)
	}

	radii := componentRadii(c.Base(), m3.ShapeExtraSmall)
	// Label geometry: its travel also decides the notch in an outlined border.
	lead, trail := c.FieldGutters()
	_, isNumber := c.Node().(*tree.NumberField)
	leadSpace, trailSpace := 0.0, 0.0
	if lead {
		leadSpace = 40 // make room for the leading icon or slot
	}
	if trail {
		trailSpace = 40
	}
	stepSpace := 0.0
	if isNumber {
		stepSpace = tree.NumberStepperWidth
	}
	lx := r.X + 16 + leadSpace
	textW := r.W - 32 - leadSpace - trailSpace - stepSpace
	align := AlignStart
	if l.RTL {
		// The leading side is the right edge, so the trailing gutter, the
		// steppers and the caret all start from the left.
		lx = r.X + 16 + trailSpace + stepSpace
		align = AlignEnd
	}
	labelStyle := l.style("bodyLarge")
	smallStyle := l.style("bodySmall")
	label := c.Label.Get()
	placeholder := c.Placeholder.Get()
	float := 0.0
	if c.LabelPosed {
		float = clamp01(c.LabelFloat)
	} else if c.LabelFloats() {
		float = 1 // a still frame shows the resting state, not frame zero
	}
	floatStyle := labelStyle
	floatStyle.Size += (smallStyle.Size - labelStyle.Size) * float
	labelCenter := r.Y + r.H/2
	floatCenter := r.Y + 16
	if !filled {
		floatCenter = r.Y // the floated label sits on the outline
	}
	labelCenter += (floatCenter - labelCenter) * float
	// An outlined border is cut behind a floating label, so the line does not
	// run through the glyphs.
	gapStart, gapEnd := 0.0, 0.0
	// The notch opens as the label's box reaches the line, so the border is not
	// cut early while the label is still inside. The corners stay whole: a large
	// radius can reach past the label's 16dp inset.
	band := maxf(maxf(radii[0], radii[1]), maxf(radii[2], radii[3]))
	band = maxf(band, bw)
	if !filled && label != "" && labelCenter-10 <= r.Y+bw {
		labelW := textWidth(l, label, floatStyle) + 8
		if l.RTL {
			gapEnd = lx + textW + 4
			gapStart = gapEnd - labelW
		} else {
			gapStart = lx - 4
			gapEnd = gapStart + labelW
		}
		gapStart = maxf(gapStart, r.X+band)
		gapEnd = minf(gapEnd, r.Right()-band)
	}
	if !filled {
		// An outlined field is transparent until the design gives it a fill, so
		// its own container colour is no fallback.
		container = 0
	}
	fill, gradient := componentFill(c.Base(), container)
	border, bw = componentBorder(c.Base(), border, bw)
	if filled {
		l.fillShape(r, fill, gradient, radii, 0, 0, clip)
		// A design border is the field's outline, so the M3 indicator stays
		// away from it; paintComponentBorder draws that border above the text.
		if !c.Base().BorderSet() {
			if c.Base().RadiusSet() {
				// A rounded field keeps a focus cue with a border instead: a square
				// indicator would cut the corners it now has.
				bc, bwid := col.Outline, 1.0
				if c.Focused {
					bc, bwid = col.Primary, 2
				}
				if errState {
					bc = col.Error
					if c.Focused {
						bwid = 2
					}
				}
				if c.Disabled.Get() {
					bc = withAlpha(bc, m3.DisabledContainerOpacity)
				}
				l.fillShape(r, 0, nil, radii, bc, bwid, clip)
			} else {
				// Active indicator along the bottom.
				ind := col.OnSurfaceVariant
				th := 1.0
				if c.Focused {
					ind, th = col.Primary, 2.0
				}
				if errState {
					ind = col.Error
					if c.Focused {
						th = 2.0
					}
				}
				l.Ops = append(l.Ops, Op{
					Kind: Fill, Shape: RoundedRect,
					Rect:  [4]float32{float32(r.X), float32(r.Bottom() - th), float32(r.W), float32(th)},
					Color: ind, Clip: clipArr(clip),
				})
			}
		}
	} else {
		if c.Focused && !c.Base().BorderSet() {
			border, bw = col.Primary, 2
		}
		if errState && !c.Base().BorderSet() {
			border = col.Error
		}
		if gapEnd > gapStart {
			l.notchedOutline(r, fill, gradient, radii, border, bw, gapStart, gapEnd, clip)
		} else {
			l.fillShape(r, fill, gradient, radii, border, bw, clip)
		}
	}
	if v := componentColor(c); v != 0 {
		fg = v
		hint = withAlpha(v, 0.7)
	}

	// A hidden field paints dots in place of the value, and the caret and the
	// selection follow them, so every width below is measured on the dots.
	obscure := c.Obscured()
	value := tree.FieldText(c.Text.Get(), obscure)
	hasValue := c.Text.Get() != "" || c.Preedit != "" || c.Focused

	// The value scrolls instead of running past the field edge: shift it left
	// just enough for the caret to stay visible, and keep every value glyph
	// inside the text box.
	c.TextScroll = 0
	if c.Focused && !l.RTL {
		c.TextScroll = textShift(fieldCaretX(l, c, labelStyle), textW)
	}
	shift := c.TextScroll
	lineW := textWidth(l, value, labelStyle)
	lineLeft := lx - shift
	if l.RTL {
		lineLeft = lx + textW - lineW
	}
	textClip := intersect(clip, tree.Rect{X: lx, Y: r.Y, W: textW, H: r.H})
	// A filled field keeps its value under the label band. An outlined label
	// lives on the border instead, so its value takes the middle of the box;
	// a field with no label has no band to sit under either.
	valueTop, valueH := r.Y+22.0, 26.0
	if !filled || label == "" {
		valueTop = r.Y + maxf((r.H-valueH)/2, 0)
	}

	// Selection sits under the value, in the same box as the caret. Each bidi
	// run contributes its own visual span, in either window direction.
	if c.Focused {
		if a, b, ok := c.Selection(); ok {
			a = tree.FieldIndex(c.Text.Get(), a, obscure)
			b = tree.FieldIndex(c.Text.Get(), b, obscure)
			for _, span := range textSelectionSpans(l, value, a, b, labelStyle) {
				x0, x1 := lineLeft+span[0], lineLeft+span[1]
				if x1-x0 <= 0 {
					continue
				}
				l.Ops = append(l.Ops, Op{
					Kind: Fill, Shape: RoundedRect,
					Rect:   [4]float32{float32(x0), float32(valueTop + 4), float32(x1 - x0), 20},
					Radius: [4]float32{2, 2, 2, 2},
					Color:  withAlpha(col.Primary, m3.SelectionOpacity),
					Clip:   clipArr(textClip),
				})
			}
		}
	}

	if hasValue {
		l.textIn(value, labelStyle, fg,
			tree.Rect{X: lx - shift, Y: valueTop, W: textW + shift, H: valueH}, align, textClip)
		// IME composition: inserted at the caret, underlined so it reads as
		// provisional. The caret then sits inside it, not after it.
		if c.Preedit != "" {
			px := lineLeft + fieldBaseCaretX(l, c, labelStyle)
			l.preedit(tree.FieldText(c.Preedit, obscure), px, valueTop, labelStyle, fg, valueTop+22, textClip)
		}
	} else if placeholder != "" {
		l.textIn(placeholder, labelStyle, hint,
			tree.Rect{X: lx, Y: valueTop, W: textW, H: valueH}, align, textClip)
	}
	if label != "" {
		labelTint := hint
		if errState {
			labelTint = col.Error
		}
		l.textIn(label, floatStyle, labelTint,
			tree.Rect{X: lx, Y: labelCenter - 10, W: textW, H: 20}, align, clip)
	}

	if nf, ok := c.Node().(*tree.NumberField); ok {
		l.paintNumberSteppers(c, nf, r, clip)
	}

	leadingColor, trailingColor := hint, hint
	if errState {
		leadingColor, trailingColor = col.Error, col.Error
	}
	leadingSize, trailingSize := 24.0, 24.0
	if tf := tree.AsTextField(c.Node()); tf != nil {
		if v := tf.LeadingIconColor.Get(); v != 0 {
			leadingColor = disabledAlpha(c, v)
		}
		if v := tf.TrailingIconColor.Get(); v != 0 {
			trailingColor = disabledAlpha(c, v)
		}
		leadW, leadH := tf.LeadingIconSize.Get(), tf.LeadingIconSize.Get()
		if leadW <= 0 {
			leadW, leadH = 24, 24
		}
		if v := tf.LeadingIconWidth.Get(); v > 0 {
			leadW = v
		}
		if v := tf.LeadingIconHeight.Get(); v > 0 {
			leadH = v
		}
		leadingSize = math.Min(leadW, leadH)
		trailW, trailH := tf.TrailingIconSize.Get(), tf.TrailingIconSize.Get()
		if trailW <= 0 {
			trailW, trailH = 24, 24
		}
		if v := tf.TrailingIconWidth.Get(); v > 0 {
			trailW = v
		}
		if v := tf.TrailingIconHeight.Get(); v > 0 {
			trailH = v
		}
		trailingSize = math.Min(trailW, trailH)
	}
	if c.Icon.Get() != "" {
		cx := r.X + 28
		if l.RTL {
			cx = r.Right() - 28
		}
		l.leadingIconIn(c.Icon.Get(), leadingSize, leadingColor, cx, r.Y+r.H/2, clip)
	}
	if c.Trailing.Get() != "" {
		cx := r.Right() - 28
		if l.RTL {
			cx = r.X + 28
		}
		l.trailingIconIn(c.Trailing.Get(), trailingSize, trailingColor, cx, r.Y+r.H/2, clip)
	}

	// Caret.
	if c.Focused && c.CaretBlink {
		caretX := lineLeft + fieldCaretX(l, c, labelStyle)
		caretTop := valueTop + 4
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect:  [4]float32{float32(caretX), float32(caretTop), 2, 20},
			Color: col.Primary, Clip: clipArr(clip),
		})
	}
	supportTint := hint
	if errState {
		supportTint = col.Error
	}
	if c.Supporting.Get() != "" {
		supportAlign := AlignStart
		if l.RTL {
			supportAlign = AlignEnd
		}
		l.textIn(c.Supporting.Get(), l.style("bodySmall"), supportTint,
			tree.Rect{X: r.X + 16, Y: r.Bottom() + 4, W: r.W - 32, H: 16}, supportAlign, clip)
	}
}

// swapAlign mirrors a logical start or end, and leaves a centred line alone.
func swapAlign(a Align) Align {
	switch a {
	case AlignStart:
		return AlignEnd
	case AlignEnd:
		return AlignStart
	}
	return a
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (l *List) paintSearchBar(c *tree.Component, r tree.Rect, clip tree.Rect) {
	col := l.Theme.Colors
	radius := radiusFor(m3.ShapeFull, r)
	container := col.SurfaceContainerHigh
	if c.Disabled.Get() {
		// A disabled search bar keeps its shape but loses the raised surface,
		// like a disabled field: onSurface at 12%, no shadow.
		container = withAlpha(col.OnSurface, m3.DisabledContainerOpacity)
	} else {
		l.shadow(r, radius, m3.Elevation3)
	}
	l.fillRect(r, container, radius, 0, 0, clip)
	fg := disabledAlpha(c, col.OnSurface)
	hint := disabledAlpha(c, col.OnSurfaceVariant)
	// A leading body replaces the search glyph; the text still starts at the
	// same 52dp so the query does not jump when the slot appears.
	if sb, _ := c.Node().(*tree.SearchBar); sb == nil || sb.LeadingNode == nil {
		cx := r.X + 28
		if l.RTL {
			cx = r.Right() - 28
		}
		l.iconIn("search", 24, hint, cx, r.Y+r.H/2, clip)
	}
	start := r.X + 52
	align := AlignStart
	if l.RTL {
		align = AlignEnd
	}
	style := l.style("bodyLarge")
	// Same caret-follow scroll as a text field, so a long query does not run
	// under the trailing icon. A right-aligned query needs none of it.
	c.TextScroll = 0
	if c.Focused && !l.RTL {
		c.TextScroll = textShift(fieldCaretX(l, c, style), r.W-104)
	}
	shift := c.TextScroll
	// Glyphs stay inside the fixed text box; only the text itself moves, so a
	// long query slides under the leading icon instead of over it.
	textBox := tree.Rect{X: r.X + 52, Y: r.Y, W: r.W - 104, H: r.H}
	textClip := intersect(clip, textBox)
	start -= shift
	line := tree.Rect{X: start, Y: r.Y + r.H/2 - 10, W: r.W - 104 + shift, H: 20}
	queryW := textWidth(l, c.Text.Get(), style)
	lineLeft := start
	if l.RTL {
		lineLeft = start + (r.W - 104) - queryW
	}

	// Selection sits under the value, in the same line box as the caret.
	if c.Focused {
		if a, b, ok := c.Selection(); ok {
			for _, span := range textSelectionSpans(l, c.Text.Get(), a, b, style) {
				x0, x1 := lineLeft+span[0], lineLeft+span[1]
				if x1-x0 <= 0 {
					continue
				}
				l.Ops = append(l.Ops, Op{
					Kind: Fill, Shape: RoundedRect,
					Rect:   [4]float32{float32(x0), float32(line.Y), float32(x1 - x0), 20},
					Radius: [4]float32{2, 2, 2, 2},
					Color:  withAlpha(col.Primary, m3.SelectionOpacity),
					Clip:   clipArr(textClip),
				})
			}
		}
	}

	text := c.Text.Get()
	if text == "" {
		text = c.Placeholder.Get()
		if text == "" {
			text = c.Label.Get()
		}
		l.textIn(text, style, hint,
			tree.Rect{X: start, Y: r.Y, W: r.W - 104 + shift, H: r.H}, align, textClip)
	} else {
		l.textIn(text, style, fg,
			tree.Rect{X: start, Y: r.Y, W: r.W - 104 + shift, H: r.H}, align, textClip)
	}
	if c.Preedit != "" && c.Focused {
		px := lineLeft + fieldBaseCaretX(l, c, style)
		l.preedit(c.Preedit, px, line.Y, style, fg, line.Y+22, textClip)
	}
	// Caret, so typing into the bar is visible. Search has no label band, so the
	// caret uses the full line height.
	if c.Focused && c.CaretBlink {
		x := lineLeft + fieldCaretX(l, c, style)
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect:  [4]float32{float32(x), float32(line.Y), 2, 20},
			Color: col.Primary, Clip: clipArr(clip),
		})
	}
	if c.Trailing.Get() != "" {
		cx := r.Right() - 28
		if l.RTL {
			cx = r.X + 28
		}
		l.trailingIconIn(c.Trailing.Get(), 24, hint, cx, r.Y+r.H/2, clip)
	}
}

// paintTooltip draws the hint above the child the tooltip wraps, on hover. It
// is the only component whose box is its content: the bubble floats outside it,
// so hovering the child is what brings it out and the layout never reserves
// room for text that is not there.
func (l *List) paintTooltip(c *tree.Component, r tree.Rect, clip tree.Rect) {
	if !c.Hover || c.Text.Get() == "" {
		return
	}
	col := l.Theme.Colors
	st := l.style("bodySmall")
	const padX, gap, h = 8.0, 6.0, 24.0
	w := textWidth(l, c.Text.Get(), st) + padX*2
	x := r.X + r.W/2 - w/2
	// A bubble that would leave the window slides back in, so a tooltip on a
	// control near the edge stays readable instead of being half cut off.
	if min := clip.X + 2; x < min {
		x = min
	}
	if max := clip.X + clip.W - w - 2; x > max && max > clip.X {
		x = max
	}
	y := r.Y - h - gap
	if y < clip.Y+2 {
		y = r.Y + r.H + gap
	}
	box := tree.Rect{X: x, Y: y, W: w, H: h}
	l.fillRect(box, col.InverseSurface, radiusFor(m3.ShapeExtraSmall, box), 0, 0, clip)
	l.textIn(c.Text.Get(), st, col.InverseOnSurface, box, AlignCenter, clip)
}
