package tree

import "github.com/goi-gui/goi/internal/pager"

// Pagination is a row of page buttons with a previous and a next arrow. The
// page is 0-based: a design writes `page: 0` for the first, and the buttons show
// 1-based numbers the way a reader counts them.
type Pagination struct {
	Component
	// Page is the current page, from 0.
	Page Prop[float64]
	// Pages is how many pages there are.
	Pages Prop[float64]
}

// Pagination geometry: every control is a 40dp square with a 4dp gap, and the
// row is centred in its box when the design gives it more width.
const (
	PaginationControl = 40.0
	PaginationGap     = 4.0
)

// PaginationButton is one control of the row. Index is the page it goes to, or
// PrevButton/NextButton/GapButton.
type PaginationButton struct {
	Rect  Rect
	Index int
}

// The controls that are not a page number.
const (
	PrevButton = -2
	NextButton = -3
	GapButton  = -4
)

// Kind implements Node.
func (*Pagination) Kind() string { return "Pagination" }

func (p *Pagination) namedProps() []NamedProp {
	return append(p.propsExcept("Pagination", "page", "pages"),
		NumberProp(&p.NodeBase, "page", DirtyPaint, &p.Page),
		NumberProp(&p.NodeBase, "pages", DirtyLayout, &p.Pages),
	)
}

// PageCount is the number of pages, at least one.
func (p *Pagination) PageCount() int {
	n := int(p.Pages.Get())
	if n < 1 {
		n = 1
	}
	return n
}

// CurrentPage is the page clamped into range.
func (p *Pagination) CurrentPage() int {
	page := int(p.Page.Get())
	if page < 0 {
		page = 0
	}
	if page >= p.PageCount() {
		page = p.PageCount() - 1
	}
	return page
}

// Buttons lays the row out inside r. The row is as wide as its controls and
// sits in the middle of r.
func (p *Pagination) Buttons(r Rect) []PaginationButton {
	return p.ButtonsDir(r, false)
}

// EachButtonDir calls fn for every control of the row in visual order without
// allocating the button slice. rtl starts with the previous arrow on the right.
func (p *Pagination) EachButtonDir(r Rect, rtl bool, fn func(PaginationButton)) {
	pages, page := p.PageCount(), p.CurrentPage()
	n := pager.Count(pages, page)
	// A narrow box shrinks the controls instead of running the last one off
	// the window: a phone gives the row 320dp, and eight 40dp controls need 348.
	size := PaginationControl
	if r.W > 0 {
		if fit := (r.W - float64(n-1)*PaginationGap) / float64(n); fit < size {
			size = fit
		}
	}
	if size < 16 {
		size = 16
	}
	total := float64(n)*size + float64(n-1)*PaginationGap
	x := r.X + (r.W-total)/2
	if x < r.X {
		x = r.X
	}
	y := r.Y + (r.H-size)/2
	emit := func(index int) {
		bx := x
		if rtl {
			bx = r.X + (r.Right() - x - size)
		}
		fn(PaginationButton{
			Rect:  Rect{X: bx, Y: y, W: size, H: size},
			Index: index,
		})
		x += size + PaginationGap
	}
	emit(PrevButton)
	pager.Each(pages, page, func(item int) {
		if item == pager.Gap {
			emit(GapButton)
			return
		}
		emit(item)
	})
	emit(NextButton)
}

// ButtonsDir is Buttons in a window direction: a right-to-left row starts with
// the previous arrow on the right.
func (p *Pagination) ButtonsDir(r Rect, rtl bool) []PaginationButton {
	out := make([]PaginationButton, 0, pager.Count(p.PageCount(), p.CurrentPage()))
	p.EachButtonDir(r, rtl, func(b PaginationButton) { out = append(out, b) })
	return out
}

// ButtonAt maps a window-space point to the control under it, or nil.
func (p *Pagination) ButtonAt(r Rect, x, y float64) *PaginationButton {
	return p.ButtonAtDir(r, x, y, false)
}

// ButtonAtDir is ButtonAt in a window direction.
func (p *Pagination) ButtonAtDir(r Rect, x, y float64, rtl bool) *PaginationButton {
	var hit *PaginationButton
	p.EachButtonDir(r, rtl, func(b PaginationButton) {
		if hit == nil && b.Rect.Contains(x, y) {
			cp := b
			hit = &cp
		}
	})
	return hit
}

// SetPage writes the page and reports it, which is what a press on a number
// does; a page outside the range is ignored.
func (p *Pagination) SetPage(page int) {
	if page < 0 || page >= p.PageCount() || page == p.CurrentPage() {
		return
	}
	p.Page.Set(float64(page))
	p.Select.Emit(page)
}

// newPagination is the zero value of the row: one page, no choice.
func newPagination() *Pagination {
	return &Pagination{
		Component: newComponent(),
		Page:      newProp(nil, "page", DirtyPaint, 0.0),
		Pages:     newProp(nil, "pages", DirtyLayout, 1.0),
	}
}
