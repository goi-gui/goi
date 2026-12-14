package ui

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"io"
	"strconv"
	"strings"
	"testing"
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

func TestWritePDFStructureAndImage(t *testing.T) {
	var buf bytes.Buffer
	img := pdfTestImage()
	if err := WritePDF(&buf, img, PDFOptions{Title: "Report (1) \\ draft"}); err != nil {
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
		"/Producer (goi)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF is missing %q", want)
		}
	}
	// The xref offset points at the table and every object offset at its header.
	at := strings.LastIndex(text, "startxref\n")
	if at < 0 {
		t.Fatal("no startxref")
	}
	rest := text[at+len("startxref\n"):]
	end := strings.IndexByte(rest, '\n')
	xref, err := strconv.Atoi(rest[:end])
	if err != nil {
		t.Fatalf("startxref: %v", err)
	}
	if !strings.HasPrefix(text[xref:], "xref\n0 7\n") {
		t.Fatalf("xref offset %d points at %q", xref, text[xref:xref+20])
	}
	for i, line := range strings.Split(strings.TrimPrefix(text[xref:], "xref\n0 7\n"), "\n")[1:7] {
		num := i + 1
		off, err := strconv.Atoi(line[:10])
		if err != nil {
			t.Fatalf("xref line %d: %v", num, err)
		}
		want := strconv.Itoa(num) + " 0 obj\n"
		if !strings.HasPrefix(text[off:], want) {
			t.Errorf("object %d offset %d points at %q", num, off, text[off:off+len(want)])
		}
	}
	// Decode the flate stream and check every RGB pixel.
	obj4 := strings.Index(text, "4 0 obj\n")
	imgStreamStart := strings.Index(text[obj4:], "stream\n") + obj4 + len("stream\n")
	endStream := strings.Index(text[imgStreamStart:], "\nendstream") + imgStreamStart
	zr, err := zlib.NewReader(bytes.NewReader(data[imgStreamStart:endStream]))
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
	content := strings.Index(text, "5 0 obj\n")
	if content < 0 || !strings.Contains(text[content:], "547.280 0 0 273.640 24.000 284.125 cm") {
		t.Errorf("content stream does not fit the 4x2 image into the A4 content box")
	}
}

func TestWritePDFOptions(t *testing.T) {
	var buf bytes.Buffer
	img := pdfTestImage()
	if err := WritePDF(&buf, img, PDFOptions{Landscape: true, PageWidth: 300, PageHeight: 400, Margin: -1, Title: "Résumé"}); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "/MediaBox [0 0 400.000 300.000]") {
		t.Errorf("landscape page box missing")
	}
	if !strings.Contains(text, "<FEFF005200E900730075006D00E9>") {
		t.Errorf("non-ASCII title was not encoded as UTF-16BE")
	}
	if err := WritePDF(&buf, img, PDFOptions{Margin: 300}); err == nil {
		t.Error("oversized margin was accepted")
	}
	if err := WritePDF(nil, img, PDFOptions{}); err == nil {
		t.Error("nil writer was accepted")
	}
	if err := WritePDF(&buf, nil, PDFOptions{}); err == nil {
		t.Error("nil image was accepted")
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
}
