package paint

import (
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/tree"
)

func TestZoomedChartLayoutAndBrushBand(t *testing.T) {
	cats := make([]string, 10)
	vals := make([]float64, 10)
	for i := range cats {
		cats[i] = "c" + string(rune('0'+i))
		vals[i] = float64(i * 10)
	}
	data := tree.ChartData{Categories: cats, Series: []tree.Series{{Values: vals}}}
	tr, _ := chartNode(t, "LineChart", "zoomable: true brushable: true", data, 400, 240)
	c := core(t, tr)
	c.SetZoomRange(2, 6)
	c.SetBrushRange(3, 4)
	r := c.Base().Bounds()
	lay := chart.LayoutOf(c, r)
	if len(lay.CatPos) != 4 {
		t.Fatalf("visible categories = %d, want 4", len(lay.CatPos))
	}
	if len(lay.Points) != 1 || len(lay.Points[0]) != 4 {
		t.Fatalf("points = %d series", len(lay.Points))
	}
	// The y coordinate of the first visible point must be the original c2
	// value (20), not c0 (0).
	if got := lay.Points[0][0].Y; math.Abs(got-chart.Pos(lay, 20)) > 0.01 {
		t.Fatalf("first point Y = %v, want %v", got, chart.Pos(lay, 20))
	}
	if hs, hi := chart.Hit(c, r, lay.CatPos[2], lay.Plot.Y+lay.Plot.H/2); hs != 0 || hi != 2 {
		t.Fatalf("zoomed hit = (%d,%d), want category 2", hs, hi)
	}
	l := &List{}
	l.Build(tr, 400, 260)
	band := withAlpha(l.Theme.Colors.Primary, 0.16)
	found := false
	for _, op := range l.Ops {
		if op.Kind == Fill && op.Color == band && op.Rect[3] > 50 {
			found = true
		}
	}
	if !found {
		t.Fatal("brush band was not painted")
	}
}
