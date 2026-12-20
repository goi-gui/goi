package paint

import (
	"math"
	"strings"

	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// paintText draws a free-standing Text node using an M3 type role.
func (l *List) paintText(t *tree.Text, r tree.Rect, clip tree.Rect) {
	st := l.style(t.Role.Get())
	if v := t.FontSize.Get(); v > 0 {
		st.Size = v
		st.LineHeight = v * 1.2
	}
	st.Weight = t.WeightFor(st.Weight)
	color := t.Color.Get()
	if color == 0 {
		color = l.Theme.Colors.OnSurface
	}
	// A text that is a link draws the way a link run does: primary and
	// underlined, whatever colour the design gave it.
	link := t.Link.Get()
	if link != "" {
		color = l.Theme.Colors.Primary
	}
	align := AlignStart
	switch t.Align.Get() {
	case "center":
		align = AlignCenter
	case "end":
		align = AlignEnd
	}
	if l.RTL && align != AlignCenter {
		align = swapAlign(align)
	}
	if !t.Align.Written() && text.BaseDirection(t.Text.Get()) {
		align = AlignEnd
	}
	// Wrapped text is one op per line, laid out with the same greedy break the
	// layout pass used, so the reserved height and the drawn lines agree. A
	// single line keeps the node's box, which is what centers short text.
	src := t.Text.Get()
	// Padding and border are inside the box the design gave the Text, so the
	// glyphs wrap and align in the remaining room.
	pe, be := t.PaddingEdges(), t.BorderEdges()
	insetL, insetT := pe.Left+be.Left, pe.Top+be.Top
	insetR, insetB := pe.Right+be.Right, pe.Bottom+be.Bottom
	inner := tree.Rect{
		X: r.X + insetL, Y: r.Y + insetT,
		W: r.W - insetL - insetR, H: r.H - insetT - insetB,
	}
	inner.W, inner.H = maxf(inner.W, 0), maxf(inner.H, 0)
	var lines []text.Line
	lh := st.LineHeight
	if lh <= 0 {
		lh = st.Size * 1.2
	}
	maxLines := int(t.MaxLines.Get())
	if maxLines < 0 {
		maxLines = 0
	}
	var single [1]text.Line
	wrapped := t.Wrap.Get() || maxLines > 0
	switch {
	case t.Truncate.Get():
		// One line, cut to the box; the ellipsis says the rest is not shown.
		single[0] = text.Line{Text: l.ellipsize(src, inner.W, st), Start: 0, End: len(src)}
		lines = single[:]
		wrapped = false
	case wrapped:
		lines = l.wrapLines(src, inner.W, st)
		if maxLines > 0 && len(lines) > maxLines {
			// Copy before rewriting the last line: wrapLines returns the cached
			// slice, and the next paint must still see the whole paragraph.
			clamped := make([]text.Line, maxLines)
			copy(clamped, lines[:maxLines])
			// The clamp hid at least one line, so the last one ends with the
			// ellipsis even when it happens to fit by itself.
			clamped[maxLines-1].Text = l.endWithEllipsis(clamped[maxLines-1].Text, inner.W, st)
			lines = clamped
		}
	default:
		single[0] = text.Line{Text: src, Start: 0, End: len(src)}
		lines = single[:]
	}
	selA, selB := t.SelA, t.SelB
	if selA > selB {
		selA, selB = selB, selA
	}
	for i, line := range lines {
		box := inner
		if wrapped {
			box = tree.Rect{X: inner.X, Y: inner.Y + float64(i)*lh, W: inner.W, H: lh}
		}
		// The highlight sits under the glyphs and only spans the selected
		// characters, so a line that follows a wrapped paragraph still reads.
		if t.Selectable.Get() && selA != selB {
			a := clampInt(selA-line.Start, 0, len(line.Text))
			b := clampInt(selB-line.Start, 0, len(line.Text))
			if a != b {
				lineW := textWidth(l, line.Text, st)
				x := box.X + alignOffset(box.W, lineW, align)
				h := st.Size * 1.35
				for _, span := range textSelectionSpans(l, line.Text, a, b, st) {
					x0, x1 := x+span[0], x+span[1]
					if x1-x0 <= 0 {
						continue
					}
					l.Ops = append(l.Ops, Op{
						Kind: Fill, Shape: RoundedRect,
						Rect:  [4]float32{float32(x0), float32(box.Y + (box.H-h)/2), float32(x1 - x0), float32(h)},
						Color: withAlpha(l.Theme.Colors.Primary, m3.SelectionOpacity),
						Clip:  clipArr(clip),
					})
				}
			}
		}
		before := len(l.Ops)
		l.textIn(line.Text, st, color, box, align, clip)
		// Text draws its own shadow: each layer is an offset copy of the glyphs,
		// softened by Blur. An inset layer has no meaning for a glyph run, so it
		// is skipped rather than drawn as a box.
		if len(l.Ops) > before {
			if shadows := l.textShadows(t); len(shadows) > 0 {
				l.Ops[len(l.Ops)-1].TextShadows = shadows
			}
			if t.FontStyle.Get() == "italic" {
				l.Ops[len(l.Ops)-1].Italic = true
			}
		}
		if line.Text != "" {
			lineW := textWidth(l, line.Text, st)
			if link != "" {
				l.decorationLine(box.X+alignOffset(box.W, lineW, align),
					box.Y+box.H/2+st.Size*textBaseline+st.Size*0.12,
					lineW, math.Max(1, math.Round(st.Size/14)), "solid", color, st.Size, clip)
			}
			l.textDecoration(t, box, lineW, align, color, st.Size, clip)
		}
	}
}

// ellipsize cuts a run to the longest prefix that fits width once an ellipsis is
// added. It is what `truncate` and the last line of `maxLines` end a run with.
func (l *List) ellipsize(s string, width float64, st m3.TextStyle) string {
	if width <= 0 || textWidth(l, s, st) <= width {
		return s
	}
	return l.endWithEllipsis(s, width, st)
}

// endWithEllipsis cuts s so the run plus an ellipsis fits width, trimming even a
// line that fits on its own.
func (l *List) endWithEllipsis(s string, width float64, st m3.TextStyle) string {
	const mark = "…"
	markW := textWidth(l, mark, st)
	// ASCII labels are the common case: slice bytes directly so the binary
	// search does not allocate a []rune and a prefix string per probe.
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		lo, hi := 0, len(s)
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if textWidth(l, s[:mid], st)+markW <= width {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		return s[:lo] + mark
	}
	runes := []rune(s)
	lo, hi := 0, len(runes)
	// Measure rune prefixes without a fresh string allocation per probe.
	prefix := make([]byte, 0, len(s))
	for lo < hi {
		mid := (lo + hi + 1) / 2
		prefix = prefix[:0]
		for _, r := range runes[:mid] {
			prefix = append(prefix, string(r)...)
		}
		if textWidth(l, string(prefix), st)+markW <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	prefix = prefix[:0]
	for _, r := range runes[:lo] {
		prefix = append(prefix, string(r)...)
	}
	return string(prefix) + mark
}

// alignOffset is where a run starts inside a box of width boxW.
func alignOffset(boxW, runW float64, align Align) float64 {
	switch align {
	case AlignCenter:
		return (boxW - runW) / 2
	case AlignEnd:
		return boxW - runW
	}
	return 0
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// textWidth measures a run, falling back to an estimate when no measurer is set.
// wrapKey identifies a wrapped run: the same text at the same column and style
// always breaks the same way, so a repaint can reuse the lines instead of
// re-walking every word.
type wrapKey struct {
	s      string
	width  float64
	size   float64
	weight int
	family string
}

// maxWrapEntries bounds the wrap cache. A page shows far fewer distinct runs
// than this; past it the map is dropped, and the visible runs wrap once more.
const maxWrapEntries = 512

// wrapLines wraps a run, reusing the previous answer when nothing changed.
func (l *List) wrapLines(s string, width float64, st m3.TextStyle) []text.Line {
	key := wrapKey{s: s, width: width, size: st.Size, weight: st.Weight, family: l.family}
	if lines, ok := l.wrap[key]; ok {
		return lines
	}
	lines := text.WrapRanges(s, width, func(run string) float64 {
		return textWidth(l, run, st)
	})
	if l.wrap == nil || len(l.wrap) >= maxWrapEntries {
		l.wrap = make(map[wrapKey][]text.Line, maxWrapEntries)
	}
	l.wrap[key] = lines
	return lines
}

func textWidth(l *List, s string, st m3.TextStyle) float64 {
	if s == "" {
		return 0
	}
	if l.MeasureFamily != nil && l.family != "" {
		return l.MeasureFamily(s, st.Size, st.Weight, l.family)
	}
	if l.Measure != nil {
		return l.Measure(s, st.Size, st.Weight)
	}
	return float64(len([]rune(s))) * st.Size * 0.55
}

// textShadows returns the layers a Text run draws, without the inset ones: CSS
// text-shadow has no inset keyword.
func (l *List) textShadows(t *tree.Text) []tree.ShadowLayer {
	all := t.Base().Shadow()
	out := make([]tree.ShadowLayer, 0, len(all))
	for _, s := range all {
		if s.Inset {
			continue
		}
		s.Color = shadowColor(s, l.Theme)
		out = append(out, s)
	}
	return out
}

// textDecoration paints the strokes `decoration` names over one line, the way
// CSS text-decoration does: the tokens combine, the style picks the stroke, and
// thickness and colour default to the font.
func (l *List) textDecoration(t *tree.Text, box tree.Rect, lineW float64, align Align, color uint32, size float64, clip tree.Rect) {
	deco := t.Decoration.Get()
	if deco == "" || deco == "none" {
		return
	}
	thickness := t.DecorationThickness.Get()
	if thickness <= 0 {
		thickness = math.Max(1, math.Round(size/14))
	}
	dcol := t.DecorationColor.Get()
	if dcol == 0 {
		dcol = color
	}
	style := t.DecorationStyle.Get()
	baseline := box.Y + box.H/2 + size*textBaseline
	x := box.X + alignOffset(box.W, lineW, align)
	for _, tok := range strings.Fields(deco) {
		var y float64
		switch tok {
		case "underline":
			y = baseline + size*0.12
		case "overline":
			y = baseline - size*0.83
		case "line-through":
			y = baseline - size*0.3
		default:
			continue
		}
		l.decorationLine(x, y, lineW, thickness, style, dcol, size, clip)
	}
}

// decorationLine draws one horizontal stroke in the requested style. size is
// the font size the stroke belongs to: the wavy style scales its wave with the
// text, because a wave sized from the stroke alone flattens to a line.
func (l *List) decorationLine(x, y, w, t float64, style string, color uint32, size float64, clip tree.Rect) {
	rect := func(x, y, w, h float64) tree.Rect {
		return tree.Rect{X: x, Y: y, W: w, H: h}
	}
	switch style {
	case "double":
		thin := math.Max(1, t/3)
		l.decorationLine(x, y-thin*0.75, w, thin, "solid", color, size, clip)
		l.decorationLine(x, y+thin*0.75, w, thin, "solid", color, size, clip)
	case "dotted":
		step := t * 2.5
		for px := x; px < x+w; px += step {
			l.fill(rect(px, y-t/2, math.Min(t, x+w-px), t), color, Circle, clip)
		}
	case "dashed":
		step := t * 5
		for px := x; px < x+w; px += step {
			l.fill(rect(px, y-t/2, math.Min(t*3, x+w-px), t), color, RoundedRect, clip)
		}
	case "wavy":
		// The wave needs an amplitude the eye reads at this font size; the
		// stroke alone would leave it a straight line at body sizes, and a
		// thick stroke needs a taller wave to stay a wave.
		amp := math.Max(math.Max(1.5, size*0.07), t*1.2)
		h := 2*amp + t
		l.Ops = append(l.Ops, Op{
			Kind: Fill, Shape: Wave, Rect: rectArr(rect(x, y-h/2, w, h)),
			Color: color, Thickness: float32(t), Clip: clipArr(clip),
		})
	default: // solid
		l.fill(rect(x, y-t/2, w, t), color, RoundedRect, clip)
	}
}

// fill appends a plain fill op for a decoration stroke.
func (l *List) fill(r tree.Rect, color uint32, shape Shape, clip tree.Rect) {
	l.Ops = append(l.Ops, Op{
		Kind: Fill, Shape: shape, Rect: rectArr(r), Color: color, Clip: clipArr(clip),
	})
}

// paintWebView draws the box the native view will cover. The view itself is a
// platform surface above the GPU layer; headless checks and the frames before
// the view is ready see this placeholder.
func (l *List) paintWebView(c *tree.Component, r tree.Rect, clip tree.Rect) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if c.Base().Background() == 0 && c.Base().Gradient("background") == nil {
		rad := l.shapeRadius(c.Base(), r)
		l.fillShape(r, l.Theme.Colors.SurfaceContainer, nil, componentRadii(c.Base(), rad), 0, 0, clip)
	}
	l.paintBox(c.Base(), r, clip)
	// The placeholder says why the view is missing; the error also reaches
	// App.OnError, but a silent box tells the user nothing.
	if wv, ok := c.Node().(*tree.WebView); ok && wv.LoadErr != nil && wv.Hint != nil {
		wv.Hint.Text.Set("WebView: " + wv.LoadErr.Error())
		wv.Hint.Color.Set(l.Theme.Colors.OnSurfaceVariant)
		box := tree.Rect{X: r.X + 14, Y: r.Y + 14, W: r.W - 28, H: r.H - 28}
		if box.W > 0 && box.H > 0 {
			l.paintText(wv.Hint, box, clip)
		}
	}
}

// carouselScrimGradient is shared by every carousel item; the painter reads
// gradients as immutable values, so one package-level value avoids allocating a
// gradient and stop slice for each item on every frame.
var carouselScrimGradient = &tree.Gradient{
	Kind:  tree.LinearKind,
	Angle: 180,
	Stops: []tree.GradientStop{
		{At: 0.35, Color: 0x00000000},
		{At: 1, Color: 0x00000099},
	},
}
