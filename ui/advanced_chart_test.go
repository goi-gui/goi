package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

func TestAdvancedChartsClickAndHover(t *testing.T) {
	for _, kind := range []string{"HeatmapChart", "FunnelChart", "TreemapChart"} {
		t.Run(kind, func(t *testing.T) {
			in, c := chartFixture(t, kind)
			c.SetData(tree.ChartData{
				Categories: []string{"A", "B", "C"},
				Series: []tree.Series{
					{Label: "One", Values: []float64{10, 40, 20}},
					{Label: "Two", Values: []float64{5, 15, 30}},
				},
			})
			r := absoluteRect(c.Node())
			lay := paint.ChartLayoutOf(c, tree.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H})
			var x, y float64
			wantSeries, wantIndex := 0, 1
			switch kind {
			case "HeatmapChart":
				cell := lay.Cells[1][2]
				x, y = cell.X+cell.W/2, cell.Y+cell.H/2
				wantSeries, wantIndex = 1, 2
			case "FunnelChart":
				stage := lay.Funnel[1]
				x, y = stage.X+stage.W/2, stage.Y+stage.H/2
			case "TreemapChart":
				tile := lay.Tiles[1]
				x, y = tile.X+tile.W/2, tile.Y+tile.H/2
			}
			picked := -1
			c.OnSelect(func(i int) { picked = i })
			in.MouseMove(x, y)
			if c.HoverSeries != wantSeries || c.HoverIndex != wantIndex {
				t.Fatalf("hover = (%d,%d), want (%d,%d)", c.HoverSeries, c.HoverIndex, wantSeries, wantIndex)
			}
			in.MouseDown(x, y, 0, false)
			in.MouseUp(x, y, 0)
			if picked != wantIndex || c.SelectedSeries != wantSeries || c.SelectedIndex != wantIndex {
				t.Fatalf("selection = picked %d state (%d,%d), want %d/(%d,%d)",
					picked, c.SelectedSeries, c.SelectedIndex, wantIndex, wantSeries, wantIndex)
			}
		})
	}
}

func TestCandlestickChartClick(t *testing.T) {
	in, c := chartFixture(t, "CandlestickChart")
	c.SetData(tree.ChartData{
		Categories: []string{"Mon", "Tue", "Wed"},
		Series: []tree.Series{
			{Label: "Open", Values: []float64{100, 102, 104}},
			{Label: "High", Values: []float64{110, 112, 108}},
			{Label: "Low", Values: []float64{95, 99, 100}},
			{Label: "Close", Values: []float64{108, 101, 106}},
		},
	})
	r := absoluteRect(c.Node())
	lay := paint.ChartLayoutOf(c, tree.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H})
	cd := lay.Candles[1]
	x, y := cd.X, cd.Body.Y+cd.Body.H/2
	picked := -1
	c.OnSelect(func(i int) { picked = i })
	in.MouseMove(x, y)
	if c.HoverIndex != 1 {
		t.Fatalf("hover index = %d, want 1", c.HoverIndex)
	}
	in.MouseDown(x, y, 0, false)
	in.MouseUp(x, y, 0)
	if picked != 1 || c.SelectedSeries != 0 || c.SelectedIndex != 1 {
		t.Fatalf("selection = picked %d state (%d,%d)", picked, c.SelectedSeries, c.SelectedIndex)
	}
}
