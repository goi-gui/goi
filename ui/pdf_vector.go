package ui

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

// pdfLink is one clickable rectangle in logical window coordinates.
type pdfLink struct {
	url  string
	rect tree.Rect
}

// pdfVectorPage is one vector PDF page built from a display list.
type pdfVectorPage struct {
	ops    []paint.Op
	width  float64
	height float64
	links  []pdfLink
}

// SaveVectorPDF captures the window's display list and writes it as a vector
// PDF: solid shapes are PDF paths, text uses the standard Helvetica fonts (so
// it is selectable and searchable), bitmaps are embedded images, and Text and
// RichText links become PDF link annotations. Gradients are approximated with
// their first color stop; shadows, backdrop blur and theme wipes are omitted.
// Call it on the UI goroutine, like Screenshot.
func (w *Window) SaveVectorPDF(path string, opt PDFOptions) error {
	list, d, lw, lh, _, err := w.captureDisplayList(CaptureOptions{})
	if err != nil {
		return err
	}
	links := collectPDFLinks(w.tree, d.input)
	page := pdfVectorPage{ops: list.Ops, width: lw, height: lh, links: links}
	return savePDFFile(path, func(out io.Writer) error {
		return writeVectorPDFPages(out, []pdfVectorPage{page}, opt)
	})
}

// collectPDFLinks mirrors interactor.linkAt for every Text and RichText node
// and returns the link rectangles in logical window coordinates.
func collectPDFLinks(tr *tree.Tree, in *interactor) []pdfLink {
	if tr == nil {
		return nil
	}
	var out []pdfLink
	for _, n := range tr.All() {
		if !n.Base().Visible() {
			continue
		}
		switch v := n.(type) {
		case *tree.Text:
			if link := v.Link.Get(); link != "" {
				r := absoluteRect(v)
				if r.W > 0 && r.H > 0 {
					out = append(out, pdfLink{url: link, rect: r})
				}
			}
		case *tree.RichText:
			if !v.HasLink() {
				continue
			}
			r := absoluteRect(v)
			st := textStyle(&v.Text)
			lh := st.LineHeight
			if lh <= 0 {
				lh = st.Size * 1.2
			}
			lines := v.Lines(r.W, st.Weight, func(weight int, s string) float64 {
				m := st
				m.Weight = weight
				if in != nil {
					return in.measureStyled(s, m)
				}
				return float64(len([]rune(s))) * m.Size * 0.55
			})
			spans := v.Spans()
			for li, line := range lines {
				if len(line) == 0 {
					continue
				}
				lineW := line[len(line)-1].X + line[len(line)-1].W
				off := 0.0
				switch v.Align.Get() {
				case "center":
					off = (r.W - lineW) / 2
				case "end":
					off = r.W - lineW
				}
				for _, run := range line {
					if run.Style < 0 || run.Style >= len(spans) || spans[run.Style].Link == "" {
						continue
					}
					out = append(out, pdfLink{
						url: spans[run.Style].Link,
						rect: tree.Rect{
							X: r.X + off + run.X,
							Y: r.Y + float64(li)*lh,
							W: run.W,
							H: lh,
						},
					})
				}
			}
		}
	}
	return out
}

type pdfVectorRenderer struct {
	b        *pdfBuilder
	ro       resolvedPDFOptions
	lw, lh   float64
	x0, y0   float64
	scale    float64
	content  strings.Builder
	images   map[*img.Data]string
	xobjects []string
	gs       map[uint32]string
	gsOrder  []uint32
	imgSeq   int
	gsSeq    int
	failed   error
}

// writeVectorPDFPages writes vector pages. It is internal so tests can call it
// with synthetic display lists without creating a window.
func writeVectorPDFPages(out io.Writer, pages []pdfVectorPage, opt PDFOptions) error {
	if out == nil {
		return errors.New("ui: WriteVectorPDF needs a writer")
	}
	if len(pages) == 0 {
		return errors.New("ui: WriteVectorPDF needs at least one page")
	}
	ro, err := resolvePDFOptions(opt)
	if err != nil {
		return err
	}
	b := &pdfBuilder{}
	catalog := b.alloc()
	pagesID := b.alloc()
	info := b.alloc()
	fonts := b.addFonts()
	kids := make([]string, 0, len(pages))
	for i, page := range pages {
		if page.width <= 0 || page.height <= 0 {
			return fmt.Errorf("ui: PDF page %d has no size", i+1)
		}
		pageID := b.alloc()
		contentID := b.alloc()
		contentW, contentH := ro.pageW-2*ro.margin, ro.pageH-2*ro.margin
		scale := math.Min(contentW/page.width, contentH/page.height)
		drawW, drawH := page.width*scale, page.height*scale
		r := &pdfVectorRenderer{
			b: b, ro: ro, lw: page.width, lh: page.height,
			x0: (ro.pageW - drawW) / 2, y0: (ro.pageH - drawH) / 2, scale: scale,
			images: map[*img.Data]string{}, gs: map[uint32]string{},
		}
		r.render(page.ops)
		if r.failed != nil {
			return r.failed
		}
		appendPDFDecorations(&r.content, fonts, "/F1", ro, i+1, len(pages))
		b.set(contentID, pdfObject{body: "<< >>", stream: []byte(r.content.String()), isStream: true})
		res := fmt.Sprintf("/Font << /F1 %d 0 R /F2 %d 0 R /F3 %d 0 R /F4 %d 0 R >>", fonts.regular, fonts.bold, fonts.italic, fonts.boldItalic)
		if len(r.xobjects) > 0 {
			res += " /XObject << " + strings.Join(r.xobjects, " ") + " >>"
		}
		if len(r.gsOrder) > 0 {
			var gs strings.Builder
			gs.WriteString(" /ExtGState <<")
			for _, a := range r.gsOrder {
				fmt.Fprintf(&gs, " /%s << /ca %.4f /CA %.4f >>", r.gs[a], float64(a)/255, float64(a)/255)
			}
			gs.WriteString(" >>")
			res += gs.String()
		}
		annots := make([]string, 0, len(page.links))
		for _, link := range page.links {
			if link.url == "" || link.rect.W <= 0 || link.rect.H <= 0 {
				continue
			}
			annID := b.alloc()
			x1, x2 := r.px(link.rect.X), r.px(link.rect.X+link.rect.W)
			yBot, yTop := r.py(link.rect.Y+link.rect.H), r.py(link.rect.Y)
			b.set(annID, pdfObject{body: fmt.Sprintf(
				"<< /Type /Annot /Subtype /Link /Rect [%.3f %.3f %.3f %.3f] /Border [0 0 0] /A << /S /URI /URI (%s) >> >>",
				x1, yBot, x2, yTop, pdfEscapeString(link.url))})
			annots = append(annots, fmt.Sprintf("%d 0 R", annID))
		}
		pageBody := fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.3f %.3f] /Resources << %s >> /Contents %d 0 R",
			pagesID, ro.pageW, ro.pageH, res, contentID)
		if len(annots) > 0 {
			pageBody += " /Annots [" + strings.Join(annots, " ") + "]"
		}
		pageBody += " >>"
		b.set(pageID, pdfObject{body: pageBody})
		kids = append(kids, fmt.Sprintf("%d 0 R", pageID))
	}
	b.set(catalog, pdfObject{body: fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)})
	b.set(pagesID, pdfObject{body: fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))})
	buildInfo(b, info, ro)
	return b.finish(out, catalog, info)
}

func (r *pdfVectorRenderer) px(x float64) float64  { return r.x0 + x*r.scale }
func (r *pdfVectorRenderer) py(y float64) float64  { return r.y0 + (r.lh-y)*r.scale }
func (r *pdfVectorRenderer) len(v float64) float64 { return v * r.scale }

func (r *pdfVectorRenderer) gsName(alpha uint32) string {
	if alpha >= 255 {
		return ""
	}
	if name, ok := r.gs[alpha]; ok {
		return name
	}
	name := fmt.Sprintf("GS%d", r.gsSeq)
	r.gsSeq++
	r.gs[alpha] = name
	r.gsOrder = append(r.gsOrder, alpha)
	return name
}

func (r *pdfVectorRenderer) fillColor(c uint32) string {
	return fmt.Sprintf("%.4f %.4f %.4f rg", float64((c>>24)&0xFF)/255, float64((c>>16)&0xFF)/255, float64((c>>8)&0xFF)/255)
}

func (r *pdfVectorRenderer) strokeColor(c uint32) string {
	return fmt.Sprintf("%.4f %.4f %.4f RG", float64((c>>24)&0xFF)/255, float64((c>>16)&0xFF)/255, float64((c>>8)&0xFF)/255)
}

func (r *pdfVectorRenderer) opacity(alpha uint32) (string, string) {
	if alpha >= 255 {
		return "", ""
	}
	name := r.gsName(alpha)
	return "q /" + name + " gs\n", "Q\n"
}

// clip emits the op's clip box, optionally rounded, and returns the matching
// closing Q. The caller must only close when this returns non-empty.
func (r *pdfVectorRenderer) clip(op paint.Op) string {
	if op.Clip[2] <= 0 || op.Clip[3] <= 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("q\n")
	x, y, w, h := float64(op.Clip[0]), float64(op.Clip[1]), float64(op.Clip[2]), float64(op.Clip[3])
	rad := float64(op.ClipRadius)
	if rad > 0 {
		boxX, boxY, boxW, boxH := x, y, w, h
		if op.ClipBox[2] > 0 && op.ClipBox[3] > 0 {
			boxX, boxY, boxW, boxH = float64(op.ClipBox[0]), float64(op.ClipBox[1]), float64(op.ClipBox[2]), float64(op.ClipBox[3])
		}
		r.roundedPath(&b, x, y, w, h, [4]float64{rad, rad, rad, rad}, boxX, boxY, boxW, boxH)
	} else {
		fmt.Fprintf(&b, "%.3f %.3f %.3f %.3f re\n", r.px(x), r.py(y+h), r.len(w), r.len(h))
	}
	b.WriteString("W n\n")
	return b.String()
}

// roundedPath writes a rounded rectangle clipped to the intersection box
// (clip). For a simple rounded rect x,y,w,h == box.
func (r *pdfVectorRenderer) roundedPath(b *strings.Builder, x, y, w, h float64, radii [4]float64, _ float64, _ float64, _ float64, _ float64) {
	x0, x1 := r.px(x), r.px(x+w)
	yTop, yBot := r.py(y), r.py(y+h)
	minSide := math.Min(w, h) * r.scale * 0.5
	tl, tr, br, bl := radii[0]*r.scale, radii[1]*r.scale, radii[2]*r.scale, radii[3]*r.scale
	clamp := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > minSide {
			return minSide
		}
		return v
	}
	tl, tr, br, bl = clamp(tl), clamp(tr), clamp(br), clamp(bl)
	const k = 0.5522847498307936
	pt := func(cmd string, ax, ay float64) {
		fmt.Fprintf(b, "%.3f %.3f %s\n", ax, ay, cmd)
	}
	pt("m", x0+tl, yTop)
	if tr > 0 {
		pt("l", x1-tr, yTop)
		fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", x1-tr+k*tr, yTop, x1, yTop-tr+k*tr, x1, yTop-tr)
	} else {
		pt("l", x1, yTop)
	}
	if br > 0 {
		pt("l", x1, yBot+br)
		fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", x1, yBot+br-k*br, x1-br+k*br, yBot, x1-br, yBot)
	} else {
		pt("l", x1, yBot)
	}
	if bl > 0 {
		pt("l", x0+bl, yBot)
		fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", x0+bl-k*bl, yBot, x0, yBot+bl-k*bl, x0, yBot+bl)
	} else {
		pt("l", x0, yBot)
	}
	if tl > 0 {
		pt("l", x0, yTop-tl)
		fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", x0, yTop-tl+k*tl, x0+tl-k*tl, yTop, x0+tl, yTop)
	} else {
		pt("l", x0, yTop)
	}
	pt("h", x0+tl, yTop)
}

func (r *pdfVectorRenderer) circlePath(b *strings.Builder, x, y, w, h float64) {
	cx, cy := r.px(x+w/2), r.py(y+h/2)
	rx, ry := r.len(w/2), r.len(h/2)
	const k = 0.5522847498307936
	fmt.Fprintf(b, "%.3f %.3f m\n", cx+rx, cy)
	fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx+rx, cy+k*ry, cx+k*rx, cy+ry, cx, cy+ry)
	fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx-k*rx, cy+ry, cx-rx, cy+k*ry, cx-rx, cy)
	fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx-rx, cy-k*ry, cx-k*rx, cy-ry, cx, cy-ry)
	fmt.Fprintf(b, "%.3f %.3f %.3f %.3f %.3f %.3f c\n", cx+k*rx, cy-ry, cx+rx, cy-k*ry, cx+rx, cy)
	b.WriteString("h\n")
}

func (r *pdfVectorRenderer) render(ops []paint.Op) {
	for _, op := range ops {
		if r.failed != nil {
			return
		}
		r.renderOp(op)
	}
}

func (r *pdfVectorRenderer) renderOp(op paint.Op) {
	clip := r.clip(op)
	if strings.HasPrefix(clip, "q\n") && op.Clip[2] <= 0 || op.Clip[2] <= 0 || op.Clip[3] <= 0 {
		return
	}
	r.content.WriteString(clip)
	defer r.content.WriteString("Q\n")

	// Optional rotate/scale about the op's pivot, in screen coordinates.
	needsTransform := op.Rotate != 0 || (op.Scale[2] != 0 && (op.Scale[0] != 1 || op.Scale[1] != 1))
	if needsTransform {
		pvx, pvy := r.px(float64(op.PivotX)), r.py(float64(op.PivotY))
		fmt.Fprintf(&r.content, "q 1 0 0 1 %.3f %.3f cm\n", pvx, pvy)
		if op.Rotate != 0 {
			a := -float64(op.Rotate)
			fmt.Fprintf(&r.content, "%.6f %.6f %.6f %.6f 0 0 cm\n", math.Cos(a), math.Sin(a), -math.Sin(a), math.Cos(a))
		}
		if op.Scale[2] != 0 {
			fmt.Fprintf(&r.content, "%.6f 0 0 %.6f 0 0 cm\n", op.Scale[0], op.Scale[1])
		}
		fmt.Fprintf(&r.content, "1 0 0 1 %.3f %.3f cm\n", -pvx, -pvy)
		defer r.content.WriteString("Q\n")
	}

	switch op.Kind {
	case paint.Fill:
		r.renderFill(op)
	case paint.Text:
		r.renderText(op)
	case paint.Bitmap:
		r.renderBitmap(op)
	case paint.Shadow, paint.Backdrop, paint.Wipe:
		// Raster-only effects; omitted in the compact vector path.
	}
}

func (r *pdfVectorRenderer) renderFill(op paint.Op) {
	x, y, w, h := float64(op.Rect[0]), float64(op.Rect[1]), float64(op.Rect[2]), float64(op.Rect[3])
	if w <= 0 || h <= 0 {
		return
	}
	color := op.Color
	if op.Gradient != nil {
		color = 0
		for _, stop := range op.Gradient.Stops {
			if stop.Color != 0 {
				color = stop.Color
				break
			}
		}
	}
	if op.Shape == paint.Arc {
		if op.Thickness <= 0 {
			return
		}
		alpha := color & 0xFF
		if alpha == 0 {
			return
		}
		pre, post := r.opacity(alpha)
		r.content.WriteString(pre)
		r.content.WriteString(r.strokeColor(color))
		fmt.Fprintf(&r.content, "%.3f w 1 J 1 j\n", r.len(float64(op.Thickness)))
		cx, cy := r.px(x+w/2), r.py(y+h/2)
		rx, ry := r.len(w/2), r.len(h/2)
		start := float64(op.StartAngle)
		end := float64(op.EndAngle)
		if end <= start {
			end += 2 * math.Pi
		}
		n := max(2, int(math.Ceil((end-start)/(math.Pi/36))))
		for i := 0; i <= n; i++ {
			a := start + (end-start)*float64(i)/float64(n)
			ax := cx + rx*math.Sin(a)
			ay := cy + ry*math.Cos(a)
			if i == 0 {
				fmt.Fprintf(&r.content, "%.3f %.3f m\n", ax, ay)
			} else {
				fmt.Fprintf(&r.content, "%.3f %.3f l\n", ax, ay)
			}
		}
		r.content.WriteString("S\n")
		r.content.WriteString(post)
		return
	}
	var path strings.Builder
	switch op.Shape {
	case paint.Circle:
		r.circlePath(&path, x, y, w, h)
	default:
		radii := [4]float64{float64(op.Radius[0]), float64(op.Radius[1]), float64(op.Radius[2]), float64(op.Radius[3])}
		r.roundedPath(&path, x, y, w, h, radii, x, y, w, h)
	}
	if color&0xFF != 0 {
		pre, post := r.opacity(color & 0xFF)
		r.content.WriteString(pre)
		r.content.WriteString(path.String())
		r.content.WriteString(r.fillColor(color) + "\n")
		r.content.WriteString("f\n")
		r.content.WriteString(post)
	}
	if op.BorderThickness > 0 && op.BorderColor&0xFF != 0 {
		pre, post := r.opacity(op.BorderColor & 0xFF)
		r.content.WriteString(pre)
		r.content.WriteString(path.String())
		r.content.WriteString(r.strokeColor(op.BorderColor) + "\n")
		fmt.Fprintf(&r.content, "%.3f w\n", r.len(float64(op.BorderThickness)))
		if op.BorderDash > 0 {
			// Approximate dashed/dotted patterns with a simple dash array.
			pattern := "3 2"
			if op.BorderDash >= 2 {
				pattern = "1 2"
			}
			fmt.Fprintf(&r.content, "[%s] 0 d\n", pattern)
		} else {
			r.content.WriteString("[] 0 d\n")
		}
		r.content.WriteString("S\n")
		if op.BorderDash > 0 {
			r.content.WriteString("[] 0 d\n")
		}
		r.content.WriteString(post)
	}
}

func (r *pdfVectorRenderer) renderText(op paint.Op) {
	if op.Icon || op.Text == "" || op.FontSize <= 0 {
		return
	}
	text := pdfWinAnsi(op.Text)
	if text == "" {
		return
	}
	font := "/F1"
	if op.Weight >= 600 {
		if op.Italic {
			font = "/F4"
		} else {
			font = "/F2"
		}
	} else if op.Italic {
		font = "/F3"
	}
	size := r.len(float64(op.FontSize))
	textW := approxHelveticaWidth(text, size, op.Weight >= 600)
	x := r.px(float64(op.TextX))
	boxW := r.len(float64(op.BoxW))
	switch op.Align {
	case paint.AlignCenter:
		x = r.px(float64(op.TextX)) + (boxW-textW)/2
	case paint.AlignEnd:
		x = r.px(float64(op.TextX)) + boxW - textW
	}
	y := r.py(float64(op.TextY))
	alpha := op.Color & 0xFF
	if alpha == 0 {
		return
	}
	pre, post := r.opacity(alpha)
	r.content.WriteString(pre)
	writePureText(&r.content, font, size, x, y, [3]uint8{uint8(op.Color >> 24), uint8(op.Color >> 16), uint8(op.Color >> 8)}, op.Text)
	r.content.WriteString(post)
}

func (r *pdfVectorRenderer) renderBitmap(op paint.Op) {
	d := op.Src
	if d == nil || d.W <= 0 || d.H <= 0 {
		return
	}
	name, err := r.imageName(d)
	if err != nil {
		r.failed = err
		return
	}
	x, y, w, h := float64(op.Rect[0]), float64(op.Rect[1]), float64(op.Rect[2]), float64(op.Rect[3])
	if w <= 0 || h <= 0 {
		return
	}
	u0, v0, u1, v1 := float64(op.UV[0]), float64(op.UV[1]), float64(op.UV[2]), float64(op.UV[3])
	if u1 <= u0 {
		u0, u1 = 0, 1
	}
	if v1 <= v0 {
		v0, v1 = 0, 1
	}
	fullW := w / (u1 - u0)
	fullH := h / (v1 - v0)
	fullX := x - u0*fullW
	fullY := y - v0*fullH
	fx := r.px(fullX)
	fy := r.py(fullY + fullH)
	fw := r.len(fullW)
	fh := r.len(fullH)
	fmt.Fprintf(&r.content, "q %.3f 0 0 %.3f %.3f %.3f cm /%s Do Q\n", fw, fh, fx, fy, name)
}

func (r *pdfVectorRenderer) imageName(d *img.Data) (string, error) {
	if name, ok := r.images[d]; ok {
		return name, nil
	}
	name := fmt.Sprintf("Im%d", r.imgSeq)
	r.imgSeq++
	// RGB and optional alpha mask.
	rgb := make([]byte, d.W*d.H*3)
	alpha := make([]byte, d.W*d.H)
	hasAlpha := false
	for i := 0; i < d.W*d.H; i++ {
		r8, g8, b8, a8 := d.Pix[i*4], d.Pix[i*4+1], d.Pix[i*4+2], d.Pix[i*4+3]
		rgb[i*3], rgb[i*3+1], rgb[i*3+2] = r8, g8, b8
		alpha[i] = a8
		if a8 != 255 {
			hasAlpha = true
		}
	}
	comp, err := zlibBytes(rgb)
	if err != nil {
		return "", err
	}
	var smaskID int
	if hasAlpha {
		acomp, err := zlibBytes(alpha)
		if err != nil {
			return "", err
		}
		smaskID = r.b.alloc()
		r.b.set(smaskID, pdfObject{
			body:   fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode >>", d.W, d.H),
			stream: acomp, isStream: true,
		})
	}
	id := r.b.alloc()
	dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode", d.W, d.H)
	if hasAlpha {
		dict += fmt.Sprintf(" /SMask %d 0 R", smaskID)
	}
	dict += " >>"
	r.b.set(id, pdfObject{body: dict, stream: comp, isStream: true})
	r.images[d] = name
	r.xobjects = append(r.xobjects, fmt.Sprintf("/%s %d 0 R", name, id))
	return name, nil
}

func zlibBytes(src []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(src); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
