package paint

import (
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// Command palette geometry. The panel floats near the top of the window,
// centred, and grows with the number of visible rows up to a cap.
const (
	CommandPaletteWidth = 560.0
	CommandPaletteTop   = 48.0
	CommandFieldHeight  = 56.0
	CommandRowHeight    = 56.0
	CommandPad          = 8.0
	CommandMaxRows      = 8
)

// CommandLayout is where a command palette draws its field and rows. Paint
// and hit-testing both read it so a click lands on the row under the pointer.
type CommandLayout struct {
	Panel  tree.Rect
	Field  tree.Rect
	List   tree.Rect
	Rows   int
	RowH   float64
	FieldH float64
	WinW   float64
	WinH   float64
}

// Row returns the box of a visible row, counted from the top of the list
// (scroll is applied by the caller).
func (c CommandLayout) Row(i int) tree.Rect {
	return tree.Rect{X: c.List.X, Y: c.List.Y + float64(i)*c.RowH, W: c.List.W, H: c.RowH}
}

// RowAt returns the visible row index under y, or -1 outside the list.
func (c CommandLayout) RowAt(y float64) int {
	if y < c.List.Y || y >= c.List.Y+c.List.H || c.RowH <= 0 {
		return -1
	}
	i := int((y - c.List.Y) / c.RowH)
	if i < 0 || i >= c.Rows {
		return -1
	}
	return i
}

// CommandLayoutOf lays out a palette in a window of winW by winH for count
// filtered commands. An empty list still reserves one row for its message.
func CommandLayoutOf(winW, winH float64, count int) CommandLayout {
	if winW <= 0 || winH <= 0 {
		return CommandLayout{WinW: winW, WinH: winH}
	}
	top := CommandPaletteTop
	panelW := winW - 32
	if panelW > CommandPaletteWidth {
		panelW = CommandPaletteWidth
	}
	if panelW < 1 {
		panelW = 1
	}
	maxRows := int((winH - 2*CommandPaletteTop - CommandFieldHeight - 2*CommandPad) / CommandRowHeight)
	if maxRows < 1 {
		maxRows = 1
	}
	if maxRows > CommandMaxRows {
		maxRows = CommandMaxRows
	}
	rows := count
	if rows < 1 {
		rows = 1
	}
	if rows > maxRows {
		rows = maxRows
	}
	panelH := CommandFieldHeight + 2*CommandPad + float64(rows)*CommandRowHeight
	if top+panelH > winH {
		if winH > panelH+16 {
			top = (winH - panelH) / 2
		} else {
			top = 0
		}
	}
	if top+panelH > winH {
		panelH = winH - top
	}
	panelX := (winW - panelW) / 2
	if panelX < 0 {
		panelX = 0
	}
	panel := tree.Rect{X: panelX, Y: top, W: panelW, H: panelH}
	field := tree.Rect{X: panelX, Y: top, W: panelW, H: CommandFieldHeight}
	list := tree.Rect{
		X: panelX + CommandPad,
		Y: top + CommandFieldHeight + CommandPad,
		W: panelW - 2*CommandPad,
		H: float64(rows) * CommandRowHeight,
	}
	if list.Y+list.H > winH {
		list.H = maxf(winH-list.Y, 0)
		rows = int(list.H / CommandRowHeight)
		if rows < 0 {
			rows = 0
		}
	}
	return CommandLayout{
		Panel: panel, Field: field, List: list,
		Rows: rows, RowH: CommandRowHeight, FieldH: CommandFieldHeight,
		WinW: winW, WinH: winH,
	}
}

// paintCommandPalette draws the open palette over the whole window: a scrim,
// the centred panel, the search field and the filtered command rows.
func (l *List) paintCommandPalette(p *tree.CommandPalette, win tree.Rect) {
	if p == nil || !p.Shown.Get() {
		return
	}
	filtered := p.Sync()
	lay := CommandLayoutOf(win.W, win.H, len(filtered))
	if lay.Panel.W <= 0 || lay.Panel.H <= 0 {
		return
	}
	col := l.Theme.Colors
	clip := win
	l.fillRect(win, withAlpha(col.Scrim, 0.52), 0, 0, 0, clip)

	panel := lay.Panel
	l.shadow(panel, m3.ShapeExtraLarge, m3.Elevation3)
	l.fillRect(panel, col.SurfaceContainerHigh, m3.ShapeExtraLarge, 0, 0, clip)

	// Search field: a leading magnifier, the query or its placeholder, and
	// the caret while the field holds focus.
	field := lay.Field
	l.leadingIconIn("search", 20, col.OnSurfaceVariant, field.X+28, field.Y+field.H/2, clip)
	style := l.style("bodyLarge")
	query := p.Text.Get()
	textX := field.X + 52
	textW := field.W - 52 - 16
	align := AlignStart
	if l.RTL {
		align = AlignEnd
	}
	textBox := tree.Rect{X: textX, Y: field.Y, W: textW, H: field.H}
	shift := 0.0
	if p.Focused && !l.RTL {
		shift = textShift(fieldCaretX(l, &p.Component, style), textW)
	}
	p.TextScroll = shift
	textClip := intersect(clip, textBox)
	if query == "" {
		ph := p.Placeholder.Get()
		if ph == "" {
			ph = "Type a command…"
		}
		l.textIn(ph, style, col.OnSurfaceVariant,
			tree.Rect{X: textX - shift, Y: field.Y, W: textW + shift, H: field.H}, align, textClip)
	} else {
		if p.Focused {
			if a, b, ok := p.Selection(); ok {
				x0 := textX - shift + textWidth(l, query[:a], style)
				x1 := textX - shift + textWidth(l, query[:b], style)
				l.Ops = append(l.Ops, Op{
					Kind: Fill, Shape: RoundedRect,
					Rect:   [4]float32{float32(x0), float32(field.Y + field.H/2 - 12), float32(x1 - x0), 24},
					Radius: [4]float32{2, 2, 2, 2},
					Color:  withAlpha(col.Primary, m3.SelectionOpacity),
					Clip:   clipArr(textClip),
				})
			}
		}
		l.textIn(query, style, col.OnSurface,
			tree.Rect{X: textX - shift, Y: field.Y, W: textW + shift, H: field.H}, align, textClip)
	}
	if p.Focused && p.CaretBlink {
		caretX := textX - shift + fieldCaretX(l, &p.Component, style)
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: RoundedRect,
			Rect:  [4]float32{float32(caretX), float32(field.Y + field.H/2 - 12), 2, 24},
			Color: col.Primary, Clip: clipArr(textClip),
		})
	}
	l.fillRect(tree.Rect{X: panel.X, Y: field.Y + field.H, W: panel.W, H: 1},
		col.OutlineVariant, 0, 0, 0, clip)

	if len(filtered) == 0 {
		l.textIn("No matching commands", l.style("bodyMedium"), col.OnSurfaceVariant,
			tree.Rect{X: lay.List.X, Y: lay.List.Y, W: lay.List.W, H: lay.RowH},
			AlignCenter, clip)
		return
	}
	labelStyle := l.style("bodyLarge")
	detailStyle := l.style("bodySmall")
	keyStyle := l.style("labelMedium")
	end := p.Scroll + lay.Rows
	if end > len(filtered) {
		end = len(filtered)
	}
	for pos := p.Scroll; pos < end; pos++ {
		i := pos - p.Scroll
		cmd, ok := p.CommandAt(filtered[pos])
		if !ok {
			continue
		}
		row := lay.Row(i)
		if pos == p.Active {
			l.fillRect(row, col.SecondaryContainer, 12, 0, 0, clip)
		}
		iconSpace, trailSpace := 0.0, 0.0
		if cmd.Icon != "" {
			iconSpace = 36
		}
		if cmd.Shortcut != "" {
			trailSpace = textWidth(l, cmd.Shortcut, keyStyle) + 24
		}
		textW := row.W - 24 - iconSpace - trailSpace
		if textW < 0 {
			textW = 0
		}
		textX := row.X + 12 + iconSpace
		align := AlignStart
		midY := row.Y + row.H/2
		if l.RTL {
			textX = row.X + 12 + trailSpace
			align = AlignEnd
			if cmd.Icon != "" {
				l.leadingIconIn(cmd.Icon, 20, col.OnSurfaceVariant, row.Right()-24, midY, clip)
			}
			if cmd.Shortcut != "" {
				l.textIn(cmd.Shortcut, keyStyle, col.OnSurfaceVariant,
					tree.Rect{X: row.X + 12, Y: row.Y, W: trailSpace, H: row.H}, AlignStart, clip)
			}
		} else {
			if cmd.Icon != "" {
				l.leadingIconIn(cmd.Icon, 20, col.OnSurfaceVariant, row.X+24, midY, clip)
			}
			if cmd.Shortcut != "" {
				l.textIn(cmd.Shortcut, keyStyle, col.OnSurfaceVariant,
					tree.Rect{X: row.Right() - 12 - trailSpace, Y: row.Y, W: trailSpace, H: row.H}, AlignEnd, clip)
			}
		}
		if cmd.Detail != "" {
			l.textIn(cmd.Label, labelStyle, col.OnSurface,
				tree.Rect{X: textX, Y: row.Y + 8, W: textW, H: 24}, align, clip)
			l.textIn(cmd.Detail, detailStyle, col.OnSurfaceVariant,
				tree.Rect{X: textX, Y: row.Y + 31, W: textW, H: 18}, align, clip)
		} else {
			l.textIn(cmd.Label, labelStyle, col.OnSurface,
				tree.Rect{X: textX, Y: row.Y, W: textW, H: row.H}, align, clip)
		}
	}
}
