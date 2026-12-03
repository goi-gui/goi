package tree

import (
	"math"

	"github.com/goi-gui/goi/internal/syntax"
)

// ShadowLayer is one shadow the renderer can draw. A layer with Inset draws
// inside the shape, the way CSS box-shadow does; every other layer draws behind
// it.
//
// The numbers are logical pixels: X and Y are the offset, Blur the softness and
// Spread the growth of the shape. Offset and blur apply to text too, where the
// shape is the glyph itself.
type ShadowLayer struct {
	X, Y   float64
	Blur   float64
	Spread float64
	Color  uint32 // 0xRRGGBBAA
	Inset  bool
	// Role is the theme role the design named instead of a literal. It is kept
	// so a theme switch can resolve the layer again; Color is what paint reads.
	Role string
	// Alpha and HasAlpha carry a role's `/ 0-100` opacity; a literal colour
	// already has its alpha.
	Alpha    uint8
	HasAlpha bool
}

// ShadowProp is the `shadow` cell. The layers are not a comparable value, so it
// is not a Prop[[]ShadowLayer]; it carries the same observable behaviour through
// a NamedProp.
type ShadowProp struct {
	base   *NodeBase
	layers []ShadowLayer
	goSet  bool
	// explicit is true once the design or Go set the property, which is what
	// lets an explicit `shadow: none` replace a component's M3 elevation
	// instead of being indistinguishable from "not written".
	explicit bool
}

// set replaces the layers without marking the node: callers do that.
func (p *ShadowProp) set(layers []ShadowLayer) {
	p.layers = append([]ShadowLayer(nil), layers...)
	// A shadow may be written after build (Go, an expression, a transition), so
	// the paint cull's margin grows with it. It never shrinks: a stale, larger
	// margin only keeps a few more nodes, never drops one that paints.
	if p.base != nil && p.base.tree != nil {
		if r := shadowReach(p.layers); r > p.base.tree.maxShadow {
			p.base.tree.maxShadow = r
		}
	}
}

// shadowReach is how far a shadow can paint outside its box.
func shadowReach(layers []ShadowLayer) float64 {
	var out float64
	for _, l := range layers {
		if l.Inset {
			continue
		}
		r := math.Abs(l.X) + math.Abs(l.Y) + math.Max(l.Blur, 0) + math.Max(l.Spread, 0)
		if r > out {
			out = r
		}
	}
	return out
}

func (p *ShadowProp) hasRole() bool {
	for _, l := range p.layers {
		if l.Role != "" {
			return true
		}
	}
	return false
}

// shadowLayers converts the parsed literal into layers paint can use. A colour
// role stays a name until ResolveColors fills it in; a hex literal is final.
func shadowLayers(sh *syntax.Shadow) []ShadowLayer {
	out := make([]ShadowLayer, len(sh.Layers))
	for i, l := range sh.Layers {
		out[i] = ShadowLayer{X: l.X, Y: l.Y, Blur: l.Blur, Spread: l.Spread, Inset: l.Inset}
		switch c := l.Color.(type) {
		case *syntax.Color:
			out[i].Color = c.RGBA
		case *syntax.Ref:
			// The resolver reads the same prefixed name a colour property uses,
			// so a custom colour may carry a scheme role's spelling without the
			// two ever meeting.
			switch c.ID {
			case "theme":
				out[i].Role = "theme:" + c.Prop
			case "customColor":
				out[i].Role = "custom:" + c.Prop
			}
			if c.HasAlpha {
				out[i].HasAlpha = true
				out[i].Alpha = opacityByte(c.Alpha)
			}
		}
	}
	return out
}

// listShadow registers the node for shadow-colour resolution.
func (b *NodeBase) listShadow() {
	if b.tree == nil || b.shadowListed {
		return
	}
	b.shadowListed = true
	b.tree.shadowNodes = append(b.tree.shadowNodes, b)
}

// resolveShadows rewrites every role-coloured shadow layer from the current
// scheme and reports whether a layer changed. The role stays on the layer so a
// later theme switch resolves it again.
func (b *NodeBase) resolveShadows(lookup func(string) (uint32, bool)) bool {
	changed := false
	for i := range b.shadow.layers {
		role := b.shadow.layers[i].Role
		if role == "" {
			continue
		}
		rgba, ok := lookup(role)
		if !ok {
			continue
		}
		if b.shadow.layers[i].HasAlpha {
			rgba = withAlphaByte(rgba, b.shadow.layers[i].Alpha)
		}
		if b.shadow.layers[i].Color == rgba {
			continue
		}
		b.shadow.layers[i].Color = rgba
		changed = true
	}
	return changed
}
