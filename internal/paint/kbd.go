package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintKbd draws one keycap per `+`-separated key; known key names become
// their symbols instead of text.
func (l *List) paintKbd(c *tree.Component, r tree.Rect, clip tree.Rect) {
	keys := m3.KbdKeys(c.Keys.Get())
	k, _ := c.Node().(*tree.Kbd)
	if k != nil {
		if len(keys) == 0 {
			k.KeyRects = k.KeyRects[:0]
			k.HoverKey = -1
		} else if cap(k.KeyRects) >= len(keys) {
			k.KeyRects = k.KeyRects[:len(keys)]
		} else {
			k.KeyRects = make([]tree.Rect, len(keys))
		}
	}
	if len(keys) == 0 {
		return
	}
	col := l.Theme.Colors
	st := l.style("labelMedium")
	h := m3.KbdKeyHeight
	if r.H < h {
		h = r.H
	}
	y := r.Y + (r.H-h)/2
	x := r.X
	for i, key := range keys {
		if i > 0 {
			x += m3.KbdGap
		}
		glyph := m3.KbdGlyph(key)
		keyW := m3.KbdGlyphSize
		if glyph == "" {
			keyW = textWidth(l, key, st)
		}
		w := m3.KbdKeyWidth(keyW)
		box := tree.Rect{X: x, Y: y, W: w, H: h}
		if k != nil {
			k.KeyRects[i] = box
		}
		l.fillRect(box, col.SurfaceContainerHighest, m3.ShapeExtraSmall, col.OutlineVariant, 1, clip)
		switch {
		case glyph == "":
			l.textIn(key, st, col.OnSurface, box, AlignCenter, clip)
		case glyph == m3.KbdWindowsGlyph:
			l.paintKbdWindows(box, col.OnSurface, clip)
		default:
			l.iconIn(glyph, m3.KbdGlyphSize, col.OnSurface, box.X+box.W/2, box.Y+box.H/2, clip)
		}
		x += w
	}
	if k != nil && k.HoverKey >= 0 && k.HoverKey < len(keys) && m3.KbdGlyph(keys[k.HoverKey]) != "" {
		l.queueTooltipText(m3.KbdName(keys[k.HoverKey]), k.KeyRects[k.HoverKey], clip)
	}
}

// paintKbdWindows draws the four panes of the Windows key inside box.
func (l *List) paintKbdWindows(box tree.Rect, color uint32, clip tree.Rect) {
	const gap = 1.5
	pane := (m3.KbdGlyphSize - gap) / 2
	x := box.X + (box.W-m3.KbdGlyphSize)/2
	y := box.Y + (box.H-m3.KbdGlyphSize)/2
	l.fillRect(tree.Rect{X: x, Y: y, W: pane, H: pane}, color, 0.5, 0, 0, clip)
	l.fillRect(tree.Rect{X: x + pane + gap, Y: y, W: pane, H: pane}, color, 0.5, 0, 0, clip)
	l.fillRect(tree.Rect{X: x, Y: y + pane + gap, W: pane, H: pane}, color, 0.5, 0, 0, clip)
	l.fillRect(tree.Rect{X: x + pane + gap, Y: y + pane + gap, W: pane, H: pane}, color, 0.5, 0, 0, clip)
}
