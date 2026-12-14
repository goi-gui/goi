package tree

import "github.com/goi-gui/goi/internal/img"

// PathOp is one command in a DrawPath.
type PathOp uint8

// DrawPath commands.
const (
	PathMove PathOp = iota
	PathLine
	PathQuad
	PathCubic
	PathClose
)

// PathSegment is one command of a DrawPath. MoveTo and LineTo use Args[0]/[1],
// QuadTo uses Args[0..3] as control point then end point, CubicTo uses Args[0..5]
// as two control points then end point, and Close uses none.
type PathSegment struct {
	Op   PathOp
	Args [6]float64
}

// DrawPath builds an open or closed outline for Canvas fill and stroke. Start a
// subpath with MoveTo, add lines or curves, and Close it or leave it open.
type DrawPath struct {
	segs []PathSegment
}

// NewDrawPath returns an empty path.
func NewDrawPath() *DrawPath { return &DrawPath{} }

// MoveTo starts a new subpath at x, y.
func (p *DrawPath) MoveTo(x, y float64) *DrawPath {
	p.segs = append(p.segs, PathSegment{Op: PathMove, Args: [6]float64{x, y}})
	return p
}

// LineTo adds a straight segment to x, y.
func (p *DrawPath) LineTo(x, y float64) *DrawPath {
	p.segs = append(p.segs, PathSegment{Op: PathLine, Args: [6]float64{x, y}})
	return p
}

// QuadTo adds a quadratic curve whose control point is cx, cy and end point x, y.
func (p *DrawPath) QuadTo(cx, cy, x, y float64) *DrawPath {
	p.segs = append(p.segs, PathSegment{Op: PathQuad, Args: [6]float64{cx, cy, x, y}})
	return p
}

// CubicTo adds a cubic curve with two control points and an end point.
func (p *DrawPath) CubicTo(c1x, c1y, c2x, c2y, x, y float64) *DrawPath {
	p.segs = append(p.segs, PathSegment{Op: PathCubic, Args: [6]float64{c1x, c1y, c2x, c2y, x, y}})
	return p
}

// Close closes the current subpath back to its start point.
func (p *DrawPath) Close() *DrawPath {
	p.segs = append(p.segs, PathSegment{Op: PathClose})
	return p
}

// Segments returns the path's commands for the painter.
func (p *DrawPath) Segments() []PathSegment {
	if p == nil {
		return nil
	}
	return p.segs
}

// CanvasPainter is the drawing surface a Canvas passes to its paint callback.
// Coordinates are local to the Canvas box, with the origin at its top-left
// corner; drawing is clipped to the box and its radius. Colors are 0xRRGGBBAA;
// Color resolves a theme role name.
type CanvasPainter interface {
	Width() float64
	Height() float64
	Color(role string) uint32

	Rect(x, y, w, h float64, color uint32)
	RoundRect(x, y, w, h, radius float64, color uint32)
	Circle(cx, cy, radius float64, color uint32)
	Arc(cx, cy, radius, start, end, width float64, color uint32)
	Line(x1, y1, x2, y2, width float64, color uint32)
	Text(text string, x, y, size float64, color uint32)
	TextWidth(text string, size float64) float64
	FillPath(path *DrawPath, color uint32)
	StrokePath(path *DrawPath, width float64, color uint32)
}

// Canvas is a box painted by a Go callback. SetPainter supplies the callback;
// it runs on the UI goroutine whenever the canvas repaints, with a painter that
// appends drawing commands in canvas-local coordinates. The common background,
// border, radius and shadow properties still apply around the callback's
// drawing.
type Canvas struct {
	NodeBase
	paint   func(CanvasPainter)
	rasters []*img.Data
}

// Kind implements Node.
func (*Canvas) Kind() string { return "Canvas" }

func (c *Canvas) namedProps() []NamedProp { return commonProps(&c.NodeBase, 0) }

// SetPainter installs the callback that draws the canvas. Passing nil clears it.
func (c *Canvas) SetPainter(fn func(CanvasPainter)) {
	c.paint = fn
	c.MarkDirty(DirtyPaint)
}

// Invalidate marks the canvas dirty, so it repaints with the current state on
// the next frame. State changes that write a Prop already schedule a frame; call
// Invalidate when the callback reads variables outside the node tree.
func (c *Canvas) Invalidate() { c.MarkDirty(DirtyPaint) }

// Paint runs the installed painter, if any. The display-list painter calls
// this; apps set the callback with SetPainter.
func (c *Canvas) Paint(p CanvasPainter) {
	if c.paint != nil {
		c.paint(p)
	}
}

// RasterImage returns the reusable bitmap for one filled path slot. The display
// list calls this; an app has no reason to.
func (c *Canvas) RasterImage(slot, w, h int) *img.Data {
	if slot < 0 {
		slot = 0
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	for len(c.rasters) <= slot {
		c.rasters = append(c.rasters, nil)
	}
	d := c.rasters[slot]
	if d == nil || d.W != w || d.H != h {
		d = &img.Data{W: w, H: h, Pix: make([]byte, w*h*4)}
		c.rasters[slot] = d
		return d
	}
	clear(d.Pix)
	d.Gen++
	return d
}
