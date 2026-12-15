package ui

import (
	"fmt"
	"image"
	"io"
	"path/filepath"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

var perfSink int

func perfWindow(b *testing.B, src string, w, h float64) (*App, *Window, *interactor) {
	b.Helper()
	a := newHeadlessApp()
	f, diag := syntax.Parse([]byte(src))
	if !diag.Empty() {
		b.Fatalf("%v", diag)
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		b.Fatalf("%v", diag)
	}
	scopes, err := setup.NewFile(f)
	if err != nil {
		b.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Marked: a.markDirty, Setup: scopes.For, SetupHas: scopes.Has})
	if err != nil {
		b.Fatal(err)
	}
	scopes.Bind(tr)
	win := &Window{tree: tr, app: a, title: tr.Root.Title.Get()}
	a.win = win
	in := &interactor{app: a, tree: tr}
	in.viewportW, in.viewportH = w, h
	layout.New(textMeasurer{}).Layout(tr.Root, w, h)
	return a, win, in
}

func BenchmarkFeature_TextWordSelection(b *testing.B) {
	s := "The quick brown fox jumps over the lazy dog — مرحبا بالعالم! שלום עולם, foo_bar123 baz. "
	for len(s) < 2048 {
		s += s
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for i := 0; i < b.N; i++ {
		c := 0
		for c < len(s)-32 {
			c = nextWord(s, c)
			c = nextWordEnd(s, c)
		}
		n := len(s) - 1
		for n > 16 {
			n = prevWord(s, n)
		}
		sink += c + n
	}
	perfSink = sink
}

func BenchmarkFeature_StoreWatch(b *testing.B) {
	_, win, _ := perfWindow(b, `store Test {
	count int
	rows []row
}
type row struct { id string label string }
Window {
	Column {
		Text { id: label text: "0" }
		for _, r := range store.Test.rows {
			Text { text: r.label }
		}
	}
}`, 320, 240)
	st := win.Store("Test")
	_ = st.Watch("count", func() { perfSink++ })
	_ = st.Watch("count", func() { perfSink += 2 })
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.SetData("count", i%5)
		win.tree.DrainWatch()
	}
}

func BenchmarkFeature_InspectAt(b *testing.B) {
	var src string
	src = `Window { Column { padding: 10 gap: 6 `
	for i := 0; i < 30; i++ {
		src += fmt.Sprintf(`Button { id: b%d label: "Button" width: 180 height: 24 } `, i)
	}
	src += ` } }`
	_, win, _ := perfWindow(b, src, 300, 900)
	pts := [][2]float64{{20, 20}, {60, 120}, {120, 300}, {40, 600}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pt := pts[i%len(pts)]
		if info, ok := win.InspectAt(pt[0], pt[1]); ok {
			perfSink += len(info.Kind) + len(info.ID)
		}
	}
}

func BenchmarkFeature_WindowState(b *testing.B) {
	path := filepath.Join(b.TempDir(), "window-state.json")
	st := savedWindowState{X: 120, Y: 80, W: 1280, H: 720, Maximized: true}
	if err := saveDesktopWindowStateTo(path, st); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := saveDesktopWindowStateTo(path, st); err != nil {
			b.Fatal(err)
		}
		got, ok := loadDesktopWindowStateFrom(path)
		if !ok || got != st {
			b.Fatalf("state = %+v ok=%v", got, ok)
		}
	}
}

func BenchmarkFeature_BackgroundJobs(b *testing.B) {
	path := filepath.Join(b.TempDir(), "jobs.json")
	SetBackgroundJobStorePath(path)
	defer func() {
		SetBackgroundJobStorePath("")
		backgroundJobMu.Lock()
		backgroundJobs = nil
		backgroundJobLoaded = false
		backgroundJobMu.Unlock()
	}()
	backgroundJobMu.Lock()
	backgroundJobLoaded = true
	backgroundJobs = map[string]*BackgroundJob{}
	for i := 0; i < 16; i++ {
		id := "job-" + string(rune('a'+i)) + "-payload"
		backgroundJobs[id] = &BackgroundJob{
			ID: id, Name: "sync", Payload: `{"page":1,"filter":"all"}`,
			MaxAttempts: 3, Attempts: 1, Status: "queued",
		}
	}
	backgroundJobMu.Unlock()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		backgroundJobMu.Lock()
		err := saveBackgroundJobsLocked()
		backgroundJobLoaded = false
		backgroundJobs = nil
		backgroundJobRecovered = nil
		loadBackgroundJobsLocked()
		n := len(backgroundJobs)
		backgroundJobMu.Unlock()
		if err != nil {
			b.Fatal(err)
		}
		if n == 0 {
			b.Fatal("empty after load")
		}
	}
}

func BenchmarkFeature_Accessibility(b *testing.B) {
	_, win, _ := perfWindow(b, `Window { Column { padding: 10 gap: 8
		Stepper { width: 300 active: 1 Step { label: "Account" } Step { label: "Profile" } Step { label: "Done" } }
		Timeline { width: 300 TimelineItem { time: "09:00" label: "Build" } TimelineItem { label: "Deploy" } }
		TransferList { width: 300 options: ["Alpha", "Beta", "Gamma"] selectedIndices: [2] }
		TreeTable { width: 300 height: 160 selectable: single
			TableColumn { label: "Name" width: 150 }
			TableColumn { label: "Kind" width: 150 }
			TableRow { expanded: true TableCell { value: "Root" Text { text: "Root" } } TableCell { value: "Folder" Text { text: "Folder" } } }
		}
		HeatmapChart { width: 300 height: 120 axis: true }
		Slider { width: 300 value: 40 }
		Rating { value: 3 stars: 5 }
	} }`, 360, 640)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		nodes := AccessibilityTree(win)
		perfSink += len(nodes)
	}
}

func BenchmarkFeature_PDFWrite(b *testing.B) {
	base := makePattern()
	pages := []PDFPage{{Image: base}, {Image: base}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := WritePDFPages(io.Discard, pages, PDFOptions{Header: "Perf", Footer: "Footer", PageNumbers: true}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFeature_SwipePullGestures(b *testing.B) {
	_, win, in := perfWindow(b, `Window { Column { width: 400 height: 420
		Dismissible { id: d width: 360 height: 80
			Button { id: row label: "Swipe me" width: 100% height: 80 }
		}
		RefreshIndicator { id: r width: 360 height: 300
			Column { width: 360 height: 300 scroll: true
				Text { text: "one" height: 40 }
				Text { text: "two" height: 700 }
			}
		}
	} }`, 400, 420)
	d := MustByID[*Dismissible](win, "d")
	row := MustByID[*Button](win, "row")
	ri := MustByID[*RefreshIndicator](win, "r")
	rb := absoluteRect(row)
	rr := absoluteRect(ri)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		in.MouseDown(rb.X+100, rb.Y+40, 0, false)
		in.MouseMove(rb.X+60, rb.Y+40)
		in.MouseMove(rb.X-60, rb.Y+40)
		in.MouseUp(rb.X-60, rb.Y+40, 0)
		in.tickDismiss(0.25)
		d.Reset()
		x, y := rr.X+rr.W/2, rr.Y+40
		in.MouseDown(x, y, 0, false)
		in.MouseMove(x, y+50)
		in.MouseMove(x, y+170)
		in.MouseUp(x, y+170, 0)
		ri.Refreshing.Set(false)
	}
}

func makePattern() *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, 240, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 240; x++ {
			i := y*m.Stride + x*4
			m.Pix[i] = uint8((x*3 + y*5) % 255)
			m.Pix[i+1] = uint8((x*7 + y*2) % 255)
			m.Pix[i+2] = uint8((x + y*11) % 255)
			m.Pix[i+3] = 255
		}
	}
	return m
}
