package tree

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// DirtyKind says what a change affects.
type DirtyKind uint8

// Dirty kinds. Layout implies paint.
const (
	DirtyPaint DirtyKind = iota
	DirtyLayout
)

// Prop is a typed, observable property cell. Set is a no-op when the value does
// not change, so assigning the same value in a handler costs nothing.
//
// It is published as ui.Prop[T].
type Prop[T comparable] struct {
	base  *NodeBase
	name  string
	dirty DirtyKind
	val   T
	// def is the value the property starts at, so `nil` can return it.
	def T
	// goSet marks a value written by Go code, so hot reload knows it should not
	// be reverted to the .goi literal.
	goSet bool
	// written marks an explicit write, from the design or from Go. A property
	// whose default means "follow the host's own behaviour" (ripple) needs to
	// tell an explicit false from the untouched default.
	written bool
}

// Written reports whether the design or Go set this property, as opposed to it
// holding the value it started with.
func (p *Prop[T]) Written() bool { return p.written }

func newProp[T comparable](owner *NodeBase, name string, dirty DirtyKind, def T) Prop[T] {
	return Prop[T]{base: owner, name: name, dirty: dirty, val: def, def: def}
}

// Get returns the current value.
func (p *Prop[T]) Get() T { return p.val }

// Clear returns the property to the value it started at, without counting as a
// write: what `nil` in a design and a nil pointer from Go both mean.
func (p *Prop[T]) Clear() {
	if p.val == p.def && !p.written && !p.goSet {
		return
	}
	p.val = p.def
	p.written = false
	p.goSet = false
	if p.base != nil {
		p.base.mark(p.dirty)
	}
}

// Set stores v and marks the owner dirty if it changed.
func (p *Prop[T]) Set(v T) {
	if p.val == v {
		if p.written {
			return
		}
		// Writing the default value still counts as a choice.
		p.written = true
		if p.base != nil {
			p.base.mark(p.dirty)
		}
		return
	}
	if p.base != nil && p.base.startGoTransition(p.name, v) {
		p.written = true
		p.goSet = true
		return
	}
	p.val = v
	p.written = true
	p.goSet = true
	if p.base != nil {
		// A colour written by Go wins over the role the design named, otherwise
		// the next ResolveColors would put the scheme's colour back.
		p.base.clearColorRole(p.name)
		p.base.mark(p.dirty)
	}
}

// Event is a typed event with any number of Go subscribers.
//
// It is published as ui.Event[E].
type Event[E any] struct {
	handlers []func(E)
}

// On subscribes fn and returns an unsubscribe function.
func (e *Event[E]) On(fn func(E)) (off func()) {
	e.handlers = append(e.handlers, fn)
	i := len(e.handlers) - 1
	return func() {
		if i < len(e.handlers) && e.handlers[i] != nil {
			e.handlers[i] = nil
		}
	}
}

// Emit calls every subscriber in subscription order. A nil handler (someone
// unsubscribed) is skipped.
func (e *Event[E]) Emit(v E) {
	for _, fn := range e.handlers {
		if fn != nil {
			fn(v)
		}
	}
}

// Len reports the number of subscriptions, including removed ones.
func (e *Event[E]) Len() int { return len(e.handlers) }

// NamedProp is a type-erased view of one property, used by the builder and by
// hot reload. It holds the cell itself rather than closures over it: a tree
// builds one of these per property of every node, so the closure set used to
// cost a few hundred bytes and five allocations per property, which for a large
// design was most of its memory. No reflection is involved either way.
type NamedProp struct {
	Name  string
	Dirty DirtyKind
	kind  propKind
	// cell is the typed property cell, always a pointer: *Prop[float64],
	// *Prop[string], *Prop[bool], *Prop[uint32] or *ShadowProp depending on
	// kind. One field instead of one per type keeps the entry at 48 bytes; a
	// node carries dozens of them and they were most of its memory.
	cell any
	// enum lists the values an enum property accepts. It points at the
	// caller's slice rather than copying its header, which saves two words per
	// property and there are dozens on every node.
	enum *[]string
}

type propKind uint8

const (
	propNumber propKind = iota
	propString
	propBool
	propColor
	propEnum
	propShadow
	// propScalar writes a string cell from a string, number or bool literal: a
	// table cell's value takes whatever the row's data holds.
	propScalar
	propRotate
	propScale
	// propList writes a design list: a chart's categories, values or colours.
	propList
	// propSize is the `size` shorthand: one number that writes both width and
	// height, so a square box is one property rather than two.
	propSize
	// propDuration is a time cell, written as `500ms` or `1s`.
	propDuration
	// propThemeTransition is a theme transition: `crossfade 500ms` or `none`.
	propThemeTransition
	// propBackdropBlur is `6` or a linear/radial gradient of radii.
	propBackdropBlur
	// propEffect is an `in` or `out` definition: a name plus its parameters.
	propEffect
)

// Get returns the value as an interface, boxing it. The expression layer reads
// properties a frame at a time, so prefer Same where a comparison is enough.
func (p *NamedProp) Get() any {
	switch p.kind {
	case propNumber:
		return p.cell.(*Prop[float64]).val
	case propDuration:
		return p.cell.(*Prop[time.Duration]).val
	case propThemeTransition:
		return p.cell.(*Prop[ThemeTransition]).val
	case propBackdropBlur:
		return p.cell.(*Prop[BackdropBlur]).val
	case propEffect:
		return p.cell.(*Prop[Effect]).val
	case propRotate:
		return p.cell.(*Prop[Rotation]).val
	case propScale:
		return p.cell.(*Prop[Scale]).val
	case propString, propEnum, propScalar:
		return p.cell.(*Prop[string]).val
	case propBool:
		return p.cell.(*Prop[bool]).val
	case propColor:
		return p.cell.(*Prop[uint32]).val
	case propShadow:
		sp := p.cell.(*ShadowProp)
		out := make([]ShadowLayer, len(sp.layers))
		copy(out, sp.layers)
		return out
	case propList:
		return p.cell.(listCell).listValue()
	case propSize:
		// The width is what a `size` reads back as; the two are the same number
		// unless the design sets one of them on its own afterwards.
		return p.cell.(*NodeBase).width.val
	}
	return nil
}

// Written reports whether the design or Go set this property, as opposed to it
// holding the value it started with.
func (p *NamedProp) Written() bool {
	switch p.kind {
	case propNumber:
		return p.cell.(*Prop[float64]).written
	case propDuration:
		return p.cell.(*Prop[time.Duration]).written
	case propThemeTransition:
		return p.cell.(*Prop[ThemeTransition]).written
	case propBackdropBlur:
		return p.cell.(*Prop[BackdropBlur]).written
	case propEffect:
		return p.cell.(*Prop[Effect]).written
	case propString, propEnum, propScalar:
		return p.cell.(*Prop[string]).written
	case propBool:
		return p.cell.(*Prop[bool]).written
	case propColor:
		return p.cell.(*Prop[uint32]).written
	case propRotate:
		return p.cell.(*Prop[Rotation]).written
	case propScale:
		return p.cell.(*Prop[Scale]).written
	}
	return false
}

// Same reports whether v already is this property's value, without boxing the
// current one.
func (p *NamedProp) Same(v any) bool {
	switch p.kind {
	case propNumber:
		f, ok := v.(float64)
		return ok && p.cell.(*Prop[float64]).val == f
	case propDuration:
		d, ok := v.(time.Duration)
		return ok && p.cell.(*Prop[time.Duration]).val == d
	case propThemeTransition:
		t, ok := v.(ThemeTransition)
		return ok && p.cell.(*Prop[ThemeTransition]).val == t
	case propBackdropBlur:
		switch x := v.(type) {
		case float64:
			return sameBackdropBlur(p.cell.(*Prop[BackdropBlur]).val, BackdropBlur{Radius: x})
		case BackdropBlur:
			return sameBackdropBlur(p.cell.(*Prop[BackdropBlur]).val, x)
		}
		return false
	case propEffect:
		e, ok := v.(Effect)
		return ok && p.cell.(*Prop[Effect]).val == e
	case propString, propEnum, propScalar:
		s, ok := v.(string)
		return ok && p.cell.(*Prop[string]).val == s
	case propBool:
		b, ok := v.(bool)
		return ok && p.cell.(*Prop[bool]).val == b
	case propColor:
		c, ok := v.(uint32)
		return ok && p.cell.(*Prop[uint32]).val == c
	case propRotate:
		r, ok := v.(Rotation)
		return ok && p.cell.(*Prop[Rotation]).val == r
	case propScale:
		sc, ok := v.(Scale)
		return ok && p.cell.(*Prop[Scale]).val == sc
	case propSize:
		f, ok := v.(float64)
		return ok && p.cell.(*NodeBase).width.val == f
	}
	return false
}

// SetLiteral applies a parsed literal, reporting false when it is not valid for
// the property type.
func (p *NamedProp) SetLiteral(v syntax.Value) bool {
	if !p.setLiteral(v) {
		return false
	}
	p.markWritten()
	return true
}

// SetDefault applies a schema default, which leaves the property unwritten: it
// is the value a design has not spoken about yet.
func (p *NamedProp) SetDefault(v syntax.Value) bool {
	return p.setLiteral(v)
}

// clear returns the property to its default, for a design's `nil`.
func (p *NamedProp) clear() {
	switch p.kind {
	case propSize:
		b := p.cell.(*NodeBase)
		b.width.Clear()
		b.height.Clear()
	case propNumber:
		p.cell.(*Prop[float64]).Clear()
	}
}

// written reports whether the design or Go set the property.
func (p *NamedProp) written() bool {
	switch c := p.cell.(type) {
	case *Prop[float64]:
		return c.Written()
	case *Prop[time.Duration]:
		return c.Written()
	case *Prop[ThemeTransition]:
		return c.Written()
	case *Prop[string]:
		return c.Written()
	case *Prop[bool]:
		return c.Written()
	case *Prop[uint32]:
		return c.Written()
	case *Prop[Rotation]:
		return c.Written()
	case *Prop[Scale]:
		return c.Written()
	case *Prop[Effect]:
		return c.Written()
	}
	return false
}

// markWritten flags the cell behind the property as explicitly set.
func (p *NamedProp) markWritten() {
	switch c := p.cell.(type) {
	case *Prop[float64]:
		c.written = true
	case *Prop[time.Duration]:
		c.written = true
	case *Prop[ThemeTransition]:
		c.written = true
	case *Prop[string]:
		c.written = true
	case *Prop[bool]:
		c.written = true
	case *Prop[uint32]:
		c.written = true
	case *Prop[Rotation]:
		c.written = true
	case *Prop[Scale]:
		c.written = true
	case *Prop[Effect]:
		c.written = true
	}
}

func (p *NamedProp) setLiteral(v syntax.Value) bool {
	switch p.kind {
	case propNumber:
		n, ok := v.(*syntax.Number)
		if !ok {
			return false
		}
		p.cell.(*Prop[float64]).val = n.Val
		return true
	case propDuration:
		d, ok := v.(*syntax.Duration)
		if !ok {
			return false
		}
		p.cell.(*Prop[time.Duration]).val = d.Val
		return true
	case propThemeTransition:
		t, ok := v.(*syntax.ThemeTransition)
		if !ok {
			return false
		}
		p.cell.(*Prop[ThemeTransition]).val = ThemeTransition{Name: t.Name, Dur: t.Duration}
		return true
	case propBackdropBlur:
		switch x := v.(type) {
		case *syntax.Number:
			p.cell.(*Prop[BackdropBlur]).val = BackdropBlur{Radius: x.Val}
			return true
		case *syntax.String:
			g, ok := csscolor.ParseValueGradient(x.Val)
			if !ok {
				return false
			}
			p.cell.(*Prop[BackdropBlur]).val = BackdropBlur{Radius: g.Max(), Gradient: g}
			return true
		}
		return false
	case propRotate:
		r, ok := v.(*syntax.Rotate)
		if !ok {
			return false
		}
		p.cell.(*Prop[Rotation]).val = rotationOf(r)
		return true
	case propScale:
		sc, ok := v.(*syntax.Scale)
		if !ok {
			return false
		}
		p.cell.(*Prop[Scale]).val = scaleOf(sc)
		return true
	case propList:
		list, ok := v.(*syntax.List)
		if !ok {
			return false
		}
		return p.cell.(listCell).setList(list.Items)
	case propSize:
		n, ok := v.(*syntax.Number)
		if !ok {
			return false
		}
		b := p.cell.(*NodeBase)
		b.width.val, b.height.val = n.Val, n.Val
		return true
	case propScalar:
		// A value is the sort key, so a number is kept as its exact decimal
		// text: `3.14` sorts and compares as written, and `42` does not become
		// "42.000000".
		sp := p.cell.(*Prop[string])
		switch x := v.(type) {
		case *syntax.String:
			sp.val = x.Val
		case *syntax.Ident:
			sp.val = x.Val
		case *syntax.Number:
			sp.val = strconv.FormatFloat(x.Val, 'f', -1, 64)
		case *syntax.Bool:
			sp.val = strconv.FormatBool(x.Val)
		default:
			return false
		}
		return true
	case propString:
		sp := p.cell.(*Prop[string])
		switch s := v.(type) {
		case *syntax.String:
			sp.val = s.Val
		case *syntax.Ident:
			sp.val = s.Val
		default:
			return false
		}
		return true
	case propEnum:
		var s string
		switch x := v.(type) {
		case *syntax.Ident:
			s = x.Val
		case *syntax.String:
			s = x.Val
		default:
			return false
		}
		if p.allows(s) {
			p.cell.(*Prop[string]).val = s
			return true
		}
		return false
	case propBool:
		b, ok := v.(*syntax.Bool)
		if !ok {
			return false
		}
		p.cell.(*Prop[bool]).val = b.Val
		return true
	case propColor:
		cp := p.cell.(*Prop[uint32])
		switch c := v.(type) {
		case *syntax.Color:
			cp.base.clearColorRole(p.Name)
			cp.base.setGradient(p.Name, nil)
			cp.val = c.RGBA
		case *syntax.String:
			// An empty value is "no colour": a conditional arm writes `""` to
			// undo the colour the other arm set.
			if c.Val == "" {
				cp.base.clearColorRole(p.Name)
				cp.base.setGradient(p.Name, nil)
				cp.val = 0
				return true
			}
			// A gradient is a fill, not a colour; only background paints one.
			if csscolor.IsGradient(c.Val) {
				if p.Name != "background" {
					return false
				}
				g, ok := csscolor.ParseGradient(c.Val)
				if !ok {
					return false
				}
				cp.base.clearColorRole(p.Name)
				cp.base.setGradient(p.Name, g)
				cp.val = 0
				return true
			}
			rgba, ok := csscolor.ParseWithOpacity(c.Val)
			if !ok {
				return false
			}
			cp.base.clearColorRole(p.Name)
			cp.base.setGradient(p.Name, nil)
			cp.val = rgba
		case *syntax.Ref:
			// `theme.primary` follows the scheme; `customColor.brand` is the
			// name the app defined with ui.SetCustomColor. The role cell keeps
			// the prefix so the resolver knows which side to ask.
			alpha := uint8(255)
			if c.HasAlpha {
				alpha = opacityByte(c.Alpha)
			}
			switch c.ID {
			case "theme":
				if !cp.base.setColorRoleAlpha(p.Name, "theme:"+c.Prop, alpha) {
					return false
				}
			case "customColor":
				if !cp.base.setColorRoleAlpha(p.Name, "custom:"+c.Prop, alpha) {
					return false
				}
			default:
				return false
			}
			cp.base.setGradient(p.Name, nil)
			return true
		case *syntax.Ident:
			if c.Val == "" {
				cp.base.clearColorRole(p.Name)
				cp.base.setGradient(p.Name, nil)
				cp.val = 0
				return true
			}
			// A CSS colour keyword is a literal. A scheme colour is a
			// reference (`theme.primary`), never a bare name, so anything else
			// is rejected here too; the schema reports the typo first.
			rgba, ok := csscolor.ParseWithOpacity(c.Val)
			if !ok {
				return false
			}
			cp.base.clearColorRole(p.Name)
			cp.base.setGradient(p.Name, nil)
			cp.val = rgba
		default:
			return false
		}
		return true
	case propEffect:
		eff, ok := v.(*syntax.Effect)
		if !ok {
			return false
		}
		cell := p.cell.(*Prop[Effect])
		cell.val = effectFromSyntax(eff)
		if cell.base != nil && cell.val.Kind != "" && cell.val.Kind != "none" {
			cell.base.listEnterExit()
		}
		return true
	case propShadow:
		sh, ok := v.(*syntax.Shadow)
		if !ok {
			return false
		}
		sp := p.cell.(*ShadowProp)
		sp.set(shadowLayers(sh))
		sp.goSet = false
		sp.explicit = true
		if sp.hasRole() {
			sp.base.listShadow()
		}
		return true
	}
	return false
}

// scaleOf converts a parsed scale to the factors paint needs: one value scales
// both axes, percentages arrived as their factor, and none is 1.
func scaleOf(sc *syntax.Scale) Scale {
	return Scale{X: sc.X, Y: sc.Y, Z: sc.Z, Set: true}
}

// rotationOf converts a parsed rotate to the radians paint needs. Only a
// z-axis rotation is turned into an angle; an x or y axis is kept so the value
// round-trips and paint can ignore the three-dimensional case it cannot show.
func rotationOf(r *syntax.Rotate) Rotation {
	axis := [3]float64{0, 0, 1}
	switch r.Axis {
	case "x":
		axis = [3]float64{1, 0, 0}
	case "y":
		axis = [3]float64{0, 1, 0}
	case "z":
		axis = [3]float64{0, 0, 1}
	default:
		if r.Vector != [3]float64{} {
			axis = r.Vector
		}
	}
	return Rotation{Angle: r.Angle * math.Pi / 180, Axis: axis}
}

func (p *NamedProp) allows(s string) bool {
	if p.enum == nil {
		return false
	}
	for _, a := range *p.enum {
		if s == a {
			return true
		}
	}
	return false
}

// CopyFrom copies another node's property of the same name and type. Hot reload
// uses it to carry Go-set values across a reload.
func (p *NamedProp) CopyFrom(src NamedProp) bool {
	switch p.kind {
	case propNumber:
		v, ok := src.Get().(float64)
		if !ok {
			return false
		}
		p.cell.(*Prop[float64]).val = v
	case propDuration:
		v, ok := src.Get().(time.Duration)
		if !ok {
			return false
		}
		p.cell.(*Prop[time.Duration]).val = v
	case propThemeTransition:
		v, ok := src.Get().(ThemeTransition)
		if !ok {
			return false
		}
		p.cell.(*Prop[ThemeTransition]).val = v
	case propBackdropBlur:
		switch x := src.Get().(type) {
		case float64:
			p.cell.(*Prop[BackdropBlur]).val = BackdropBlur{Radius: x}
		case BackdropBlur:
			p.cell.(*Prop[BackdropBlur]).val = x
		default:
			return false
		}
	case propEffect:
		v, ok := src.Get().(Effect)
		if !ok {
			return false
		}
		p.cell.(*Prop[Effect]).val = v
	case propString, propEnum:
		v, ok := src.Get().(string)
		if !ok || (p.kind == propEnum && !p.allows(v)) {
			return false
		}
		p.cell.(*Prop[string]).val = v
	case propBool:
		v, ok := src.Get().(bool)
		if !ok {
			return false
		}
		p.cell.(*Prop[bool]).val = v
	case propColor:
		v, ok := src.Get().(uint32)
		if !ok {
			return false
		}
		p.cell.(*Prop[uint32]).val = v
	case propShadow:
		layers, ok := src.Get().([]ShadowLayer)
		if !ok {
			return false
		}
		sp := p.cell.(*ShadowProp)
		sp.set(layers)
		sp.goSet = true
		sp.explicit = true
		if sp.hasRole() {
			sp.base.listShadow()
		}
		return true
	default:
		return false
	}
	p.setGoSet(true)
	return true
}

// SetColor writes a resolved 0xRRGGBBAA without going through a literal. Only
// color properties have it; the theme resolver uses it.
func (p *NamedProp) SetColor(rgba uint32) {
	if p.kind == propColor {
		p.cell.(*Prop[uint32]).val = rgba
	}
}

// GoSet reports whether Go code changed this property since the tree was built.
func (p *NamedProp) GoSet() bool {
	switch p.kind {
	case propNumber:
		return p.cell.(*Prop[float64]).goSet
	case propDuration:
		return p.cell.(*Prop[time.Duration]).goSet
	case propThemeTransition:
		return p.cell.(*Prop[ThemeTransition]).goSet
	case propBackdropBlur:
		return p.cell.(*Prop[BackdropBlur]).goSet
	case propEffect:
		return p.cell.(*Prop[Effect]).goSet
	case propString, propEnum:
		return p.cell.(*Prop[string]).goSet
	case propBool:
		return p.cell.(*Prop[bool]).goSet
	case propColor:
		return p.cell.(*Prop[uint32]).goSet
	case propShadow:
		return p.cell.(*ShadowProp).goSet
	}
	return false
}

func (p *NamedProp) setGoSet(v bool) {
	switch p.kind {
	case propNumber:
		p.cell.(*Prop[float64]).goSet = v
	case propDuration:
		p.cell.(*Prop[time.Duration]).goSet = v
	case propThemeTransition:
		p.cell.(*Prop[ThemeTransition]).goSet = v
	case propBackdropBlur:
		p.cell.(*Prop[BackdropBlur]).goSet = v
	case propEffect:
		p.cell.(*Prop[Effect]).goSet = v
	case propString, propEnum:
		p.cell.(*Prop[string]).goSet = v
	case propBool:
		p.cell.(*Prop[bool]).goSet = v
	case propColor:
		p.cell.(*Prop[uint32]).goSet = v
	case propShadow:
		p.cell.(*ShadowProp).goSet = v
	}
}

// ListProp is a property whose value is a design list. It holds the parsed
// items; parse reads them through the schema, so the checker and the builder
// agree on what an item may be.
type ListProp[T comparable] struct {
	base  *NodeBase
	name  string
	dirty DirtyKind
	val   []T
	parse func([]syntax.Value) ([]T, error)
	// onChange runs after a write that changed the items, which is how a chart
	// whose series reads a store field rebuilds its data.
	onChange func()
}

// listCell is what a NamedProp of a list property talks to, so the builder does
// not need to know the item type.
type listCell interface {
	setList(items []syntax.Value) bool
	listValue() any
}

// Get returns the items.
func (p *ListProp[T]) Get() []T { return p.val }

// Set replaces the items and marks the owner dirty when they changed.
func (p *ListProp[T]) Set(v []T) {
	if slices.Equal(p.val, v) {
		return
	}
	p.val = v
	if p.base != nil {
		p.base.mark(p.dirty)
	}
	p.changed()
}

func (p *ListProp[T]) setList(items []syntax.Value) bool {
	v, err := p.parse(items)
	if err != nil {
		return false
	}
	if slices.Equal(p.val, v) {
		return true
	}
	p.val = v
	p.changed()
	return true
}

func (p *ListProp[T]) changed() {
	if p.onChange != nil {
		p.onChange()
	}
}

func (p *ListProp[T]) listValue() any { return p.val }

// ListPropOf builds a NamedProp for a list cell. The schema owns what an item
// means, so parse goes through it rather than reading the syntax here.
func ListPropOf[T comparable](b *NodeBase, name string, dirty DirtyKind, p *ListProp[T]) NamedProp {
	p.base, p.name, p.dirty = b, name, dirty
	return NamedProp{Name: name, Dirty: dirty, kind: propList, cell: p}
}

// ListItems parses a design list whose items are all one Go type: the strings,
// numbers or colours a chart property holds.
func ListItems[T comparable](elem schema.ValueType, items []syntax.Value) ([]T, error) {
	out := make([]T, 0, len(items))
	for _, item := range items {
		v, err := schema.ListItem(elem, item)
		if err != nil {
			return nil, err
		}
		typed, ok := v.(T)
		if !ok {
			return nil, errors.New("unexpected list item")
		}
		out = append(out, typed)
	}
	return out, nil
}

// StringProp builds a NamedProp for a string cell.
func StringProp(b *NodeBase, name string, p *Prop[string]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, kind: propString, cell: p}
}

// RotateProp builds a NamedProp for a Rotation cell, written as a CSS rotate
// value.
func RotateProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[Rotation]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propRotate, cell: p}
}

// ScaleProp builds a NamedProp for a Scale cell, written as a CSS scale value.
func ScaleProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[Scale]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propScale, cell: p}
}

// LayoutStringProp builds a NamedProp for a string cell whose change moves the
// layout: an icon decides how much room its label has.
func LayoutStringProp(b *NodeBase, name string, p *Prop[string]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: DirtyLayout, kind: propString, cell: p}
}

// ScalarProp builds a NamedProp for a string cell that also accepts a number or
// a bool literal, formatting it as text.
func ScalarProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[string]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propScalar, cell: p}
}

// NumberProp builds a NamedProp for a float64 cell.
func NumberProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[float64]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propNumber, cell: p}
}

// DurationProp builds a NamedProp for a time cell, written as `500ms` or `1s`.
func DurationProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[time.Duration]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propDuration, cell: p}
}

// ThemeTransitionProp builds a NamedProp for a `crossfade 500ms`, `wipe 500ms`
// or `none` value.
func ThemeTransitionProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[ThemeTransition]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propThemeTransition, cell: p}
}

// BackdropBlurProp builds a NamedProp for a number or a blur gradient.
func BackdropBlurProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[BackdropBlur]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propBackdropBlur, cell: p}
}

// SizeProp builds the `size` shorthand. It owns no cell of its own: writing it
// writes width and height, which is what a square box needs in one property.
// Reading it back gives the width, so `width: other.size` still means something
// after a design sets the two axes apart.
func SizeProp(b *NodeBase) NamedProp {
	b.width.base = b
	return NamedProp{Name: "size", Dirty: DirtyLayout, kind: propSize, cell: b}
}

// BoolProp builds a NamedProp for a bool cell.
func BoolProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[bool]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propBool, cell: p}
}

// ColorProp builds a NamedProp for a uint32 RGBA cell.
func ColorProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[uint32]) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propColor, cell: p}
}

// NamedShadow builds a NamedProp for the common `shadow` cell.
func NamedShadow(b *NodeBase, name string, p *ShadowProp) NamedProp {
	p.base = b
	return NamedProp{Name: name, Dirty: DirtyPaint, kind: propShadow, cell: p}
}

// EnumProp builds a NamedProp whose literal must be one of allowed.
func EnumProp(b *NodeBase, name string, dirty DirtyKind, p *Prop[string], allowed []string) NamedProp {
	wire(b, name, p)
	return NamedProp{Name: name, Dirty: dirty, kind: propEnum, cell: p, enum: &allowed}
}

// wire connects a property cell to its owner so Set can mark the tree dirty.
// It runs when the node's table is first built, before any literal is applied.
func wire[T comparable](b *NodeBase, name string, p *Prop[T]) {
	p.base = b
	p.name = name
}
