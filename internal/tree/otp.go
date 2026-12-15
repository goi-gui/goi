package tree

import (
	"math"
	"strings"
)

// OTPField is a one-time-code input: a row of single-character cells, one per
// digit. The value is the code and the text is its display; typing fills the
// next free cell, a press puts the caret in a cell, and Enter submits.
type OTPField struct {
	Component
	// Length is how many cells the code has.
	Length Prop[float64]
	// Value is the code the app reads. It is written back on every edit and
	// copied into the text on layout when the design changes it.
	Value Prop[string]
}

// OTP geometry: a 48dp cell with an 8dp gap; a row that does not fit shrinks
// its cells instead of running past the field.
const (
	OTPCellSize = 48.0
	OTPCellMaxH = 56.0
	OTPGap      = 8.0
	OTPMaxCells = 12
)

// Kind implements Node.
func (*OTPField) Kind() string { return "OTPField" }

func (c *OTPField) namedProps() []NamedProp {
	return append(c.propsExcept("OTPField", "length", "value"),
		NumberProp(&c.NodeBase, "length", DirtyLayout, &c.Length),
		StringProp(&c.NodeBase, "value", &c.Value))
}

// CellCount is the number of cells, clamped to a sane row.
func (c *OTPField) CellCount() int {
	n := int(c.Length.Get() + 0.5)
	if n < 1 {
		n = 1
	}
	if n > OTPMaxCells {
		n = OTPMaxCells
	}
	return n
}

// Code keeps only the digits of s and cuts it to the cell count.
func (c *OTPField) Code(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' && b.Len() < c.CellCount() {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Cells places the row inside a painted field box: cells are at most 48dp
// square and 8dp apart, and the whole run is centred.
func (c *OTPField) Cells(r Rect) []Rect {
	return c.CellsDir(r, false)
}

// CellsDir is Cells in a window direction: a right-to-left row puts the first
// cell on the right, so typing fills it from there.
func (c *OTPField) CellsDir(r Rect, rtl bool) []Rect {
	n := c.CellCount()
	out := make([]Rect, 0, n)
	c.EachCellDir(r, rtl, func(cell Rect) { out = append(out, cell) })
	return out
}

// EachCellDir calls fn for each cell in visual order without allocating the
// slice CellsDir returns.
func (c *OTPField) EachCellDir(r Rect, rtl bool, fn func(Rect)) {
	n := c.CellCount()
	if n <= 0 {
		return
	}
	gap := OTPGap
	size := OTPCellSize
	if need := float64(n)*size + float64(n-1)*gap; need > r.W {
		size = (r.W - float64(n-1)*gap) / float64(n)
		size = maxf(size, 16)
	}
	runW := float64(n)*size + float64(n-1)*gap
	h := math.Min(size, math.Min(r.H, OTPCellMaxH))
	x := r.X + maxf((r.W-runW)/2, 0)
	y := r.Y + (r.H-h)/2
	for i := 0; i < n; i++ {
		cell := Rect{X: x + float64(i)*(size+gap), Y: y, W: size, H: h}
		if rtl {
			cell.X = r.X + r.W - (cell.X - r.X) - cell.W
		}
		fn(cell)
	}
}

// CellAt returns the cell under a window point, or -1.
func (c *OTPField) CellAt(r Rect, x float64) int {
	return c.CellAtDir(r, x, false)
}

// CellAtDir is CellAt in a window direction.
func (c *OTPField) CellAtDir(r Rect, x float64, rtl bool) int {
	found := -1
	i := 0
	c.EachCellDir(r, rtl, func(cell Rect) {
		if found < 0 && x >= cell.X && x < cell.Right() {
			found = i
		}
		i++
	})
	return found
}

// ActiveCell is the cell the caret is in. Focus puts the caret after the code,
// so the first empty cell takes the outline, and a press moves it to the cell
// under the pointer even when the code is full.
func (c *OTPField) ActiveCell() int {
	n := c.CellCount()
	i := c.Caret
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

// Natural is the row's size: cells and gaps, plus the supporting line.
func (c *OTPField) Natural() (w, h float64) {
	n := c.CellCount()
	w = float64(n)*OTPCellSize + float64(n-1)*OTPGap
	h = OTPCellMaxH
	if c.Supporting.Get() != "" {
		h += 20
	}
	return w, h
}

// SyncValue writes the design's value into the text, unless the reader is
// typing. It also cuts a code the length shrank under.
func (c *OTPField) SyncValue() {
	if c.Focused {
		return
	}
	want := c.Code(c.Value.Get())
	if c.Text.Get() != want {
		c.Text.Set(want)
	}
	if c.Value.Get() != want {
		c.Value.Set(want)
	}
}
