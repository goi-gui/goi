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
