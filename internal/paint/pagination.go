package paint

import (
	"strconv"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// paintPagination draws the page row: arrows at the ends, the page numbers with
// ellipses where they jump, and the current page filled.
func (l *List) paintPagination(c *tree.Component, r tree.Rect, clip tree.Rect) {
	pg, ok := c.Node().(*tree.Pagination)
	if !ok {
		return
	}
	col := l.Theme.Colors
	page, pages := pg.CurrentPage(), pg.PageCount()
	style := l.style("labelLarge")
	pg.EachButtonDir(r, l.RTL, func(b tree.PaginationButton) {
		switch b.Index {
		case tree.PrevButton, tree.NextButton:
			name, edge := "chevron_left", 0
			if b.Index == tree.NextButton {
				name, edge = "chevron_right", pages-1
			}
			if l.RTL {
				// Back is to the right in a right-to-left row.
				name = "chevron_right"
				if b.Index == tree.NextButton {
					name = "chevron_left"
				}
			}
			color := col.OnSurfaceVariant
			if page == edge {
				color = withAlpha(col.OnSurface, m3.DisabledOpacity)
			}
			l.leadingIconIn(name, 24, color,
				b.Rect.X+b.Rect.W/2, b.Rect.Y+b.Rect.H/2, clip)
		case tree.GapButton:
			l.leadingIconIn("more_horiz", 20, col.OnSurfaceVariant,
				b.Rect.X+b.Rect.W/2, b.Rect.Y+b.Rect.H/2, clip)
		default:
			label := strconv.Itoa(b.Index + 1)
			if b.Index == page {
				l.fillRect(b.Rect, col.Primary, radiusFor(m3.ShapeFull, b.Rect), 0, 0, clip)
				l.textIn(label, style, col.OnPrimary, b.Rect, AlignCenter, clip)
				return
			}
			l.textIn(label, style, col.OnSurfaceVariant, b.Rect, AlignCenter, clip)
		}
	})
}
