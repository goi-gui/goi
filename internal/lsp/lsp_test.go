package lsp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// client drives a server over in-memory pipes, so the tests speak the real
// protocol instead of calling handlers directly.
//
// A reader goroutine drains everything the server writes into a queue. Without
// it a notification the test is not waiting for (diagnostics) would block the
// server inside io.Pipe and wedge the next request.
type client struct {
	t    *testing.T
	to   io.Writer
	next int

	mu    sync.Mutex
	queue []*message
}

func newClient(t *testing.T) *client {
	t.Helper()
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	srv := New(c2sR, s2cW)
	go func() { _ = srv.Run() }()

	c := &client{t: t, to: c2sW}
	go func() {
		r := bufio.NewReader(s2cR)
		for {
			m, err := readMessage(r)
			if err != nil {
				return
			}
			c.mu.Lock()
			c.queue = append(c.queue, m)
			c.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = c2sW.Close()
		_ = s2cW.Close()
	})
	return c
}

// send writes a message.
func (c *client) send(m *message) {
	c.t.Helper()
	if err := writeMessage(c.to, m); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

// notify sends a notification.
func (c *client) notify(method string, params any) {
	c.t.Helper()
	body, err := json.Marshal(params)
	if err != nil {
		c.t.Fatal(err)
	}
	c.send(&message{Method: method, Params: body})
}

// request sends a request and returns the decoded result, skipping the
// notifications that arrive in between.
func (c *client) request(method string, params any) json.RawMessage {
	c.t.Helper()
	body, err := json.Marshal(params)
	if err != nil {
		c.t.Fatal(err)
	}
	c.next++
	id, _ := json.Marshal(c.next)
	c.send(&message{ID: id, Method: method, Params: body})
	m := c.nextMatching(func(m *message) bool { return string(m.ID) == string(id) })
	if m.Error != nil {
		c.t.Fatalf("%s: %s", method, m.Error.Message)
	}
	raw, err := json.Marshal(m.Result)
	if err != nil {
		c.t.Fatal(err)
	}
	return raw
}

// nextMatching waits for a queued message that matches, dropping the rest.
func (c *client) nextMatching(want func(*message) bool) *message {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		for i, m := range c.queue {
			if want(m) {
				c.queue = append(c.queue[:i], c.queue[i+1:]...)
				c.mu.Unlock()
				return m
			}
		}
		c.mu.Unlock()
		if time.Now().After(deadline) {
			c.t.Fatal("timed out waiting for a message")
		}
		time.Sleep(time.Millisecond)
	}
}

// diagnostics waits for publishDiagnostics for uri.
func (c *client) diagnostics(uri string) []diagnostic {
	c.t.Helper()
	m := c.nextMatching(func(m *message) bool {
		if m.Method != "textDocument/publishDiagnostics" {
			return false
		}
		var p struct {
			URI string `json:"uri"`
		}
		return json.Unmarshal(m.Params, &p) == nil && p.URI == uri
	})
	var p struct {
		Diagnostics []diagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal(m.Params, &p); err != nil {
		c.t.Fatal(err)
	}
	return p.Diagnostics
}

// writeDesign writes src into dir/name and returns its URI.
func writeDesign(t *testing.T, dir, name, src string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return pathToURI(filepath.Join(dir, name))
}

// openDoc opens a document on the server.
func (c *client) openDoc(uri, text string) {
	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": uri, "version": 1, "text": text},
	})
}

// changeDoc sends a full-sync change, the only mode the server advertises.
func (c *client) changeDoc(uri, text string) {
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": uri, "version": 2},
		"contentChanges": []map[string]any{{"text": text}},
	})
}

// pos converts a byte offset in src into a position.
func pos(src string, off int) position {
	return newLineIndex([]byte(src)).position(off)
}

// at finds the position of the first occurrence of needle in src.
func at(t *testing.T, src, needle string, delta int) position {
	t.Helper()
	i := strings.Index(src, needle)
	if i < 0 {
		t.Fatalf("%q not in source", needle)
	}
	return pos(src, i+delta)
}

func TestDiagnosticsReportUnknownProperty(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tid: main\n\tnope: 1\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	diags := c.diagnostics(uri)
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %v, want one", diags)
	}
	if !strings.Contains(diags[0].Message, "unknown property") {
		t.Fatalf("message = %q", diags[0].Message)
	}
	// The range must cover the offending property, not the whole file.
	if diags[0].Range.Start.Line != 2 || diags[0].Range.Start.Character != 1 {
		t.Fatalf("range start = %+v, want line 2 col 1", diags[0].Range.Start)
	}
}

// TestDiagnosticsClearWhenFixed guards the empty-list publish: a client keeps the
// last squiggle until it is told the file is clean.
func TestDiagnosticsClearWhenFixed(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tnope: 1\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	if diags := c.diagnostics(uri); len(diags) != 1 {
		t.Fatalf("diagnostics = %v, want one", diags)
	}
	c.changeDoc(uri, "Window {\n\tid: main\n}\n")
	if diags := c.diagnostics(uri); len(diags) != 0 {
		t.Fatalf("stale diagnostics = %v", diags)
	}
}

func TestDiagnosticsLandInTheFragment(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	frag := "props { title string }\nColumn {\n\tbogus: 1\n}\n"
	fragURI := writeDesign(t, dir, "Side.goi", frag)
	src := "import Side \"./Side.goi\"\nWindow {\n\tid: main\n\tSide { title: \"x\" }\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	diags := c.diagnostics(fragURI)
	if len(diags) != 1 || !strings.Contains(diags[0].Message, "unknown property") {
		t.Fatalf("fragment diagnostics = %v", diags)
	}
	if diags[0].Range.Start.Line != 2 {
		t.Fatalf("range start = %+v, want line 2", diags[0].Range.Start)
	}
}

func TestCompletionOffersImportedFragments(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	writeDesign(t, dir, "Side.goi", "props { title string }\nColumn { }\n")
	src := "import Side \"./Side.goi\"\nWindow {\n\t\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\n", 1),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	for _, it := range list.Items {
		if it.Label == "Side" && it.Detail == "fragment" {
			return
		}
	}
	t.Fatalf("the imported fragment is missing from completion: %v", list.Items)
}

// TestCompletionOffersParentMembers: `parent.` lists the enclosing element's
// properties, and a chain walks that many elements up.
func TestCompletionOffersParentMembers(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	labels := func(name, ref string) map[string]bool {
		src := "Window {\n\tColumn {\n\t\tRow {\n\t\t\tIcon { icon: add width: " + ref + " }\n\t\t}\n\t}\n}\n"
		uri := writeDesign(t, dir, name, src)
		c.openDoc(uri, src)
		pos := at(t, src, ref, len(ref))
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, it := range list.Items {
			out[it.Label] = true
		}
		return out
	}

	// The icon sits in a Row, so `parent.` offers the row's own properties and
	// not the window's.
	got := labels("one.goi", "parent.")
	if !got["spacing"] || !got["mainAxisAlign"] {
		t.Fatalf("parent members missing: %v", got)
	}
	if got["title"] {
		t.Fatal("window members leaked into parent")
	}

	// Three steps up from the icon is the window.
	got = labels("chain.goi", "parent.parent.parent.")
	if !got["title"] {
		t.Fatalf("chained parent members missing: %v", got)
	}
}

func TestCompletionOffersPropertiesAndChildren(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\t\n", 2),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["spacing"] || !labels["padding"] {
		t.Fatalf("properties missing: %v", list.Items)
	}
	if !labels["Button"] || !labels["Text"] {
		t.Fatalf("child elements missing: %v", list.Items)
	}
}

// TestCompletionRichTextOffersOnlyText guards the one element whose children
// are data: offering a Button there only produces a diagnostic.
func TestCompletionRichTextOffersOnlyText(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tRichText {\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\t\n", 2),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["Text"] {
		t.Fatalf("Text missing from a RichText: %v", list.Items)
	}
	if labels["Button"] || labels["Column"] {
		t.Fatalf("a non-Text element completed inside a RichText: %v", list.Items)
	}
}

// TestCompletionChartOffersOnlySeries is the same guard for a chart's data:
// only a ChartSeries belongs inside one.
func TestCompletionChartOffersOnlySeries(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tBarChart {\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\t\n", 2),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["ChartSeries"] || !labels["categories"] {
		t.Fatalf("ChartSeries or categories missing from a chart: %v", list.Items)
	}
	if labels["Button"] || labels["Text"] {
		t.Fatalf("a non-series element completed inside a chart: %v", list.Items)
	}
}

// TestCompletionSankeyOffersOnlyLinks guards the third data-carrying parent:
// a SankeyChart takes SankeyLink children, not ordinary elements.
func TestCompletionSankeyOffersOnlyLinks(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tSankeyChart {\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\t\n", 2),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["SankeyLink"] {
		t.Fatalf("SankeyLink missing from a SankeyChart: %v", list.Items)
	}
	if labels["Button"] || labels["Text"] || labels["ChartSeries"] {
		t.Fatalf("a non-link element completed inside a SankeyChart: %v", list.Items)
	}
}

// TestCompletionPaletteOffersOnlyCommands: a CommandPalette takes Command
// children, not ordinary elements.
func TestCompletionPaletteOffersOnlyCommands(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tCommandPalette {\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\t\n", 2),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["Command"] {
		t.Fatalf("Command missing from a CommandPalette: %v", list.Items)
	}
	if labels["Button"] || labels["Text"] || labels["ChartSeries"] {
		t.Fatalf("a non-Command element completed inside a CommandPalette: %v", list.Items)
	}
}

// TestSVGVocabulary is the same guard for a newer element: the design must stop
// being squiggled, and completion must offer it. A goipls binary installed before
// SVG existed reported `unknown element "SVG"`, and only a rebuild fixed it.
func TestSVGVocabulary(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\t\n", 2),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	for _, it := range list.Items {
		if it.Label == "SVG" {
			if !strings.Contains(it.Documentation.Value, "src") {
				t.Fatalf("SVG doc = %q, want its properties", it.Documentation.Value)
			}
			return
		}
	}
	t.Fatalf("completion does not offer SVG: %v", list.Items)
}

// TestWindowChromeVocabulary covers the window's own switches: they must not be
// squiggled, and hover must explain what they do to the native window.
func TestWindowChromeVocabulary(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tdisableResize: true\n\tfullscreen: false\n\tminWidth: 400\n\tmaxHeight: 900\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	// Completion inside the root offers both switches, so the schema the server
	// imports really knows them.
	comp := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\n\tdisableResize", 1),
	})
	var list completionList
	if err := json.Unmarshal(comp, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["disableResize"] || !labels["fullscreen"] || !labels["minHeight"] {
		t.Fatalf("window properties missing from completion: %v", labels)
	}

	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "disableResize", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "maximize") {
		t.Fatalf("hover = %q", h.Contents.Value)
	}
}

// TestTitleBarVocabulary keeps the editor honest about the custom title bar:
// the element, its property on Window and the OS global must all be in the
// schema the server imports, or a design that draws its own frame is covered in
// red squiggles.
func TestTitleBarVocabulary(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `Window {
	titleBar: custom
	Column {
		TitleBar {
			visible: app.os == "linux"
			height: 44

			IconButton { icon: close }
		}
	}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	// The property is known and enum-checked: a typo reports the accepted
	// values instead of "unknown property".
	bad := `Window {
	titleBar: nope
}
`
	badURI := writeDesign(t, dir, "bad.goi", bad)
	c.openDoc(badURI, bad)
	diags := c.diagnostics(badURI)
	if len(diags) != 1 || !strings.Contains(diags[0].Message, "titleBar") {
		t.Fatalf("diagnostics = %v, want one about titleBar", diags)
	}

	// Hover documents the property, so the two modes are discoverable.
	hres := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "titleBar", 2),
	})
	var hovered struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(hres, &hovered); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hovered.Contents.Value, "titleBar") {
		t.Fatalf("hover = %q", hovered.Contents.Value)
	}

	// The element is a child candidate inside a container.
	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "height: 44\n\n", len("height: 44\n\n")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var titleBar bool
	for _, it := range list.Items {
		if it.Label == "TitleBar" {
			titleBar = true
		}
	}
	if !titleBar {
		t.Fatalf("TitleBar missing from %d children", len(list.Items))
	}
}

// TestCompletionOffersGlobalMembers covers `app.` and `window.`: the closed set
// an expression may read, so `app.os` is discoverable instead of guesswork.
func TestCompletionOffersGlobalMembers(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tTitleBar {\n\t\tvisible: app.\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "visible: app.", len("visible: app.")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	for _, want := range []string{"theme", "dark", "os"} {
		if !labels[want] {
			t.Fatalf("app.%s missing from %v", want, labels)
		}
	}
	if labels["width"] {
		t.Fatal("window members leaked into app")
	}

	// window keeps its own pair.
	src2 := "Window {\n\tTitleBar {\n\t\twidth: window.\n\t}\n}\n"
	uri2 := writeDesign(t, dir, "two.goi", src2)
	c.openDoc(uri2, src2)
	res = c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri2},
		"position":     at(t, src2, "width: window.", len("width: window.")),
	})
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels = map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["width"] || !labels["height"] || labels["os"] {
		t.Fatalf("window members = %v", labels)
	}
}

// TestConditionalInsertsNoSnippet keeps the keyword bare: an example entry
// would guess a value the property may not take.
func TestConditionalInsertsNoSnippet(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(true)
	dir := t.TempDir()
	src := "Window {\n\tRectangle {\n\t\tbackground: conditional\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	for _, it := range completionAt(t, c, uri, src, "conditional").Items {
		if it.Label != "conditional" {
			continue
		}
		if it.InsertText != "conditional " || it.Snippet != "" {
			t.Fatalf("conditional inserts %q (snippet %q)", it.InsertText, it.Snippet)
		}
		return
	}
	t.Fatal("conditional missing from completion")
}

// TestCompletionOffersElementsInsideSwitchArm keeps a case body an ordinary
// element body: only the header before the first arm holds case/default.
func TestCompletionOffersElementsInsideSwitchArm(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "store Test {\n\tmode string\n}\nWindow {\n\tColumn {\n\t\tswitch store.Test.mode {\n\t\tcase \"a\":\n\t\t\tTe\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := map[string]bool{}
	for _, it := range completionAt(t, c, uri, src, "\t\t\tTe").Items {
		labels[it.Label] = true
	}
	if !labels["Text"] {
		t.Fatalf("Text missing inside a switch arm: %v", labels)
	}
}

// TestCompletionOffersFieldsOfANestedLoop walks a list inside a bridge shape:
// the loop variable holds the element type of that list, not its parent.
func TestCompletionOffersFieldsOfANestedLoop(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "store Test {\n\tdevice Device\n}\ntype Device struct {\n\tUsers []User\n}\ntype User struct {\n\tImgURL string\n}\nWindow {\n\tColumn {\n\t\tfor _, user := range store.Test.device.Users {\n\t\t\tText { text: user. }\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := map[string]bool{}
	for _, it := range completionAt(t, c, uri, src, "user.").Items {
		labels[it.Label] = true
	}
	if !labels["ImgURL"] {
		t.Fatalf("nested loop fields = %v", labels)
	}
}

// TestCompletionOffersShapeFields completes a bridge value that holds a
// declared type: `store.Test.device.` lists the fields Device declares, and a
// second dot walks one field further.
func TestCompletionOffersShapeFields(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "store Test {\n\tdevice Device\n}\ntype Device struct {\n\tName string\n\tApps []App\n}\ntype App struct { Name string }\nWindow {\n\tColumn {\n\t\tText { text: store.Test.device. }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := map[string]bool{}
	for _, it := range completionAt(t, c, uri, src, "store.Test.device.").Items {
		labels[it.Label] = true
	}
	for _, want := range []string{"Name", "Apps"} {
		if !labels[want] {
			t.Fatalf("Device.%s missing from %v", want, labels)
		}
	}
	if labels["theme"] || labels["width"] {
		t.Fatalf("unrelated members leaked into shape fields: %v", labels)
	}

	// A prop walks its declared type too.
	part := "props {\n\tdevice Device\n}\ntype Device struct {\n\tName string\n}\nColumn {\n\tText { text: props.device. }\n}\n"
	uri2 := writeDesign(t, dir, "part.goi", part)
	c.openDoc(uri2, part)
	labels = map[string]bool{}
	for _, it := range completionAt(t, c, uri2, part, "props.device.").Items {
		labels[it.Label] = true
	}
	if !labels["Name"] {
		t.Fatalf("Device.Name missing from prop fields: %v", labels)
	}
}

func TestCompletionOffersEnumValues(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tButton {\n\t\tvariant: \n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "variant: ", len("variant: ")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var tonal bool
	for _, it := range list.Items {
		if it.Label == "tonal" {
			tonal = true
		}
		if it.Label == "spacing" {
			t.Fatal("a property was offered in value position")
		}
	}
	if !tonal {
		t.Fatalf("variant values missing: %v", list.Items)
	}
}

func TestCompletionOffersBreakpointsInsideMap(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tpadding: { \n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "padding: { ", len("padding: { ")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var base bool
	for _, it := range list.Items {
		if it.Label == "base" {
			base = true
		}
	}
	if !base {
		t.Fatalf("breakpoints missing: %v", list.Items)
	}
}

func TestCompletionOffersStatesInsideState(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tbackground: state { \n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "background: state { ", len("background: state { ")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, it := range list.Items {
		found[it.Label] = true
	}
	for _, want := range []string{"default", "hover", "active", "focus", "disabled", "checked"} {
		if !found[want] {
			t.Fatalf("state %q missing: %v", want, list.Items)
		}
	}
}

func TestCompletionOffersIconNames(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tIconButton {\n\t\ticon: ho\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "icon: ho", len("icon: ho")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var home bool
	for _, it := range list.Items {
		if !strings.HasPrefix(it.Label, "ho") {
			t.Fatalf("unfiltered item %q", it.Label)
		}
		if it.Label == "home" {
			home = true
		}
	}
	if !home {
		t.Fatalf("home missing from %d items", len(list.Items))
	}
}

// TestIconItemsThatNeedQuotes keeps `icon: 10k` from lexing as a number.
func TestIconItemsThatNeedQuotes(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tIconButton {\n\t\ticon: 10\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "icon: 10", len("icon: 10")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, it := range list.Items {
		if it.Label == "10k" {
			found = true
			if it.InsertText != `"10k"` {
				t.Fatalf("insertText = %q, want a quoted name", it.InsertText)
			}
		}
	}
	if !found {
		t.Fatalf("10k missing from %d items", len(list.Items))
	}
}

// TestIconListIsCapped keeps one keystroke from carrying every icon name.
func TestIconListIsCapped(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tIconButton {\n\t\ticon: \n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "icon: ", len("icon: ")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != maxIconItems || !list.IsIncomplete {
		t.Fatalf("items = %d, incomplete = %v, want %d and true", len(list.Items), list.IsIncomplete, maxIconItems)
	}
}

func TestHoverDocumentsAProperty(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tspacing: 8\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "spacing", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "spacing") || !strings.Contains(h.Contents.Value, "number") {
		t.Fatalf("hover = %q", h.Contents.Value)
	}
}

// TestHoverExplainsColours separates a theme role from a custom name: the
// second is not in the schema, but the app can define it at runtime.
func TestHoverExplainsColours(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tRectangle {\n\t\tbackground: primary\n\t\tborderColor: myBrand\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	hover := func(needle string) string {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, needle, 2),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		return h.Contents.Value
	}

	if got := hover("primary"); !strings.Contains(got, "write `theme.primary`") {
		t.Fatalf("role hover = %q", got)
	}
	if got := hover("myBrand"); !strings.Contains(got, "customColor.myBrand") {
		t.Fatalf("custom hover = %q", got)
	}
}

func TestSymbolsMirrorTheElementTree(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tCard {\n\t\t\tText { text: \"x\" }\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
	var syms []symbol
	if err := json.Unmarshal(res, &syms); err != nil {
		t.Fatal(err)
	}
	if len(syms) != 1 || syms[0].Name != "Window" {
		t.Fatalf("symbols = %+v", syms)
	}
	if len(syms[0].Children) != 1 || syms[0].Children[0].Name != "Column" {
		t.Fatalf("children = %+v", syms[0].Children)
	}
	grand := syms[0].Children[0].Children
	if len(grand) != 1 || grand[0].Name != "Card" || len(grand[0].Children) != 1 {
		t.Fatalf("nested = %+v", grand)
	}
}

func TestDefinitionFollowsAnImport(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	fragURI := writeDesign(t, dir, "Side.goi", "props { title string }\nColumn { }\n")
	src := "import Side \"./Side.goi\"\nWindow {\n\tid: main\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "Side.goi", 3),
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != fragURI {
		t.Fatalf("locations = %+v, want %s", locs, fragURI)
	}
}

func TestDefinitionFollowsAFragmentCall(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	fragURI := writeDesign(t, dir, "Side.goi", "props { title string }\nColumn { }\n")
	src := "import Side \"./Side.goi\"\nWindow {\n\tSide { }\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\tSide { }", 2),
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != fragURI {
		t.Fatalf("locations = %+v, want %s", locs, fragURI)
	}
}

func TestFoldingCoversElements(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tid: a\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/foldingRange", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
	var fr []foldingRange
	if err := json.Unmarshal(res, &fr); err != nil {
		t.Fatal(err)
	}
	if len(fr) != 2 {
		t.Fatalf("folding ranges = %+v, want two elements", fr)
	}
	if fr[0].StartLine != 0 || fr[0].EndLine != 4 {
		t.Fatalf("outer range = %+v", fr[0])
	}
}

// TestPositionsUseUTF16 keeps the byte-offset to column conversion honest: a
// Turkish letter and an emoji are two UTF-16 units apart from their byte length.
func TestPositionsUseUTF16(t *testing.T) {
	src := "Text { text: \"şğü😀\" }\n"
	idx := newLineIndex([]byte(src))
	off := strings.Index(src, "}") // the brace after the string
	p := idx.position(off)
	if p.Line != 0 {
		t.Fatalf("line = %d", p.Line)
	}
	// The prefix before the brace is 20 runes; the emoji counts as two UTF-16
	// units, so the column is 21.
	if p.Character != 21 {
		t.Fatalf("character = %d, want 21", p.Character)
	}
	if got := idx.offset(p); got != off {
		t.Fatalf("round trip = %d, want %d", got, off)
	}
}

// TestCompletionOffersCodeLanguages: `language` is a plain string in the
// schema, so without a special case the editor would offer no values at all.
func TestCompletionOffersCodeLanguages(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tCode {\n\t\tlanguage: g\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "language: g", len("language: g")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var goLexer bool
	for _, it := range list.Items {
		if !strings.HasPrefix(it.Label, "g") {
			t.Fatalf("unfiltered item %q", it.Label)
		}
		if it.Label == "go" {
			goLexer = true
		}
	}
	if !goLexer {
		t.Fatalf("go missing from %d items", len(list.Items))
	}
}

// TestLanguageItemsThatNeedQuotes: `c++` cannot be a bare .goi identifier, so
// accepting the item must insert quotes or the file stops parsing.
func TestLanguageItemsThatNeedQuotes(t *testing.T) {
	out, _ := languageItems("c++", false)
	if len(out) == 0 {
		t.Fatal("no language matched c++")
	}
	if got := out[0].InsertText; got != `"c++"` {
		t.Fatalf("insertText = %q, want a quoted name", got)
	}
}

// TestChildrenSlotIsAFragment keeps the editor quiet on a fragment that only
// takes children: like a file with props, it has no Window root.
func TestChildrenSlotIsAFragment(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	// The bad property is the only expected error: if the file were treated as
	// an entry point it would also complain that the root is not Window.
	src := "Column {\n\tgap: 5\n\t$children\n\tText { nope: 1 }\n}\n"
	uri := writeDesign(t, dir, "Card.goi", src)
	c.openDoc(uri, src)

	diags := c.diagnostics(uri)
	if len(diags) != 1 || !strings.Contains(diags[0].Message, "unknown property") {
		t.Fatalf("diagnostics = %v, want one unknown property", diags)
	}
}

// TestNonWindowRootIsNotAnEntryError pins the editor rule: goipls validates
// every file as a fragment, so a page split out of a window may have any root.
// Only the runtime requires a program's entry point to be a Window.
func TestNonWindowRootIsNotAnEntryError(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Column {\n\tbogus: 1\n}\n"
	uri := writeDesign(t, dir, "Page.goi", src)
	c.openDoc(uri, src)

	diags := c.diagnostics(uri)
	if len(diags) != 1 || !strings.Contains(diags[0].Message, "unknown property") {
		t.Fatalf("diagnostics = %v, want only the unknown property", diags)
	}
}

// TestCompletionOffersChildrenSlot keeps the slot discoverable where it is
// valid: a container body, and never inside a leaf.
func TestCompletionOffersChildrenSlot(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\t$\n\t}\n}\n"
	uri := writeDesign(t, dir, "Card.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "$\n", 1),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var slot bool
	for _, it := range list.Items {
		if it.Label == "$children" {
			slot = true
		}
		if it.Label == "Text" {
			t.Fatalf("an element was offered after '$': %v", list.Items)
		}
	}
	if !slot {
		t.Fatalf("$children missing: %v", list.Items)
	}

	// A leaf cannot hold the slot.
	leaf := "Window {\n\tText {\n\t\t$\n\t}\n}\n"
	leafURI := writeDesign(t, dir, "Leaf.goi", leaf)
	c.openDoc(leafURI, leaf)
	res = c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": leafURI},
		"position":     at(t, leaf, "$\n", 1),
	})
	list = completionList{}
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	for _, it := range list.Items {
		if it.Label == "$children" {
			t.Fatal("$children was offered inside a leaf")
		}
	}
}

// TestHoverExplainsTheSlot documents a slot where it is written, so it does not
// need the docs site to be understood.
func TestHoverExplainsTheSlot(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Column {\n\t$children\n\tListItem { label: \"x\" }\n}\n"
	uri := writeDesign(t, dir, "Card.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "$children", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "slot") {
		t.Fatalf("hover on $children = %q", h.Contents.Value)
	}
}

// TestIfBlockIsKnownToTheEditor covers the three things a design needs while
// typing a block: the block adds no diagnostic of its own, the body is still a
// normal element body, and the outline shows the arms' elements.
func TestIfBlockIsKnownToTheEditor(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `Window {
	Column {
		if app.dark {
			Text { text: "dark" }
		} else {
			Text { nope: 1 text: "light" }
			
		}
	}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	// Exactly one problem: the property inside the arm. The block itself is
	// swallowed by the parser, not reported as unknown.
	diags := c.diagnostics(uri)
	if len(diags) != 1 || !strings.Contains(diags[0].Message, "unknown property") {
		t.Fatalf("diagnostics = %v, want one unknown property", diags)
	}

	// Completion inside an arm offers the enclosing element's properties.
	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\t\t\n\t\t}", 3),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	var sawSpacing bool
	for _, it := range list.Items {
		if it.Label == "spacing" {
			sawSpacing = true
		}
	}
	if !sawSpacing {
		t.Fatalf("the arm body did not complete as a Column body: %v", list.Items)
	}

	// The outline shows both arms, so the block is navigable.
	res = c.request("textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
	var syms []symbol
	if err := json.Unmarshal(res, &syms); err != nil {
		t.Fatal(err)
	}
	var block *symbol
	for i := range syms[0].Children[0].Children {
		if strings.HasPrefix(syms[0].Children[0].Children[i].Name, "if ") {
			block = &syms[0].Children[0].Children[i]
		}
	}
	if block == nil || len(block.Children) != 2 {
		t.Fatalf("outline has no block with two arms: %+v", syms[0].Children[0].Children)
	}
	if !strings.Contains(block.Name, "app.dark") {
		t.Fatalf("block label = %q, want the condition in it", block.Name)
	}
}

// TestCompletionOffersBlockTags offers the Go control statements and the
// formatf builtin at member level.
func TestCompletionOffersBlockTags(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tif app.dark {\n\t\t\t\n\t\t}\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := func(pos position) map[string]bool {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, it := range list.Items {
			out[it.Label] = true
		}
		return out
	}

	inner := labels(at(t, src, "\t\t\t\n\t\t}", 3))
	if !inner["if"] || !inner["for"] || !inner["switch"] || !inner["formatf"] {
		t.Fatalf("control statements missing inside a body: %v", inner)
	}
	outer := labels(at(t, src, "\t\t\n\t}\n}\n", 2))
	if !outer["if"] {
		t.Fatalf("if not offered at member level: %v", outer)
	}
}

// TestDataAndEachAreKnownToTheEditor covers the editor surface of the data
// feature: `store.Test.` completes the variables, a loop variable completes its
// fields, hover explains both, and the outline names the each block.
func TestDataAndEachAreKnownToTheEditor(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `store Test {
	rows []ticket
	loading bool
}
type ticket struct { title string, unread bool }
Window {
	Column {
		for _, r := range store.Test.rows {
			ListItem { label: r. }
		}
		Text { text: store.Test. }
	}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := func(pos position) map[string]bool {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, it := range list.Items {
			out[it.Label] = true
		}
		return out
	}

	// A loop variable completes the shape's fields and nothing else.
	row := labels(at(t, src, "label: r. }", 9))
	if !row["title"] || !row["unread"] {
		t.Fatalf("row fields missing: %v", row)
	}
	if row["padding"] {
		t.Fatal("a property was offered as a row field")
	}

	// `store.Test.` completes the declared variables.
	vars := labels(at(t, src, "text: store.Test. }", len("text: store.Test.")))
	if !vars["rows"] || !vars["loading"] {
		t.Fatalf("bridge variables missing: %v", vars)
	}

	// The only problems are the two references left open with a dot; the data
	// block, the loop variable and the block itself add none.
	diags := c.diagnostics(uri)
	if len(diags) != 2 || !strings.Contains(diags[0].Message, "after '.'") {
		t.Fatalf("diagnostics = %v, want the two open references", diags)
	}

	// The outline names the block with its list and shows the arm's elements.
	// The completion file above does not parse (open dots), and the outline is
	// only built for a file that does, so a clean copy is used here.
	clean := `store Test { rows []ticket }
type ticket struct { title string, unread bool }
Window {
	Column {
		for _, r := range store.Test.rows {
			ListItem { label: r.title selected: r.unread }

			switch r.title {
			case "a":
				Text { text: "a" }
			}
		}
	}
}
`
	cleanURI := writeDesign(t, dir, "clean.goi", clean)
	c.openDoc(cleanURI, clean)
	res := c.request("textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
	})
	var syms []symbol
	if err := json.Unmarshal(res, &syms); err != nil {
		t.Fatal(err)
	}
	var each *symbol
	for i := range syms[0].Children[0].Children {
		if strings.HasPrefix(syms[0].Children[0].Children[i].Name, "for") {
			each = &syms[0].Children[0].Children[i]
		}
	}
	if each == nil || !strings.Contains(each.Name, "rows") {
		t.Fatalf("outline has no for loop over store.Test.rows: %+v", syms[0].Children[0].Children)
	}
	var sw *symbol
	for i := range each.Children {
		if strings.HasPrefix(each.Children[i].Name, "switch") {
			sw = &each.Children[i]
		}
	}
	if sw == nil || !strings.Contains(sw.Name, "r.title") {
		t.Fatalf("outline has no switch on r.title: %+v", each.Children)
	}
	if len(each.Children) != 2 || each.Children[0].Name != "ListItem" {
		t.Fatalf("each arm children = %+v", each.Children)
	}
}

// TestCompletionInsideList covers a value list: after `theme.` the roles are the
// completion, which is what a colour list is written from.
func TestCompletionInsideList(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tPieChart {\n\t\tChartSeries { colors: [theme.] }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "colors: [theme.", len("colors: [theme.")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	// The label is the whole reference, since the editor replaces `theme.` too.
	if !labels["theme.primary"] || !labels["theme.onSurfaceVariant"] {
		t.Fatalf("theme roles missing inside a list: %v", labels)
	}
}

// TestCompletionOffersModeGlobals keeps the two new app globals discoverable,
// with the light/dark meaning in the detail line.
func TestCompletionOffersModeGlobals(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\ttheme: app.\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "theme: app.", len("theme: app.")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	details := map[string]string{}
	for _, it := range list.Items {
		details[it.Label] = it.Detail
	}
	for _, want := range []string{"mode", "systemMode", "theme", "dark", "os"} {
		if _, ok := details[want]; !ok {
			t.Fatalf("app.%s missing: %v", want, details)
		}
	}
	if !strings.Contains(details["mode"], "light | dark") {
		t.Fatalf("app.mode detail = %q", details["mode"])
	}
	if !strings.Contains(details["systemMode"], "light | dark") {
		t.Fatalf("app.systemMode detail = %q", details["systemMode"])
	}
}

// TestBridgeIsKnownToTheEditor covers the two new completion paths: the
// `store.Test.` members are the declared handlers, and an event property offers a
// handler call rather than a literal.
func TestBridgeIsKnownToTheEditor(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `store Test {
	onOpen func(id string)
}
Window {
	Column {
		Button { onClick:  }
		Button { onClick: store.Test. }
	}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := func(pos position) map[string]bool {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, it := range list.Items {
			out[it.Label] = true
		}
		return out
	}

	call := labels(at(t, src, "onClick:  }", 9))
	if !call["store.Test.onOpen"] {
		t.Fatalf("handler call missing: %v", call)
	}
	if call["true"] {
		t.Fatal("a literal was offered for an event")
	}

	member := labels(at(t, src, "onClick: store.Test. ", len("onClick: store.Test.")))
	if !member["onOpen()"] {
		t.Fatalf("bridge members missing: %v", member)
	}
}

// TestIDReferencesAreKnownToTheEditor covers reading another node by its id:
// `width: abc.width` completes the id while it is typed, then the element's
// properties after the dot, explains either half on hover, and jumps to the
// `id:` that declares it.
func TestIDReferencesAreKnownToTheEditor(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	// The completion file leaves two values open mid-typing, which is what the
	// editor sees on every keystroke, so it need not parse.
	src := `Window {
	Rectangle {
		id: abc
		width: 200
	}
	Rectangle {
		width: ab
		height: abc.
	}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := func(pos position) map[string]bool {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, it := range list.Items {
			out[it.Label] = true
		}
		return out
	}

	// A value position offers the ids the file declares, beside its own values.
	value := labels(at(t, src, "width: ab\n", len("width: ab")))
	if !value["abc"] {
		t.Fatalf("id missing from a value position: %v", value)
	}

	// `abc.` offers the element's properties, common ones included.
	member := labels(at(t, src, "height: abc.\n", len("height: abc.")))
	if !member["width"] || !member["visible"] {
		t.Fatalf("id members missing: %v", member)
	}
	if member["spacing"] {
		t.Fatal("a Column property leaked into a Rectangle member list")
	}

	// Hover and go-to-definition need a file that parses, since they work off
	// the AST. The reference reads `abc.width` there.
	clean := `Window {
	Rectangle {
		id: abc
		width: 200
	}
	Rectangle {
		height: abc.width
	}
}
`
	cleanURI := writeDesign(t, dir, "clean.goi", clean)
	c.openDoc(cleanURI, clean)

	hres := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "abc.width", 1),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(hres, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "width") || !strings.Contains(h.Contents.Value, "Rectangle") {
		t.Fatalf("hover on abc. = %q", h.Contents.Value)
	}

	dres := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "abc.width", 1),
	})
	var locs []location
	if err := json.Unmarshal(dres, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 {
		t.Fatalf("locations = %+v, want one", locs)
	}
	if want := pos(clean, strings.Index(clean, "id: abc")+len("id: ")); locs[0].Range.Start != want {
		t.Fatalf("definition = %+v, want the id at %+v", locs[0].Range.Start, want)
	}
}

// TestPropsAreKnownToTheEditor covers a fragment's input block: `props.`
// completes the declared props with their types, the type position completes the
// four scalar types, and hover explains the declaration.
func TestPropsAreKnownToTheEditor(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `props {
	title string
	count float64
}
Column {
	Text { text: props. }
}
`
	uri := writeDesign(t, dir, "Card.goi", src)
	c.openDoc(uri, src)

	items := func(p position) map[string]completionResult {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     p,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]completionResult{}
		for _, it := range list.Items {
			out[it.Label] = it
		}
		return out
	}

	member := items(at(t, src, "text: props. }", len("text: props.")))
	if !strings.Contains(member["title"].Detail, "string") || !strings.Contains(member["count"].Detail, "float64") {
		t.Fatalf("props members = %v", member)
	}

	// After a prop's name the vocabulary is Go's primitives, and the declared
	// types are suggested too.
	decl := items(at(t, src, "count float64", len("count ")))
	for _, want := range []string{"bool", "string", "float64", "int", "uint64", "color"} {
		if _, ok := decl[want]; !ok {
			t.Fatalf("type %q missing from %v", want, decl)
		}
	}

	// Hover works off the AST, so it needs a file that parses.
	clean := `props {
	title string
	count float64
}
Column {
	Text { text: props.title }
}
`
	cleanURI := writeDesign(t, dir, "Clean.goi", clean)
	c.openDoc(cleanURI, clean)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "title string", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "props.title") || !strings.Contains(h.Contents.Value, "string") {
		t.Fatalf("hover on the declaration = %q", h.Contents.Value)
	}
}

// TestFormatfAndCompositePropsAreKnownToTheEditor covers the editor surface of
// the formatf builtin and of list/handler props: a reference inside the call
// still hovers, `props.` shows the composite types, and an event offers the
// fragment's own handler prop.
func TestFormatfAndCompositePropsAreKnownToTheEditor(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `props {
	rows []ticket
	onOpen func(id string)
	count float64
}
type ticket struct { title string }
Column {
	Text { text: formatf("%v items", props.count) }
	Button { label: "x" onClick: props. }
	for _, row := range props.rows { row }
	for range props.
}
`
	uri := writeDesign(t, dir, "Card.goi", src)
	c.openDoc(uri, src)

	items := func(p position) map[string]completionResult {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     p,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]completionResult{}
		for _, it := range list.Items {
			out[it.Label] = it
		}
		return out
	}

	member := items(at(t, src, "onClick: props. }", len("onClick: props.")))
	if !strings.Contains(member["rows"].Detail, "[]ticket") {
		t.Fatalf("list prop detail = %q", member["rows"].Detail)
	}
	if !strings.Contains(member["onOpen"].Detail, "func(id string)") {
		t.Fatalf("handler prop detail = %q", member["onOpen"].Detail)
	}
	if _, ok := member["count"]; !ok {
		t.Fatalf("scalar prop missing: %v", member)
	}

	// An event property offers the handler the fragment declares.
	call := items(at(t, src, "onClick: props. }", len("onClick: ")))
	if _, ok := call["props.onOpen"]; !ok {
		t.Fatalf("props handler call missing: %v", call)
	}

	// Inside `range props.` the list names complete, so the loop is walkable.
	each := items(at(t, src, "range props.", len("range props.")))
	if _, ok := each["rows"]; !ok {
		t.Fatalf("props list missing from the range completion: %v", each)
	}

	// A reference inside ${...} is a real reference: hovering it works.
	clean := `props { count float64}
Column {
	Text { text: formatf("%v items", props.count) }
}
`
	cleanURI := writeDesign(t, dir, "Clean.goi", clean)
	c.openDoc(cleanURI, clean)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "props.count)", 1),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "props.count") {
		t.Fatalf("hover inside formatf = %q", h.Contents.Value)
	}
}

// TestGoDeclarationsAreKnownToTheEditor covers the Go-shaped language in the
// editor: declaration types complete, a loop variable shows what it holds, a
// shape field explains itself, and formatf is offered in a string position.
func TestGoDeclarationsAreKnownToTheEditor(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `props {
	Title string
	Rows  []ticket
}
store Test {
	Count int
	OnAdd func(n int)
}
type ticket struct {
	title  string
	unread bool
}
Window {
	Column {
		for i, row := range props.Rows {
			Text { text: row.title }
			Text { text: i }
		}
		Text { text:  }
		Text { text: formatf("%d", store.Test.Count) }
	}
}
`
	uri := writeDesign(t, dir, "Card.goi", src)
	c.openDoc(uri, src)

	items := func(p position) map[string]completionResult {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     p,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]completionResult{}
		for _, it := range list.Items {
			out[it.Label] = it
		}
		return out
	}

	// A declaration's type position offers Go's primitives and the declared
	// types.
	types := items(at(t, src, "Count int", len("Count ")))
	for _, want := range []string{"string", "float64", "uint64", "color", "ticket", "[]", "map[string]", "func("} {
		if _, ok := types[want]; !ok {
			t.Fatalf("type %q missing from a declaration: %v", want, types)
		}
	}

	// formatf is offered where a string goes.
	values := items(at(t, src, "text:  }", len("text: ")))
	if _, ok := values["formatf"]; !ok {
		t.Fatalf("formatf missing from a string value: %v", values)
	}

	// Hover explains the field a loop variable reads. Hover works off the AST,
	// so it needs a file that parses; the completion file above does not.
	clean := `props {
	Rows []ticket
}
type ticket struct {
	title  string
	unread bool
}
Window {
	Column {
		for i, row := range props.Rows {
			Text { text: row.title }
		}
	}
}
`
	cleanURI := writeDesign(t, dir, "Clean.goi", clean)
	c.openDoc(cleanURI, clean)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "row.title", 1),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "row.title") || !strings.Contains(h.Contents.Value, "string") {
		t.Fatalf("hover on a loop field = %q", h.Contents.Value)
	}

	// Hover explains a shape field with its type.
	res = c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "unread bool", 2),
	})
	h = struct {
		Contents doc `json:"contents"`
	}{}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "ticket.unread") || !strings.Contains(h.Contents.Value, "bool") {
		t.Fatalf("hover on a shape field = %q", h.Contents.Value)
	}
}

// TestFragmentInstanceCompletesItsProps covers writing a call site: the body of
// `Counter { }` completes the props the fragment declares (with their Go types),
// the root's overridable properties and the slots, the value after a prop
// completes like its declared type, and hover explains both the alias and the
// prop. The fragment is read from disk, and an open buffer wins over disk.
func TestFragmentInstanceCompletesItsProps(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	frag := `props {
	Label  string
	Count  int
	OnStep func(delta int)
	Rows   []Row
}
type Row struct { title string }
Column {
	spacing: 4
	$header
	$children
}
`
	fragURI := writeDesign(t, dir, "Counter.goi", frag)
	src := `import Counter "./Counter.goi"
store Test { Step int }
Window {
	Column {
		Counter {
			
		}
		Counter { Count:  }
	}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	items := func(p position) map[string]completionResult {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     p,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]completionResult{}
		for _, it := range list.Items {
			out[it.Label] = it
		}
		return out
	}

	body := items(at(t, src, "\t\t\t\n", 3))
	for _, want := range []string{"Label", "Count", "OnStep", "Rows"} {
		if _, ok := body[want]; !ok {
			t.Fatalf("fragment prop %q missing from the instance body: %v", want, body)
		}
	}
	if !strings.Contains(body["Rows"].Detail, "[]Row") {
		t.Fatalf("Rows detail = %q", body["Rows"].Detail)
	}
	// The root's own properties are overridable on the call.
	if _, ok := body["spacing"]; !ok {
		t.Fatalf("the fragment root's property is missing: %v", body)
	}
	// The slots it fills are offered too.
	for _, want := range []string{"$children", "$header"} {
		if _, ok := body[want]; !ok {
			t.Fatalf("slot %q missing: %v", want, body)
		}
	}

	// A scalar prop offers the bridge values and formatf, so the instance can
	// write `Count: store.Test.Step`.
	value := items(at(t, src, "Count:  }", len("Count: ")))
	if _, ok := value["store.Test.Step"]; !ok {
		t.Fatalf("bridge values missing after a prop: %v", value)
	}
	if _, ok := value["formatf"]; !ok {
		t.Fatalf("formatf missing after a prop: %v", value)
	}

	// Hover explains the instance and the prop. It works off the AST, so it
	// needs a file that parses; the completion file above does not.
	clean := `import Counter "./Counter.goi"
store Test { Step int }
Window {
	Column {
		Counter { Count: store.Test.Step }
	}
}
`
	cleanURI := writeDesign(t, dir, "Clean.goi", clean)
	c.openDoc(cleanURI, clean)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "Counter { Count", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "fragment") || !strings.Contains(h.Contents.Value, "Label") {
		t.Fatalf("hover on the alias = %q", h.Contents.Value)
	}
	res = c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": cleanURI},
		"position":     at(t, clean, "Count: store.Test.Step", 2),
	})
	h = struct {
		Contents doc `json:"contents"`
	}{}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "Count") || !strings.Contains(h.Contents.Value, "int") {
		t.Fatalf("hover on a prop = %q", h.Contents.Value)
	}

	// An open buffer wins: editing the fragment updates the call site.
	changed := `props {
	Title string
}
Column { }
`
	c.openDoc(fragURI, changed)
	body = items(at(t, src, "\t\t\t\n", 3))
	if _, ok := body["Title"]; !ok {
		t.Fatalf("the edited fragment's prop is missing: %v", body)
	}
	if _, ok := body["Label"]; ok {
		t.Fatal("a prop the buffer removed is still offered")
	}
}

// TestDefinitionOfSetupFunctionAndBridgeParts jumps from a call to the setup
// function it names, and from each part of `store.Test.device.Field` to the
// declaration that part means.
func TestDefinitionOfSetupFunctionAndBridgeParts(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `store Test {
	selectedDevice Device
}

type Device struct {
	CPUUsage map[string]float64
}

setup {
	func getTempAverage(v map[string]float64) float64 {
		return 0
	}
}

Window {
	Column {
		Text { text: getTempAverage(store.Test.selectedDevice.CPUUsage) }
		for k := range store.Test.selectedDevice.CPUUsage {
			Text { text: k }
		}
	}
}`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	for _, tc := range []struct {
		marker  string
		at      int
		wantIdx int
	}{
		{"getTempAverage(store.Test", 0, strings.Index(src, "func getTempAverage") + len("func ")},
		{"store.Test.selectedDevice", 1, 0},
		{"store.Test.selectedDevice", len("store.Test.") + 2, strings.Index(src, "selectedDevice Device")},
		{"selectedDevice.CPUUsage", len("selectedDevice.") + 2, strings.Index(src, "CPUUsage map")},
	} {
		res := c.request("textDocument/definition", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, tc.marker, tc.at),
		})
		var locs []location
		if err := json.Unmarshal(res, &locs); err != nil {
			t.Fatal(err)
		}
		if len(locs) != 1 {
			t.Fatalf("%q+%d: locations = %+v, want one", tc.marker, tc.at, locs)
		}
		if want := pos(src, tc.wantIdx); locs[0].Range.Start != want {
			t.Fatalf("%q+%d: definition = %+v, want %+v", tc.marker, tc.at, locs[0].Range.Start, want)
		}
	}
}

// TestDefinitionOfSetupValues jumps from a setup value used as a property
// value, a condition or a modifier entry to the declaration that names it.
func TestDefinitionOfSetupValues(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `setup {
	var isFavourite = false

	var expanded = true

	var scale = 2

	func toggleFavourite() {
		isFavourite = !isFavourite
	}
}

Window {
	Column {
		IconButton {
			iconColor: conditional {
				isFavourite: red
			}
			filledIcon: isFavourite
			onClick:    toggleFavourite
		}
		Column {
			gap: conditional {
				!expanded: 0
				expanded:  6
			}
			width: expanded ? 1 : scale
			visible: responsive {
				base: expanded
			}
			if expanded {
				Text { text: "shown" }
			}
		}
	}
}`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	for _, tc := range []struct {
		name   string
		marker string
		at     int
		decl   string
		ident  string
	}{
		{"conditional condition", "isFavourite: red", 0, "var isFavourite", "isFavourite"},
		{"property value", "filledIcon: isFavourite", len("filledIcon: "), "var isFavourite", "isFavourite"},
		{"negated condition", "!expanded: 0", 1, "var expanded", "expanded"},
		{"ternary condition", "expanded ? 1", 0, "var expanded", "expanded"},
		{"ternary value", ": scale", len(": "), "var scale", "scale"},
		{"responsive value", "base: expanded", len("base: "), "var expanded", "expanded"},
		{"if condition", "if expanded {", len("if "), "var expanded", "expanded"},
		{"setup call", "toggleFavourite()", 0, "func toggleFavourite", "toggleFavourite"},
	} {
		res := c.request("textDocument/definition", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, tc.marker, tc.at),
		})
		var locs []location
		if err := json.Unmarshal(res, &locs); err != nil {
			t.Fatal(err)
		}
		if len(locs) != 1 {
			t.Fatalf("%s: locations = %+v, want one", tc.name, locs)
		}
		wantIdx := strings.Index(src, tc.decl) + len(tc.decl) - len(tc.ident)
		if want := pos(src, wantIdx); locs[0].Range.Start != want {
			t.Fatalf("%s: definition = %+v, want %+v", tc.name, locs[0].Range.Start, want)
		}
	}

	// The declaration, the design uses and the Go uses are one name for the
	// editor's hover, references, rename and highlight.
	use := at(t, src, "filledIcon: isFavourite", len("filledIcon: "))
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     use,
	})
	var hover struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &hover); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hover.Contents.Value, "setup variable") ||
		!strings.Contains(hover.Contents.Value, "bool") {
		t.Fatalf("setup hover = %q", hover.Contents.Value)
	}

	res = c.request("textDocument/references", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     use,
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 5 {
		t.Fatalf("setup references = %+v, want the declaration, two design uses and two Go uses", locs)
	}

	res = c.request("textDocument/documentHighlight", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     use,
	})
	var highlights []struct {
		Range rng `json:"range"`
	}
	if err := json.Unmarshal(res, &highlights); err != nil {
		t.Fatal(err)
	}
	if len(highlights) != 5 {
		t.Fatalf("setup highlights = %+v", highlights)
	}

	res = c.request("textDocument/prepareRename", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     use,
	})
	var prep struct {
		Placeholder string `json:"placeholder"`
	}
	if err := json.Unmarshal(res, &prep); err != nil {
		t.Fatal(err)
	}
	if prep.Placeholder != "isFavourite" {
		t.Fatalf("setup prepareRename = %+v", prep)
	}

	res = c.request("textDocument/rename", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     use,
		"newName":      "faved",
	})
	var edit struct {
		Changes map[string][]textEdit `json:"changes"`
	}
	if err := json.Unmarshal(res, &edit); err != nil {
		t.Fatal(err)
	}
	if edits := edit.Changes[uri]; len(edits) != 5 {
		t.Fatalf("setup rename edits = %+v", edits)
	} else {
		for _, e := range edits {
			if e.NewText != "faved" {
				t.Fatalf("setup rename text = %q", e.NewText)
			}
		}
	}
}

// TestDefinitionOfPropsAndLoopFields jumps from a prop and a loop variable,
// and from the shape fields they read, to the declarations.
func TestDefinitionOfPropsAndLoopFields(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `props {
	user DeviceUser
}

type DeviceUser struct {
	ImgURL string
}

type Device struct {
	Users []DeviceUser
}

store Test {
	selectedDevice Device
}

Window {
	Column {
		for _, user := range store.Test.selectedDevice.Users {
			Text { text: user.ImgURL }
		}
		Text { text: props.user.ImgURL }
	}
}`
	uri := writeDesign(t, dir, "part.goi", src)
	c.openDoc(uri, src)

	for _, tc := range []struct {
		marker  string
		at      int
		wantIdx int
	}{
		{"user.ImgURL", 1, strings.Index(src, "_, user := range") + len("_, ")},
		{"user.ImgURL", len("user.") + 2, strings.Index(src, "ImgURL string")},
		{"props.user", 1, strings.Index(src, "props {")},
		{"props.user", len("props.") + 2, strings.Index(src, "user DeviceUser")},
		{"props.user.ImgURL", len("props.user.") + 2, strings.Index(src, "ImgURL string")},
	} {
		res := c.request("textDocument/definition", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, tc.marker, tc.at),
		})
		var locs []location
		if err := json.Unmarshal(res, &locs); err != nil {
			t.Fatal(err)
		}
		if len(locs) != 1 {
			t.Fatalf("%q+%d: locations = %+v, want one", tc.marker, tc.at, locs)
		}
		if want := pos(src, tc.wantIdx); locs[0].Range.Start != want {
			t.Fatalf("%q+%d: definition = %+v, want %+v", tc.marker, tc.at, locs[0].Range.Start, want)
		}
	}
}

// TestDefinitionOfTypeAndSetupCode jumps from a field's declared type to the
// `type` block, and from Go names inside a setup body to their declarations.
func TestDefinitionOfTypeAndSetupCode(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `store Test {
	selectedDevice Device
	fetchDevice    func(id string)
}

type Device struct {
	Serial      string
	Connections []Connection
}

type Connection struct {
	MacAddress string
}

setup {
	func helper() string { return "" }

	func format(b uint) string {
		s := helper()
		for i := 0; i < 1; i++ {
			_ = i
		}
		return s + fmt.Sprint(b)
	}

	func onMount() {
		store.Test.fetchDevice(store.Test.selectedDevice.Serial)
		_ = helper()
	}
}

Window {
	Text { text: "x" }
}`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	for _, tc := range []struct {
		marker  string
		at      int
		wantIdx int
	}{
		{"Connections []Connection", len("Connections []") + 2, strings.Index(src, "type Connection") + len("type ")},
		{"store.Test.fetchDevice", len("store.Test.") + 2, strings.Index(src, "fetchDevice    func")},
		{"store.Test.selectedDevice", len("store.Test.") + 2, strings.Index(src, "selectedDevice Device")},
		{"helper()", 2, strings.Index(src, "func helper") + len("func ")},
		{"return s +", len("return ") + 1, strings.Index(src, "s := helper()")},
		{"fmt.Sprint(b)", len("fmt.Sprint(") + 1, strings.Index(src, "func format(b") + len("func format(")},
		{"_ = i", len("_ = ") + 1, strings.Index(src, "i := 0")},
	} {
		res := c.request("textDocument/definition", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, tc.marker, tc.at),
		})
		var locs []location
		if err := json.Unmarshal(res, &locs); err != nil {
			t.Fatal(err)
		}
		if len(locs) != 1 {
			t.Fatalf("%q+%d: locations = %+v, want one", tc.marker, tc.at, locs)
		}
		if want := pos(src, tc.wantIdx); locs[0].Range.Start != want {
			t.Fatalf("%q+%d: definition = %+v, want %+v", tc.marker, tc.at, locs[0].Range.Start, want)
		}
	}
}

// TestFormattingAnswersWithOneEdit covers save-on-format: the server formats the
// whole document, and answers with no edits when the file is already clean.
func TestFormattingAnswersWithOneEdit(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `props {
Title string
Long  int
}
Window {
Column {
gap: 10
padding: 10
Text { text: "x" }
}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/formatting", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"options":      map[string]any{"tabSize": 4, "insertSpaces": false},
	})
	var edits []textEdit
	if err := json.Unmarshal(res, &edits); err != nil {
		t.Fatal(err)
	}
	if len(edits) != 1 {
		t.Fatalf("edits = %d, want one whole-document edit", len(edits))
	}
	want := `props {
	Title string
	Long  int
}

Window {
	Column {
		gap:     10
		padding: 10

		Text {
			text: "x"
		}
	}
}
`
	if edits[0].NewText != want {
		t.Fatalf("formatted:\n%s\n--- want ---\n%s", edits[0].NewText, want)
	}

	// Saving a clean file asks for no work.
	c.changeDoc(uri, want)
	res = c.request("textDocument/formatting", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"options":      map[string]any{"tabSize": 4},
	})
	edits = nil
	if err := json.Unmarshal(res, &edits); err != nil {
		t.Fatal(err)
	}
	if len(edits) != 0 {
		t.Fatalf("a clean file produced %d edit(s)", len(edits))
	}
}

// TestCompletionOffersPlaybackMethods covers the design-side transport: an
// event completes `spin.play()` for an animated id, not for a plain one.
func TestCompletionOffersPlaybackMethods(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tImage { id: spin }\n\t\tButton { onClick: spin. }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "onClick: spin.", len("onClick: spin.")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	for _, want := range []string{"play(…)", "pause(…)", "stop(…)"} {
		if !labels[want] {
			t.Fatalf("%s missing from %v", want, labels)
		}
	}
}

// TestHoverExplainsPlaybackMethod documents `spin.pause` as a method rather than
// as an unknown property.
func TestHoverExplainsPlaybackMethod(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tSVG { id: spin }\n\t\tButton { onClick: spin.pause }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "spin.pause", len("spin.pause")),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "pause") || !strings.Contains(h.Contents.Value, "frame") {
		t.Fatalf("hover = %q", h.Contents.Value)
	}
}

// TestColourCompletionOffersCSSForms covers the wider colour syntax: a role, a
// CSS keyword and both gradient snippets appear in a colour position.
func TestColourCompletionOffersCSSForms(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tRectangle {\n\t\tbackground: \n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "background: ", len("background: ")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	for _, want := range []string{"theme", "customColor", "theme.primary", "white", "transparent", `"linear-gradient(…)"`, `"radial-gradient(…)"`} {
		if !labels[want] {
			t.Fatalf("%s missing from %d items", want, len(list.Items))
		}
	}
}

// TestHoverExplainsCSSColour tells a keyword and a gradient from a custom name.
func TestHoverExplainsCSSColour(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tRectangle {\n\t\tbackground: \"linear-gradient(90deg, red, blue)\"\n\t\tborderColor: \"rgba(0,0,0,0.5)\"\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	// Inside the gradient string, and inside rgba().
	for _, needle := range []string{"linear-gradient(90deg, red", "rgba(0,0,0,0.5)"} {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, needle, 2),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.Contents.Value, "CSS") {
			t.Fatalf("hover for %q = %q", needle, h.Contents.Value)
		}
	}
}

// TestColourReferenceCompletion covers `theme.` and `customColor.`: the members
// of each namespace, and the two prefixes themselves in a colour position.
func TestColourReferenceCompletion(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tText {\n\t\ttext: \"x\"\n\t\tcolor: theme.\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "color: theme.", len("color: theme.")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	for _, want := range []string{"theme.primary", "theme.onSurface", "theme.surfaceContainerHigh"} {
		if !labels[want] {
			t.Fatalf("%s missing from %d items", want, len(list.Items))
		}
	}
	if labels["width"] {
		t.Fatal("element properties leaked into theme members")
	}
	// Picking one replaces the `theme.` the design typed instead of appending to
	// it, which is what produced `theme.theme.primary`.
	for _, it := range list.Items {
		if it.Label != "theme.primary" {
			continue
		}
		if it.TextEdit == nil {
			t.Fatal("theme.primary has no textEdit, so the client appends after the dot")
		}
		if it.TextEdit.NewText != "theme.primary" {
			t.Fatalf("textEdit inserts %q", it.TextEdit.NewText)
		}
		// The edit starts where the reference starts, not after the dot.
		if it.TextEdit.Range.Start.Character != len("\t\tcolor: ") {
			t.Fatalf("textEdit starts at column %d, want %d",
				it.TextEdit.Range.Start.Character, len("\t\tcolor: "))
		}
	}
}

// TestThemeMemberCompletionFiltersOnTheMember checks a half-typed member: after
// `theme.pr` only the matching roles come back, and each still replaces the
// whole reference.
func TestThemeMemberCompletionFiltersOnTheMember(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tText {\n\t\ttext: \"x\"\n\t\tcolor: theme.pr\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "color: theme.pr", len("color: theme.pr")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) == 0 {
		t.Fatal("nothing completed after theme.pr")
	}
	for _, it := range list.Items {
		if !strings.HasPrefix(it.Label, "theme.pr") {
			t.Fatalf("%q does not match the typed member", it.Label)
		}
		if it.TextEdit == nil || it.TextEdit.NewText != it.Label {
			t.Fatalf("%q would be inserted on top of the typed reference", it.Label)
		}
		if it.TextEdit.Range.Start.Character != len("\t\tcolor: ") {
			t.Fatalf("%q replaces from column %d", it.Label, it.TextEdit.Range.Start.Character)
		}
	}
}

// TestHoverExplainsColourReference explains both halves of theme.primary and a
// custom name.
func TestHoverExplainsColourReference(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tText {\n\t\ttext: \"x\"\n\t\tcolor: theme.primary\n\t}\n\tRectangle {\n\t\tbackground: customColor.brand\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	hover := func(needle string, delta int) string {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, needle, delta),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		return h.Contents.Value
	}
	if got := hover("theme.", 1); !strings.Contains(got, "colour scheme") {
		t.Fatalf("theme hover = %q", got)
	}
	if got := hover("theme.primary", len("theme.")); !strings.Contains(got, "theme role") {
		t.Fatalf("role hover = %q", got)
	}
	if got := hover("customColor.brand", len("customColor.")); !strings.Contains(got, "SetCustomColor") {
		t.Fatalf("custom hover = %q", got)
	}
}

// TestRotateCompletionAndHover covers the new property: the CSS forms complete,
// and hover explains it.
func TestRotateCompletionAndHover(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\trotate: \n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "rotate: ", len("rotate: ")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	for _, want := range []string{"none", "90deg", "x 90deg", "1 1 1 90deg"} {
		if !labels[want] {
			t.Fatalf("%s missing from %d items", want, len(list.Items))
		}
	}

	valid := "Window {\n\tColumn {\n\t\trotate: 90deg\n\t}\n}\n"
	uri2 := writeDesign(t, dir, "hover.goi", valid)
	c.openDoc(uri2, valid)
	res = c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri2},
		"position":     at(t, valid, "rotate", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "rotate") {
		t.Fatalf("hover = %q", h.Contents.Value)
	}
}

// TestThemeHoverExplainsRegistration keeps goipls in step with DefineTheme: the
// property that names a scheme explains where schemes come from.
func TestThemeHoverExplainsRegistration(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\ttheme: darkFromSeed\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "theme", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DefineTheme", "lightFromSeed", "darkFromSeed"} {
		if !strings.Contains(h.Contents.Value, want) {
			t.Fatalf("hover missing %q: %q", want, h.Contents.Value)
		}
	}
}

// initializeWithSnippets performs the handshake, so the server knows whether the
// editor can take a snippet.
func (c *client) initializeWithSnippets(support bool) {
	c.initializeAs("", support)
}

// initializeAsZed performs the handshake as Zed does, which matters to the
// code action because it reads snippets in the LSP 3.18 shape.
func (c *client) initializeAsZed() {
	c.initializeAs("Zed", true)
}

func (c *client) initializeAs(name string, support bool) {
	params := map[string]any{
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"completion": map[string]any{
					"completionItem": map[string]any{"snippetSupport": support},
				},
			},
			"workspace": map[string]any{
				"workspaceEdit": map[string]any{"snippetEditSupport": support},
			},
		},
	}
	if name != "" {
		params["clientInfo"] = map[string]any{"name": name}
	}
	c.request("initialize", params)
}

// completionAt asks for completions at the end of marker in src.
func completionAt(t *testing.T, c *client, uri, src, marker string) completionList {
	t.Helper()
	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, marker, len(marker)),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	return list
}

// TestCompletionInsertsBraces is the whole point of the snippet support: picking
// an element writes its body and parks the caret inside, indented under the
// element that holds it, and picking a property writes its colon.
func TestCompletionInsertsBraces(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(true)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tTe\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	byLabel := map[string]completionResult{}
	for _, it := range completionAt(t, c, uri, src, "\t\tTe").Items {
		byLabel[it.Label] = it
	}
	// A leaf opens its braces on one line, where its properties go.
	if got := byLabel["Text"]; got.InsertText != "Text { $0 }" || got.InsertTextFormat != 2 {
		t.Fatalf("Text inserts %q (format %d)", got.InsertText, got.InsertTextFormat)
	}

	// A container opens a body, one level under the element that holds it.
	src2 := "Window {\n\tCol\n}\n"
	uri2 := writeDesign(t, dir, "b.goi", src2)
	c.openDoc(uri2, src2)
	byLabel = map[string]completionResult{}
	for _, it := range completionAt(t, c, uri2, src2, "\tCol").Items {
		byLabel[it.Label] = it
	}
	if want := "Column {\n\t\t$0\n\t}"; byLabel["Column"].InsertText != want {
		t.Fatalf("Column inserts %q, want %q", byLabel["Column"].InsertText, want)
	}

	// The word being typed is also a member: `padding:` completes beside a
	// prefixed element.
	src3 := "Window {\n\tColumn {\n\t\tpa\n\t}\n}\n"
	uri3 := writeDesign(t, dir, "c.goi", src3)
	c.openDoc(uri3, src3)
	byLabel = map[string]completionResult{}
	for _, it := range completionAt(t, c, uri3, src3, "\t\tpa").Items {
		byLabel[it.Label] = it
	}
	if want := "padding: $0"; byLabel["padding"].InsertText != want || byLabel["padding"].InsertTextFormat != 2 {
		t.Fatalf("padding inserts %q", byLabel["padding"].InsertText)
	}
}

// TestCompletionWithoutSnippets keeps a text-only client working: the element
// is still its name, and a property still gets its colon.
func TestCompletionWithoutSnippets(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(false)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\t\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	byLabel := map[string]completionResult{}
	for _, it := range completionAt(t, c, uri, src, "\t\t\n").Items {
		byLabel[it.Label] = it
	}
	if got := byLabel["Text"]; got.InsertText != "" || got.InsertTextFormat != 0 {
		t.Fatalf("Text inserts %q (format %d) without snippet support", got.InsertText, got.InsertTextFormat)
	}
	if got := byLabel["padding"]; got.InsertText != "padding: " {
		t.Fatalf("padding inserts %q", got.InsertText)
	}
}

// TestCompletionOffersDeclarations is the top level: outside every element only
// import, props, bridge, data and type are legal, so those are what completes.
func TestCompletionOffersDeclarations(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(true)
	dir := t.TempDir()
	src := "im\nWindow {\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	byLabel := map[string]completionResult{}
	for _, it := range completionAt(t, c, uri, src, "im").Items {
		byLabel[it.Label] = it
	}
	if len(byLabel) != 1 {
		t.Fatalf("top-level items = %v, want only the declarations", byLabel)
	}
	imp, ok := byLabel["import"]
	if !ok {
		t.Fatalf("import missing at the top level: %v", byLabel)
	}
	if !strings.HasPrefix(imp.InsertText, `import `) || imp.InsertTextFormat != 2 {
		t.Fatalf("import inserts %q", imp.InsertText)
	}
	// A declaration block opens its braces too.
	src2 := "pro\nWindow {\n}\n"
	uri2 := writeDesign(t, dir, "b.goi", src2)
	c.openDoc(uri2, src2)
	byLabel = map[string]completionResult{}
	for _, it := range completionAt(t, c, uri2, src2, "pro").Items {
		byLabel[it.Label] = it
	}
	if props, ok := byLabel["props"]; !ok || props.InsertText != "props {\n\t$0\n}" {
		t.Fatalf("props inserts %q", props.InsertText)
	}
}

// TestCompletionOffersModifierSnippets covers the blocks any value may open.
func TestCompletionOffersModifierSnippets(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(true)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tpadding: \n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	byLabel := map[string]completionResult{}
	for _, it := range completionAt(t, c, uri, src, "padding: ").Items {
		byLabel[it.Label] = it
	}
	if got := byLabel["responsive"]; got.InsertText != "responsive {\n\t\t\tbase: $0\n\t\t}" {
		t.Fatalf("responsive inserts %q", got.InsertText)
	}
	if got := byLabel["state"]; got.InsertText != "state {\n\t\t\tdefault: $0\n\t\t}" {
		t.Fatalf("state inserts %q", got.InsertText)
	}
}

// TestCompletionOffersSwitchArms keeps a switch body from completing elements:
// only a case or a default is legal there.
func TestCompletionOffersSwitchArms(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(true)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tswitch app.os {\n\t\t\tca\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	items := completionAt(t, c, uri, src, "switch app.os {\n\t\t\tca").Items
	byLabel := map[string]completionResult{}
	for _, it := range items {
		byLabel[it.Label] = it
	}
	if len(byLabel) != 1 {
		t.Fatalf("switch body items = %v, want only the arms", byLabel)
	}
	if got := byLabel["case"].InsertText; got != "case $0:" {
		t.Fatalf("case inserts %q", got)
	}
}

// TestNoCompletionInsideABlockString keeps a document from popping a list on
// every word: inside `!"…"!` nothing a design can complete is being typed.
func TestNoCompletionInsideABlockString(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(true)
	dir := t.TempDir()
	src := "Window {\n\tMarkdown {\n\t\ttext: !\"# Title\n\n\t\t\ta t\"!\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	if items := completionAt(t, c, uri, src, "a t").Items; len(items) != 0 {
		t.Fatalf("completion inside a block string = %v", items)
	}
	// Outside it the same word is a property, not prose.
	src2 := "Window {\n\tMarkdown {\n\t\tte\n\t}\n}\n"
	uri2 := writeDesign(t, dir, "b.goi", src2)
	c.openDoc(uri2, src2)
	found := false
	for _, it := range completionAt(t, c, uri2, src2, "\t\tte").Items {
		if it.Label == "text" {
			found = true
		}
	}
	if !found {
		t.Fatal("text: missing outside a block string")
	}
}

// TestPopoverSlotIsOfferedAndExplained covers the built-in slot: `$popover`
// completes inside Popover and nowhere else, and hovering it says what it is.
func TestPopoverSlotIsOfferedAndExplained(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tPopover {\n\t\t$\n\t\tButton { label: \"Open\" }\n\t}\n\tCard {\n\t\t$\n\t}\n}\n"
	uri := writeDesign(t, dir, "Main.goi", src)
	c.openDoc(uri, src)

	offer := func(pos any) completionList {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		return list
	}
	has := func(list completionList, label string) bool {
		for _, it := range list.Items {
			if it.Label == label {
				return true
			}
		}
		return false
	}
	if !has(offer(at(t, src, "$\n", 1)), "$popover") {
		t.Fatal("$popover was not offered inside Popover")
	}
	if has(offer(at(t, src, "$\n", 2)), "$popover") {
		t.Fatal("$popover was offered inside Card")
	}

	valid := "Window {\n\tPopover {\n\t\t$popover {\n\t\t\tCard { label: \"x\" }\n\t\t}\n\t}\n}\n"
	validURI := writeDesign(t, dir, "Slot.goi", valid)
	c.openDoc(validURI, valid)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": validURI},
		"position":     at(t, valid, "$popover", 2),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "Popover") {
		t.Fatalf("hover on $popover = %q", h.Contents.Value)
	}
}

// TestRemovedPropertiesAreNotOffered: the vocabulary is the schema, so a
// property that no longer exists is neither completed nor accepted. This is the
// goipls half of the cleanup: completion offers only what the painter reads, and
// writing a removed name reports a diagnostic instead of doing nothing.
func TestRemovedPropertiesAreNotOffered(t *testing.T) {
	cases := []struct{ element, prop, normal string }{
		{"List", "variant", "spacing"},
		{"Toolbar", "variant", "spacing"},
		{"Chip", "checked", "label"},
		{"SearchBar", "leadingIcon", "placeholder"},
		{"FAB", "expanded", "icon"},
		{"BottomSheet", "supporting", "label"},
		{"SideSheet", "supporting", "label"},
		{"DatePicker", "variant", "label"},
		{"Card", "leadingIcon", "label"},
		{"ButtonGroup", "disabled", "spacing"},
		{"Text", "surfaceColor", "text"},
		{"SVG", "surfaceColor", "src"},
	}
	for _, tc := range cases {
		c := newClient(t)
		dir := t.TempDir()

		// Completion: the removed name is absent, a real one is present.
		src := "Window {\n\t" + tc.element + " {\n\t\t\n\t}\n}\n"
		uri := writeDesign(t, dir, "main.goi", src)
		c.openDoc(uri, src)
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, "\t\t\n", 2),
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		labels := map[string]bool{}
		for _, it := range list.Items {
			labels[it.Label] = true
		}
		if labels[tc.prop] {
			t.Errorf("%s still completes %q", tc.element, tc.prop)
		}
		if !labels[tc.normal] {
			t.Errorf("%s: %q is no longer offered either: %v", tc.element, tc.normal, list.Items)
		}

		// A design that writes it reports a diagnostic.
		bad := "Window {\n\t" + tc.element + " {\n\t\t" + tc.prop + ": 1\n\t}\n}\n"
		badURI := writeDesign(t, dir, "bad.goi", bad)
		c.openDoc(badURI, bad)
		diags := c.diagnostics(badURI)
		if len(diags) == 0 {
			t.Errorf("%s.%s produced no diagnostic", tc.element, tc.prop)
			continue
		}
		found := false
		for _, d := range diags {
			if strings.Contains(d.Message, tc.prop) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s.%s diagnostic does not name the property: %v", tc.element, tc.prop, diags)
		}
	}
}

// TestKeptPropertiesAreStillOffered: the cleanup must not take a property that
// still does something.
func TestKeptPropertiesAreStillOffered(t *testing.T) {
	cases := []struct{ element, prop string }{
		{"Button", "variant"},
		{"Chip", "variant"},
		{"Chip", "selected"},
		{"SegmentedButton", "variant"},
		{"DatePicker", "label"},
		{"Card", "disabled"},
		{"FAB", "label"},
		{"TimePicker", "variant"},
	}
	for _, tc := range cases {
		c := newClient(t)
		dir := t.TempDir()
		src := "Window {\n\t" + tc.element + " {\n\t\t\n\t}\n}\n"
		uri := writeDesign(t, dir, "main.goi", src)
		c.openDoc(uri, src)
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, "\t\t\n", 2),
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, it := range list.Items {
			if it.Label == tc.prop {
				found = true
			}
		}
		if !found {
			t.Errorf("%s no longer completes %q", tc.element, tc.prop)
		}
	}
}

// TestVersionIsReported keeps the editor's serverInfo useful: a goipls built
// from a tag reports it, a checkout says "dev".
func TestVersionIsReported(t *testing.T) {
	if Version() == "" {
		t.Fatal("no version")
	}
	if got := Version(); got != "dev" && !strings.HasPrefix(got, "v") {
		t.Fatalf("version = %q, want dev or a module version", got)
	}
}

// TestCompletionOffersLoopControls offers continue and break inside a for
// body, and keeps them out of an ordinary element body.
func TestCompletionOffersLoopControls(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tfor i := range 5 {\n\t\t\tif i == 1 {\n\t\t\t\tco\n\t\t\t}\n\t\t\tbr\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	labels := func(marker string) map[string]bool {
		out := map[string]bool{}
		for _, it := range completionAt(t, c, uri, src, marker).Items {
			out[it.Label] = true
		}
		return out
	}
	if got := labels("\t\t\t\tco"); !got["continue"] {
		t.Fatalf("continue missing inside a for: %v", got)
	}
	if got := labels("\t\t\tbr"); !got["break"] {
		t.Fatalf("break missing inside a for: %v", got)
	}
	outside := "Window {\n\tColumn {\n\t\tco\n\t}\n}\n"
	outURI := writeDesign(t, dir, "outside.goi", outside)
	c.openDoc(outURI, outside)
	for _, it := range completionAt(t, c, outURI, outside, "\t\tco").Items {
		if it.Label == "continue" || it.Label == "break" {
			t.Fatalf("%s offered outside a loop", it.Label)
		}
	}
}

// TestCompletionOffersScrollMethods: a scrolling id completes the six scroll
// shortcuts, and an element that does not scroll does not.
func TestCompletionOffersScrollMethods(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tid: page\n\t\tButton {\n\t\t\tonClick: page.\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "onClick: page.", len("onClick: page.")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	for _, want := range []string{"scrollTo(…)", "scrollToSmooth(…)", "scrollToChildSmooth(…)"} {
		if !labels[want] {
			t.Fatalf("%s missing: %v", want, list.Items)
		}
	}

	still := "Window {\n\tStack {\n\t\tid: still\n\t\tButton {\n\t\t\tonClick: still.\n\t\t}\n\t}\n}\n"
	uri = writeDesign(t, dir, "still.goi", still)
	c.openDoc(uri, still)
	res = c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, still, "onClick: still.", len("onClick: still.")),
	})
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	for _, it := range list.Items {
		if it.Label == "scrollTo(…)" {
			t.Fatal("a Stack that does not scroll offers scrollTo")
		}
	}

	// An explicit property overrides the kind's default in both directions.
	for _, tc := range []struct {
		name, src string
		want      bool
	}{
		{"stack on", "Window {\n\tStack {\n\t\tid: box\n\t\tscroll: true\n\t\tButton {\n\t\t\tonClick: box.\n\t\t}\n\t}\n}\n", true},
		{"column off", "Window {\n\tColumn {\n\t\tid: box\n\t\tscroll: false\n\t\tButton {\n\t\t\tonClick: box.\n\t\t}\n\t}\n}\n", false},
	} {
		uri := writeDesign(t, dir, tc.name+".goi", tc.src)
		c.openDoc(uri, tc.src)
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, tc.src, "onClick: box.", len("onClick: box.")),
		})
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, it := range list.Items {
			if it.Label == "scrollTo(…)" {
				found = true
			}
		}
		if found != tc.want {
			t.Fatalf("%s: scrollTo offered = %v, want %v", tc.name, found, tc.want)
		}
	}
}

// TestCodeActionWrapsTheElement: a caret inside an element offers one action
// that wraps it and puts a placeholder on the new element's name.
func TestCodeActionWrapsTheElement(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tText {\n\t\t\ttext: \"hi\"\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeWithSnippets(true)
	c.openDoc(uri, src)

	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, `text: "hi"`, 0), "end": at(t, src, `text: "hi"`, 0)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Title string `json:"title"`
		Kind  string `json:"kind"`
		Edit  struct {
			DocumentChanges []struct {
				TextDocument struct {
					URI     string `json:"uri"`
					Version *int   `json:"version"`
				} `json:"textDocument"`
				Edits []struct {
					Range            rng    `json:"range"`
					NewText          string `json:"newText"`
					InsertTextFormat int    `json:"insertTextFormat"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 {
		t.Fatalf("actions = %v, want one", actions)
	}
	a := actions[0]
	if a.Title != "Wrap with component" || a.Kind != "refactor.rewrite" {
		t.Fatalf("action = %+v", a)
	}
	if len(a.Edit.DocumentChanges) != 1 || len(a.Edit.DocumentChanges[0].Edits) != 1 {
		t.Fatalf("edit = %+v", a.Edit)
	}
	edit := a.Edit.DocumentChanges[0].Edits[0]
	if edit.InsertTextFormat != 2 {
		t.Fatalf("insertTextFormat = %d, want snippet", edit.InsertTextFormat)
	}
	want := "\t\t$0 {\n\t\t\tText {\n\t\t\t\ttext: \"hi\"\n\t\t\t}\n\t\t}"
	if edit.NewText != want {
		t.Fatalf("newText = %q\nwant %q", edit.NewText, want)
	}
	if edit.Range.Start.Line != 2 || edit.Range.Start.Character != 0 {
		t.Fatalf("range start = %+v, want the Text line's start", edit.Range.Start)
	}
	if edit.Range.End.Line != 4 || edit.Range.End.Character != 3 {
		t.Fatalf("range end = %+v, want after Text's closing brace", edit.Range.End)
	}
}

// TestCodeActionSkipsTheRootAndOtherKinds: the window is not a child to wrap,
// and a quick-fix request does not get a refactor.
func TestCodeActionSkipsTheRootAndOtherKinds(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tText {}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, "Window", 0), "end": at(t, src, "Window", 0)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	if strings.TrimSpace(string(res)) != "[]" {
		t.Fatalf("root action = %s, want none", res)
	}

	res = c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, "Text", 0), "end": at(t, src, "Text", 0)},
		"context":      map[string]any{"only": []string{"quickfix"}},
	})
	if strings.TrimSpace(string(res)) != "[]" {
		t.Fatalf("quickfix request = %s, want none", res)
	}
}

// TestCodeActionWrapsAnInlineElement: a one-line design keeps the wrapper on
// one line instead of guessing indentation.
func TestCodeActionWrapsAnInlineElement(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window { Column { Text {} } }\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeWithSnippets(true)
	c.openDoc(uri, src)

	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, "Text", 0), "end": at(t, src, "Text", 0)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Edit struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText string `json:"newText"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 || len(actions[0].Edit.DocumentChanges) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
	got := actions[0].Edit.DocumentChanges[0].Edits[0].NewText
	if got != "$0 { Text {} }" {
		t.Fatalf("inline newText = %q", got)
	}
}

// TestCodeActionWithoutSnippetSupport: a client that cannot take a snippet
// still gets the wrap, with a literal Column and no caret placeholder.
func TestCodeActionWithoutSnippetSupport(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tText { text: \"$5\" }\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeWithSnippets(false)
	c.openDoc(uri, src)

	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, "Text", 0), "end": at(t, src, "Text", 0)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Edit struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText          string `json:"newText"`
					InsertTextFormat int    `json:"insertTextFormat"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
	edit := actions[0].Edit.DocumentChanges[0].Edits[0]
	if edit.InsertTextFormat != 0 || edit.NewText != "\tColumn {\n\t\tText { text: \"$5\" }\n\t}" {
		t.Fatalf("plain wrap = %d %q", edit.InsertTextFormat, edit.NewText)
	}
}

// TestCodeActionKeepsAFullLineSelectionInsideItsElement: selecting the line,
// indentation and trailing newline included, still wraps that element instead of
// its parent.
func TestCodeActionKeepsAFullLineSelectionInsideItsElement(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tText {\n\t\t\ttext: \"hi\"\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeWithSnippets(true)
	c.openDoc(uri, src)

	lineStart := strings.Index(src, "\t\tText")
	closeEnd := strings.Index(src, "\t\t}") + len("\t\t}")
	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": pos(src, lineStart), "end": pos(src, closeEnd+1)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Edit struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText string `json:"newText"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
	if got := actions[0].Edit.DocumentChanges[0].Edits[0].NewText; !strings.Contains(got, "$0 {\n\t\t\tText {") {
		t.Fatalf("selected line wrapped something else: %q", got)
	}
}

// TestCodeActionEscapesSnippetSyntax keeps a design's own $ literal when the
// wrapper is a snippet, or the client would read it as a tabstop.
func TestCodeActionEscapesSnippetSyntax(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tText {\n\t\t\ttext: \"$5\"\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeWithSnippets(true)
	c.openDoc(uri, src)

	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, `text: "$5"`, 0), "end": at(t, src, `text: "$5"`, 0)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Edit struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText string `json:"newText"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	got := actions[0].Edit.DocumentChanges[0].Edits[0].NewText
	if !strings.Contains(got, `text: "\$5"`) {
		t.Fatalf("dollar was not escaped: %q", got)
	}
}

// TestCodeActionUsesZedsSnippetShape: Zed reads the LSP 3.18 snippet object,
// and $0 leaves the name empty with the caret waiting there.
func TestCodeActionUsesZedsSnippetShape(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tText {}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeAsZed()
	c.openDoc(uri, src)

	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, "Text", 0), "end": at(t, src, "Text", 0)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Edit struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText string `json:"newText"`
					Snippet struct {
						Kind  string `json:"kind"`
						Value string `json:"value"`
					} `json:"snippet"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
	edit := actions[0].Edit.DocumentChanges[0].Edits[0]
	if edit.Snippet.Kind != "snippet" || edit.Snippet.Value != "\t$0 {\n\t\tText {}\n\t}" {
		t.Fatalf("zed snippet = %+v, newText %q", edit.Snippet, edit.NewText)
	}
	if edit.NewText != "" {
		t.Fatalf("zed got newText %q, want none", edit.NewText)
	}
}

// TestCodeActionWrapsSeveralSelectedComponents: a selection across two siblings
// wraps that run, and the component after it stays outside.
func TestCodeActionWrapsSeveralSelectedComponents(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tText { text: \"a\" }\n\t\tText { text: \"b\" }\n\t\tCard {}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeWithSnippets(true)
	c.openDoc(uri, src)

	from := strings.Index(src, "\t\tText")
	second := strings.Index(src, "\t\tText { text: \"b\" }")
	to := second + len("\t\tText { text: \"b\" }")
	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": pos(src, from), "end": pos(src, to)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Edit struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText string `json:"newText"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
	got := actions[0].Edit.DocumentChanges[0].Edits[0].NewText
	want := "\t\t$0 {\n\t\t\tText { text: \"a\" }\n\t\t\tText { text: \"b\" }\n\t\t}"
	if got != want {
		t.Fatalf("multi wrap = %q\nwant %q", got, want)
	}
	if strings.Contains(got, "Card") {
		t.Fatal("the component after the selection was wrapped")
	}
}

// TestCompletionAutoImportsAFragment: a sibling .goi file that the design does
// not import yet is offered with the unnamed import in additionalTextEdits.
func TestCompletionAutoImportsAFragment(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	writeDesign(t, dir, "Side.goi", "Column { Text { text: \"hi\" } }\n")
	src := "Window {\n\t\n}\n"
	uri := writeDesign(t, dir, "Main.goi", src)
	c.openDoc(uri, src)

	list := completionAt(t, c, uri, src, "\t")
	var found bool
	for _, it := range list.Items {
		if it.Label != "Side" {
			continue
		}
		found = true
		if it.Detail != "fragment · auto import" {
			t.Fatalf("detail = %q", it.Detail)
		}
		if len(it.AdditionalTextEdits) != 1 {
			t.Fatalf("import edits = %+v", it.AdditionalTextEdits)
		}
		edit := it.AdditionalTextEdits[0]
		if edit.NewText != "import \"goi://Side.goi\"\n\n" {
			t.Fatalf("import text = %q", edit.NewText)
		}
		if edit.Range.Start.Line != 0 || edit.Range.Start.Character != 0 {
			t.Fatalf("import range = %+v", edit.Range)
		}
	}
	if !found {
		t.Fatalf("Side was not offered: %+v", list.Items)
	}

	// An imported file is not offered again as an auto import.
	src = "import Side \"./Side.goi\"\nWindow {\n\t\n}\n"
	uri = writeDesign(t, dir, "Imported.goi", src)
	c.openDoc(uri, src)
	list = completionAt(t, c, uri, src, "\t")
	for _, it := range list.Items {
		if it.Label == "Side" && len(it.AdditionalTextEdits) > 0 {
			t.Fatalf("an imported fragment got a second import: %+v", it.AdditionalTextEdits)
		}
	}
}

// TestCodeActionImportsTheUnknownFragment: the unknown-element diagnostic gets
// a quick fix that inserts the unnamed import.
func TestCodeActionImportsTheUnknownFragment(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	writeDesign(t, dir, "Side.goi", "Column { Text { text: \"hi\" } }\n")
	src := "Window {\n\tSide {}\n}\n"
	uri := writeDesign(t, dir, "Main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": at(t, src, "Side", 0), "end": at(t, src, "Side", len("Side"))},
		"context": map[string]any{"diagnostics": []any{map[string]any{
			"message": `unknown element "Side"`,
			"range":   map[string]any{"start": at(t, src, "Side", 0), "end": at(t, src, "Side", len("Side"))},
		}}},
	})
	var actions []struct {
		Title string `json:"title"`
		Kind  string `json:"kind"`
		Edit  struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText string `json:"newText"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	for _, a := range actions {
		if a.Title != `Import "goi://Side.goi"` {
			continue
		}
		if a.Kind != "quickfix" {
			t.Fatalf("kind = %q", a.Kind)
		}
		got := a.Edit.DocumentChanges[0].Edits[0].NewText
		if got != "import \"goi://Side.goi\"\n\n" {
			t.Fatalf("import text = %q", got)
		}
		return
	}
	t.Fatalf("no import quick fix: %+v", actions)
}

// projectDesign writes one file under dir/assets and returns its URI.
func projectDesign(t *testing.T, dir, name, src string) string {
	t.Helper()
	full := filepath.Join(dir, "assets", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	return writeDesign(t, filepath.Dir(full), filepath.Base(full), src)
}

// TestContainerImportAndAutoImport: goi:// imports resolve from the goi.yaml
// assets root, and auto import offers files from anywhere under it with a
// container path.
func TestContainerImportAndAutoImport(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "goi.yaml"), []byte("assets: assets\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	otherURI := projectDesign(t, dir, "shared/Other.goi", "Column { Text { text: \"other\" } }\n")
	projectDesign(t, dir, "ui/Side.goi", "Column { Text { text: \"side\" } }\n")
	projectDesign(t, dir, "pages/Page.goi", "Column { Text { text: \"page\" } }\n")
	if err := os.MkdirAll(filepath.Join(dir, "outside"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeDesign(t, filepath.Join(dir, "outside"), "Stray.goi", "Column {}\n")
	src := "import \"goi://shared/Other.goi\"\n\nWindow {\n\tColumn {\n\t\tOther {}\n\t\t\n\t}\n}\n"
	uri := projectDesign(t, dir, "ui/Main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "\t\tOther {}", 2),
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != otherURI {
		t.Fatalf("goi:// definition = %+v, want %s", locs, otherURI)
	}
	list := completionAt(t, c, uri, src, "\t\t")
	var side, page bool
	for _, it := range list.Items {
		if len(it.AdditionalTextEdits) == 0 {
			continue
		}
		switch it.Label {
		case "Side":
			side = true
			if got := it.AdditionalTextEdits[0].NewText; got != "import \"goi://ui/Side.goi\"\n" {
				t.Fatalf("Side import = %q", got)
			}
		case "Page":
			page = true
			if got := it.AdditionalTextEdits[0].NewText; got != "import \"goi://pages/Page.goi\"\n" {
				t.Fatalf("Page import = %q", got)
			}
		case "Other":
			t.Fatalf("an imported fragment was offered again: %+v", it)
		case "Stray":
			t.Fatal("a .goi file outside the assets directory was offered")
		}
	}
	if !side || !page {
		t.Fatalf("auto imports missing: side=%v page=%v %+v", side, page, list.Items)
	}
}

// TestPathCompletion: a quoted import or src completes container paths from the
// assets root, and relative paths from the document's directory.
func TestPathCompletion(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "goi.yaml"), []byte("assets: assets\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	projectDesign(t, dir, "shared/Other.goi", "Column {}\n")
	projectDesign(t, dir, "ui/Side.goi", "Column {}\n")
	projectDesign(t, dir, "ui/pic.png", "not really a png\n")
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), []byte("root picture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	projectDesign(t, dir, "images/cover.png", "not really a png\n")
	src := "import \"goi://\n\nWindow {\n\tColumn {\n\t\tImage { src: \"goi://images/\" }\n\t\tImage { src: \"./\" }\n\t}\n}\n"
	uri := projectDesign(t, dir, "ui/Main.goi", src)
	c.openDoc(uri, src)

	// Container import: directories from the asset root.
	list := completionAt(t, c, uri, src, "import \"goi://")
	labels := pathLabels(list)
	if !labels["goi://shared/"] || !labels["goi://ui/"] || !labels["goi://images/"] {
		t.Fatalf("container import completion = %v", labels)
	}

	// Relative import: the file beside the document.
	list = completionAt(t, c, uri, src, "import \"")
	labels = pathLabels(list)
	if !labels["./Side.goi"] || labels["./pic.png"] {
		t.Fatalf("relative import completion = %v", labels)
	}

	// src lists files too, and goi:// continues into a directory.
	list = completionAt(t, c, uri, src, "src: \"goi://images/")
	labels = pathLabels(list)
	if !labels["goi://images/cover.png"] {
		t.Fatalf("container src completion = %v", labels)
	}

	list = completionAt(t, c, uri, src, "src: \"./")
	labels = pathLabels(list)
	if !labels["./pic.png"] {
		t.Fatalf("relative src completion = %v", labels)
	}
}

func pathLabels(list completionList) map[string]bool {
	out := map[string]bool{}
	for _, it := range list.Items {
		out[it.Label] = true
	}
	return out
}

// TestResponsesAlwaysCarryResultOrError pins the JSON-RPC shape VS Code
// enforces: a reply has a result (null when there is nothing to say) or an
// error, never neither. `result` used to be omitted with omitempty, which made
// hover over nothing an invalid response.
func TestResponsesAlwaysCarryResultOrError(t *testing.T) {
	var out bytes.Buffer
	s := New(strings.NewReader(""), &out)
	if err := s.reply(&message{ID: json.RawMessage("7")}, nil); err != nil {
		t.Fatal(err)
	}
	body := framedJSON(t, out.Bytes())
	if got, ok := body["result"]; !ok || string(got) != "null" {
		t.Fatalf("reply result = %s (present %v), want null: %s", got, ok, out.Bytes())
	}
	if _, ok := body["error"]; ok {
		t.Fatalf("successful reply carries an error: %s", out.Bytes())
	}
	if string(body["id"]) != "7" {
		t.Fatalf("id = %s, want 7", body["id"])
	}

	out.Reset()
	if err := s.fail(&message{ID: json.RawMessage("8")}, codeInvalidParams, "bad"); err != nil {
		t.Fatal(err)
	}
	body = framedJSON(t, out.Bytes())
	if _, ok := body["result"]; ok {
		t.Fatalf("failed reply carries a result: %s", out.Bytes())
	}
	if _, ok := body["error"]; !ok {
		t.Fatalf("failed reply has no error: %s", out.Bytes())
	}
}

// framedJSON returns the JSON body of one framed message.
func framedJSON(t *testing.T, framed []byte) map[string]json.RawMessage {
	t.Helper()
	i := bytes.Index(framed, []byte("\r\n\r\n"))
	if i < 0 {
		t.Fatalf("no header terminator in %q", framed)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(framed[i+4:], &body); err != nil {
		t.Fatalf("bad body %q: %v", framed[i+4:], err)
	}
	return body
}

// TestDiagnosticsLandInSetup proves a Go syntax error inside setup is reported
// at the setup line, not as a .goi property error.
func TestDiagnosticsLandInSetup(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "setup {\n\tvar name = )\n}\n\nWindow { }\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	diags := c.diagnostics(uri)
	if len(diags) == 0 {
		t.Fatal("a broken setup block produced no diagnostic")
	}
	if !strings.Contains(diags[0].Message, "expected") {
		t.Fatalf("message = %q", diags[0].Message)
	}
	if diags[0].Range.Start.Line != 1 {
		t.Fatalf("range start = %+v, want the setup line", diags[0].Range.Start)
	}
}

// TestCompletionOffersSetupNames checks both halves: a setup declaration is
// offered as a property value, and Go names complete inside the block.
func TestCompletionOffersSetupNames(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `setup {
	var count = 1

	func greet(n string) string { return n }
}

Window { Column {
	Text { text: }
} }
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	list := completionAt(t, c, uri, src, "text: ")
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["count"] || !labels["greet(…)"] {
		t.Fatalf("setup values missing from a property: %v", list.Items)
	}

	setupSrc := `setup {
	var count = 1

	func greet(n string) string { return n }

	gr
}

Window {}
`
	setupURI := writeDesign(t, dir, "setup.goi", setupSrc)
	c.openDoc(setupURI, setupSrc)
	list = completionAt(t, c, setupURI, setupSrc, "\tgr")
	labels = map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["greet"] {
		t.Fatalf("setup body completion missing greet: %v", list.Items)
	}
}

// TestSetupTypeErrorsAreReported keeps the compiler check wired to the editor.
func TestSetupTypeErrorsAreReported(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "setup {\n\tvar count int = \"not a number\"\n}\n\nWindow { }\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	diags := c.diagnostics(uri)
	if len(diags) == 0 || !strings.Contains(diags[0].Message, "cannot use") {
		t.Fatalf("setup type error was not reported: %v", diags)
	}
}

// TestParentHoverAndDefinition covers the two editor answers a `parent` chain
// needs: the word explains the element it names, and it jumps there.
func TestParentHoverAndDefinition(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tspacing: 8\n\t\tIcon { width: parent.spacing }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	hover := func(needle string, off int) string {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, needle, off),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		return h.Contents.Value
	}
	if got := hover("parent.spacing", 1); !strings.Contains(got, "Column") {
		t.Fatalf("parent hover = %q", got)
	}
	if got := hover("parent.spacing", len("parent.s")); !strings.Contains(got, "spacing") {
		t.Fatalf("parent property hover = %q", got)
	}

	res := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "parent.spacing", 1),
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].Range.Start != at(t, src, "Column", 0) {
		t.Fatalf("parent definition = %+v, want the Column", locs)
	}

	res = c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "parent.spacing", len("parent.s")),
	})
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].Range.Start != at(t, src, "spacing: 8", 0) {
		t.Fatalf("property definition = %+v, want the spacing line", locs)
	}
}

// TestReferencesRenameAndHighlight: an id is one name in two places, so the
// editor can list, rename and highlight both.
func TestReferencesRenameAndHighlight(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tRectangle { id: box width: 10 }\n\t\tRectangle { width: box.width }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	pos := at(t, src, "box.width", 1)
	res := c.request("textDocument/references", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 2 {
		t.Fatalf("references = %+v, want the declaration and the use", locs)
	}

	res = c.request("textDocument/documentHighlight", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
	})
	var highlights []struct {
		Range rng `json:"range"`
	}
	if err := json.Unmarshal(res, &highlights); err != nil {
		t.Fatal(err)
	}
	if len(highlights) != 2 {
		t.Fatalf("highlights = %+v", highlights)
	}

	res = c.request("textDocument/prepareRename", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
	})
	var prep struct {
		Placeholder string `json:"placeholder"`
	}
	if err := json.Unmarshal(res, &prep); err != nil {
		t.Fatal(err)
	}
	if prep.Placeholder != "box" {
		t.Fatalf("prepareRename = %+v", prep)
	}

	res = c.request("textDocument/rename", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
		"newName":      "panel",
	})
	var edit struct {
		Changes map[string][]textEdit `json:"changes"`
	}
	if err := json.Unmarshal(res, &edit); err != nil {
		t.Fatal(err)
	}
	edits := edit.Changes[uri]
	if len(edits) != 2 {
		t.Fatalf("rename edits = %+v", edits)
	}
	for _, e := range edits {
		if e.NewText != "panel" {
			t.Fatalf("rename text = %q", e.NewText)
		}
	}
}

// TestDocumentLinkOpensTheImport keeps a fragment import clickable.
func TestDocumentLinkOpensTheImport(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	fragURI := writeDesign(t, dir, "Side.goi", "props { title string }\nColumn { }\n")
	src := "import Side \"./Side.goi\"\nWindow {\n\tSide { }\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/documentLink", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
	var links []struct {
		Target string `json:"target"`
	}
	if err := json.Unmarshal(res, &links); err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].Target != fragURI {
		t.Fatalf("links = %+v, want %s", links, fragURI)
	}
}

// TestDiagnosticsUnderlineCalls: a call in the wrong place is reported on the
// call itself, including the result-type and event-result rules.
func TestDiagnosticsUnderlineCalls(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	for _, tc := range []struct {
		name, src, at string
	}{
		{"property result", "store Test { ok() bool }\nWindow { Text { text: store.Test.ok() } }\n", "store.Test.ok()"},
		{"event result", "store Test { name() string }\nWindow { Text { text: \"x\" onClick: store.Test.name } }\n", "store.Test.name"},
		{"setup result in if", "setup {\n\tfunc count() int { return 1 }\n}\nWindow { Column { if count() { Text { text: \"x\" } } } }\n", "count() { Text"},
	} {
		uri := writeDesign(t, dir, strings.ReplaceAll(tc.name, " ", "_")+".goi", tc.src)
		c.openDoc(uri, tc.src)
		diags := c.diagnostics(uri)
		if len(diags) == 0 {
			t.Errorf("%s: no diagnostic", tc.name)
			continue
		}
		want := at(t, tc.src, tc.at, 0)
		if diags[0].Range.Start != want {
			t.Errorf("%s: range starts at %+v, want %+v", tc.name, diags[0].Range.Start, want)
		}
	}
}

// TestDiagnosticsUnderlineSetupLimits: the generic, hook and reserved-name
// limits point at the declaration in the setup block.
func TestDiagnosticsUnderlineSetupLimits(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "setup {\n\tfunc onMount(x int) {}\n\tfunc id[T any](v T) T { return v }\n\tvar value = 1\n}\nWindow { }\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	diags := c.diagnostics(uri)
	if len(diags) < 3 {
		t.Fatalf("diagnostics = %+v, want the three setup limits", diags)
	}
	for _, want := range []string{"onMount", "generic", "collides"} {
		found := false
		for _, d := range diags {
			if strings.Contains(d.Message, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no diagnostic mentions %q: %+v", want, diags)
		}
	}
}

// TestDiagnosticsUnderlineEffectCalls: an effect without a dependency and one
// with a dependency that is not an address are both reported, and the valid
// call is not.
func TestDiagnosticsUnderlineEffectCalls(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "setup {\n\tvar name string\n\tfunc onMount() {\n\t\teffect(func() {})\n\t\teffect(func() {}, name)\n\t\teffect(func() {}, &name)\n\t}\n}\nWindow { }\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	diags := c.diagnostics(uri)
	if len(diags) != 2 {
		t.Fatalf("diagnostics = %+v, want two", diags)
	}
	var messages []string
	for _, d := range diags {
		messages = append(messages, d.Message)
	}
	for _, want := range []string{"at least one dependency", "&name"} {
		found := false
		for _, msg := range messages {
			if strings.Contains(msg, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no diagnostic mentions %q: %v", want, messages)
		}
	}
	if diags[0].Range.Start.Line != 3 || diags[1].Range.Start.Line != 4 {
		t.Errorf("lines = %d and %d, want 3 and 4", diags[0].Range.Start.Line, diags[1].Range.Start.Line)
	}
}

// TestStateRefHover: `parent.state.hover` explains its two words, and the
// state part has no declaration to jump to.
func TestStateRefHover(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tText { id: label visible: parent.state.hover }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	hover := func(needle string, off int) string {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, needle, off),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		return h.Contents.Value
	}
	if got := hover("parent.state.hover", len("parent.")); !strings.Contains(got, "interaction state") {
		t.Fatalf("state hover = %q", got)
	}
	if got := hover("parent.state.hover", len("parent.state.")); !strings.Contains(got, "pointer") {
		t.Fatalf("state key hover = %q", got)
	}

	for _, off := range []int{len("parent."), len("parent.state.")} {
		res := c.request("textDocument/definition", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, "parent.state.hover", off),
		})
		var locs []location
		if err := json.Unmarshal(res, &locs); err != nil {
			t.Fatal(err)
		}
		if len(locs) != 0 {
			t.Fatalf("state definition = %+v, want none", locs)
		}
	}

	// The state keys complete after `parent.` and `parent.state.`.
	comp := "Window {\n\tColumn {\n\t\tText { visible: parent.state. }\n\t}\n}\n"
	compURI := writeDesign(t, dir, "comp.goi", comp)
	c.openDoc(compURI, comp)
	labels := map[string]bool{}
	for _, it := range completionAt(t, c, compURI, comp, "parent.").Items {
		labels[it.Label] = true
	}
	if !labels["state"] {
		t.Fatalf("parent. does not offer state: %v", labels)
	}
	labels = map[string]bool{}
	for _, it := range completionAt(t, c, compURI, comp, "parent.state.").Items {
		labels[it.Label] = true
	}
	if !labels["hover"] || !labels["focus"] || labels["default"] {
		t.Fatalf("parent.state. completion = %v", labels)
	}
}

// TestDefinitionOfBareStringNames jumps from a bare name in a string property
// to the setup variable or loop binding it reads.
func TestDefinitionOfBareStringNames(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `setup {
	var greeting = "hi"
}

store Test {
	names []string
}

Window {
	Column {
		Text { text: greeting }
		for _, name := range store.Test.names {
			Text { text: name }
		}
	}
}
`
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	for _, tc := range []struct {
		marker  string
		at      int
		wantIdx int
	}{
		{"text: greeting", len("text: "), strings.Index(src, "var greeting") + len("var ")},
		{"text: name", len("text: "), strings.Index(src, "_, name := range") + len("_, ")},
	} {
		res := c.request("textDocument/definition", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, tc.marker, tc.at),
		})
		var locs []location
		if err := json.Unmarshal(res, &locs); err != nil {
			t.Fatal(err)
		}
		if len(locs) != 1 {
			t.Fatalf("%q: locations = %+v, want one", tc.marker, locs)
		}
		if want := pos(src, tc.wantIdx); locs[0].Range.Start != want {
			t.Fatalf("%q: definition = %+v, want %+v", tc.marker, locs[0].Range.Start, want)
		}
	}

	hover := func(marker string) string {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, marker, len(marker)),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		return h.Contents.Value
	}
	if got := hover("greeting"); !strings.Contains(got, "setup variable") {
		t.Fatalf("setup hover = %q", got)
	}
	if got := hover("text: name"); !strings.Contains(got, "loop variable") {
		t.Fatalf("loop hover = %q", got)
	}

	bad := "Window { Text { text: Kaan } }\n"
	badURI := writeDesign(t, dir, "bad.goi", bad)
	c.openDoc(badURI, bad)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": badURI},
		"position":     at(t, bad, "Kaan", 0),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "needs quotes") {
		t.Fatalf("bare string hover = %q", h.Contents.Value)
	}
}

// TestTextFieldSlotsComplete: a leaf component with named slots offers them
// even though it takes no generic children.
func TestTextFieldSlotsComplete(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tTextField {\n\t\t$\n\t}\n}\n"
	uri := writeDesign(t, dir, "Main.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "$\n", 1),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if !labels["$leading"] || !labels["$trailing"] {
		t.Fatalf("text field slots missing: %v", list.Items)
	}
	if labels["$children"] {
		t.Fatal("$children was offered inside a text field")
	}
	for _, it := range list.Items {
		if it.Label != "$leading" {
			continue
		}
		if it.TextEdit == nil || it.TextEdit.NewText != "$leading" {
			t.Fatalf("slot edit = %+v, want a replacement with $leading", it.TextEdit)
		}
		if want := at(t, src, "$\n", 0); it.TextEdit.Range.Start != want {
			t.Fatalf("slot edit starts at %+v, want %+v", it.TextEdit.Range.Start, want)
		}
	}
}

// TestNoCompletionInsideComments: a comment is prose, so no element, property
// or value popup appears there.
func TestNoCompletionInsideComments(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\t// Button text\n\tColumn {\n\t\t/* Text and width */\n\t\t$\n\t}\n}\n"
	uri := writeDesign(t, dir, "Main.goi", src)
	c.openDoc(uri, src)

	for _, marker := range []string{"// Button text", "/* Text and width */"} {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, marker, len(marker)-4),
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 0 {
			t.Fatalf("%q offered %d items, want none", marker, len(list.Items))
		}
	}
}

// TestStoreCompletionScansGlobalStores: `store.` offers the global stores in
// *.store.goi files and the current file's local store, but not another page's
// local store. After the store name, its fields and handlers complete.
func TestStoreCompletionScansGlobalStores(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	main := `import Other "./Other.goi"

store Local { title string }

Window {
	Column {
		Other {}
		Text { text: store. }
		Text { text: store.Auth. }
	}
}`
	other := `store OtherStore { value string }
Column { Text { text: store.OtherStore.value } }`
	auth := `store Auth {
	username string
	login    func()
}`
	uri := writeDesign(t, dir, "Main.goi", main)
	writeDesign(t, dir, "Other.goi", other)
	writeDesign(t, dir, "Auth.store.goi", auth)
	c.openDoc(uri, main)

	labels := func(pos position) map[string]bool {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, it := range list.Items {
			out[it.Label] = true
		}
		return out
	}

	names := labels(at(t, main, "text: store. }", len("text: store.")))
	if !names["Auth"] || !names["Local"] {
		t.Fatalf("store names = %v, want Auth and Local", names)
	}
	if names["OtherStore"] {
		t.Fatalf("a local store from another file was offered: %v", names)
	}

	fields := labels(at(t, main, "text: store.Auth. }", len("text: store.Auth.")))
	if !fields["username"] || !fields["login()"] {
		t.Fatalf("store fields = %v, want username and login()", fields)
	}
}

// TestStoreFileCompletion: a *.store.goi file opens and completes its field
// types even though it has no root element.
func TestStoreFileCompletion(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := `store Auth {
	username string
	user     User
}

type User struct { name string }
`
	uri := writeDesign(t, dir, "Auth.store.goi", src)
	c.openDoc(uri, src)

	res := c.request("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, src, "user     ", len("user     ")),
	})
	var list completionList
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, it := range list.Items {
		found[it.Label] = true
	}
	if !found["User"] || !found["string"] {
		t.Fatalf("store field types = %v, want User and string", found)
	}
}

// TestStoreFileDiagnostics: a store file is validated without a root element,
// so an unknown field type reports where it was written.
func TestStoreFileDiagnostics(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "store Auth {\n\tuser Nope\n}\n"
	uri := writeDesign(t, dir, "Auth.store.goi", src)
	c.openDoc(uri, src)
	diags := c.diagnostics(uri)
	if len(diags) != 1 || !strings.Contains(diags[0].Message, "unknown type") {
		t.Fatalf("diagnostics = %v, want an unknown type", diags)
	}
}

// TestDefinitionOfAShapeInAStoreFile: a prop's type declared in a global store
// file jumps to that file, not to an offset in the open fragment.
func TestDefinitionOfAShapeInAStoreFile(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	store := "store Todo {\n\tlist []Todo\n}\n\ntype Todo struct {\n\tID   int\n\tText string\n}\n"
	storePath := filepath.Join(dir, "Todo.store.goi")
	if err := os.WriteFile(storePath, []byte(store), 0o644); err != nil {
		t.Fatal(err)
	}
	frag := "props {\n\ttodo Todo\n}\n\nColumn { }\n"
	uri := writeDesign(t, dir, "TodoItem.goi", frag)
	c.openDoc(uri, frag)

	res := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, frag, "todo Todo", len("todo ")+1),
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 {
		t.Fatalf("locations = %+v", locs)
	}
	if want := pathToURI(storePath); locs[0].URI != want {
		t.Fatalf("uri = %s, want %s", locs[0].URI, want)
	}
	wantLine := strings.Count(store[:strings.Index(store, "type Todo")], "\n")
	if got := locs[0].Range.Start; got.Line != wantLine || got.Character != len("type ") {
		t.Fatalf("range start = %+v, want line %d column %d", got, wantLine, len("type "))
	}
}

// TestHoverHandlerSignatures: an event property's hover names the function
// signature the event takes, which the schema keeps out of the attr list.
func TestHoverHandlerSignatures(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tButton { onClick: store.App.open }\n" +
		"\t\tSwitch { onToggle: store.App.toggle }\n" +
		"\t\tTextField { onEdit: store.App.edit }\n" +
		"\t\tColumn { scroll: true onScroll: store.App.scroll }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	for _, tc := range []struct{ marker, want string }{
		{"onClick: store.App.open", "Handler: `func()`"},
		{"onToggle: store.App.toggle", "Handler: `func(value bool)`"},
		{"onEdit: store.App.edit", "Handler: `func(value string)`"},
		{"onScroll: store.App.scroll", "func(x float64, y float64, maxX float64, maxY float64, byUser bool)"},
	} {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, tc.marker, 1),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.Contents.Value, tc.want) {
			t.Fatalf("hover of %q = %q, want %q", tc.marker, h.Contents.Value, tc.want)
		}
	}
}

// TestHoverFragmentHandlerProp: a fragment's handler prop shows its signature
// both where it is declared and where the instance passes it.
func TestHoverFragmentHandlerProp(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	child := "props {\n\tonSave func(id string)\n}\n\nButton { onClick: props.onSave }\n"
	childURI := writeDesign(t, dir, "Child.goi", child)
	// The setup function has the prop's name, so the property must win on its
	// own name and the function on the value.
	main := "import Child \"./Child.goi\"\n\nsetup {\n\tfunc onSave(id string) {}\n}\n\nWindow {\n\tChild { onSave: onSave }\n}\n"
	uri := writeDesign(t, dir, "main.goi", main)
	c.openDoc(uri, main)
	c.openDoc(childURI, child)

	check := func(docURI, text, marker string) {
		t.Helper()
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": docURI},
			"position":     at(t, text, marker, 1),
		})
		var h struct {
			Contents doc `json:"contents"`
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.Contents.Value, "Handler: `func(id string)`") ||
			!strings.Contains(h.Contents.Value, "handler prop") {
			t.Fatalf("hover of %q = %q", marker, h.Contents.Value)
		}
	}
	check(childURI, child, "onSave func(id string)")
	check(uri, main, "onSave: onSave")

	// The value side is the setup function that fills the prop.
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, main, "onSave: onSave", len("onSave: ")+1),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "A setup function") {
		t.Fatalf("hover of the value = %q, want the setup function", h.Contents.Value)
	}
}

// TestHoverEventOnAFragmentInstance: a fragment instance's event applies to the
// fragment's root, so the hover reads the signature from that root.
func TestHoverEventOnAFragmentInstance(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	writeDesign(t, dir, "Child.goi", "Button { label: \"x\" }\n")
	main := "import Child \"./Child.goi\"\nWindow {\n\tChild { onClick: window.close }\n}\n"
	uri := writeDesign(t, dir, "main.goi", main)
	c.openDoc(uri, main)

	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     at(t, main, "onClick: window.close", 1),
	})
	var h struct {
		Contents doc `json:"contents"`
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Contents.Value, "on `Child`") || !strings.Contains(h.Contents.Value, "Handler: `func()`") {
		t.Fatalf("hover = %q", h.Contents.Value)
	}
}

// TestRouterIntellisense: the router handle and its actions complete in design
// values, setup bodies and inline handlers, and hover explains each action.
func TestRouterIntellisense(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	want := []string{"push", "replace", "replaceAll", "reset", "openURL", "back", "forward", "param", "query"}

	checkCompletion := func(name, src, marker string) {
		t.Helper()
		uri := writeDesign(t, dir, name, src)
		c.openDoc(uri, src)
		list := completionAt(t, c, uri, src, marker)
		labels := map[string]bool{}
		var replaceAll completionResult
		for _, it := range list.Items {
			labels[it.Label] = true
			if it.Label == "replaceAll" {
				replaceAll = it
			}
		}
		for _, m := range want {
			if !labels[m] {
				t.Fatalf("%s: router.%s missing from %v", name, m, labels)
			}
		}
		if replaceAll.Documentation == nil || !strings.Contains(replaceAll.Documentation.Value, "router.replaceAll") {
			t.Fatalf("%s: replaceAll completion has no docs: %+v", name, replaceAll.Documentation)
		}
	}

	checkCompletion("design.goi", "Window {\n\tColumn {\n\t\tvisible: router.\n\t}\n}\n", "visible: router.")
	checkCompletion("setup.goi", "setup {\n\tfunc goHome() {\n\t\trouter.\n\t}\n}\nWindow {\n\tRouter { Route { path: \"/\" } }\n}\n", "\t\trouter.")
	checkCompletion("inline.goi", "Window {\n\tButton { onClick: func() { router. } }\n}\n", "router.")

	// Hover on the router identifier and one of its methods in Go setup.
	src := "setup {\n\tfunc goHome() {\n\t\trouter.replaceAll(\"/login\")\n\t}\n}\nWindow {\n\tRouter { Route { path: \"/\" } }\n}\n"
	uri := writeDesign(t, dir, "hover.goi", src)
	c.openDoc(uri, src)
	for _, tc := range []struct {
		name   string
		marker string
		pos    int
		text   string
	}{
		{"router handle", "router.replaceAll", 2, "Router handle"},
		{"replaceAll", "router.replaceAll", len("router.") + 2, "replaceAll"},
	} {
		res := c.request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     at(t, src, tc.marker, tc.pos),
		})
		var h struct {
			Contents doc
		}
		if err := json.Unmarshal(res, &h); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.Contents.Value, tc.text) {
			t.Fatalf("%s hover = %q, want %q", tc.name, h.Contents.Value, tc.text)
		}
	}

	// Design-mode hover explains the router namespace and its action.
	designSrc := "Window {\n\tButton { onClick: router.replaceAll }\n}\n"
	designURI := writeDesign(t, dir, "hoverdesign.goi", designSrc)
	c.openDoc(designURI, designSrc)
	dres := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": designURI},
		"position":     at(t, designSrc, "router.replaceAll", len("router.")+2),
	})
	var dH struct {
		Contents doc
	}
	if err := json.Unmarshal(dres, &dH); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dH.Contents.Value, "router.replaceAll(path string)") {
		t.Fatalf("design router.replaceAll hover = %q", dH.Contents.Value)
	}

	// Inline handler hover follows the same router selector.
	inSrc := "Window {\n\tButton { onClick: func() { router.back() } }\n}\n"
	inURI := writeDesign(t, dir, "hoverinline.goi", inSrc)
	c.openDoc(inURI, inSrc)
	res := c.request("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": inURI},
		"position":     at(t, inSrc, "router.back", len("router.")+1),
	})
	var inH struct {
		Contents doc
	}
	if err := json.Unmarshal(res, &inH); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(inH.Contents.Value, "router.back()") {
		t.Fatalf("inline router.back hover = %q", inH.Contents.Value)
	}
}

// TestCodeActionDoesNotWrapAcrossIfArms: two elements in different arms share
// a block pointer, but a single wrapper cannot span the brace between them.
func TestCodeActionDoesNotWrapAcrossIfArms(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tif app.dark {\n\t\t\tText { text: \"a\" }\n\t\t} else {\n\t\t\tText { text: \"b\" }\n\t\t}\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.initializeWithSnippets(true)
	c.openDoc(uri, src)

	from := strings.Index(src, "\t\t\tText { text: \"a\" }")
	second := strings.Index(src, "\t\t\tText { text: \"b\" }")
	to := second + len("\t\t\tText { text: \"b\" }")
	res := c.request("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        map[string]any{"start": pos(src, from), "end": pos(src, to)},
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var actions []struct {
		Edit struct {
			DocumentChanges []struct {
				Edits []struct {
					NewText string `json:"newText"`
				} `json:"edits"`
			} `json:"documentChanges"`
		} `json:"edit"`
	}
	if err := json.Unmarshal(res, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 || len(actions[0].Edit.DocumentChanges) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
	got := actions[0].Edit.DocumentChanges[0].Edits[0].NewText
	if strings.Contains(got, "else") || strings.Contains(got, `text: "b"`) {
		t.Fatalf("wrap crossed the if/else arm:\n%s", got)
	}
}

// TestDefinitionOfGlobalStoreFieldJumpsToStoreFile: a global store is merged
// into the bundle, so its offsets belong to the store file, not the open page.
func TestDefinitionOfGlobalStoreFieldJumpsToStoreFile(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	store := "store Auth {\n\tdevice Device\n}\n\ntype Device struct {\n\tUsers []User\n}\n\ntype User struct {\n\tName string\n}\n"
	storePath := filepath.Join(dir, "Auth.store.goi")
	if err := os.WriteFile(storePath, []byte(store), 0o644); err != nil {
		t.Fatal(err)
	}
	page := "Window {\n\tColumn {\n\t\tText { text: store.Auth.device.Users }\n\t}\n}\n"
	uri := writeDesign(t, dir, "Main.goi", page)
	c.openDoc(uri, page)

	atPos := func(marker string) position {
		off := strings.Index(page, marker)
		return pos(page, off)
	}
	res := c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     atPos("Users"),
	})
	var locs []location
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != pathToURI(storePath) {
		t.Fatalf("Users definition = %+v, want %s", locs, pathToURI(storePath))
	}
	off := strings.Index(store, "Users []User")
	want := pos(store, off)
	if locs[0].Range.Start != want {
		t.Fatalf("Users range = %+v, want %+v", locs[0].Range.Start, want)
	}

	// A setup selector resolves the nested field through the shape, not to
	// the first field on the path.
	setupPage := "setup {\n\tvar _ = store.Auth.device.Users\n}\n\nWindow { }\n"
	setupURI := writeDesign(t, dir, "Setup.goi", setupPage)
	c.openDoc(setupURI, setupPage)
	res = c.request("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": setupURI},
		"position":     pos(setupPage, strings.Index(setupPage, "Users")),
	})
	locs = nil
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != pathToURI(storePath) || locs[0].Range.Start != want {
		t.Fatalf("setup Users definition = %+v, want %+v in %s", locs, want, storePath)
	}
}

// TestCompletionMethodWithArgsInsertsPlaceholder: a transport method that
// needs arguments gets a snippet with the caret inside the call instead of an
// empty call the validator rejects.
func TestCompletionMethodWithArgsInsertsPlaceholder(t *testing.T) {
	c := newClient(t)
	c.initializeWithSnippets(true)
	dir := t.TempDir()
	src := "Window {\n\tColumn {\n\t\tVideo { id: vid }\n\t\tButton { onClick: vid. }\n\t}\n}\n"
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)
	list := completionAt(t, c, uri, src, "onClick: vid.")
	for _, it := range list.Items {
		if it.Label == "vid.seek(…)" {
			if it.InsertText != "func() { vid.seek($0) }" {
				t.Fatalf("seek insert = %q, want func() { vid.seek($0) }", it.InsertText)
			}
			return
		}
	}
	t.Fatalf("vid.seek(…) missing from %+v", list.Items)
}
