package ui

import (
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/platform"
)

// TestWebviewURLExtractsEmbeddedPage: a goi:// page keeps its sibling CSS and
// scripts because the whole container is written to one temp directory, and
// the directory goes away with the views.
func TestWebviewURLExtractsEmbeddedPage(t *testing.T) {
	a := newHeadlessApp()
	a.assets = fstest.MapFS{
		"ui/docs/index.html": &fstest.MapFile{Data: []byte("<link rel=stylesheet href=style.css>")},
		"ui/docs/style.css":  &fstest.MapFile{Data: []byte("body{margin:0}")},
		"odd/a#b.html":       &fstest.MapFile{Data: []byte("x")},
	}
	url, err := a.webviewURL("goi://ui/docs/index.html")
	if err != nil {
		t.Fatalf("goi://: %v", err)
	}
	if !strings.HasPrefix(url, "file:///") {
		t.Fatalf("url = %q, want a three-slash file URL", url)
	}
	parsed, err := neturl.Parse(url)
	if err != nil || parsed.Path == "" {
		t.Fatalf("url = %q does not parse: %v", url, err)
	}
	index := parsed.Path
	got, err := os.ReadFile(index)
	if err != nil || string(got) != "<link rel=stylesheet href=style.css>" {
		t.Fatalf("index content = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(index), "style.css")); err != nil {
		t.Fatalf("the sibling asset did not land next to the page: %v", err)
	}

	// A second asset reuses the same directory rather than copying twice.
	url2, err := a.webviewURL("goi://ui/docs/style.css")
	if err != nil {
		t.Fatalf("second goi://: %v", err)
	}
	parsed2, err := neturl.Parse(url2)
	if err != nil {
		t.Fatalf("second url = %q does not parse: %v", url2, err)
	}
	if filepath.Dir(parsed2.Path) != filepath.Dir(index) {
		t.Fatal("the second asset was extracted to a different directory")
	}

	// A plain URL is passed straight through.
	if got, err := a.webviewURL("https://example.com/x"); err != nil || got != "https://example.com/x" {
		t.Fatalf("https url = %q, %v", got, err)
	}

	// A missing entry is an error, not an empty page.
	if _, err := a.webviewURL("goi://ui/docs/missing.html"); err == nil {
		t.Fatal("a missing embedded page loaded without an error")
	}

	// A path that walks out of the design is refused: goi:// is the design
	// container, not the file system.
	if _, err := a.webviewURL("goi://../../../../etc/hostname"); err == nil {
		t.Fatal("goi://.. escaped the design container")
	}

	// A name with URL syntax characters survives the trip to a file URL.
	url3, err := a.webviewURL("goi://odd/a#b.html")
	if err != nil {
		t.Fatalf("odd name: %v", err)
	}
	if !strings.Contains(url3, "%23") {
		t.Fatalf("url = %q does not escape #", url3)
	}

	a.closeWebviews()
	if a.webviewDir != "" {
		t.Fatalf("webviewDir = %q after close", a.webviewDir)
	}
	if _, err := os.Stat(filepath.Dir(index)); !os.IsNotExist(err) {
		t.Fatalf("the extraction directory survived closeWebviews: %v", err)
	}
}

// TestWebviewFrameClipsAndHidesUnderNativeLimits: a native view cannot follow
// a rotation, a scale or a fade, so those report not placeable. A clipped view
// reports its visible intersection instead of disappearing.
func TestWebviewFrameClipsAndHidesUnderNativeLimits(t *testing.T) {
	cases := []struct {
		name         string
		src          string
		ok           bool
		clipW, clipH float64
	}{
		{"visible", `Window { Stack { width: 300 height: 200
			WebView { id: view width: 100 height: 100 } } }`, true, 100, 100},
		{"clipped", `Window { Stack { width: 300 height: 200
			WebView { id: view width: 400 height: 100 } } }`, true, 300, 100},
		{"rotated", `Window { Stack { width: 300 height: 200 rotate: 45deg
			WebView { id: view width: 100 height: 100 } } }`, false, 0, 0},
		{"scaled", `Window { Stack { width: 300 height: 200 scale: 2
			WebView { id: view width: 100 height: 100 } } }`, false, 0, 0},
		{"half faded", `Window { Stack { width: 300 height: 200 opacity: 0.5
			WebView { id: view width: 100 height: 100 } } }`, false, 0, 0},
		{"faded", `Window { Stack { width: 300 height: 200 opacity: 0
			WebView { id: view width: 100 height: 100 } } }`, false, 0, 0},
		{"hidden", `Window { Stack { width: 300 height: 200
			WebView { id: view width: 100 height: 100 visible: false } } }`, false, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, win, _ := inputFixture(t, tc.src, 500, 400)
			wv := MustByID[*WebView](win, "view")
			frame, clip, ok := a.webviewFrame(wv)
			if ok != tc.ok {
				t.Fatalf("webviewFrame ok = %v, want %v (frame=%+v clip=%+v)", ok, tc.ok, frame, clip)
			}
			if ok && (clip.W != tc.clipW || clip.H != tc.clipH) {
				t.Fatalf("clip = %+v, want %gx%g", clip, tc.clipW, tc.clipH)
			}
		})
	}
}

func TestWebviewFrameFollowsScrollAndClips(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
		Column {
			id:     page
			width:  300
			height: 120
			scroll: true
			Column {
				Rectangle { width: 300 height: 100 }
				WebView { id: view width: 300 height: 80 }
				Rectangle { width: 300 height: 100 }
			}
		}
	}`, 500, 400)
	page := MustByID[*Column](win, "page")
	wv := MustByID[*WebView](win, "view")
	frame, clip, ok := (&App{}).webviewFrame(wv)
	if !ok || frame.Y != 100 || clip.Y != 100 || clip.H != 20 {
		t.Fatalf("initial frame=%+v clip=%+v ok=%v", frame, clip, ok)
	}
	page.Base().SetScrollOffset(50)
	frame, clip, ok = (&App{}).webviewFrame(wv)
	if !ok || frame.Y != 50 || clip.Y != 50 || clip.H != 70 {
		t.Fatalf("after 50 scroll frame=%+v clip=%+v ok=%v", frame, clip, ok)
	}
	page.Base().SetScrollOffset(160)
	frame, clip, ok = (&App{}).webviewFrame(wv)
	if !ok || frame.Y != -60 || clip.Y != 0 || clip.H != 20 {
		t.Fatalf("after 160 scroll frame=%+v clip=%+v ok=%v", frame, clip, ok)
	}
}

// TestTreeHasWebview: only a design with the element pays for the runtime.
func TestTreeHasWebview(t *testing.T) {
	_, win, _ := inputFixture(t, `Window { Column { WebView { width: 10 height: 10 } } }`, 100, 100)
	if !treeHasWebview(win.tree) {
		t.Fatal("a nested WebView was not found")
	}
	_, win, _ = inputFixture(t, `Window { Column { Text { text: "hi" } } }`, 100, 100)
	if treeHasWebview(win.tree) {
		t.Fatal("a design without a WebView reported one")
	}
}

func TestWebviewMessageReachesTheNode(t *testing.T) {
	_, win, _ := inputFixture(t, `Window { WebView { id: view width: 10 height: 10 } }`, 100, 100)
	wv := MustByID[*WebView](win, "view")
	var got []string
	wv.OnMessage(func(msg string) { got = append(got, msg) })
	wv.DeliverMessage("hello")
	wv.DeliverMessage("world")
	if len(got) != 2 || got[0] != "hello" || got[1] != "world" {
		t.Fatalf("messages = %v", got)
	}
}

// fakeWebview records only the calls the headless sync test needs.
type fakeWebview struct {
	platform.Webview
	visible    bool
	destroyed  bool
	html, base string
	loaded     int
}

func (f *fakeWebview) SetBounds(_, _, _, _, _, _, _, _ float64) {}
func (f *fakeWebview) SetVisible(v bool)                        { f.visible = v }
func (f *fakeWebview) Destroy()                                 { f.destroyed = true }
func (f *fakeWebview) LoadHTML(html, base string) {
	f.html, f.base = html, base
	f.loaded++
}

func TestWebviewKeepAliveSurvivesLeavingViewport(t *testing.T) {
	a, win, _ := inputFixture(t, `Window {
		Column {
			id:     page
			width:  300
			height: 120
			scroll: true
			Column {
				Rectangle { width: 300 height: 100 }
				WebView { id: view width: 300 height: 80 keepAlive: true }
				Rectangle { width: 300 height: 300 }
			}
		}
	}`, 500, 400)
	page := MustByID[*Column](win, "page")
	wv := MustByID[*WebView](win, "view")
	if !wv.KeepAlive.Get() {
		t.Fatal("keepAlive did not parse as true")
	}
	fake := &fakeWebview{}
	e := &webviewEntry{node: wv, view: fake, zoom: 1}
	wv.SetController(e)
	a.webviews = []*webviewEntry{e}
	a.syncWebviews(&platform.Window{})
	if fake.destroyed || !fake.visible {
		t.Fatalf("visible sync destroyed=%v visible=%v", fake.destroyed, fake.visible)
	}
	page.Base().SetScrollOffset(260)
	a.syncWebviews(&platform.Window{})
	if fake.destroyed || fake.visible || len(a.webviews) != 1 {
		t.Fatalf("offscreen keepAlive destroyed=%v visible=%v views=%d", fake.destroyed, fake.visible, len(a.webviews))
	}
	page.Base().SetScrollOffset(0)
	a.syncWebviews(&platform.Window{})
	if fake.destroyed || !fake.visible {
		t.Fatalf("returned sync destroyed=%v visible=%v", fake.destroyed, fake.visible)
	}
}

func TestWebviewReloadReloadsInlineHTML(t *testing.T) {
	fake := &fakeWebview{}
	e := &webviewEntry{view: fake, html: "<p>hi</p>", base: "https://example.com/"}
	e.Reload()
	if fake.loaded != 1 || fake.html != e.html || fake.base != e.base {
		t.Fatalf("reload loaded=%d html=%q base=%q", fake.loaded, fake.html, fake.base)
	}
}
