package paint

import (
	"math"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/chart"
	"github.com/goi-gui/goi/internal/tree"
)

func TestHeatmapChartLayoutHitAndPaint(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"Mon", "Tue", "Wed"},
		Series: []tree.Series{
			{Label: "AM", Values: []float64{1, 2, 3}},
			{Label: "PM", Values: []float64{4, 5, 6}},
		},
	}
	tr, l := chartNode(t, "HeatmapChart", "grid: true axis: true values: true", data, 300, 200)
	c := core(t, tr)
	r := c.Base().Bounds()
	lay := chart.LayoutOf(c, r)
	if len(lay.Cells) != 2 || len(lay.Cells[0]) != 3 {
		t.Fatalf("cells = %d rows, want 2x3", len(lay.Cells))
	}
	for s := range lay.Cells {
		for i, cell := range lay.Cells[s] {
			if cell.W <= 0 || cell.H <= 0 {
				t.Fatalf("cell %d,%d has size %vx%v", s, i, cell.W, cell.H)
			}
			hs, hi := chart.Hit(c, r, cell.X+cell.W/2, cell.Y+cell.H/2)
			if hs != s || hi != i {
				t.Fatalf("hit in cell %d,%d = (%d,%d)", s, i, hs, hi)
			}
		}
	}
	if s, i := chart.Hit(c, r, r.X+1, r.Y+1); s != -1 || i != -1 {
		t.Fatalf("outside heatmap hit = (%d,%d)", s, i)
	}
	if lay.Max != 6 || lay.Min != 1 {
		t.Fatalf("range = %v..%v, want 1..6", lay.Min, lay.Max)
	}
	var texts []string
	for _, op := range l.Ops {
		if op.Kind == Text && !op.Icon {
			texts = append(texts, op.Text)
		}
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"Mon", "Tue", "Wed", "AM", "PM", "1", "6"} {
		if !strings.Contains(joined, want) {
			t.Errorf("heatmap text %q missing from %v", want, texts)
		}
	}
}

func TestFunnelChartLayoutHitAndPaint(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"Visit", "Signup", "Buy"},
		Series:     []tree.Series{{Label: "2026", Values: []float64{100, 60, 25}}},
	}
	tr, l := chartNode(t, "FunnelChart", "values: true", data, 300, 220)
	c := core(t, tr)
	r := c.Base().Bounds()
	lay := chart.LayoutOf(c, r)
	if len(lay.Funnel) != 3 {
		t.Fatalf("stages = %d, want 3", len(lay.Funnel))
	}
	for i, stage := range lay.Funnel {
		if stage.W <= 0 || stage.H <= 0 {
			t.Fatalf("stage %d has size %vx%v", i, stage.W, stage.H)
		}
		if stage.X < r.X || stage.X+stage.W > r.Right()+0.01 {
			t.Fatalf("stage %d spills out of the chart: %+v", i, stage)
		}
		if hs, hi := chart.Hit(c, r, stage.X+stage.W/2, stage.Y+stage.H/2); hs != 0 || hi != i {
			t.Fatalf("stage %d hit = (%d,%d)", i, hs, hi)
		}
	}
	if !(lay.FunnelTop[0] > lay.FunnelTop[1] && lay.FunnelTop[1] > lay.FunnelTop[2]) {
		t.Fatalf("funnel widths not decreasing: %v", lay.FunnelTop)
	}
	var texts []string
	for _, op := range l.Ops {
		if op.Kind == Text && !op.Icon {
			texts = append(texts, op.Text)
		}
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"Visit", "Signup", "Buy", "100%"} {
		if !strings.Contains(joined, want) {
			t.Errorf("funnel text %q missing from %v", want, texts)
		}
	}
}

func TestTreemapChartLayoutHitAndPaint(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"A", "B", "C", "D"},
		Series: []tree.Series{
			{Label: "Size", Values: []float64{50, 30, 15, 5}, Colors: []uint32{0xAA0000FF, 0x00AA00FF, 0x0000AAFF, 0xAAAA00FF}},
		},
	}
	tr, l := chartNode(t, "TreemapChart", "grid: true values: true", data, 320, 220)
	c := core(t, tr)
	r := c.Base().Bounds()
	lay := chart.LayoutOf(c, r)
	if len(lay.Tiles) != 4 {
		t.Fatalf("tiles = %d, want 4", len(lay.Tiles))
	}
	areas := make([]float64, 4)
	for i, tile := range lay.Tiles {
		if tile.W <= 0 || tile.H <= 0 {
			t.Fatalf("tile %d has size %vx%v", i, tile.W, tile.H)
		}
		areas[i] = tile.W * tile.H
		if hs, hi := chart.Hit(c, r, tile.X+tile.W/2, tile.Y+tile.H/2); hs != 0 || hi != i {
			t.Fatalf("tile %d hit = (%d,%d)", i, hs, hi)
		}
		if tile.X < r.X-0.01 || tile.Y < r.Y-0.01 || tile.X+tile.W > r.Right()+0.01 || tile.Y+tile.H > r.Bottom()+0.01 {
			t.Fatalf("tile %d outside the chart: %+v", i, tile)
		}
	}
	if !(areas[0] > areas[1] && areas[1] > areas[2] && areas[2] > areas[3]) {
		t.Fatalf("tile areas do not follow values: %v", areas)
	}
	if math.Abs(areas[0]/areas[1]-50.0/30.0) > 0.08 {
		t.Fatalf("area ratio = %v, want about 50/30 = 1.67", areas[0]/areas[1])
	}
	var texts []string
	for _, op := range l.Ops {
		if op.Kind == Text && !op.Icon {
			texts = append(texts, op.Text)
		}
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"A", "B", "C", "D", "50"} {
		if !strings.Contains(joined, want) {
			t.Errorf("treemap text %q missing from %v", want, texts)
		}
	}

	// A zero or negative value leaves its tile empty and unpainted.
	zero := tree.ChartData{
		Categories: []string{"X", "Y", "Z"},
		Series:     []tree.Series{{Values: []float64{10, 0, 5}}},
	}
	tz, _ := chartNode(t, "TreemapChart", "", zero, 300, 200)
	cz := core(t, tz)
	rz := cz.Base().Bounds()
	lz := chart.LayoutOf(cz, rz)
	if len(lz.Tiles) != 3 || lz.Tiles[1].W != 0 || lz.Tiles[1].H != 0 {
		t.Fatalf("zero-value tile = %+v", lz.Tiles)
	}
	if s, i := chart.Hit(cz, rz, rz.X+rz.W/2, rz.Y+rz.H/2); s == 0 && i == 1 {
		t.Fatal("an empty tile was hit")
	}
}

func TestCandlestickChartLayoutHitAndPaint(t *testing.T) {
	data := tree.ChartData{
		Categories: []string{"Mon", "Tue", "Wed"},
		Series: []tree.Series{
			{Label: "Open", Values: []float64{100, 102, 104}},
			{Label: "High", Values: []float64{110, 112, 108}},
			{Label: "Low", Values: []float64{95, 99, 100}},
			{Label: "Close", Values: []float64{108, 101, 106}},
		},
	}
	tr, l := chartNode(t, "CandlestickChart", "grid: true axis: true", data, 320, 220)
	c := core(t, tr)
	r := c.Base().Bounds()
	lay := chart.LayoutOf(c, r)
	if len(lay.Candles) != 3 {
		t.Fatalf("candles = %d, want 3", len(lay.Candles))
	}
	first := lay.Candles[0]
	if !first.Up || first.OpenY <= first.CloseY {
		t.Fatalf("first candle = %+v, want rising body", first)
	}
	if first.HighY > math.Min(first.OpenY, first.CloseY) || first.LowY < math.Max(first.OpenY, first.CloseY) {
		t.Fatalf("first wick does not span the body: %+v", first)
	}
	second := lay.Candles[1]
	if second.Up || second.OpenY >= second.CloseY {
		t.Fatalf("second candle = %+v, want falling body", second)
	}
	for i, cd := range lay.Candles {
		if cd.Body.W <= 0 || cd.Body.H <= 0 {
			t.Fatalf("candle %d body = %+v", i, cd.Body)
		}
		if hs, hi := chart.Hit(c, r, cd.X, cd.Body.Y+cd.Body.H/2); hs != 0 || hi != i {
			t.Fatalf("candle %d hit = (%d,%d)", i, hs, hi)
		}
	}
	var texts []string
	up, down := 0, 0
	for _, op := range l.Ops {
		if op.Kind == Text && !op.Icon {
			texts = append(texts, op.Text)
		}
		if op.Kind == Fill {
			switch op.Color {
			case l.Theme.Colors.Primary:
				up++
			case l.Theme.Colors.Error:
				down++
			}
		}
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"Mon", "Tue", "Wed"} {
		if !strings.Contains(joined, want) {
			t.Errorf("axis label %q missing from %v", want, texts)
		}
	}
	if up == 0 || down == 0 {
		t.Fatalf("candle fills: up=%d down=%d, want both colours", up, down)
	}
}
