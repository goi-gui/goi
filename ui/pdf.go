package ui

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const (
	pdfDefaultWidth  = 595.28 // A4 width in PDF points
	pdfDefaultHeight = 841.89 // A4 height in PDF points
	pdfDefaultMargin = 24.0
)

// PDFPaperSize is one named page size in PDF points.
type PDFPaperSize struct {
	Name   string
	Width  float64
	Height float64
}

var pdfPaperSizes = []PDFPaperSize{
	{Name: "A4", Width: 595.28, Height: 841.89},
	{Name: "Letter", Width: 612, Height: 792},
	{Name: "A3", Width: 841.89, Height: 1190.55},
	{Name: "Legal", Width: 612, Height: 1008},
}

// PDFPaperSizes returns the paper presets PDFOptions.Paper accepts. The slice
// is a copy the caller may modify.
func PDFPaperSizes() []PDFPaperSize {
	out := make([]PDFPaperSize, len(pdfPaperSizes))
	copy(out, pdfPaperSizes)
	return out
}

func pdfPaperByName(name string) (PDFPaperSize, bool) {
	for _, p := range pdfPaperSizes {
		if strings.EqualFold(strings.TrimSpace(name), p.Name) {
			return p, true
		}
	}
	return PDFPaperSize{}, false
}

// PDFPage is one page of a multi-page PDF. Image is scaled to fit the page's
// margins with its aspect ratio kept; nil images are rejected.
type PDFPage struct {
	Image image.Image
}

// PDFOptions controls PDF page layout and rendering. The zero value is A4
// portrait with a 24-point margin and lossless RGB image compression.
//
// Paper selects a preset (A4, Letter, A3, Legal); when empty, PageWidth and
// PageHeight are used, with zero falling back to A4. Margin zero uses 24 points
// and a negative margin means no margin. Landscape swaps the page dimensions.
// JPEGQuality 1..100 switches page images from lossless Flate to JPEG;
// Background is the color (0xRRGGBB) composited under image alpha and defaults
// to white. SlicePages splits an image taller than one page into vertically
// continuing pages. Header, Footer and PageNumbers draw decorations in the
// margins with the standard Helvetica font. Vector asks Window.SavePDF and
// Window.Print to emit the display list as vector shapes and selectable text
// instead of a raster page.
type PDFOptions struct {
	Paper       string
	Landscape   bool
	PageWidth   float64
	PageHeight  float64
	Margin      float64
	Title       string
	Author      string
	Subject     string
	Keywords    string
	Creator     string
	JPEGQuality int
	Background  uint32
	SlicePages  bool
	PageNumbers bool
	Header      string
	Footer      string
	Vector      bool
}

type resolvedPDFOptions struct {
	pageW, pageH float64
	margin       float64
	background   [3]uint8
	header, foot string
	pageNumbers  bool
	slice        bool
	jpegQuality  int
	title        string
	author       string
	subject      string
	keywords     string
	creator      string
}

func resolvePDFOptions(opt PDFOptions) (resolvedPDFOptions, error) {
	r := resolvedPDFOptions{
		pageW:       pdfDefaultWidth,
		pageH:       pdfDefaultHeight,
		background:  [3]uint8{255, 255, 255},
		header:      opt.Header,
		foot:        opt.Footer,
		pageNumbers: opt.PageNumbers,
		slice:       opt.SlicePages,
		title:       opt.Title,
		author:      opt.Author,
		subject:     opt.Subject,
		keywords:    opt.Keywords,
		creator:     opt.Creator,
	}
	if strings.TrimSpace(opt.Paper) != "" {
		p, ok := pdfPaperByName(opt.Paper)
		if !ok {
			return r, fmt.Errorf("ui: PDF paper %q is not one of A4, Letter, A3, Legal", opt.Paper)
		}
		r.pageW, r.pageH = p.Width, p.Height
	} else {
		if opt.PageWidth != 0 {
			r.pageW = opt.PageWidth
		}
		if opt.PageHeight != 0 {
			r.pageH = opt.PageHeight
		}
	}
	if r.pageW <= 0 || r.pageH <= 0 {
		return r, errors.New("ui: PDF page size must be positive")
	}
	if opt.Landscape {
		r.pageW, r.pageH = r.pageH, r.pageW
	}
	if opt.Margin == 0 {
		r.margin = pdfDefaultMargin
	} else if opt.Margin < 0 {
		r.margin = 0
	} else {
		r.margin = opt.Margin
	}
	if r.margin*2 >= r.pageW || r.margin*2 >= r.pageH {
		return r, fmt.Errorf("ui: PDF margin %g is too large for a %gx%g page", r.margin, r.pageW, r.pageH)
	}
	if opt.Background != 0 {
		r.background = [3]uint8{uint8(opt.Background >> 24), uint8(opt.Background >> 16), uint8(opt.Background >> 8)}
	}
	if opt.JPEGQuality != 0 {
		q := opt.JPEGQuality
		if q < 1 {
			q = 1
		}
		if q > 100 {
			q = 100
		}
		r.jpegQuality = q
	}
	return r, nil
}

// pdfObject is one indirect PDF object. A nil stream means body holds the
// whole object dictionary; otherwise body is the dictionary before /Length
// and stream, and the builder appends the binary stream and endstream.
type pdfObject struct {
	body     string
	stream   []byte
	isStream bool
}

type pdfBuilder struct {
	objs []pdfObject
}

func (b *pdfBuilder) alloc() int {
	b.objs = append(b.objs, pdfObject{})
	return len(b.objs)
}

func (b *pdfBuilder) set(id int, obj pdfObject) {
	b.objs[id-1] = obj
}

func (b *pdfBuilder) finish(out io.Writer, root, info int) error {
	cw := &countWriter{w: out}
	write := func(s string) error {
		_, err := io.WriteString(cw, s)
		return err
	}
	if err := write("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n"); err != nil {
		return err
	}
	offsets := make([]int, len(b.objs)+1)
	for i, obj := range b.objs {
		offsets[i+1] = cw.n
		if err := write(fmt.Sprintf("%d 0 obj\n", i+1)); err != nil {
			return err
		}
		if obj.isStream {
			dict := strings.TrimSuffix(strings.TrimSpace(obj.body), ">>")
			if err := write(strings.TrimSpace(dict) + fmt.Sprintf(" /Length %d >>\nstream\n", len(obj.stream))); err != nil {
				return err
			}
			if _, err := cw.Write(obj.stream); err != nil {
				return err
			}
			if err := write("\nendstream\nendobj\n"); err != nil {
				return err
			}
			continue
		}
		if err := write(obj.body); err != nil {
			return err
		}
		if err := write("\nendobj\n"); err != nil {
			return err
		}
	}
	xref := cw.n
	if err := write(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(b.objs)+1)); err != nil {
		return err
	}
	for i := 1; i <= len(b.objs); i++ {
		if err := write(fmt.Sprintf("%010d 00000 n \n", offsets[i])); err != nil {
			return err
		}
	}
	return write(fmt.Sprintf("trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(b.objs)+1, root, info, xref))
}

type pdfFonts struct {
	regular, bold, italic, boldItalic int
}

func (b *pdfBuilder) addFonts() pdfFonts {
	f := pdfFonts{}
	set := func(base string) int {
		id := b.alloc()
		b.set(id, pdfObject{body: fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding >>", base)})
		return id
	}
	f.regular = set("Helvetica")
	f.bold = set("Helvetica-Bold")
	f.italic = set("Helvetica-Oblique")
	f.boldItalic = set("Helvetica-BoldOblique")
	return f
}

func pdfDate(t time.Time) string {
	return t.UTC().Format("D:20060102150405") + "+00'00'"
}

func buildInfo(b *pdfBuilder, id int, opt resolvedPDFOptions) {
	var parts []string
	parts = append(parts, "/Producer (goi)")
	creator := opt.creator
	if creator == "" {
		creator = "goi"
	}
	parts = append(parts, "/Creator "+pdfLiteral(creator))
	if opt.title != "" {
		parts = append(parts, "/Title "+pdfLiteral(opt.title))
	}
	if opt.author != "" {
		parts = append(parts, "/Author "+pdfLiteral(opt.author))
	}
	if opt.subject != "" {
		parts = append(parts, "/Subject "+pdfLiteral(opt.subject))
	}
	if opt.keywords != "" {
		parts = append(parts, "/Keywords "+pdfLiteral(opt.keywords))
	}
	parts = append(parts, "/CreationDate "+pdfLiteral(pdfDate(time.Now())))
	b.set(id, pdfObject{body: "<< " + strings.Join(parts, " ") + " >>"})
}

// WritePDF writes img as a one-page PDF. It is a shorthand for
// WritePDFPages(out, []PDFPage{{Image: img}}, opt).
func WritePDF(out io.Writer, img image.Image, opt PDFOptions) error {
	return WritePDFPages(out, []PDFPage{{Image: img}}, opt)
}

// WritePDFPages writes one page per PDFPage. Each image is fitted inside the
// page margins with its aspect ratio preserved and centered. Text added to the
// page is raster; use PDFOptions.Vector with Window.SavePDF for selectable text.
func WritePDFPages(out io.Writer, pages []PDFPage, opt PDFOptions) error {
	if out == nil {
		return errors.New("ui: WritePDF needs a writer")
	}
	if len(pages) == 0 {
		return errors.New("ui: WritePDF needs at least one page")
	}
	ro, err := resolvePDFOptions(opt)
	if err != nil {
		return err
	}
	if ro.slice {
		pages, err = slicePDFPages(pages, ro)
		if err != nil {
			return err
		}
	}
	b := &pdfBuilder{}
	catalog := b.alloc()
	pagesID := b.alloc()
	info := b.alloc()
	fonts := b.addFonts()
	kids := make([]string, 0, len(pages))
	for i, page := range pages {
		if page.Image == nil {
			return fmt.Errorf("ui: PDF page %d needs an image", i+1)
		}
		bounds := page.Image.Bounds()
		w, h := bounds.Dx(), bounds.Dy()
		if w <= 0 || h <= 0 {
			return fmt.Errorf("ui: PDF page %d has an empty image", i+1)
		}
		pageID := b.alloc()
		contentID := b.alloc()
		imageID := b.alloc()
		imageData, filter, err := encodePDFImage(page.Image, ro)
		if err != nil {
			return err
		}
		b.set(imageID, pdfObject{
			body:   fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /%s >>", w, h, filter),
			stream: imageData, isStream: true,
		})
		contentW, contentH := ro.pageW-2*ro.margin, ro.pageH-2*ro.margin
		scale := math.Min(contentW/float64(w), contentH/float64(h))
		drawW, drawH := float64(w)*scale, float64(h)*scale
		x0, y0 := (ro.pageW-drawW)/2, (ro.pageH-drawH)/2
		var content strings.Builder
		fmt.Fprintf(&content, "q\n%.3f 0 0 %.3f %.3f %.3f cm\n/Im0 Do\nQ\n", drawW, drawH, x0, y0)
		appendPDFDecorations(&content, fonts, "/F1", ro, i+1, len(pages))
		b.set(contentID, pdfObject{body: "<< >>", stream: []byte(content.String()), isStream: true})
		b.set(pageID, pdfObject{body: fmt.Sprintf(
			"<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.3f %.3f] /Resources << /XObject << /Im0 %d 0 R >> /Font << /F1 %d 0 R /F2 %d 0 R /F3 %d 0 R /F4 %d 0 R >> >> /Contents %d 0 R >>",
			pagesID, ro.pageW, ro.pageH, imageID, fonts.regular, fonts.bold, fonts.italic, fonts.boldItalic, contentID)})
		kids = append(kids, fmt.Sprintf("%d 0 R", pageID))
	}
	b.set(catalog, pdfObject{body: fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)})
	b.set(pagesID, pdfObject{body: fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))})
	buildInfo(b, info, ro)
	return b.finish(out, catalog, info)
}

// pdfImageScratch keeps the conversion buffers, the deflate compressor and its
// output buffer across pages; only the final compressed stream is retained.
type pdfImageScratch struct {
	rgba   *image.RGBA
	opaque *image.RGBA
	rgb    []byte
	buf    bytes.Buffer
	zw     *zlib.Writer
}

var pdfImagePool = sync.Pool{New: func() any { return &pdfImageScratch{} }}

func encodePDFImage(img image.Image, ro resolvedPDFOptions) ([]byte, string, error) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	st := pdfImagePool.Get().(*pdfImageScratch)
	defer pdfImagePool.Put(st)
	need := w * h * 3
	if cap(st.rgb) < need {
		st.rgb = make([]byte, need)
	} else {
		st.rgb = st.rgb[:need]
	}
	rgb := st.rgb
	var rgba *image.RGBA
	if src, ok := img.(*image.RGBA); ok && src.Bounds().Min == (image.Point{}) {
		rgba = src
	} else {
		if st.rgba == nil || st.rgba.Bounds().Dx() != w || st.rgba.Bounds().Dy() != h {
			st.rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		}
		rgba = st.rgba
		draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	}
	// Composite RGB over the page background; PDF images here are opaque RGB.
	bg := ro.background
	for y := 0; y < h; y++ {
		src := rgba.Pix[y*rgba.Stride : y*rgba.Stride+w*4]
		dst := rgb[y*w*3 : (y+1)*w*3]
		for x := 0; x < w; x++ {
			sr, sg, sb, sa := uint32(src[x*4]), uint32(src[x*4+1]), uint32(src[x*4+2]), uint32(src[x*4+3])
			inv := 255 - sa
			dst[x*3] = uint8((sr*sa + uint32(bg[0])*inv + 127) / 255)
			dst[x*3+1] = uint8((sg*sa + uint32(bg[1])*inv + 127) / 255)
			dst[x*3+2] = uint8((sb*sa + uint32(bg[2])*inv + 127) / 255)
		}
	}
	if ro.jpegQuality > 0 {
		if st.opaque == nil || st.opaque.Bounds().Dx() != w || st.opaque.Bounds().Dy() != h {
			st.opaque = image.NewRGBA(image.Rect(0, 0, w, h))
		}
		opaque := st.opaque
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := (y*w + x) * 3
				j := y*opaque.Stride + x*4
				opaque.Pix[j], opaque.Pix[j+1], opaque.Pix[j+2], opaque.Pix[j+3] = rgb[i], rgb[i+1], rgb[i+2], 255
			}
		}
		st.buf.Reset()
		if err := jpeg.Encode(&st.buf, opaque, &jpeg.Options{Quality: ro.jpegQuality}); err != nil {
			return nil, "", err
		}
		out := append([]byte(nil), st.buf.Bytes()...)
		return out, "DCTDecode", nil
	}
	st.buf.Reset()
	if st.zw == nil {
		zw, err := zlib.NewWriterLevel(&st.buf, zlib.BestSpeed)
		if err != nil {
			return nil, "", err
		}
		st.zw = zw
	} else {
		st.zw.Reset(&st.buf)
	}
	if _, err := st.zw.Write(rgb); err != nil {
		return nil, "", err
	}
	if err := st.zw.Close(); err != nil {
		return nil, "", err
	}
	out := append([]byte(nil), st.buf.Bytes()...)
	return out, "FlateDecode", nil
}

func slicePDFPages(pages []PDFPage, ro resolvedPDFOptions) ([]PDFPage, error) {
	contentW, contentH := ro.pageW-2*ro.margin, ro.pageH-2*ro.margin
	var out []PDFPage
	for _, page := range pages {
		if page.Image == nil {
			out = append(out, page)
			continue
		}
		b := page.Image.Bounds()
		w, h := b.Dx(), b.Dy()
		if w <= 0 || h <= 0 {
			out = append(out, page)
			continue
		}
		scale := contentW / float64(w)
		maxRows := int(math.Floor(contentH / scale))
		if maxRows < 1 {
			maxRows = 1
		}
		if h <= maxRows {
			out = append(out, page)
			continue
		}
		for y := 0; y < h; y += maxRows {
			end := min(y+maxRows, h)
			sub := image.NewRGBA(image.Rect(0, 0, w, end-y))
			draw.Draw(sub, sub.Bounds(), page.Image, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
			out = append(out, PDFPage{Image: sub})
		}
	}
	return out, nil
}

// writePureText adds a Helvetica text run to a PDF content stream. x and y are
// in PDF points from the bottom-left.
func writePureText(content *strings.Builder, font string, size, x, y float64, color [3]uint8, text string) {
	if text == "" {
		return
	}
	enc := pdfWinAnsi(text)
	fmt.Fprintf(content, "BT %s %.2f Tf %.4f %.4f %.4f rg 1 0 0 1 %.3f %.3f Tm (%s) Tj ET\n",
		font, size, float64(color[0])/255, float64(color[1])/255, float64(color[2])/255, x, y, pdfEscapeString(enc))
}

// appendPDFDecorations draws the optional header, footer and page number in the
// page margins. The content image is already fitted inside the margins, so
// these never overlap it unless the margin is too small for the 9pt line.
func appendPDFDecorations(content *strings.Builder, fonts pdfFonts, _ string, ro resolvedPDFOptions, page, total int) {
	const size = 9.0
	color := [3]uint8{90, 90, 90}
	topY := ro.pageH - max(2.0, ro.margin*0.35)
	bottomY := max(2.0, ro.margin*0.25)
	if ro.header != "" {
		writePureText(content, "/F1", size, ro.margin, topY, color, ro.header)
	}
	if ro.foot != "" {
		writePureText(content, "/F1", size, ro.margin, bottomY, color, ro.foot)
	}
	if ro.pageNumbers {
		text := fmt.Sprintf("Page %d of %d", page, total)
		w := approxHelveticaWidth(text, size, false)
		x := ro.pageW - ro.margin - w
		if ro.foot != "" {
			x = max(ro.margin, x)
		}
		writePureText(content, "/F1", size, x, bottomY, color, text)
	}
}

// approxHelveticaWidth approximates the advance of a Helvetica string for
// right-aligning page numbers without a font metrics table.
func approxHelveticaWidth(s string, size float64, bold bool) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case r == ' ':
			w += 0.278
		case r >= '0' && r <= '9':
			w += 0.556
		case r >= 'A' && r <= 'Z':
			if bold {
				w += 0.722
			} else {
				w += 0.667
			}
		default:
			w += 0.556
		}
	}
	return w * size
}

func pdfEscapeString(s string) string {
	return strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(s)
}

// pdfWinAnsi converts text to the WinAnsiEncoding PDF standard fonts use.
// Bytes supported by Windows-1252 are kept; characters outside it become '?'.
func pdfWinAnsi(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x80:
			b.WriteByte(byte(r))
		case r >= 0xA0 && r <= 0xFF:
			b.WriteByte(byte(r))
		default:
			if c, ok := winAnsiExtra[r]; ok {
				b.WriteByte(c)
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

var winAnsiExtra = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E,
	'‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97,
	'˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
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
		return "(" + pdfEscapeString(s) + ")"
	}
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteByte('>')
	return b.String()
}

// SavePDF captures the window and writes it as a PDF. With PDFOptions.Vector
// it exports the display list as vector shapes and selectable text instead of
// rasterizing the window. Call it on the UI goroutine, like Screenshot.
func (w *Window) SavePDF(path string, opt PDFOptions) error {
	if opt.Vector {
		return w.SaveVectorPDF(path, opt)
	}
	img, err := w.Screenshot()
	if err != nil {
		return err
	}
	return SavePDFPages(path, []PDFPage{{Image: img}}, opt)
}

// savePDFFile writes a PDF atomically: a temporary file in the destination
// directory is renamed only after the writer succeeds.
func savePDFFile(path string, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, ".goi-pdf-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	clean := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if err := write(tmp); err != nil {
		clean()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// SavePDFPages writes pages as a PDF without leaving a partial file behind on
// failure. Call it from the UI goroutine when pages come from screenshots.
func SavePDFPages(path string, pages []PDFPage, opt PDFOptions) error {
	return savePDFFile(path, func(out io.Writer) error {
		return WritePDFPages(out, pages, opt)
	})
}
