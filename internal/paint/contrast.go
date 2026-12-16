package paint

import (
	"math"

	"github.com/goi-gui/goi/internal/tree"
)

// foregroundColorProps are the per-node cells a design writes to pick a
// foreground. When one was written explicitly, automatic contrast leaves it
// alone even if it is hard to read.
var foregroundColorProps = [...]string{
	"color", "textColor", "iconColor",
	"leadingIconColor", "trailingIconColor",
	"labelColor", "supportingColor",
	"selectedLabelColor", "selectedIconColor",
	"foreground", "controlsIconColor", "controlsTextColor", "subtitleColor",
}

// linearChannel converts an 8-bit sRGB channel to linear light, the space WCAG
// contrast is defined in.
func linearChannel(v uint32) float64 {
	c := float64(v) / 255
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// relativeLuminance returns the WCAG relative luminance of an opaque colour.
func relativeLuminance(c uint32) float64 {
	return 0.2126*linearChannel((c>>24)&0xFF) +
		0.7152*linearChannel((c>>16)&0xFF) +
		0.0722*linearChannel((c>>8)&0xFF)
}

// contrastRatio is the WCAG contrast ratio between two opaque colours.
func contrastRatio(a, b uint32) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// overColor composites fg with its alpha over an opaque background.
func overColor(bg, fg uint32) uint32 {
	a := float64(fg&0xFF) / 255
	if a <= 0 {
		return bg | 0xFF
	}
	if a >= 1 {
		return fg | 0xFF
	}
	mix := func(shift uint) uint32 {
		f := float64((fg >> shift) & 0xFF)
		b := float64((bg >> shift) & 0xFF)
		return uint32(f*a + b*(1-a) + 0.5)
	}
	return mix(24)<<24 | mix(16)<<16 | mix(8)<<8 | 0xFF
}

// contrastInk picks black or white, whichever has the higher WCAG contrast
// against bg. It is the fallback when a component's own foreground role is too
// close to a custom or fill-derived background.
func contrastInk(bg uint32) uint32 {
	const black, white = uint32(0x000000FF), uint32(0xFFFFFFFF)
	if contrastRatio(black, bg) >= contrastRatio(white, bg) {
		return black
	}
	return white
}

// ensureContrast keeps an explicitly chosen foreground, but replaces a default
// one with black or white when its ratio against bg is below min.
func ensureContrast(fg, bg uint32, min float64) uint32 {
	if contrastRatio(overColor(bg, fg), bg) >= min {
		return fg
	}
	return contrastInk(bg)
}

// explicitForeground colors are the foreground values the design or Go wrote.
// Ops using one of them are left exactly as chosen; default roles in the same
// node can still be adjusted.
func explicitForeground(b *tree.NodeBase) ([]uint32, bool) {
	if b == nil {
		return nil, false
	}
	if r, ok := b.Node().(*tree.RichText); ok {
		for _, sp := range r.Spans() {
			if sp.Color != 0 || sp.ColorRole != "" || sp.Link != "" {
				return nil, true
			}
		}
	}
	var out []uint32
	for _, name := range foregroundColorProps {
		if !b.PropWritten(name) {
			continue
		}
		if v, ok := b.PropValue(name); ok {
			if c, ok := v.(uint32); ok && c != 0 {
				out = append(out, c)
			}
		}
	}
	return out, false
}

func isExplicitColor(explicit []uint32, c uint32) bool {
	for _, v := range explicit {
		if v == c {
			return true
		}
	}
	return false
}

// backdropAt composites the fills behind point (x,y) just before op index i.
// It walks backwards until an opaque fill and then composites the collected
// layers over the scheme surface, so translucent scrims and alpha backgrounds
// are judged by the colour the glyphs actually sit on.
func (l *List) backdropAt(from, i int, x, y float64, base uint32) uint32 {
	var layers [16]uint32
	n := 0
	if from < 0 {
		from = 0
	}
	for j := i - 1; j >= from; j-- {
		op := &l.Ops[j]
		if op.Kind != Fill {
			continue
		}
		if op.Shape != RoundedRect && op.Shape != CSSGradient && op.Shape != Circle {
			continue
		}
		if x < float64(op.Rect[0])-0.5 || x > float64(op.Rect[0]+op.Rect[2])+0.5 ||
			y < float64(op.Rect[1])-0.5 || y > float64(op.Rect[1]+op.Rect[3])+0.5 {
			continue
		}
		col := op.Color
		if op.Gradient != nil {
			col = op.Gradient.At(x-float64(op.Rect[0]), y-float64(op.Rect[1]),
				float64(op.Rect[2]), float64(op.Rect[3]))
		}
		if col&0xFF == 0 {
			continue
		}
		if n < len(layers) {
			layers[n] = col
			n++
		}
		if col&0xFF == 0xFF {
			break
		}
	}
	out := base
	for k := n - 1; k >= 0; k-- {
		out = overColor(out, layers[k])
	}
	return out
}

// applyContrast turns default foreground ops into readable black/white when
// their fill or background demands it. Explicit foreground colours are kept.
func (l *List) applyContrast(b *tree.NodeBase, from int) {
	if l.Theme == nil || b == nil || from >= len(l.Ops) {
		return
	}
	hasText := false
	for i := from; i < len(l.Ops); i++ {
		if l.Ops[i].Kind == Text && l.Ops[i].Color&0xFF == 0xFF {
			hasText = true
			break
		}
	}
	if !hasText {
		return
	}
	if _, ok := tree.MediaNode(b.Node()); ok {
		return
	}
	explicit, skipAll := explicitForeground(b)
	if skipAll {
		return
	}
	if v, ok := b.PropValue("disabled"); ok {
		if disabled, ok := v.(bool); ok && disabled {
			return
		}
	}
	for i := from; i < len(l.Ops); i++ {
		op := &l.Ops[i]
		if op.Kind != Text || op.Color&0xFF != 0xFF || isExplicitColor(explicit, op.Color) {
			continue
		}
		// Sample around the visual centre of the text box or glyph.
		x := float64(op.Rect[0] + op.Rect[2]/2)
		y := float64(op.Rect[1] + op.Rect[3]/2)
		bg := l.backdropAt(from, i, x, y, l.bg)
		min := 4.5
		if op.Icon {
			min = 3.0
		}
		fg := overColor(bg, op.Color)
		if contrastRatio(fg, bg) >= min {
			continue
		}
		op.Color = contrastInk(bg)
	}
}
