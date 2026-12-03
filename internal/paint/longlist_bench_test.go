package paint

import (
	"strconv"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// longListTree builds a scrolling column of n rows, the shape a long list has:
// a fixed viewport, a scrollable body and most rows outside the frame.
func longListTree(b testing.TB, n int) *tree.Tree {
	b.Helper()
	var src strings.Builder
	src.WriteString("Window { Column { width: 400 height: 600 scroll: true")
	for i := 0; i < n; i++ {
		src.WriteString(" Row { height: 40 Text { text: \"row ")
		src.WriteString(strconv.Itoa(i))
		src.WriteString("\" } }")
	}
	src.WriteString(" } }")
	tr, diag := tree.BuildSource([]byte(src.String()), nil)
	if !diag.Empty() {
		b.Fatalf("%v", diag)
	}
	return tr
}

// BenchmarkPaintLongList is one paint of a list whose rows are mostly offscreen:
// what a scroll or a hover in a long list pays per frame.
func BenchmarkPaintLongList(b *testing.B) {
	tr := longListTree(b, 2000)
	layout.New(nil).Layout(tr.Root, 1024, 768)
	l := &List{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Build(tr, 1024, 768)
	}
	b.ReportMetric(float64(len(l.Ops)), "ops/frame")
}

// BenchmarkPaintLongListScrolled is the same list scrolled to the middle, so
// the cull cannot rely on the viewport starting at the content's top.
func BenchmarkPaintLongListScrolled(b *testing.B) {
	tr := longListTree(b, 2000)
	layout.New(nil).Layout(tr.Root, 1024, 768)
	col := tr.Root.Kids()[0]
	col.Base().SetScrollOffset(20000)
	l := &List{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Build(tr, 1024, 768)
	}
	b.ReportMetric(float64(len(l.Ops)), "ops/frame")
}

// longStoreTree builds a store-backed list of n rows, optionally windowed. The
// rows come from data rather than a written-out design, which is how an app
// with a long list actually builds one.
func longStoreTree(tb testing.TB, n int, virtual bool) *tree.Tree {
	tb.Helper()
	mode := "none"
	if virtual {
		mode = "auto"
	}
	tr, diag := tree.BuildSource([]byte(`store Test { items []string }
Window {
	Column {
		id:      page
		width:   400
		height:  600
		scroll:  true
		virtual: `+mode+`
		for _, item := range store.Test.items {
			Text { key: item text: item height: 40 }
		}
	}
}`), nil)
	if !diag.Empty() {
		tb.Fatalf("%v", diag)
	}
	items := make([]string, n)
	for i := range items {
		items[i] = strconv.Itoa(i)
	}
	tr.SetStoreData("Test", "items", items)
	return tr
}

func benchmarkStoreFrame(b *testing.B, n int, virtual bool) {
	tr := longStoreTree(b, n, virtual)
	lay := layout.New(nil)
	lay.Layout(tr.Root, 1024, 768)
	page, _ := tr.ByID("page")
	page.Base().SetScrollOffsetFor(tree.AxisY, 100000)
	lay.Layout(tr.Root, 1024, 768)
	l := &List{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lay.Layout(tr.Root, 1024, 768)
		l.Build(tr, 1024, 768)
	}
	b.ReportMetric(float64(len(l.Ops)), "ops/frame")
}

// BenchmarkFullListFrame is the 5000-row baseline: layout walks every row even
// though paint culls almost all of them.
func BenchmarkFullListFrame(b *testing.B) { benchmarkStoreFrame(b, 5000, false) }

// BenchmarkVirtualListFrame is the same list with virtual: auto, so layout only
// sees the rows in view.
func BenchmarkVirtualListFrame(b *testing.B) { benchmarkStoreFrame(b, 5000, true) }

// BenchmarkVirtualList100kFrame is the same frame with 100,000 rows: the build
// and layout cost should stay the size of the window, not the data.
func BenchmarkVirtualList100kFrame(b *testing.B) { benchmarkStoreFrame(b, 100000, true) }

// BenchmarkVirtualListScrollFrame is a real scroll frame: the offset moves far
// enough to cross into new rows, so the fill, measurement and layout all run.
func BenchmarkVirtualListScrollFrame(b *testing.B) {
	tr := longStoreTree(b, 100000, true)
	lay := layout.New(nil)
	lay.Layout(tr.Root, 1024, 768)
	page, _ := tr.ByID("page")
	page.Base().SetScrollOffsetFor(tree.AxisY, 4000)
	lay.Layout(tr.Root, 1024, 768)
	l := &List{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		page.Base().SetScrollOffsetFor(tree.AxisY, float64((i+2)%2000)*4000)
		lay.Layout(tr.Root, 1024, 768)
		l.Build(tr, 1024, 768)
	}
	b.ReportMetric(float64(len(l.Ops)), "ops/frame")
}
