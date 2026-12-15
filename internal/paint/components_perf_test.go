package paint

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

func perfTree(b *testing.B, src string) *tree.Tree {
	b.Helper()
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		b.Fatalf("design: %v", diag)
	}
	return tr
}

func perfFrame(b *testing.B, tr *tree.Tree, w, h float64) {
	b.Helper()
	e := layout.New(nil)
	l := &List{Theme: m3.Light()}
	e.Layout(tr.Root, w, h)
	l.Build(tr, w, h)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Layout(tr.Root, w, h)
		l.Build(tr, w, h)
	}
}

func BenchmarkComp_SnackbarBannerSelectPaginationSplitView(b *testing.B) {
	tr := perfTree(b, `Window { Column { padding: 10 gap: 8
		Snackbar { label: "Deleted" action: "Undo" width: 360 }
		Banner { label: "Update ready" action: "Restart" width: 360 }
		Select { width: 360 label: "Country" options: ["Türkiye", "Deutschland", "France", "Spain", "Italy"] }
		Pagination { pages: 20 page: 2 width: 360 }
		SplitView { width: 360 height: 120 ratio: 0.5 divider: 8 Column { Text { text: "Left" } } Column { Text { text: "Right" } } }
	} }`)
	perfFrame(b, tr, 420, 500)
}

func BenchmarkComp_AccordionRatingTreeNumberOTP(b *testing.B) {
	tr := perfTree(b, `Window { Column { padding: 10 gap: 8
		Accordion { label: "Details" width: 360 expanded: true Text { text: "Body" } }
		Rating { value: 3 stars: 5 }
		TreeView { width: 360 TreeItem { label: "Documents" expanded: true leadingIcon: "folder" TreeItem { label: "Report.pdf" } TreeItem { label: "Notes.txt" } } }
		NumberField { label: "Quantity" value: 3 width: 240 }
		OTPField { length: 6 value: "1234" supporting: "Code" width: 260 }
	} }`)
	perfFrame(b, tr, 420, 500)
}

func BenchmarkComp_StepperTimelineTransferList(b *testing.B) {
	tr := perfTree(b, `Window { Column { padding: 10 gap: 8
		Stepper { width: 360 active: 1 Step { label: "Account" } Step { label: "Profile" supporting: "Name" } Step { label: "Done" } }
		Timeline { width: 360 TimelineItem { time: "09:00" label: "Build" supporting: "main" } TimelineItem { label: "Tests" icon: "error" error: true } TimelineItem { label: "Deploy" } }
		TransferList { width: 360 options: ["Alpha", "Beta", "Gamma", "Delta"] selectedIndices: [3] }
	} }`)
	perfFrame(b, tr, 420, 520)
}

func BenchmarkComp_QRCodeBarcode(b *testing.B) {
	tr := perfTree(b, `Window { Column { padding: 10 gap: 8
		QRCode { width: 200 height: 200 data: "https://goi.example/components/qrcode" }
		Barcode { width: 320 height: 80 data: "GOI-128-2026-001" }
	} }`)
	perfFrame(b, tr, 400, 400)
}

func BenchmarkComp_TreeTable(b *testing.B) {
	var rows strings.Builder
	for r := 0; r < 12; r++ {
		fmt.Fprintf(&rows, `TableRow { expanded: true TableCell { value: "Root %d" Text { text: "Root %d" } } TableCell { value: "Folder" Text { text: "Folder" } }
			TableRow { TableCell { value: "Child %d" Text { text: "Child %d" } } TableCell { value: "File" Text { text: "File" } } } }
`, r, r, r, r)
	}
	tr := perfTree(b, `Window { TreeTable { width: 420 height: 400 selectable: single
		TableColumn { label: "Name" width: 220 }
		TableColumn { label: "Kind" width: 200 }
		`+rows.String()+`
	} }`)
	perfFrame(b, tr, 480, 500)
}

func setChartData(tr *tree.Tree, id string, data tree.ChartData) {
	n, ok := tr.ByID(id)
	if !ok {
		panic("no chart " + id)
	}
	h, ok := n.(interface{ ChartCore() *tree.Chart })
	if !ok {
		panic("not chart " + id)
	}
	h.ChartCore().SetData(data)
}

func BenchmarkComp_NewCharts(b *testing.B) {
	cats := make([]string, 12)
	for i := range cats {
		cats[i] = fmt.Sprintf("C%d", i)
	}
	vals := func(base float64) []float64 {
		out := make([]float64, len(cats))
		for i := range out {
			out[i] = base + float64((i*37)%20)
		}
		return out
	}
	data := tree.ChartData{Categories: cats, Series: []tree.Series{
		{Label: "S1", Values: vals(10)}, {Label: "S2", Values: vals(5)},
	}}
	tr := perfTree(b, `Window { Column { padding: 10 gap: 8
		HeatmapChart { id: heat width: 360 height: 140 grid: true axis: true values: true }
		FunnelChart { id: funnel width: 360 height: 200 values: true }
		TreemapChart { id: tree width: 360 height: 200 values: true }
		CandlestickChart { id: candle width: 360 height: 200 grid: true axis: true }
		SankeyChart { id: sankey width: 360 height: 200 values: true }
	} }`)
	setChartData(tr, "heat", data)
	setChartData(tr, "funnel", tree.ChartData{Categories: []string{"Visit", "Signup", "Buy", "Repeat"}, Series: []tree.Series{{Label: "2026", Values: []float64{100, 60, 25, 12}}}})
	setChartData(tr, "tree", tree.ChartData{Categories: []string{"A", "B", "C", "D", "E"}, Series: []tree.Series{{Label: "Size", Values: []float64{40, 25, 18, 10, 7}}}})
	setChartData(tr, "candle", tree.ChartData{Categories: []string{"Mon", "Tue", "Wed", "Thu", "Fri"}, Series: []tree.Series{
		{Label: "O", Values: []float64{10, 12, 11, 14, 13}}, {Label: "H", Values: []float64{14, 15, 13, 16, 17}}, {Label: "L", Values: []float64{9, 10, 10, 12, 11}}, {Label: "C", Values: []float64{12, 11, 14, 13, 16}},
	}})
	if n, ok := tr.ByID("sankey"); ok {
		n.(*tree.SankeyChart).SetLinks([]tree.SankeyLinkData{
			{From: "A", To: "B", Value: 50}, {From: "A", To: "C", Value: 30},
			{From: "B", To: "D", Value: 45}, {From: "C", To: "D", Value: 25},
		})
	}
	perfFrame(b, tr, 420, 1000)
}

func BenchmarkComp_ChartZoomPanBrush(b *testing.B) {
	cats := make([]string, 200)
	vals := make([]float64, 200)
	for i := range cats {
		cats[i] = fmt.Sprintf("C%d", i)
		vals[i] = float64((i*37)%100) + 10
	}
	tr := perfTree(b, `Window { Column { padding: 10 gap: 8
		LineChart { id: line width: 420 height: 220 zoomable: true brushable: true grid: true axis: true legend: true }
		BarChart { id: bar width: 420 height: 220 zoomable: true brushable: true grid: true axis: true }
	} }`)
	data := tree.ChartData{Categories: cats, Series: []tree.Series{{Label: "S", Values: vals}}}
	setChartData(tr, "line", data)
	setChartData(tr, "bar", data)
	ln, _ := tr.ByID("line")
	lc := ln.(*tree.LineChart).ChartCore()
	bc := func() *tree.Chart { n, _ := tr.ByID("bar"); return n.(*tree.BarChart).ChartCore() }()
	lc.SetZoomRange(70, 130)
	lc.SetBrushRange(80, 120)
	bc.SetZoomRange(70, 130)
	bc.SetBrushRange(80, 120)
	perfFrame(b, tr, 460, 480)
}

func BenchmarkComp_MenubarContextSubmenus(b *testing.B) {
	tr := perfTree(b, `Window { Column {
		Menubar { width: 400
			MenuButton { id: file label: "File" open: true $menu { Menu {
				MenuItem { label: "New" }
				MenuItem { label: "Open" }
				MenuItem { label: "Export" $menu { Menu { MenuItem { label: "PDF" } MenuItem { label: "PNG" } } } }
			} } }
			MenuButton { label: "Edit" }
			MenuButton { label: "View" }
		}
		Rectangle { height: 300 }
	} }`)
	perfFrame(b, tr, 460, 360)
}

func BenchmarkComp_DateRangePicker(b *testing.B) {
	tr := perfTree(b, `Window { Column {
		DateRangePicker { id: range label: "Trip dates" start: "2026-11-10" end: "2026-11-20" width: 328 height: 480 }
	} }`)
	perfFrame(b, tr, 360, 560)
}

func BenchmarkComp_TableAdvanced(b *testing.B) {
	var rows strings.Builder
	for r := 0; r < 30; r++ {
		fmt.Fprintf(&rows, `TableRow { TableCell { value: "Name %d" Text { text: "Name %d" } } TableCell { value: "Role %d" Text { text: "Role %d" } } }
`, r, r, r, r)
	}
	tr := perfTree(b, `Window { Table { id: t width: 420 height: 360 scroll: true stickyHeader: true frozenColumns: 1 groupBy: "role"
		TableColumn { columnKey: "name" label: "Name" width: 180 sortable: true }
		TableColumn { columnKey: "role" label: "Role" width: 200 sortable: true }
		`+rows.String()+`
	} }`)
	perfFrame(b, tr, 460, 400)
}

func BenchmarkComp_GridSpans(b *testing.B) {
	tr := perfTree(b, `Window { Grid { width: 400 columns: 4 gap: 4
		Rectangle { colSpan: 2 rowSpan: 2 height: 80 background: #ff0000 }
		Rectangle { height: 40 background: #00ff00 }
		Rectangle { colSpan: 2 height: 40 background: #0000ff }
		Rectangle { height: 40 background: #ffff00 }
		Rectangle { rowSpan: 2 height: 80 background: #ff00ff }
		Rectangle { height: 40 background: #00ffff }
	} }`)
	perfFrame(b, tr, 440, 200)
}

func BenchmarkComp_Canvas(b *testing.B) {
	tr := perfTree(b, `Window { Column {
		Canvas { id: cv width: 360 height: 200 background: #ffffffff radius: 8 }
	} }`)
	n, _ := tr.ByID("cv")
	cv := n.(*tree.Canvas)
	for i := 0; i < 80; i++ {
		cv.SetPainter(func(p tree.CanvasPainter) {
			for j := 0; j < 40; j++ {
				x := float64(j * 8)
				p.Rect(x, 10, 6, 40, 0xFF0000FF)
				p.Circle(x+3, 80, 4, 0x00FF00FF)
				p.Line(x, 100, x+6, 140, 2, 0x0000FFFF)
			}
		})
	}
	perfFrame(b, tr, 400, 240)
}

func BenchmarkComp_TooltipCarouselRTL(b *testing.B) {
	tr := perfTree(b, `Window { direction: rtl Column { padding: 10 gap: 8
		Tooltip { width: 200 height: 60 text: "Saves to library" Text { text: "Hover me" } }
		Carousel { height: 200
			CarouselItem { width: 180 label: "One" Rectangle { background: #ff0000 } }
			CarouselItem { width: 180 label: "Two" Rectangle { background: #00ff00 } }
			CarouselItem { width: 180 label: "Three" Rectangle { background: #0000ff } }
		}
	} }`)
	perfFrame(b, tr, 500, 360)
}

func BenchmarkComp_Editors(b *testing.B) {
	var src strings.Builder
	src.WriteString("Window { Column { padding: 10 gap: 8\n")
	src.WriteString(`RichTextEditor { id: note width: 420 height: 180 }`)
	src.WriteString(`Code { language: go editable: true width: 420 height: 180 text: "`)
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&src, "func f%d(x int) int { return x + %d }\\n", i, i)
	}
	src.WriteString(`" }`)
	src.WriteString(`RichTextEditor { width: 420 height: 120 text: "mixed مرحبا emoji 😀 bold styles and a longer line of text for wrapping" }`)
	src.WriteString("\n} }")
	tr := perfTree(b, src.String())
	n, _ := tr.ByID("note")
	ed := n.(*tree.RichTextEditor)
	var spans []tree.Span
	for i := 0; i < 30; i++ {
		spans = append(spans, tree.Span{Text: fmt.Sprintf("run %d ", i), Bold: i%2 == 0}, tree.Span{Text: "مرحبا 😀 ", Italic: i%3 == 0})
	}
	ed.SetSpans(spans)
	perfFrame(b, tr, 460, 520)
}

func BenchmarkFeature_RTL(b *testing.B) {
	tr := perfTree(b, `Window { direction: rtl Column { padding: 10 gap: 8
		Text { text: "مرحبا بالعالم hello world" }
		Button { label: "إرسال" leadingIcon: "send" trailingIcon: "arrow_forward" width: 280 }
		TextField { label: "الاسم" text: "أحمد" leadingIcon: "person" width: 280 }
		SearchBar { width: 280 text: "بحث" }
		NumberField { width: 280 label: "العدد" value: 12 }
		TextArea { width: 280 height: 70 text: "سطر أول\nسطر ثانٍ" }
		Slider { width: 280 value: 35 }
		Rating { value: 4 stars: 5 }
		OTPField { length: 6 value: "1234" width: 260 }
		Grid { width: 280 columns: 3 gap: 6
			Rectangle { height: 24 }
			Rectangle { height: 24 }
			Rectangle { height: 24 }
		}
		Table { width: 280 height: 120
			TableColumn { label: "الاسم" width: 140 sortable: true }
			TableColumn { label: "الدور" width: 140 }
			TableRow { TableCell { value: "أحمد" Text { text: "أحمد" } } TableCell { value: "مطور" Text { text: "مطور" } } }
		}
		Row { width: 280 scroll: true
			Row { width: 600 height: 30 Text { text: "أفقياً بعيداً" } }
		}
	} }`)
	perfFrame(b, tr, 340, 760)
}
