package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintTransferList draws the dual-list selector: two rounded panes with their
// headers and rows, and the two arrow buttons between them. The source pane is
// on the leading side; RTL mirrors the panes, the row arrow icons and the text
// alignment together.
func (l *List) paintTransferList(c *tree.Component, r tree.Rect, clip tree.Rect) {
	tl, ok := c.Node().(*tree.TransferList)
	if !ok {
		return
	}
	col := l.Theme.Colors
	lay := tree.TransferLayoutOf(r, l.RTL)
	disabled := c.Disabled.Get()
	alpha := 1.0
	if disabled {
		alpha = m3.DisabledOpacity
	}
	tint := func(v uint32) uint32 {
		if disabled {
			return withAlpha(v, alpha)
		}
		return v
	}
	headerStyle := l.style("titleSmall")
	rowStyle := l.style("bodyMedium")
	align := AlignStart
	if l.RTL {
		align = AlignEnd
	}
	options := tl.Options.Get()

	drawPane := func(pane, body tree.Rect, title string, count int, itemAt func(int) int, cursor, scroll int, paneIndex int) {
		if pane.W <= 0 || pane.H <= 0 {
			return
		}
		border := tint(col.OutlineVariant)
		borderW := 1.0
		if c.Focused && tl.ActivePane == paneIndex {
			border = col.Primary
			borderW = 2
		}
		l.fillRect(pane, col.SurfaceContainerLow, 12, border, borderW, clip)
		headerH := tree.TransferHeader
		if headerH > pane.H {
			headerH = pane.H
		}
		if title != "" {
			headerBox := tree.Rect{X: pane.X + 12, Y: pane.Y, W: pane.W - 24, H: headerH}
			if headerBox.W > 0 {
				l.textIn(l.ellipsize(title, headerBox.W, headerStyle), headerStyle,
					tint(col.OnSurfaceVariant), headerBox, align, clip)
			}
		}
		if pane.H > tree.TransferHeader {
			divider := tree.Rect{X: pane.X + 1, Y: pane.Y + tree.TransferHeader - 1, W: pane.W - 2, H: 1}
			if divider.W > 0 {
				l.fillRect(divider, tint(col.OutlineVariant), 0, 0, 0, clip)
			}
		}
		if body.W <= 0 || body.H <= 0 {
			return
		}
		bodyClip := intersect(clip, body)
		rows := int(body.H / tree.TransferRow)
		if rows < 1 {
			rows = 1
		}
		if max := count - rows; scroll > max {
			scroll = max
		}
		if scroll < 0 {
			scroll = 0
		}
		for pos := 0; pos < rows; pos++ {
			at := scroll + pos
			if at < 0 || at >= count {
				break
			}
			idx := itemAt(at)
			if idx < 0 || idx >= len(options) {
				continue
			}
			row := tree.Rect{X: body.X, Y: body.Y + float64(pos)*tree.TransferRow, W: body.W, H: tree.TransferRow}
			textColor := tint(col.OnSurface)
			if idx == cursor {
				l.fillRect(row, tint(col.SecondaryContainer), 8, 0, 0, bodyClip)
				textColor = tint(col.OnSecondaryContainer)
			}
			textBox := tree.Rect{X: row.X + 12, Y: row.Y, W: row.W - 24, H: row.H}
			if textBox.W <= 0 {
				continue
			}
			l.textIn(l.ellipsize(options[idx], textBox.W, rowStyle), rowStyle, textColor,
				textBox, align, bodyClip)
		}
		if count > rows {
			trackH := body.H - 8
			if trackH > 0 {
				thumbH := trackH * float64(rows) / float64(count)
				if thumbH < 24 {
					thumbH = 24
				}
				if thumbH > trackH {
					thumbH = trackH
				}
				maxScroll := count - rows
				ratio := 0.0
				if maxScroll > 0 {
					ratio = float64(scroll) / float64(maxScroll)
				}
				thumbY := body.Y + 4 + (trackH-thumbH)*ratio
				x := pane.Right() - 8
				if l.RTL {
					x = pane.X + 5
				}
				l.fillRect(tree.Rect{X: x, Y: thumbY, W: 3, H: thumbH},
					withAlpha(tint(col.OnSurfaceVariant), 0.5), 1.5, 0, 0, bodyClip)
			}
		}
	}

	srcCount, dstCount := 0, 0
	tl.EachSourceIndex(func(int) { srcCount++ })
	tl.EachTargetIndex(func(int) { dstCount++ })
	atSource := func(at int) int {
		idx := -1
		pos := 0
		tl.EachSourceIndex(func(i int) {
			if pos == at {
				idx = i
			}
			pos++
		})
		return idx
	}
	atTarget := func(at int) int {
		idx := -1
		pos := 0
		tl.EachTargetIndex(func(i int) {
			if pos == at {
				idx = i
			}
			pos++
		})
		return idx
	}
	drawPane(lay.SourcePane, lay.SourceBody, tl.SourceLabel.Get(), srcCount, atSource,
		tl.SourceCursor, tl.SourceScroll, 0)
	drawPane(lay.TargetPane, lay.TargetBody, tl.TargetLabel.Get(), dstCount, atTarget,
		tl.TargetCursor, tl.TargetScroll, 1)

	drawButton := func(rect tree.Rect, icon string, enabled bool) {
		bg := tint(col.SecondaryContainer)
		fg := tint(col.OnSecondaryContainer)
		if disabled {
			bg = withAlpha(col.OnSurface, 0.12)
			fg = withAlpha(col.OnSurface, 0.38)
		} else if !enabled {
			bg = withAlpha(col.OnSurface, 0.08)
			fg = withAlpha(col.OnSurface, 0.38)
		}
		l.fillRect(rect, bg, tree.TransferButton/2, 0, 0, clip)
		l.iconIn(icon, 20, fg, rect.X+rect.W/2, rect.Y+rect.H/2, clip)
	}
	outIcon, inIcon := "arrow_forward", "arrow_back"
	if l.RTL {
		outIcon, inIcon = "arrow_back", "arrow_forward"
	}
	drawButton(lay.MoveToTarget, outIcon, !disabled && tl.CanMoveToTarget())
	drawButton(lay.MoveToSource, inIcon, !disabled && tl.CanMoveToSource())
}
