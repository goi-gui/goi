package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintSelect draws the field and, while it is open, the option list. The list
// is not a node: the select owns it, the way a popover owns its panel, so paint
// and input share the geometry in tree.Select.Panel.
func (l *List) paintSelect(c *tree.Component, r tree.Rect, clip tree.Rect) {
	s, ok := c.Node().(*tree.Select)
	if !ok {
		return
	}
	col := l.Theme.Colors
	field := TextFieldBox(r, c.Supporting.Get() != "")
	filled := variant(c, "filled") == "filled"
	fg := disabledAlpha(c, col.OnSurface)
	hint := disabledAlpha(c, col.OnSurfaceVariant)
	container := col.SurfaceContainerHighest
	border := col.Outline
	bw := 1.0
	errState := c.Error.Get() && !c.Disabled.Get()
	if c.Disabled.Get() {
		container = withAlpha(container, m3.DisabledContainerOpacity)
		border = withAlpha(border, m3.DisabledContainerOpacity)
	}

	radii := componentRadii(c.Base(), m3.ShapeExtraSmall)
	lead, _ := c.FieldGutters()
	leadSpace, trailSpace := 0.0, 40.0 // the arrow keeps its end
	if lead {
		leadSpace = 40
	}
	lx := field.X + 16 + leadSpace
	textW := field.W - 32 - leadSpace - trailSpace
	align := AlignStart
	if l.RTL {
		// The leading icon takes the right edge and the arrow the left.
		lx = field.X + 16 + trailSpace
		align = AlignEnd
	}

	// The label floats when there is a choice or the list is open, and rests
	// inside an empty field otherwise, the way a placeholder does.
	label := c.Label.Get()
	placeholder := c.Placeholder.Get()
	selected := s.Selected()
	float := 0.0
	if selected != "" || s.Shown.Get() || placeholder != "" {
		float = 1
	}
	labelStyle := l.style("bodyLarge")
	smallStyle := l.style("bodySmall")
	floatStyle := labelStyle
	floatStyle.Size += (smallStyle.Size - labelStyle.Size) * float
	labelCenter := field.Y + field.H/2
	floatCenter := field.Y + 16
	if !filled {
		floatCenter = field.Y
	}
	labelCenter += (floatCenter - labelCenter) * float

	gapStart, gapEnd := 0.0, 0.0
	band := maxf(maxf(radii[0], radii[1]), maxf(radii[2], radii[3]))
	band = maxf(band, bw)
	if !filled && label != "" && labelCenter-10 <= field.Y+bw {
		labelW := textWidth(l, label, floatStyle) + 8
		if l.RTL {
			gapEnd = field.Right() - 16 - leadSpace + 4
			gapStart = gapEnd - labelW
		} else {
			gapStart = lx - 4
			gapEnd = gapStart + labelW
		}
		gapStart = maxf(gapStart, field.X+band)
		gapEnd = minf(gapEnd, field.Right()-band)
	}

	if filled {
		fill, gradient := componentFill(c.Base(), container)
		l.fillShape(field, fill, gradient, radii, 0, 0, clip)
		if !c.Base().BorderSet() {
			ind := col.OnSurfaceVariant
			th := 1.0
			if c.Focused || s.Shown.Get() {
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
				Rect:  [4]float32{float32(field.X), float32(field.Bottom() - th), float32(field.W), float32(th)},
				Color: ind, Clip: clipArr(clip),
			})
		}
	} else {
		if c.Focused || s.Shown.Get() {
			border, bw = col.Primary, 2
		}
		if errState && !c.Base().BorderSet() {
			border = col.Error
		}
		if gapEnd > gapStart {
			l.notchedOutline(field, 0, nil, radii, border, bw, gapStart, gapEnd, clip)
		} else {
			l.fillShape(field, 0, nil, radii, border, bw, clip)
		}
	}

	l.stateLayer(c, field, radii[0], col.OnSurface, clip)

	// A searchable field shows what has been typed while its list is open, and
	// the chosen value otherwise.
	searchable := s.Searchable.Get()
	query := s.Query()
	value := selected
	if searchable && (query != "" || (s.Shown.Get() && c.Focused)) {
		value = query
	}
	// The typed text stays separate from the placeholder the empty box shows,
	// so the caret and the composition measure the text, not the hint.
	text := value
	valueColor := fg
	if value == "" {
		value = placeholder
		valueColor = hint
	}
	valueTop, valueH := field.Y+22.0, 26.0
	if !filled || label == "" {
		valueTop = field.Y + maxf((field.H-valueH)/2, 0)
	}
	textClip := clip
	shift := 0.0
	if searchable {
		// The value scrolls so the caret stays inside the box, the same way a
		// text field does.
		c.TextScroll = 0
		if c.Focused && !l.RTL {
			c.TextScroll = textShift(fieldCaretX(l, c, labelStyle), textW)
		}
		shift = c.TextScroll
		textClip = intersect(clip, tree.Rect{X: lx, Y: valueTop, W: textW, H: valueH})
		if s.Shown.Get() && c.Focused {
			if a, b, ok := c.Selection(); ok {
				x0 := lx - shift + textWidth(l, text[:a], labelStyle)
				x1 := lx - shift + textWidth(l, text[:b], labelStyle)
				if l.RTL {
					x0 = lx + fieldValueCaret(l, c, labelStyle, textW, a)
					x1 = lx + fieldValueCaret(l, c, labelStyle, textW, b)
					if x0 > x1 {
						x0, x1 = x1, x0
					}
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
	if value != "" {
		l.textIn(value, labelStyle, valueColor,
			tree.Rect{X: lx - shift, Y: valueTop, W: textW + shift, H: valueH}, align, textClip)
	}
	if searchable && c.Preedit != "" && s.Shown.Get() {
		n := tree.FieldIndex(c.Text.Get(), minInt(c.Caret, len(c.Text.Get())), false)
		px := lx - shift + textWidth(l, text[:minInt(n, len(text))], labelStyle)
		l.preedit(c.Preedit, px, valueTop, labelStyle, fg, valueTop+22, textClip)
	}
	if searchable && s.Shown.Get() && c.Focused && c.CaretBlink {
		caretX := lx - shift + fieldCaretX(l, c, labelStyle)
		if l.RTL {
			caretX = lx + fieldValueCaret(l, c, labelStyle, textW,
				tree.FieldIndex(c.Text.Get(), minInt(c.Caret, len(c.Text.Get())), false))
		}
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect:  [4]float32{float32(caretX), float32(valueTop + 4), 2, 20},
			Color: col.Primary, Clip: clipArr(clip),
		})
	}
	if label != "" {
		labelTint := hint
		if errState {
			labelTint = col.Error
		}
		l.textIn(label, floatStyle, labelTint,
			tree.Rect{X: lx, Y: labelCenter - 10, W: textW, H: 20}, align, clip)
	}

	iconColor := hint
	if errState {
		iconColor = col.Error
	}
	if c.Icon.Get() != "" {
		cx := field.X + 28
		if l.RTL {
			cx = field.Right() - 28
		}
		l.leadingIconIn(c.Icon.Get(), 24, iconColor, cx, field.Y+field.H/2, clip)
	}
	arrow := "arrow_drop_down"
	if s.Shown.Get() {
		arrow = "arrow_drop_up"
	}
	acx := field.Right() - 28
	if l.RTL {
		acx = field.X + 28
	}
	l.trailingIconIn(arrow, 24, iconColor, acx, field.Y+field.H/2, clip)

	if c.Supporting.Get() != "" {
		supportTint := hint
		if errState {
			supportTint = col.Error
		}
		l.textIn(c.Supporting.Get(), l.style("bodySmall"), supportTint,
			tree.Rect{X: field.X + 16, Y: field.Bottom() + 4, W: field.W, H: 16}, AlignStart, clip)
	}

	// The open list.
	panel, rows := s.Panel(field, l.window)
	if !s.Shown.Get() || rows == 0 {
		s.PanelRect = tree.Rect{}
		s.VisibleRows = 0
		return
	}
	s.PanelRect = panel
	s.VisibleRows = rows
	l.shadow(panel, m3.ShapeExtraSmall, m3.Elevation3)
	l.fillRect(panel, col.SurfaceContainer, m3.ShapeExtraSmall, 0, 0, clip)
	selectedIndex := int(s.SelectedIndex.Get())
	multiple := s.Multiple.Get()
	active := s.ActiveOption()
	var chosen map[int]bool
	if multiple {
		chosen = make(map[int]bool, len(s.Indices.Get()))
		for _, idx := range s.SelectedIndices() {
			chosen[idx] = true
		}
	}
	list := s.Matches()
	for i := 0; i < rows; i++ {
		pos := s.Scroll + i
		if pos < 0 || pos >= len(list) {
			continue
		}
		idx := list[pos]
		row := tree.Rect{
			X: panel.X,
			Y: panel.Y + tree.SelectPanelPad + float64(i)*tree.SelectRowHeight,
			W: panel.W,
			H: tree.SelectRowHeight,
		}
		// A picked single row stays tinted; with several the tint marks the
		// row the keyboard is on.
		if (!multiple && idx == selectedIndex) || (idx == active && c.Focused) {
			l.fillRect(row, col.SurfaceContainerHighest, 0, 0, 0, clip)
		}
		rowX, rowW, rowAlign := row.X+16, row.W-56, AlignStart
		if multiple {
			// The checkbox takes the leading edge and the label follows it.
			rowW = row.W - 62
			box := 18.0
			bx := row.X + 16
			if l.RTL {
				bx = row.Right() - 16 - box
			}
			br := tree.Rect{X: bx, Y: row.Y + (row.H-box)/2, W: box, H: box}
			if chosen[idx] {
				l.fillRect(br, col.Primary, 2, 0, 0, clip)
				l.iconIn("check", box, col.OnPrimary, br.X+box/2, br.Y+box/2, clip)
			} else {
				l.fillRect(br, 0, 2, col.OnSurfaceVariant, 2, clip)
			}
			rowX += 30
		}
		if l.RTL {
			if multiple {
				rowX, rowW = row.X+16, row.W-62
			} else {
				rowX, rowW = row.X+56, row.W-72
			}
			rowAlign = AlignEnd
		}
		l.textIn(s.Options.Get()[idx], l.style("labelLarge"), disabledAlpha(c, col.OnSurface),
			tree.Rect{X: rowX, Y: row.Y, W: rowW, H: row.H}, rowAlign, clip)
		if !multiple && idx == selectedIndex {
			cx := row.Right() - 24
			if l.RTL {
				cx = row.X + 24
			}
			l.trailingIconIn("check", 20, col.Primary, cx, row.Y+row.H/2, clip)
		}
	}
}
