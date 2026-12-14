package ui

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf16"
)

const (
	pdfDefaultWidth  = 595.28 // A4 width in PDF points
	pdfDefaultHeight = 841.89 // A4 height in PDF points
	pdfDefaultMargin = 24.0
)

// PDFOptions controls how an image is placed on a PDF page. The zero value is
// A4 portrait with a 24-point margin. PageWidth and PageHeight are in PDF
// points (1/72 inch); zero uses A4. Margin zero uses 24 points and a negative
// margin means no margin. Landscape swaps the page's width and height.
type PDFOptions struct {
	Landscape  bool
	PageWidth  float64
	PageHeight float64
	Margin     float64
	Title      string
}

// WritePDF writes img to out as a one-page PDF. The image is embedded losslessly
// as zlib-compressed RGB and fitted inside the page's margins with its aspect
// ratio preserved, centered on the page. Text is part of the image, not
// selectable PDF text.
func WritePDF(out io.Writer, img image.Image, opt PDFOptions) error {
	if out == nil {
		return fmt.Errorf("ui: WritePDF needs a writer")
	}
	if img == nil {
		return fmt.Errorf("ui: WritePDF needs an image")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return fmt.Errorf("ui: WritePDF needs a non-empty image")
	}
	pw, ph := opt.PageWidth, opt.PageHeight
	if pw == 0 {
		pw = pdfDefaultWidth
	}
	if ph == 0 {
		ph = pdfDefaultHeight
	}
	if pw < 0 || ph < 0 {
		return fmt.Errorf("ui: WritePDF page size must be positive")
	}
	if opt.Landscape {
		pw, ph = ph, pw
	}
	margin := opt.Margin
	if margin == 0 {
		margin = pdfDefaultMargin
	} else if margin < 0 {
		margin = 0
	}
	if margin*2 >= pw || margin*2 >= ph {
		return fmt.Errorf("ui: WritePDF margin %g is too large for a %gx%g page", margin, pw, ph)
	}

	// Convert to RGB rows and compress them once so the stream length is known.
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	var compressed bytes.Buffer
	zw, err := zlib.NewWriterLevel(&compressed, zlib.BestSpeed)
	if err != nil {
		return err
	}
	row := make([]byte, w*3)
	for y := 0; y < h; y++ {
		src := rgba.Pix[y*rgba.Stride : y*rgba.Stride+w*4]
		for x := 0; x < w; x++ {
			row[x*3] = src[x*4]
			row[x*3+1] = src[x*4+1]
			row[x*3+2] = src[x*4+2]
		}
		if _, err := zw.Write(row); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}

	contentW, contentH := pw-2*margin, ph-2*margin
	scale := math.Min(contentW/float64(w), contentH/float64(h))
	drawW, drawH := float64(w)*scale, float64(h)*scale
	x0, y0 := (pw-drawW)/2, (ph-drawH)/2
	content := fmt.Sprintf("q\n%.3f 0 0 %.3f %.3f %.3f cm\n/Im0 Do\nQ\n", drawW, drawH, x0, y0)
	title := pdfLiteral(opt.Title)

	cw := &countWriter{w: out}
	write := func(s string) error {
		_, err := io.WriteString(cw, s)
		return err
	}
	if err := write("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n"); err != nil {
		return err
	}
	offsets := make([]int, 7)
	object := func(num int, body string) error {
		offsets[num] = cw.n
		if err := write(fmt.Sprintf("%d 0 obj\n", num)); err != nil {
			return err
		}
		if err := write(body); err != nil {
			return err
		}
		return write("\nendobj\n")
	}
	if err := object(1, "<< /Type /Catalog /Pages 2 0 R >>"); err != nil {
		return err
	}
	if err := object(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"); err != nil {
		return err
	}
	page := fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.3f %.3f] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>", pw, ph)
	if err := object(3, page); err != nil {
		return err
	}
	offsets[4] = cw.n
	if err := write(fmt.Sprintf("4 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>\nstream\n", w, h, compressed.Len())); err != nil {
		return err
	}
	if _, err := cw.Write(compressed.Bytes()); err != nil {
		return err
	}
	if err := write("\nendstream\nendobj\n"); err != nil {
		return err
	}
	if err := object(5, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content)); err != nil {
		return err
	}
	info := "<< /Producer (goi)"
	if title != "" {
		info += " /Title " + title
	}
	info += " >>"
	if err := object(6, info); err != nil {
		return err
	}
	xref := cw.n
	if err := write("xref\n0 7\n0000000000 65535 f \n"); err != nil {
		return err
	}
	for i := 1; i <= 6; i++ {
		if err := write(fmt.Sprintf("%010d 00000 n \n", offsets[i])); err != nil {
			return err
		}
	}
	return write(fmt.Sprintf("trailer\n<< /Size 7 /Root 1 0 R /Info 6 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref))
}

// countWriter counts bytes written while forwarding them to w.
type countWriter struct {
	w io.Writer
	n int
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += n
	return n, err
}

// pdfLiteral encodes a PDF text string. Plain ASCII stays readable; anything
// else is written as a UTF-16BE hex string, which PDF readers understand.
func pdfLiteral(s string) string {
	if s == "" {
		return ""
	}
	ascii := true
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			ascii = false
			break
		}
	}
	if ascii {
		s = strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(s)
		return "(" + s + ")"
	}
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteByte('>')
	return b.String()
}

// SavePDF captures the window and writes it as a one-page PDF. It uses the
// same page options as WritePDF. Call it on the UI goroutine, like Screenshot.
func (w *Window) SavePDF(path string, opt PDFOptions) error {
	img, err := w.Screenshot()
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := WritePDF(f, img, opt); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}
