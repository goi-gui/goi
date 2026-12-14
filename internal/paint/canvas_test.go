package paint

import (
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func canvasList(t *testing.T, src string, w, h float64, setup func(*tree.Canvas)) *List {
	t.Helper()
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(nil).Layout(tr.Root, w, h)
	n, ok := tr.ByID("cv")
	if !ok {
		t.Fatal("canvas id missing")
	}
	cv := n.(*tree.Canvas)
	if setup != nil {
		setup(cv)
	}
	l := &List{}
	l.Build(tr, w, h)
	return l
}

func TestCanvasPainterPrimitives(t *testing.T) {
	var primary uint32
	var width, height float64
	var halign int
	l := canvasList(t, `Window {
		Canvas { id: cv width: 120 height: 80 background: #ffffffff radius: 8 }
	}`, 200, 100, func(cv *tree.Canvas) {
		cv.SetPainter(func(p tree.CanvasPainter) {
			width, height = p.Width(), p.Height()
			primary = p.Color("primary")
			if p.Color("noSuchRole") != 0 {
				t.Errorf("unknown role did not resolve to zero")
			}
			p.Rect(10, 20, 30, 40, 0xFF0000FF)
			p.RoundRect(50, 10, 20, 16, 5, 0x00FF00FF)
			p.Circle(90, 30, 6, 0x0000FFFF)
			p.Arc(100, 60, 10, math.Pi, 2*math.Pi, 3, 0xFF00FFFF)
			p.Line(5, 70, 25, 70, 4, 0x112233FF)
			p.Text("hi", 10, 5, 12, 0x010203FF)
			path := tree.NewDrawPath().MoveTo(10, 10).LineTo(40, 10).LineTo(40, 40).LineTo(10, 40).Close()
			p.FillPath(path, 0xABCDEFEF)
			stroke := tree.NewDrawPath().MoveTo(0, 60).LineTo(20, 60).LineTo(20, 75)
			p.StrokePath(stroke, 2, 0xFF0000FF)
			halign = int(p.TextWidth("hi", 12))
		})
	})
	if width != 120 || height != 80 {
		t.Fatalf("size = %v x %v", width, height)
	}
	if primary != m3.Light().Colors.Primary {
		t.Fatalf("primary = %08x", primary)
	}
	if halign <= 0 {
		t.Fatal("TextWidth returned zero")
	}
	// Background fill, then the painter's ops.
	found := map[string]bool{}
	var sawText, sawBitmap, sawArc, sawLine bool
	for i, op := range l.Ops {
		if i == 0 {
			if op.Rect != [4]float32{0, 0, 120, 80} || op.Radius[0] != 8 {
				t.Fatalf("background = %+v", op)
			}
			continue
		}
		if op.Clip != [4]float32{0, 0, 120, 80} || op.ClipRadius != 8 || op.ClipBox != [4]float32{0, 0, 120, 80} {
			t.Fatalf("op %d clip = %+v box=%v radius=%v", i, op.Clip, op.ClipBox, op.ClipRadius)
		}
		switch {
		case op.Rect == [4]float32{10, 20, 30, 40} && op.Color == 0xFF0000FF:
			found["rect"] = true
		case op.Rect == [4]float32{50, 10, 20, 16} && op.Radius[0] == 5 && op.Color == 0x00FF00FF:
			found["round"] = true
		case op.Shape == Circle && op.Rect == [4]float32{84, 24, 12, 12} && op.Color == 0x0000FFFF:
			found["circle"] = true
		case op.Shape == Arc:
			sawArc = true
			if op.Thickness != 3 || math.Abs(float64(op.StartAngle)-float64(math.Pi)) > 1e-5 {
				t.Fatalf("arc = %+v", op)
			}
		case op.Color == 0x112233FF && op.Rect == [4]float32{5, 68, 20, 4} && op.Radius[0] == 2:
			sawLine = true
		case op.Kind == Text:
			sawText = true
			if op.Text != "hi" || op.FontSize != 12 || op.Color != 0x010203FF {
				t.Fatalf("text = %+v", op)
			}
		case op.Kind == Bitmap:
			sawBitmap = true
			if op.Src == nil || op.Src.W < 10 || op.Src.H < 10 {
				t.Fatalf("bitmap = %+v", op)
			}
			if op.Rect != [4]float32{10, 10, 30, 30} {
				t.Fatalf("bitmap rect = %v", op.Rect)
			}
			// A filled square covers its middle pixel.
			i := ((op.Src.H/2)*op.Src.W + op.Src.W/2) * 4
			if op.Src.Pix[i+3] != 0xEF {
				t.Fatalf("bitmap alpha = %d, want 0xef", op.Src.Pix[i+3])
			}
		}
	}
	for _, k := range []string{"rect", "round", "circle"} {
		if !found[k] {
			t.Errorf("missing %s op", k)
		}
	}
	if !sawArc || !sawLine || !sawText || !sawBitmap {
		t.Fatalf("ops = arc:%v line:%v text:%v bitmap:%v", sawArc, sawLine, sawText, sawBitmap)
	}
}

func TestCanvasFillPathHole(t *testing.T) {
	l := canvasList(t, `Window { Canvas { id: cv width: 40 height: 40 } }`, 100, 100, func(cv *tree.Canvas) {
		cv.SetPainter(func(p tree.CanvasPainter) {
			path := tree.NewDrawPath().
				MoveTo(0, 0).LineTo(20, 0).LineTo(20, 20).LineTo(0, 20).Close().
				MoveTo(5.5, 5).LineTo(5.5, 15).LineTo(14.5, 15).LineTo(14.5, 5).Close()
			p.FillPath(path, 0xFF0000FF)
		})
	})
	var op Op
	for _, o := range l.Ops {
		if o.Kind == Bitmap {
			op = o
		}
	}
	if op.Src == nil {
		t.Fatal("no bitmap op emitted")
	}
	at := func(x, y int) byte { return op.Src.Pix[(y*op.Src.W+x)*4+3] }
	if at(2, 2) != 255 {
		t.Fatalf("outer ring alpha = %d", at(2, 2))
	}
	if at(10, 10) != 0 {
		t.Fatalf("hole alpha = %d, want 0", at(10, 10))
	}
	// The hole's fractional left edge anti-aliases in column 5.
	if a := at(5, 10); a == 0 || a == 255 {
		t.Fatalf("expected a partially covered pixel near the hole, got %d", a)
	}
}

func TestCanvasStrokePathEmitsCapsuleAndJoin(t *testing.T) {
	l := canvasList(t, `Window { Canvas { id: cv width: 60 height: 40 } }`, 100, 100, func(cv *tree.Canvas) {
		cv.SetPainter(func(p tree.CanvasPainter) {
			path := tree.NewDrawPath().MoveTo(5, 5).LineTo(35, 5).LineTo(35, 30)
			p.StrokePath(path, 4, 0xFF0000FF)
		})
	})
	lines, dots := 0, 0
	for _, op := range l.Ops {
		if op.Kind != Fill {
			continue
		}
		if op.Shape == Circle {
			dots++
		} else if op.Shape == RoundedRect {
			lines++
		}
	}
	if lines != 2 || dots != 1 {
		t.Fatalf("lines=%d dots=%d", lines, dots)
	}
}

func TestCanvasCallbackCanBeCleared(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window { Canvas { id: cv width: 20 height: 20 } }`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	cv := tr.Root.Kids()[0].Node().(*tree.Canvas)
	cv.SetPainter(func(p tree.CanvasPainter) { p.Rect(0, 0, 10, 10, 0xFFFFFFFF) })
	cv.SetPainter(nil)
	layout.New(nil).Layout(tr.Root, 100, 100)
	l := &List{}
	l.Build(tr, 100, 100)
	if len(l.Ops) != 0 {
		t.Fatalf("cleared canvas drew %d ops", len(l.Ops))
	}
}
