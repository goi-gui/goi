package tree

import (
	"strconv"
	"testing"
)

func TestChartZoomAndBrushState(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		LineChart {
			id:         c
			width:      400
			height:     240
			zoomable:   true
			brushable:  true
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("c")
	lc := n.(*LineChart)
	c := lc.ChartCore()
	if !c.Zoomable.Get() || !c.Brushable.Get() {
		t.Fatalf("zoomable/brushable = %v/%v", c.Zoomable.Get(), c.Brushable.Get())
	}
	cats := make([]string, 10)
	vals := make([]float64, 10)
	for i := range cats {
		cats[i] = "c" + strconv.Itoa(i)
		vals[i] = float64(i * 10)
	}
	c.SetData(ChartData{Categories: cats, Series: []Series{{Values: vals}}})
	if c.TotalCategories() != 10 || c.CategoryCount() != 10 || c.Zoomed() {
		t.Fatalf("initial view: total=%d count=%d zoomed=%v", c.TotalCategories(), c.CategoryCount(), c.Zoomed())
	}
	c.SetZoomRange(2, 6)
	if lo, hi := c.ZoomRange(); lo != 2 || hi != 6 || c.CategoryCount() != 4 || !c.Zoomed() {
		t.Fatalf("zoomed view = %d..%d count=%d zoomed=%v", lo, hi, c.CategoryCount(), c.Zoomed())
	}
	if c.CategoryLabel(0) != "c2" || c.OriginalCategory(3) != 5 {
		t.Fatalf("mapping label=%q original=%d", c.CategoryLabel(0), c.OriginalCategory(3))
	}
	if v, ok := c.DataAt(0, 1); !ok || v != 30 {
		t.Fatalf("DataAt(0,1) = %v %v, want 30", v, ok)
	}
	c.SetZoomRange(0, 10)
	if c.Zoomed() || c.CategoryCount() != 10 {
		t.Fatalf("full range did not clear zoom: zoomed=%v count=%d", c.Zoomed(), c.CategoryCount())
	}
	c.SetZoomRange(2, 6)
	c.ResetZoom()
	if c.Zoomed() {
		t.Fatal("ResetZoom left chart zoomed")
	}

	c.SetBrushRange(3, 7)
	if lo, hi, ok := c.BrushSelection(); !ok || lo != 3 || hi != 7 {
		t.Fatalf("brush = %d..%d ok=%v", lo, hi, ok)
	}
	c.ClearBrush()
	if _, _, ok := c.BrushSelection(); ok {
		t.Fatal("ClearBrush left a selection")
	}
	var got [2]int
	c.OnBrush(func(lo, hi int) { got = [2]int{lo, hi} })
	c.BrushEvent.Emit([2]int{1, 4})
	if got != [2]int{1, 4} {
		t.Fatalf("brush event = %v", got)
	}
}
