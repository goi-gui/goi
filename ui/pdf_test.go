package ui

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

func pdfTestImage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			c := color.RGBA{R: 255, A: 255}
			if x >= 2 {
				c = color.RGBA{B: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// pdfXref parses the xref table into object number -> byte offset.
func pdfXref(t *testing.T, data []byte) map[int]int {
	t.Helper()
	text := string(data)
	at := strings.LastIndex(text, "startxref\n")
	if at < 0 {
		t.Fatal("no startxref")
	}
	rest := text[at+len("startxref\n"):]
	xref, err := strconv.Atoi(rest[:strings.IndexByte(rest, '\n')])
	if err != nil {
		t.Fatalf("startxref: %v", err)
	}
	if !strings.HasPrefix(text[xref:], "xref\n0 ") {
		t.Fatalf("xref offset %d points at %q", xref, text[xref:xref+20])
	}
	tail := text[xref:]
	lines := strings.Split(tail, "\n")
	n, err := strconv.Atoi(strings.Fields(lines[1])[1])
	if err != nil {
		t.Fatalf("xref size: %v", err)
	}
	out := make(map[int]int)
	for i := 1; i < n; i++ {
		line := lines[2+i]
		off, err := strconv.Atoi(line[:10])
		if err != nil {
			t.Fatalf("xref line %d: %v", i, err)
		}
		if !strings.HasPrefix(text[off:], strconv.Itoa(i)+" 0 obj\n") {
			t.Fatalf("object %d offset %d points at %q", i, off, text[off:off+16])
		}
		out[i] = off
	}
	return out
}

func pdfObjectAt(data []byte, offsets map[int]int, id int) string {
	off := offsets[id]
	next := len(data)
	for _, o := range offsets {
		if o > off && o < next {
			next = o
		}
	}
	return string(data[off:next])
}

func pdfStreamData(t *testing.T, data []byte, offsets map[int]int, id int) []byte {
	t.Helper()
	body := pdfObjectAt(data, offsets, id)
	start := strings.Index(body, "stream\n")
	if start < 0 {
		t.Fatalf("object %d has no stream", id)
	}
	start += len("stream\n")
	end := strings.LastIndex(body, "\nendstream")
	if end < start {
		t.Fatalf("object %d stream end not found", id)
	}
	return []byte(body[start:end])
}

func TestWritePDFStructureAndImage(t *testing.T) {
	var buf bytes.Buffer
	img := pdfTestImage()
	if err := WritePDF(&buf, img, PDFOptions{Title: "Report (1) \\ draft", Author: "Ada", Subject: "Tests", Keywords: "goi,pdf"}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if !bytes.HasPrefix(data, []byte("%PDF-1.4\n")) {
		t.Fatalf("missing PDF header: %q", data[:16])
	}
	text := string(data)
	for _, want := range []string{
		"/MediaBox [0 0 595.280 841.890]",
		"/Width 4 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8",
		"/Title (Report \\(1\\) \\\\ draft)",
		"/Author (Ada)",
		"/Subject (Tests)",
		"/Keywords (goi,pdf)",
		"/Producer (goi)",
		"/CreationDate (D:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF is missing %q", want)
		}
	}
	offsets := pdfXref(t, data)
	if len(offsets) != 10 {
		t.Fatalf("object count = %d, want 10", len(offsets))
	}
	// Find the image object and decode its flate stream.
	imgID := 0
	for id := range offsets {
		if body := pdfObjectAt(data, offsets, id); strings.Contains(body, "/Subtype /Image") {
			imgID = id
		}
	}
	if imgID == 0 {
		t.Fatal("image object not found")
	}
	zr, err := zlib.NewReader(bytes.NewReader(pdfStreamData(t, data, offsets, imgID)))
	if err != nil {
		t.Fatalf("image zlib: %v", err)
	}
	raw, err := io.ReadAll(zr)
	zr.Close()
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{255, 0, 0, 255, 0, 0, 0, 0, 255, 0, 0, 255}
	if len(raw) != len(want)*2 || !bytes.Equal(raw[:len(want)], want) || !bytes.Equal(raw[len(want):], want) {
		t.Errorf("decoded RGB = %v, want two rows of %v", raw, want)
	}
	// The content stream fits the 4x2 image to the A4 width minus 24pt margins
	// and centers it vertically.
	if !strings.Contains(text, "547.280 0 0 273.640 24.000 284.125 cm") {
		t.Errorf("content stream does not fit the 4x2 image into the A4 content box")
	}
}

func TestWritePDFOptionsAndMetadata(t *testing.T) {
	var buf bytes.Buffer
	img := pdfTestImage()
	if err := WritePDF(&buf, img, PDFOptions{Landscape: true, PageWidth: 300, PageHeight: 400, Margin: -1, Title: "Résumé", Creator: "MyApp"}); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "/MediaBox [0 0 400.000 300.000]") {
		t.Errorf("landscape page box missing")
	}
	if !strings.Contains(text, "<FEFF005200E900730075006D00E9>") {
		t.Errorf("non-ASCII title was not encoded as UTF-16BE")
	}
	if !strings.Contains(text, "/Creator (MyApp)") {
		t.Errorf("creator metadata missing")
	}
	for _, opt := range []PDFOptions{
		{Margin: 300},
		{Paper: "B5"},
		{PageWidth: -1},
	} {
		if err := WritePDF(&buf, img, opt); err == nil {
			t.Errorf("options %+v were accepted", opt)
		}
	}
	if err := WritePDF(nil, img, PDFOptions{}); err == nil {
		t.Error("nil writer was accepted")
	}
	if err := WritePDF(&buf, nil, PDFOptions{}); err == nil {
		t.Error("nil image was accepted")
	}
	if got := PDFPaperSizes(); len(got) < 4 {
		t.Errorf("paper presets = %v", got)
	}
	// Letter preset, JPEG quality, header/footer/page numbers.
	var b2 bytes.Buffer
	if err := WritePDF(&b2, img, PDFOptions{Paper: "letter", JPEGQuality: 80, Header: "Quarterly", Footer: "Confidential", PageNumbers: true}); err != nil {
		t.Fatal(err)
	}
	t2 := b2.String()
	for _, want := range []string{
		"/MediaBox [0 0 612.000 792.000]",
		"/Filter /DCTDecode",
		"(Quarterly)",
		"(Confidential)",
		"(Page 1 of 1)",
	} {
		if !strings.Contains(t2, want) {
			t.Errorf("JPEG/decorated PDF missing %q", want)
		}
	}
}

func TestWritePDFPagesAndSlice(t *testing.T) {
	var buf bytes.Buffer
	if err := WritePDFPages(&buf, []PDFPage{{Image: pdfTestImage()}, {Image: pdfTestImage()}}, PDFOptions{PageNumbers: true}); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "/Type /Pages /Kids [") || !strings.Contains(text, "/Count 2") {
		t.Errorf("multi-page tree missing:\n%s", text[:300])
	}
	if !strings.Contains(text, "(Page 2 of 2)") || !strings.Contains(text, "(Page 1 of 2)") {
		t.Error("page numbers missing")
	}
	if err := WritePDFPages(&buf, nil, PDFOptions{}); err == nil {
		t.Error("empty page list was accepted")
	}
	if err := WritePDFPages(&buf, []PDFPage{{}}, PDFOptions{}); err == nil {
		t.Error("nil page image was accepted")
	}

	// A tall image slices into several pages at the same scale.
	tall := image.NewRGBA(image.Rect(0, 0, 40, 400))
	for i := range tall.Pix {
		tall.Pix[i] = 200
	}
	var sliced bytes.Buffer
	if err := WritePDFPages(&sliced, []PDFPage{{Image: tall}}, PDFOptions{SlicePages: true}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(sliced.String(), "/Subtype /Image"); n < 2 {
		t.Errorf("tall image produced %d image objects, want sliced pages", n)
	}

	// Transparent image pixels composite over Background (white by default).
	clear := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var one bytes.Buffer
	if err := WritePDF(&one, clear, PDFOptions{}); err != nil {
		t.Fatal(err)
	}
	offs := pdfXref(t, one.Bytes())
	id := 0
	for k := range offs {
		if strings.Contains(pdfObjectAt(one.Bytes(), offs, k), "/Subtype /Image") {
			id = k
		}
	}
	zr, _ := zlib.NewReader(bytes.NewReader(pdfStreamData(t, one.Bytes(), offs, id)))
	raw, _ := io.ReadAll(zr)
	zr.Close()
	if len(raw) != 3 || raw[0] != 255 || raw[1] != 255 || raw[2] != 255 {
		t.Errorf("transparent pixel RGB = %v, want white", raw)
	}

	// SavePDFPages writes atomically and leaves nothing behind on failure.
	dir := t.TempDir()
	path := filepath.Join(dir, "out.pdf")
	if err := SavePDFPages(path, []PDFPage{{Image: pdfTestImage()}}, PDFOptions{}); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(path); err != nil || st.Size() == 0 {
		t.Fatalf("saved PDF missing: %v", err)
	}
	badPath := filepath.Join(dir, "bad.pdf")
	if err := SavePDFPages(badPath, []PDFPage{{Image: pdfTestImage()}}, PDFOptions{Margin: 500}); err == nil {
		t.Fatal("invalid PDF save succeeded")
	}
	if _, err := os.Stat(badPath); !os.IsNotExist(err) {
		t.Error("failed SavePDFPages left a file")
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".goi-pdf-*"))
	if len(matches) != 0 {
		t.Errorf("temporary files left behind: %v", matches)
	}
}

func TestWriteVectorPDFTextLinksAndShapes(t *testing.T) {
	ops := []paint.Op{
		{
			Kind: paint.Fill, Shape: paint.RoundedRect,
			Rect: [4]float32{20, 20, 160, 60}, Radius: [4]float32{12, 12, 12, 12},
			Color: 0x6750A4FF, Clip: [4]float32{0, 0, 300, 200},
		},
		{
			Kind: paint.Text, Rect: [4]float32{20, 100, 260, 24},
			Text: "Hello vector PDF", FontSize: 18, Weight: 700,
			Color: 0x1D1B20FF, Align: paint.AlignStart,
			TextX: 20, TextY: 120, BoxW: 260, Clip: [4]float32{0, 0, 300, 200},
		},
		{
			Kind: paint.Bitmap, Rect: [4]float32{200, 20, 40, 20},
			Src: &img.Data{W: 2, H: 1, Pix: []byte{255, 0, 0, 255, 0, 0, 255, 255}},
			UV:  [4]float32{0, 0, 1, 1}, Color: 0xFFFFFFFF,
			Clip: [4]float32{0, 0, 300, 200},
		},
	}
	links := []pdfLink{{url: "https://goi.dev/docs?x=1", rect: tree.Rect{X: 20, Y: 100, W: 120, H: 24}}}
	var buf bytes.Buffer
	if err := writeVectorPDFPages(&buf, []pdfVectorPage{{ops: ops, width: 300, height: 200, links: links}}, PDFOptions{Title: "Vector"}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	text := string(data)
	offsets := pdfXref(t, data)
	if !strings.Contains(text, "/Subtype /Link") || !strings.Contains(text, "/URI (https://goi.dev/docs?x=1)") {
		t.Errorf("link annotation missing")
	}
	if !strings.Contains(text, "(Hello vector PDF)") || !strings.Contains(text, "/Subtype /Image") {
		t.Errorf("vector output lacks text or bitmap")
	}
	// The text lives in a content stream, not as an image.
	foundText := false
	for id := range offsets {
		body := pdfObjectAt(data, offsets, id)
		if strings.Contains(body, "stream\n") && !strings.Contains(body, "/Subtype /Image") {
			stream := pdfStreamData(t, data, offsets, id)
			if bytes.Contains(stream, []byte("(Hello vector PDF) Tj")) {
				foundText = true
			}
		}
	}
	if !foundText {
		t.Error("text command not found in page content stream")
	}
	// If poppler's pdftotext is installed, extraction confirms selection works.
	if bin, err := exec.LookPath("pdftotext"); err == nil {
		path := filepath.Join(t.TempDir(), "vector.pdf")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(bin, path, "-").CombinedOutput()
		if err != nil {
			t.Fatalf("pdftotext: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "Hello vector PDF") {
			t.Errorf("pdftotext output = %q, want the text", out)
		}
	}
}

func TestScreenshotNeedsLiveWindow(t *testing.T) {
	var nilWin *Window
	if _, err := nilWin.Screenshot(); err == nil {
		t.Error("nil window screenshot succeeded")
	}
	if err := (&Window{}).SavePDF("unused.pdf", PDFOptions{}); err == nil {
		t.Error("SavePDF on an empty window succeeded")
	}
	if err := (&Window{}).SavePDF("unused.pdf", PDFOptions{Vector: true}); err == nil {
		t.Error("SavePDF vector on an empty window succeeded")
	}
}

func TestPDFHighDPILargeImage(t *testing.T) {
	// A 2x capture of a 1265x1376 window; record size and time as the
	// high-DPI export measurement without making a flaky timing assertion.
	img := image.NewRGBA(image.Rect(0, 0, 2530, 2752))
	for y := 0; y < 2752; y++ {
		for x := 0; x < 2530; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	start := time.Now()
	var buf bytes.Buffer
	if err := WritePDF(&buf, img, PDFOptions{JPEGQuality: 90}); err != nil {
		t.Fatal(err)
	}
	t.Logf("high-DPI JPEG PDF: %d bytes in %v", buf.Len(), time.Since(start))
	if buf.Len() == 0 {
		t.Fatal("empty PDF")
	}
}
