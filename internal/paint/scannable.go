package paint

import (
	"github.com/goi-gui/goi/internal/barcode"
	"github.com/goi-gui/goi/internal/tree"
)

// paintQRCode draws a white card with the QR modules on top. A common
// background property replaces the white fill through the normal box pass.
func (l *List) paintQRCode(c *tree.Component, r tree.Rect, clip tree.Rect) {
	q, ok := c.Node().(*tree.QRCode)
	if !ok {
		return
	}
	l.fillRect(r, 0xFFFFFFFF, 0, 0, 0, clip)
	modules, err := q.Matrix()
	if err != nil {
		l.textIn("QR data too long", l.style("labelSmall"), l.Theme.Colors.Error, r, AlignCenter, clip)
		return
	}
	if len(modules) == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	fg := q.Foreground.Get()
	if fg == 0 {
		fg = 0x000000FF
	}
	const quiet = 4.0
	n := len(modules)
	side := minf(r.W, r.H)
	cell := side / float64(n+2*int(quiet))
	x0 := r.X + (r.W-side)/2 + quiet*cell
	y0 := r.Y + (r.H-side)/2 + quiet*cell
	for row := 0; row < n; row++ {
		for col := 0; col < n; {
			if !modules[row][col] {
				col++
				continue
			}
			start := col
			for col < n && modules[row][col] {
				col++
			}
			box := tree.Rect{
				X: x0 + float64(start)*cell,
				Y: y0 + float64(row)*cell,
				W: float64(col-start)*cell + 0.15,
				H: cell + 0.15,
			}
			l.fillRect(box, fg, 0, 0, 0, clip)
		}
	}
}

// paintBarcode draws white paper with the Code 128 bars on top; a common
// background property replaces the white fill.
func (l *List) paintBarcode(c *tree.Component, r tree.Rect, clip tree.Rect) {
	b, ok := c.Node().(*tree.Barcode)
	if !ok {
		return
	}
	l.fillRect(r, 0xFFFFFFFF, 0, 0, 0, clip)
	if r.W <= 0 || r.H <= 0 {
		return
	}
	modules, err := barcode.Modules(b.Data.Get())
	if err != nil {
		l.textIn("Barcode data must be printable ASCII", l.style("labelSmall"), l.Theme.Colors.Error, r, AlignCenter, clip)
		return
	}
	if len(modules) == 0 {
		return
	}
	fg := b.Foreground.Get()
	if fg == 0 {
		fg = 0x000000FF
	}
	moduleW := r.W / float64(len(modules))
	for i := 0; i < len(modules); {
		if !modules[i] {
			i++
			continue
		}
		start := i
		for i < len(modules) && modules[i] {
			i++
		}
		l.fillRect(tree.Rect{
			X: r.X + float64(start)*moduleW,
			Y: r.Y,
			W: float64(i-start) * moduleW,
			H: r.H,
		}, fg, 0, 0, 0, clip)
	}
}
