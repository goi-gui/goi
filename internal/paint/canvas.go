package paint

import (
	"math"
	"sort"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// canvasPainter implements tree.CanvasPainter by appending display-list ops.
type canvasPainter struct {
	l          *List
	c          *tree.Canvas
	box        tree.Rect
	clip       tree.Rect
	clipBox    [4]float32
	clipRadius float32
	slot       int
}

// paintCanvas runs a Canvas callback and captures its drawing as display-list
// ops. The canvas box clips the drawing and rounds its corners with the node's
// radius, while the common background, border and shadow paint around it.
func (l *List) paintCanvas(c *tree.Canvas, r tree.Rect, clip tree.Rect) {
	clip = intersect(clip, r)
	if clip.W <= 0 || clip.H <= 0 {
		return
	}
	p := &l.canvasP
	*p = canvasPainter{
		l:          l,
		c:          c,
		box:        r,
		clip:       clip,
		clipBox:    rectArr(r),
		clipRadius: float32(clampRadius(c.Radius(), r)),
	}
	c.Paint(p)
}

func (p *canvasPainter) clipOp(op *Op) {
	op.Clip = clipArr(p.clip)
	op.ClipBox = p.clipBox
	op.ClipRadius = p.clipRadius
}

func (p *canvasPainter) Width() float64  { return p.box.W }
func (p *canvasPainter) Height() float64 { return p.box.H }

func (p *canvasPainter) Color(role string) uint32 {
	if p.l.Theme == nil {
		return 0
	}
	if c, ok := p.l.Theme.Colors.Role(role); ok {
		return c
	}
	return 0
}

func (p *canvasPainter) Rect(x, y, w, h float64, color uint32) {
	p.fill(tree.Rect{X: p.box.X + x, Y: p.box.Y + y, W: w, H: h}, 0, color)
}

func (p *canvasPainter) RoundRect(x, y, w, h, radius float64, color uint32) {
	p.fill(tree.Rect{X: p.box.X + x, Y: p.box.Y + y, W: w, H: h}, radius, color)
}

func (p *canvasPainter) fill(r tree.Rect, radius float64, color uint32) {
	if color&0xFF == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	rad := float32(clampRadius(radius, r))
	op := Op{
		Kind:   Fill,
		Shape:  RoundedRect,
		Rect:   rectArr(r),
		Radius: [4]float32{rad, rad, rad, rad},
		Color:  color,
	}
	p.clipOp(&op)
	p.l.Ops = append(p.l.Ops, op)
}

func (p *canvasPainter) Circle(cx, cy, radius float64, color uint32) {
	p.disc(p.box.X+cx, p.box.Y+cy, radius, color)
}

func (p *canvasPainter) disc(cx, cy, radius float64, color uint32) {
	if radius <= 0 || color&0xFF == 0 {
		return
	}
	op := Op{
		Kind:  Fill,
		Shape: Circle,
		Rect:  [4]float32{float32(cx - radius), float32(cy - radius), float32(radius * 2), float32(radius * 2)},
		Color: color,
	}
	p.clipOp(&op)
	p.l.Ops = append(p.l.Ops, op)
}

func (p *canvasPainter) Arc(cx, cy, radius, start, end, width float64, color uint32) {
	if radius <= 0 || width <= 0 || color&0xFF == 0 {
		return
	}
	x, y := p.box.X+cx, p.box.Y+cy
	op := Op{
		Kind:       Fill,
		Shape:      Arc,
		Rect:       [4]float32{float32(x - radius), float32(y - radius), float32(radius * 2), float32(radius * 2)},
		Color:      color,
		Thickness:  float32(width),
		StartAngle: float32(start),
		EndAngle:   float32(end),
	}
	p.clipOp(&op)
	p.l.Ops = append(p.l.Ops, op)
}

func (p *canvasPainter) Line(x1, y1, x2, y2, width float64, color uint32) {
	p.segment(p.box.X+x1, p.box.Y+y1, p.box.X+x2, p.box.Y+y2, width, color)
}

// segment draws one capsule between two window-space points, the same primitive
// map boundaries use: a rounded quad turned along the line.
func (p *canvasPainter) segment(x1, y1, x2, y2, width float64, color uint32) {
	if width <= 0 || color&0xFF == 0 {
		return
	}
	dx, dy := x2-x1, y2-y1
	length := math.Hypot(dx, dy)
	if length < 0.01 {
		return
	}
	cx, cy := (x1+x2)/2, (y1+y2)/2
	rad := float32(width / 2)
	op := Op{
		Kind:  Fill,
		Shape: RoundedRect,
		Rect: [4]float32{
			float32(cx - length/2), float32(cy - width/2),
			float32(length), float32(width),
		},
		Radius: [4]float32{rad, rad, rad, rad},
		Color:  color,
		Rotate: float32(math.Atan2(dy, dx)),
		PivotX: float32(cx),
		PivotY: float32(cy),
	}
	p.clipOp(&op)
	p.l.Ops = append(p.l.Ops, op)
}

func (p *canvasPainter) Text(text string, x, y, size float64, color uint32) {
	if text == "" || size <= 0 || color&0xFF == 0 {
		return
	}
	st := m3.TextStyle{Size: size, Weight: 400}
	w := textWidth(p.l, text, st)
	box := tree.Rect{X: p.box.X + x, Y: p.box.Y + y, W: w, H: size * 1.2}
	before := len(p.l.Ops)
	p.l.textIn(text, st, color, box, AlignStart, p.clip)
	for i := before; i < len(p.l.Ops); i++ {
		p.clipOp(&p.l.Ops[i])
	}
}

func (p *canvasPainter) TextWidth(text string, size float64) float64 {
	if text == "" || size <= 0 {
		return 0
	}
	return textWidth(p.l, text, m3.TextStyle{Size: size, Weight: 400})
}

// FillPath fills a path using the nonzero winding rule. Opposite-oriented
// subpaths therefore cut holes; the fill is rasterized into a reusable bitmap
// with analytic horizontal coverage and vertical supersampling.
func (p *canvasPainter) FillPath(path *tree.DrawPath, color uint32) {
	if path == nil || color&0xFF == 0 {
		return
	}
	subs := flattenCanvasPath(path, p.l.deviceScale())
	if len(subs) == 0 {
		return
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, sp := range subs {
		for _, pt := range sp.pts {
			minX, maxX = min(minX, pt.x), max(maxX, pt.x)
			minY, maxY = min(minY, pt.y), max(maxY, pt.y)
		}
	}
	if minX >= maxX || minY >= maxY {
		return
	}
	// Only rasterize the part that can reach the canvas clip.
	cx0 := max(minX, p.clip.X-p.box.X)
	cy0 := max(minY, p.clip.Y-p.box.Y)
	cx1 := min(maxX, p.clip.Right()-p.box.X)
	cy1 := min(maxY, p.clip.Bottom()-p.box.Y)
	if cx1 <= cx0 || cy1 <= cy0 {
		return
	}
	w, h := cx1-cx0, cy1-cy0
	scale := p.l.deviceScale()
	pw := max(1, int(math.Ceil(w*scale)))
	ph := max(1, int(math.Ceil(h*scale)))
	const maxRaster = 2048
	if pw > maxRaster || ph > maxRaster {
		f := min(float64(maxRaster)/float64(pw), float64(maxRaster)/float64(ph))
		pw = max(1, int(float64(pw)*f))
		ph = max(1, int(float64(ph)*f))
	}
	slot := p.slot
	p.slot++
	d := p.c.RasterImage(slot, pw, ph)
	rasterFillPath(d, subs, cx0, cy0, w, h, color)
	op := Op{
		Kind:  Bitmap,
		Src:   d,
		UV:    [4]float32{0, 0, 1, 1},
		Color: 0xFFFFFFFF,
		Rect:  [4]float32{float32(p.box.X + cx0), float32(p.box.Y + cy0), float32(w), float32(h)},
	}
	p.clipOp(&op)
	p.l.Ops = append(p.l.Ops, op)
}

// StrokePath strokes an open or closed path with round caps and round joins.
func (p *canvasPainter) StrokePath(path *tree.DrawPath, width float64, color uint32) {
	if path == nil || width <= 0 || color&0xFF == 0 {
		return
	}
	for _, sp := range flattenCanvasPath(path, p.l.deviceScale()) {
		pts := sp.pts
		if len(pts) == 0 {
			continue
		}
		if len(pts) == 1 {
			p.disc(p.box.X+pts[0].x, p.box.Y+pts[0].y, width/2, color)
			continue
		}
		for i := 1; i < len(pts); i++ {
			p.segment(p.box.X+pts[i-1].x, p.box.Y+pts[i-1].y,
				p.box.X+pts[i].x, p.box.Y+pts[i].y, width, color)
		}
		if sp.closed {
			p.segment(p.box.X+pts[len(pts)-1].x, p.box.Y+pts[len(pts)-1].y,
				p.box.X+pts[0].x, p.box.Y+pts[0].y, width, color)
		}
		for i := 1; i < len(pts)-1; i++ {
			if sharpCanvasJoin(pts[i-1], pts[i], pts[i+1]) {
				p.disc(p.box.X+pts[i].x, p.box.Y+pts[i].y, width/2, color)
			}
		}
		if sp.closed && len(pts) > 2 && sharpCanvasJoin(pts[len(pts)-2], pts[0], pts[1]) {
			p.disc(p.box.X+pts[0].x, p.box.Y+pts[0].y, width/2, color)
		}
	}
}

// sharpCanvasJoin reports whether two segments meet at a visible corner rather
// than continuing a flattened curve. Only corners get a join disc; smooth
// polylines stay cheap.
func sharpCanvasJoin(a, b, c canvasPt) bool {
	v1x, v1y := b.x-a.x, b.y-a.y
	v2x, v2y := c.x-b.x, c.y-b.y
	l1, l2 := math.Hypot(v1x, v1y), math.Hypot(v2x, v2y)
	if l1 == 0 || l2 == 0 {
		return false
	}
	return (v1x*v2x+v1y*v2y)/(l1*l2) < 0.98
}

type canvasPt struct{ x, y float64 }

type canvasSubpath struct {
	pts    []canvasPt
	closed bool
}

// flattenCanvasPath turns path commands into polylines, sampling quadratic and
// cubic curves finely enough for the device pixel ratio.
func flattenCanvasPath(path *tree.DrawPath, scale float64) []canvasSubpath {
	if path == nil {
		return nil
	}
	var out []canvasSubpath
	var cur canvasSubpath
	var x, y, sx, sy float64
	active := false
	flush := func() {
		if len(cur.pts) > 0 {
			out = append(out, cur)
		}
		cur = canvasSubpath{}
	}
	ensure := func() {
		if active {
			return
		}
		cur = canvasSubpath{pts: []canvasPt{{x, y}}}
		sx, sy = x, y
		active = true
	}
	for _, seg := range path.Segments() {
		a := seg.Args
		switch seg.Op {
		case tree.PathMove:
			flush()
			x, y = a[0], a[1]
			sx, sy = x, y
			cur = canvasSubpath{pts: []canvasPt{{x, y}}}
			active = true
		case tree.PathLine:
			ensure()
			x, y = a[0], a[1]
			cur.pts = append(cur.pts, canvasPt{x, y})
		case tree.PathQuad:
			ensure()
			n := canvasCurveSteps(scale, math.Hypot(a[0]-x, a[1]-y)+math.Hypot(a[2]-a[0], a[3]-a[1]))
			x0, y0 := x, y
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				u := 1 - t
				cur.pts = append(cur.pts, canvasPt{
					x: u*u*x0 + 2*u*t*a[0] + t*t*a[2],
					y: u*u*y0 + 2*u*t*a[1] + t*t*a[3],
				})
			}
			x, y = a[2], a[3]
		case tree.PathCubic:
			ensure()
			length := math.Hypot(a[0]-x, a[1]-y) +
				math.Hypot(a[2]-a[0], a[3]-a[1]) +
				math.Hypot(a[4]-a[2], a[5]-a[3])
			n := canvasCurveSteps(scale, length)
			x0, y0 := x, y
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				u := 1 - t
				cur.pts = append(cur.pts, canvasPt{
					x: u*u*u*x0 + 3*u*u*t*a[0] + 3*u*t*t*a[2] + t*t*t*a[4],
					y: u*u*u*y0 + 3*u*u*t*a[1] + 3*u*t*t*a[3] + t*t*t*a[5],
				})
			}
			x, y = a[4], a[5]
		case tree.PathClose:
			if active {
				cur.closed = true
				flush()
				active = false
				x, y = sx, sy
			}
		}
	}
	flush()
	return out
}

func canvasCurveSteps(scale, length float64) int {
	if scale <= 0 {
		scale = 1
	}
	n := int(math.Ceil(length * scale / 3))
	if n < 4 {
		n = 4
	}
	if n > 256 {
		n = 256
	}
	return n
}

type canvasEdge struct {
	x0, y0, x1, y1 float64
	dir            int
}

type canvasCross struct {
	x   float64
	dir int
}

// rasterFillPath fills polygons into d using nonzero winding. Each bitmap row is
// sampled at several subrows; horizontal span overlap is computed analytically,
// so edges anti-alias without allocating a per-sample coverage grid.
func rasterFillPath(d *img.Data, subs []canvasSubpath, x0, y0, w, h float64, color uint32) {
	pw, ph := d.W, d.H
	if pw <= 0 || ph <= 0 || w <= 0 || h <= 0 {
		return
	}
	edges := make([]canvasEdge, 0, 16)
	for _, sp := range subs {
		pts := sp.pts
		if len(pts) < 2 {
			continue
		}
		for i := 0; i < len(pts); i++ {
			a, b := pts[i], pts[(i+1)%len(pts)]
			if a.y == b.y {
				continue
			}
			dir := 1
			if b.y < a.y {
				dir = -1
			}
			edges = append(edges, canvasEdge{x0: a.x, y0: a.y, x1: b.x, y1: b.y, dir: dir})
		}
	}
	if len(edges) == 0 {
		return
	}
	ss := 4
	if ph > 512 {
		ss = 2
	}
	cov := make([]float32, pw)
	crossings := make([]canvasCross, 0, 16)
	cr, cg, cb, ca := uint8(color>>24), uint8(color>>16), uint8(color>>8), uint8(color&0xFF)
	for py := 0; py < ph; py++ {
		clear(cov)
		for sy := 0; sy < ss; sy++ {
			yy := y0 + (float64(py*ss+sy)+0.5)/float64(ph*ss)*h
			crossings = crossings[:0]
			for _, e := range edges {
				if (e.y0 <= yy && e.y1 > yy) || (e.y1 <= yy && e.y0 > yy) {
					t := (yy - e.y0) / (e.y1 - e.y0)
					crossings = append(crossings, canvasCross{x: e.x0 + t*(e.x1-e.x0), dir: e.dir})
				}
			}
			if len(crossings) < 2 {
				continue
			}
			sort.Slice(crossings, func(i, j int) bool { return crossings[i].x < crossings[j].x })
			wind := 0
			last := 0.0
			for _, c := range crossings {
				if wind != 0 && c.x > last {
					ua := (last - x0) / w * float64(pw)
					ub := (c.x - x0) / w * float64(pw)
					addCanvasSpan(cov, ua, ub)
				}
				wind += c.dir
				last = c.x
			}
		}
		for px, c := range cov {
			if c <= 0 {
				continue
			}
			a := float64(c) / float64(ss) * float64(ca)
			if a <= 0 {
				continue
			}
			if a > 255 {
				a = 255
			}
			alpha := uint8(a + 0.5)
			if alpha == 0 {
				continue
			}
			i := (py*pw + px) * 4
			d.Pix[i], d.Pix[i+1], d.Pix[i+2], d.Pix[i+3] = cr, cg, cb, alpha
		}
	}
}

// addCanvasSpan adds the overlap of a horizontal span [ua,ub] in pixel units to
// a row's coverage.
func addCanvasSpan(cov []float32, ua, ub float64) {
	pw := len(cov)
	if ua < 0 {
		ua = 0
	}
	if ub > float64(pw) {
		ub = float64(pw)
	}
	if ub <= ua {
		return
	}
	i0 := max(0, int(math.Floor(ua)))
	i1 := min(pw, int(math.Ceil(ub)))
	for i := i0; i < i1; i++ {
		lo := math.Max(ua, float64(i))
		hi := math.Min(ub, float64(i+1))
		if hi > lo {
			cov[i] += float32(hi - lo)
		}
	}
}
