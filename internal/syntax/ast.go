// Package syntax turns .goi source text into an immutable AST.
//
// The parser is deliberately small: a file is one element, an element has a
// name and braces, and members are either `name: value` properties or nested
// elements. Newlines are not tokens; the parser distinguishes a property from a
// child element by looking at the token after the identifier.
package syntax

import (
	"strings"
	"time"
)

// Pos is a byte offset into the source, converted to line/column for diagnostics.
type Pos int

// Pos returns the position as a Pos.
func (p Pos) Pos() Pos { return p }

// File is a parsed .goi file. Exactly one root element, after an optional
// preamble of `import`, `props`, `store` and `type` declarations.
type File struct {
	// Src is the path the file was read from, for diagnostics. Empty for a file
	// parsed from memory.
	Src string
	// Imports lists the fragments this file pulls in, in source order.
	Imports []Import
	// Props declares the values a fragment expects from its instance. A file
	// with props is a fragment: its root may be any element, not just Window.
	Props []Prop
	// Stores is the app's named stores. A file declares at most one; the asset
	// loader merges the stores of every file it reads plus the global
	// `*.store.goi` files into the tree it builds.
	Stores []DataStore
	// Setups holds the `setup { ... }` blocks, one per file. Code is the Go
	// source between the braces, kept verbatim for the interpreter.
	Setups []Setup
	// Shapes is one `type Name struct { ... }` per row type a for loop can walk.
	Shapes []DataShape
	// Fragment records a `$children` slot. A file that has one is a fragment
	// too: it is opened on its own only to preview it, without children.
	Fragment bool
	Root     *Element
	// Comments lists every comment in source order. The parser keeps them only
	// for the formatter; nothing downstream reads them.
	Comments []Comment
	// PropsAt and StoreAt are the positions of the `props` and `store`
	// keywords, so a comment before the block stays outside it.
	PropsAt, StoreAt Pos
}

// Comment is one `// …` or `/* … */` with its span in the source.
type Comment struct {
	At, End Pos
	Text    string
	// Block distinguishes `/* … */` from a line comment.
	Block bool
}

// CommentAt returns the comment that starts at pos.
func (f *File) CommentAt(pos Pos) *Comment {
	if f == nil {
		return nil
	}
	for i := range f.Comments {
		if f.Comments[i].At == pos {
			return &f.Comments[i]
		}
	}
	return nil
}

// IsFragment reports whether the file is meant to be imported rather than
// opened as a window: it declares props or a `$children` slot.
func (f *File) IsFragment() bool { return len(f.Props) > 0 || f.Fragment }

// Setup is one `setup { ... }` block: Go declarations whose names are visible
// to the elements of the file it was written in.
type Setup struct {
	Src string
	// At is the `setup` keyword, Body is the first byte after `{`, and End is
	// just past the closing `}`. Line is the 1-based line Body starts on.
	At, Body, End Pos
	Line          int
	Code          string
	// Props is the owning file's props block, so setup code can read the
	// values its fragment instance passed.
	Props []Prop
}

// Import is `import Sidebar "./Sidebar.goi"`, or `import "./Sidebar.goi"`
// when the alias follows the file's base name.
type Import struct {
	Path  string // as written, relative to the importing file
	Alias string // the element name that instantiates the fragment
	At    Pos
	// AliasAt is the position of the alias, for diagnostics. An implicit alias
	// points at the quoted path, because that is what the design wrote.
	AliasAt Pos
	// Implicit marks `import "path"`, whose alias comes from the file name.
	Implicit bool
}

// TypeKind is the shape of a declared type.
type TypeKind int

// Type kinds. A type is written the way Go writes it.
const (
	// TypeScalar is a primitive such as `string`, `int` or `float64`.
	TypeScalar TypeKind = iota
	// TypeSlice is `[]T`.
	TypeSlice
	// TypeMap is `map[K]V`.
	TypeMap
	// TypeFunc is `func(a string) bool`.
	TypeFunc
)

// Type is a Go-like type expression: `string`, `[]User`, `map[string]int` or
// `func(id string)`.
type Type struct {
	Kind TypeKind
	// Name is the scalar's name, or the map's key type.
	Name string
	// Elem is the slice element type or the map value type.
	Elem *Type
	// Args are a func's parameters, and Result is its single return type, if
	// any. A store handler may return a value that setup code reads.
	Args   []Field
	Result *Type
	// Variadic marks a func parameter written `...T`; the type itself is T.
	Variadic bool
	// At is the position of the type as written, for diagnostics.
	At Pos
}

// IsScalar reports whether the type is a named primitive.
func (t *Type) IsScalar() bool { return t != nil && t.Kind == TypeScalar }

// Scalar returns the scalar name, or "" for a composite.
func (t *Type) Scalar() string {
	if t == nil || t.Kind != TypeScalar {
		return ""
	}
	return t.Name
}

// variadicElem writes the element type without the variadic marker, so
// `...[]string` keeps its slice form.
func (t *Type) variadicElem() string {
	c := *t
	c.Variadic = false
	return c.String()
}

// String writes the type back the way the file spells it.
func (t *Type) String() string {
	if t == nil {
		return "?"
	}
	if t.Variadic {
		return "..." + t.variadicElem()
	}
	switch t.Kind {
	case TypeSlice:
		return "[]" + t.Elem.String()
	case TypeMap:
		return "map[" + t.Name + "]" + t.Elem.String()
	case TypeFunc:
		var b strings.Builder
		b.WriteString("func(")
		for i, a := range t.Args {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(a.Name + " " + a.Type.String())
		}
		b.WriteString(")")
		if t.Result != nil {
			b.WriteString(" " + t.Result.String())
		}
		return b.String()
	}
	return t.Name
}

// Field is one declaration: a store field, a props entry, a shape field or
// a handler parameter. The four are aliases of this type, so one parser, one
// validator and one completion path serve all of them.
type Field struct {
	Name   string
	NameAt Pos
	Type   Type
	// At is the type's position, for diagnostics.
	At Pos
	// Raw marks an inline capture that must keep the Go value it came from,
	// rather than the map form the tree uses for a design row.
	Raw bool
}

// DataField is one field of a shape, or a handler parameter.
type DataField = Field

// Prop is one entry of a fragment's `props { title string }` block.
type Prop = Field

// DataStore is `store Auth { username string }`, the values and handlers one
// named store exposes. Src is the file that declared it, and Global marks a
// `*.store.goi` store every file may read.
type DataStore struct {
	Name   string
	NameAt Pos
	Fields []Field
	// At is the opening brace, Close the closing one.
	At, Close Pos
	Src       string
	Global    bool
}

// DataShape is `type ticket struct { title string }`, the row type a for loop walks.
type DataShape struct {
	Name   string
	NameAt Pos
	Fields []Field
	// At is the opening brace, Close the closing one.
	At, Close Pos
	// Src is the file that declares the shape, set when the parser was given
	// a name. The loader merges shapes from store files, so a hover or a jump
	// needs to know which file the offsets belong to.
	Src string
}

// Shape returns the named shape, or nil.
func (f *File) Shape(name string) *DataShape {
	if f == nil {
		return nil
	}
	for i := range f.Shapes {
		if f.Shapes[i].Name == name {
			return &f.Shapes[i]
		}
	}
	return nil
}

// Store returns the named store, or nil.
func (f *File) Store(name string) *DataStore {
	if f == nil {
		return nil
	}
	for i := range f.Stores {
		if f.Stores[i].Name == name {
			return &f.Stores[i]
		}
	}
	return nil
}

// StoreFor returns the store a file may read: the named global store, or the
// local store declared in src. A local store from another file is not visible.
func (f *File) StoreFor(name, src string) *DataStore {
	st := f.Store(name)
	if st == nil {
		return nil
	}
	if st.Global || st.Src == src {
		return st
	}
	return nil
}

// Field returns the named field of the store, or nil.
func (s *DataStore) Field(name string) *Field {
	if s == nil {
		return nil
	}
	for i := range s.Fields {
		if s.Fields[i].Name == name {
			return &s.Fields[i]
		}
	}
	return nil
}

// Prop returns the named prop, or nil.
func (f *File) Prop(name string) *Prop {
	if f == nil {
		return nil
	}
	for i := range f.Props {
		if f.Props[i].Name == name {
			return &f.Props[i]
		}
	}
	return nil
}

// BlockKind identifies a control block.
type BlockKind int

// Block kinds. Both are written the way Go writes them.
const (
	// BlockIf is `if cond { ... } else if cond { ... } else { ... }`.
	BlockIf BlockKind = iota
	// BlockFor is `for i, v := range list { ... }`.
	BlockFor
	// BlockSwitch is `switch expr { case a, b: ... default: ... }`.
	BlockSwitch
	// BlockContinue and BlockBreak are the loop statements `continue` and
	// `break`. They have no arms and no body.
	BlockContinue
	BlockBreak
)

// Block is a control block inside an element body. Its arms are built and
// toggled at runtime; a design file declares no logic of its own.
type Block struct {
	Kind BlockKind
	// At is the position of the `if` or `for` keyword, for diagnostics.
	At Pos
	// Close is the position of the '}' that ends the block.
	Close Pos
	// Src names the file this block came from.
	Src string
	// CallerSrc and CallerScope mark a block whose range or condition came from
	// a fragment caller's props, so setup names resolve in the caller's context.
	CallerSrc   string
	CallerScope string
	// Branches holds the `if`, `else if` and `else` arms in source order. Only
	// the last one may have a nil Cond, which is the else arm. A for block has
	// exactly one arm with a nil Cond; a switch block's arms carry Vals instead,
	// and its default arm has neither.
	Branches []Branch
	// KeyVar, ValVar and Range belong to BlockFor: `for key, val := range X`.
	// A name is "" when the design did not write it and "_" when it is
	// deliberately ignored.
	KeyVar string
	KeyAt  Pos
	ValVar string
	ValAt  Pos
	// Range is the value the loop walks: a list reference, a map reference or
	// a number. RangeAt is its position.
	Range   Value
	RangeAt Pos
	// Subject and SubjectAt belong to BlockSwitch: the value every case arm is
	// compared against.
	Subject   Value
	SubjectAt Pos
}

// Branch is one arm of a block.
type Branch struct {
	// Cond is the arm's condition, or nil for `else`.
	Cond Value
	// Vals are a switch arm's case values, in source order. Nil on the default
	// arm, and on every arm of an if or a for.
	Vals []Value
	// At is the position of the arm's '{', or of its `case`/`default` keyword.
	At Pos
	// Members are the arm's properties, elements and blocks, in source order.
	Members []Member
}

// LoopKey is the name the key is bound to, or "" when it is ignored.
func (b *Block) LoopKey() string {
	if b == nil || b.KeyVar == "_" {
		return ""
	}
	return b.KeyVar
}

// LoopVal is the name the value is bound to, or "" when it is ignored.
func (b *Block) LoopVal() string {
	if b == nil || b.ValVar == "_" {
		return ""
	}
	return b.ValVar
}

// Element is `Name { members... }`.
type Element struct {
	Name   string
	NameAt Pos
	Open   Pos // position of '{'
	Close  Pos // position of '}'
	// Src names the file this element came from. Pos values on this element are
	// offsets into that file, not into the file being built.
	Src string
	// Scope names the fragment instance that owns this element, empty for the
	// entry page. Two calls of one fragment get distinct scopes, so their setup
	// variables do not mix.
	Scope string
	// Members preserves source order so instantiation and error messages are
	// predictable. Use Props/Children to read them by kind.
	Members []Member
	// Resolved marks an element the loader has finished with: its imports are
	// expanded and its instance is a concrete schema element. A later pass must
	// not resolve it again, or a child written in one file could be read as a
	// fragment call of the file it was passed into.
	Resolved bool
	// InstanceProps holds the values this fragment instance passed for its
	// props block. Asset expansion fills it on the fragment's root; setup reads
	// them per instance.
	InstanceProps map[string]InstanceProp
}

// InstanceProp is one prop value a fragment instance passed.
type InstanceProp struct {
	Value Value
	// Src is the file the value was written in, so a reference to that file's
	// setup resolves there. Scope is the caller's fragment instance, when the
	// value names a setup function in a fragment.
	Src   string
	Scope string
}

// Props returns the element's properties in source order.
func (e *Element) Props() []*Property {
	var out []*Property
	for _, m := range e.Members {
		if p, ok := m.(*Property); ok {
			out = append(out, p)
		}
	}
	return out
}

// Children returns the element's child elements in source order.
func (e *Element) Children() []*Element {
	var out []*Element
	for _, m := range e.Members {
		if c, ok := m.(*Element); ok {
			out = append(out, c)
		}
	}
	return out
}

// WalkElements calls fn for e and every element below it, including the ones
// inside block branches, parents before children.
func WalkElements(e *Element, fn func(*Element)) {
	if e == nil {
		return
	}
	fn(e)
	for _, m := range e.Members {
		switch x := m.(type) {
		case *Element:
			WalkElements(x, fn)
		case *Block:
			walkBlockElements(x, fn)
		}
	}
}

// walkBlockElements is WalkElements for a block that is itself a member.
func walkBlockElements(b *Block, fn func(*Element)) {
	for _, br := range b.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *Element:
				WalkElements(x, fn)
			case *Block:
				walkBlockElements(x, fn)
			}
		}
	}
}

// Prop returns the last property with the given name, or nil.
func (e *Element) Prop(name string) *Property {
	var found *Property
	for _, m := range e.Members {
		if p, ok := m.(*Property); ok && p.Name == name {
			found = p
		}
	}
	return found
}

// Member is a *Property, an *Element or a *Block.
type Member interface{ member() }

func (*Property) member() {}
func (*Element) member()  {}
func (*Block) member()    {}

// Property is `Name: Value`.
type Property struct {
	Name   string
	NameAt Pos
	Value  Value
	// Src names the file this property was written in. It differs from the
	// element's Src when an instance overrides a fragment property.
	Src string
	// CallerSrc and CallerScope mark a property whose value came from a fragment
	// caller (an override or a substituted prop), so setup names resolve in the
	// caller's file and instance.
	CallerSrc   string
	CallerScope string
}

// ValueKind identifies the type of a literal.
type ValueKind int

// Value kinds.
const (
	StringKind ValueKind = iota
	NumberKind
	BoolKind
	ColorKind
	IdentKind
	NilKind
	MapKind
	PercentKind
	RefKind
	BinaryKind
	UnaryKind
	TernaryKind
	CallKind
	ShadowKind
	RotateKind
	ScaleKind
	TransitionKind
	EffectKind
	ModifierValueKind
	ListKind
	SlotRefKind
	FuncLitKind
	DurationKind
	ThemeTransitionKind
	IndexKind
)

// Value is a property literal. The concrete type is one of *String,
// *Number, *Bool, *Color, *Ident, *Map, *Percent, *Ref, *Binary, *Shadow,
// *Transition, *List or *Duration.
type Value interface {
	Kind() ValueKind
	Pos() Pos
}

// String is a quoted string literal.
type String struct {
	At  Pos
	Val string
}

// Number is an integer or floating point literal.
type Number struct {
	At  Pos
	Val float64
}

// Bool is `true` or `false`.
type Bool struct {
	At  Pos
	Val bool
}

// Color is a `#rgb`, `#rrggbb` or `#rrggbbaa` literal, already expanded to
// 0xRRGGBBAA, or a CSS colour name the parser resolved to the same form.
type Color struct {
	At   Pos
	RGBA uint32
	// Name keeps the CSS name the design wrote, when it wrote one, so the
	// formatter can put `gray / 50` back instead of a hex spelling.
	Name       string
	NameQuoted bool
	// Opacity and HasOpacity preserve a `/ 0-100` suffix so the formatter can
	// write it back; RGBA already has the alpha it produced.
	Opacity    float64
	HasOpacity bool
}

// List is `[a, b, c]`: a property whose value is a list, such as a chart's
// categories, values or slice colours. The items are ordinary values, so a
// colour in one may be a literal or a `theme.` role.
type List struct {
	At    Pos
	Items []Value
}

// Transition is `width 500ms ease-out 100ms, height 500ms`: the properties a
// node animates when their value changes, with how long each takes. `all` is
// the wildcard every property falls back to.
type Transition struct {
	At      Pos
	Entries []TransitionEntry
}

// TransitionEntry is one property, its duration, and the optional timing
// function and delay that follow it.
type TransitionEntry struct {
	Property string
	Duration time.Duration
	// Timing is a CSS timing function: linear, ease, ease-in, ease-out or
	// ease-in-out. Empty keeps the default curve.
	Timing string
	Delay  time.Duration
}

// Effect is `fade { delay: 200ms duration: 200ms }`: how an element enters or
// leaves when its visibility changes. The name picks the effect and the entries
// are its parameters; both are validated against the schema, so an unknown name
// or key is a diagnostic rather than a silently ignored line.
type Effect struct {
	At      Pos
	Name    string
	Entries []EffectEntry
}

// EffectEntry is one parameter of an Effect: `delay: 200ms`, `x: 100`,
// `axis: y`.
type EffectEntry struct {
	At    Pos
	Key   string
	KeyAt Pos
	Value Value
}

// Kind implements Value.
func (*Effect) Kind() ValueKind { return EffectKind }

// Pos implements Value.
func (e *Effect) Pos() Pos { return e.At }

// Kind implements Value.
func (*Transition) Kind() ValueKind { return TransitionKind }

// Pos implements Value.
func (t *Transition) Pos() Pos { return t.At }

// Kind implements Value.
func (*List) Kind() ValueKind { return ListKind }

// Pos implements Value.
func (l *List) Pos() Pos { return l.At }

// ThemeTransition is `crossfade 500ms` or `none`: how a new scheme arrives.
type ThemeTransition struct {
	At       Pos
	Name     string
	Duration time.Duration
}

// Kind implements Value.
func (*ThemeTransition) Kind() ValueKind { return ThemeTransitionKind }

// Pos implements Value.
func (t *ThemeTransition) Pos() Pos { return t.At }

// Duration is `500ms` or `1s`, used by a property measured in time.
type Duration struct {
	At  Pos
	Val time.Duration
}

// Kind implements Value.
func (*Duration) Kind() ValueKind { return DurationKind }

// Pos implements Value.
func (d *Duration) Pos() Pos { return d.At }

// Nil is the `nil` literal, which clears a property whose default means
// "inherit" (a margin side, a border side, a Positioned offset).
type Nil struct {
	At Pos
}

// Kind implements Value.
func (*Nil) Kind() ValueKind { return NilKind }

// Pos implements Value.
func (n *Nil) Pos() Pos { return n.At }

// Ident is a bare identifier, used for enums and for the string-like `id`.
type Ident struct {
	At  Pos
	Val string
}

// Map is `{ key: value, ... }`, the responsive form of a property value.
type Map struct {
	At      Pos
	Entries []MapEntry
}

// MapEntry is one `key: value` pair inside a Map.
type MapEntry struct {
	Key   string
	KeyAt Pos
	Value Value
}

// ModifierKind is the keyword of a `responsive { ... }`, `conditional { ... }`
// or `state { ... }` value.
type ModifierKind int

// Modifier kinds.
const (
	// ModifierResponsive is `responsive { base: 8, md: 16 }`: the value follows
	// the window width.
	ModifierResponsive ModifierKind = iota
	// ModifierConditional is `conditional { store.Auth.narrow: 10 }`: the first
	// true condition picks the value.
	ModifierConditional
	// ModifierState is `state { hover: #ff0000 }`: the value follows the
	// element's interaction state.
	ModifierState
)

// String returns the keyword as written.
func (k ModifierKind) String() string {
	switch k {
	case ModifierConditional:
		return "conditional"
	case ModifierState:
		return "state"
	default:
		return "responsive"
	}
}

// Modifier is a keyword-led value block. Responsive entries key a breakpoint
// name to a value, state entries key an interaction state to a value, and
// conditional entries pair a condition with the value it selects. Any entry
// value may be another modifier, so the three forms nest.
type Modifier struct {
	At      Pos
	Form    ModifierKind
	Entries []ModifierEntry
}

// ModifierEntry is one line of a Modifier. Key and KeyAt are the breakpoint or
// state name; Value is the result in every form, and Cond is the condition of a
// conditional entry. A conditional `default: value` entry has Key "default" and
// no Cond.
type ModifierEntry struct {
	At    Pos
	Key   string
	KeyAt Pos
	Value Value
	Cond  Value
}

// Percent is `<number>%`, relative to the space the parent offers. Only width
// and height accept it.
type Percent struct {
	At  Pos
	Val float64
}

// Ref is `id.property`, a read of another element's property. Path carries the
// fields a shape value is walked through, so `store.Auth.device.Name` keeps reading
// the shape row the store holds.
type Ref struct {
	At   Pos
	ID   string
	Prop string
	// Path is every field after Prop, in the order written.
	Path []string
	// Src is the file the reference was written in. The loader sets it on a
	// value substituted for a fragment's prop, so a store local to the caller
	// stays visible where the instance wrote it.
	Src string
	// Alpha is a colour reference's `/ 0-100` opacity, and HasAlpha tells 0
	// apart from "no suffix". Only theme and customColor references use it.
	Alpha    float64
	HasAlpha bool
}

// Index is `map[key]` or `list[i]`, a read of one entry of a value the design
// already names. The map is a string-keyed one, as a store map is.
type Index struct {
	At   Pos
	Base Value
	Key  Value
}

// Kind implements Value.
func (*Index) Kind() ValueKind { return IndexKind }

// Pos implements Value.
func (x *Index) Pos() Pos { return x.At }

// SlotRef is `$name` in a value, the argument of len: it counts the elements an
// instance passed to that slot. It is only legal inside a fragment, and the
// loader replaces it with the number before the tree is built.
type SlotRef struct {
	At   Pos
	Name string // with the '$', as written
}

// Kind implements Value.
func (*SlotRef) Kind() ValueKind { return SlotRefKind }

// Pos implements Value.
func (s *SlotRef) Pos() Pos { return s.At }

// FuncLit is an inline Go function value: `func(value string) { props.save(value) }`.
// Params and Result are the signature the design wrote; Body is the raw Go
// source between the braces, interpreted by the setup engine.
type FuncLit struct {
	At     Pos
	Params []Field
	Result *Type
	Body   string
	BodyAt Pos
	End    Pos
	// Src is the file the literal was written in, so its body compiles in that
	// file's setup program even after a fragment copies it.
	Src string
	// Props is the owning file's props block. A file with inline functions but
	// no setup still needs it for the generated program.
	Props []Prop
	// Captures are the loop variables the body reads, filled by the validator.
	// The runtime hands their values to the compiled closure factory.
	Captures []Field
}

// Kind implements Value.
func (*FuncLit) Kind() ValueKind { return FuncLitKind }

// Pos implements Value.
func (f *FuncLit) Pos() Pos { return f.At }

// Call is a function call: `store.Auth.onOpen(post.id)` as the whole value of an
// event property, or a builtin such as `formatf("%d items", count)` in a value.
// A handler call's arguments are evaluated when the event fires.
type Call struct {
	At     Pos
	Callee *Ref
	// Name is the bare function name for a builtin call (`formatf`), and empty
	// when Callee names a store handler.
	Name string
	Args []Value
	// CallerSrc and CallerScope mark a call substituted for a fragment's
	// `props.handler`: the callee is a setup function in the caller's file.
	CallerSrc   string
	CallerScope string
}

// Binary is an expression: Left Op Right. Op is one of "+", "-", "*", "/",
// "%", "==", "!=", "<", "<=", ">", ">=", "&&", "||".
type Binary struct {
	At    Pos
	Op    string
	Left  Value
	Right Value
}

// Unary is `!x` or `-x`.
type Unary struct {
	At Pos
	Op string
	X  Value
}

// Shadow is the value of a `shadow:` property: one or more layers separated by
// commas. It is written the way CSS writes a shadow, without quotes:
//
//	shadow: 2 2 5 primary, 0 0 8 #FF0000 inset
//
// A layer is `x y [blur [spread]] [color] [inset]`, so the examples in the docs
// read exactly like the CSS it borrows from.
type Shadow struct {
	At     Pos
	Layers []ShadowLayer
}

// ShadowLayer is one shadow in a Shadow value. Zero Blur is a hard edge, zero
// Spread keeps the shape's size, and a nil Color means the theme's shadow
// colour.
type ShadowLayer struct {
	At           Pos
	X, Y         float64
	Blur, Spread float64
	Color        Value // *Color or *Ident; nil for the theme's shadow colour
	// Inset is the trailing keyword: the shadow is drawn inside the shape, the
	// way CSS box-shadow paints it.
	Inset bool
}

// Rotate is a CSS `rotate` value: `none`, `90deg`, `x 90deg` or a vector plus an
// angle. Angle is in degrees; Axis is "x", "y", "z" or empty, and Vector carries
// the three numbers of the vector form.
type Rotate struct {
	At     Pos
	Axis   string
	Vector [3]float64
	Angle  float64
}

// Kind implements Value.
func (r *Rotate) Kind() ValueKind { return RotateKind }

// Pos implements Value.
func (r *Rotate) Pos() Pos { return r.At }

// Scale is a CSS `scale` value: `none`, one factor, two (x, y) or three
// (x, y, z). A percentage is written `50%` and stored as 0.5, the factor CSS
// computes; one value scales both axes equally.
type Scale struct {
	At      Pos
	X, Y, Z float64
}

// Kind implements Value.
func (s *Scale) Kind() ValueKind { return ScaleKind }

// Pos implements Value.
func (s *Scale) Pos() Pos { return s.At }

// Ternary is `cond ? then : else`.
type Ternary struct {
	At         Pos
	Cond       Value
	Then, Else Value
}

// Kind implementations.

func (s *String) Kind() ValueKind   { return StringKind }
func (n *Number) Kind() ValueKind   { return NumberKind }
func (b *Bool) Kind() ValueKind     { return BoolKind }
func (c *Color) Kind() ValueKind    { return ColorKind }
func (i *Ident) Kind() ValueKind    { return IdentKind }
func (m *Map) Kind() ValueKind      { return MapKind }
func (p *Percent) Kind() ValueKind  { return PercentKind }
func (r *Ref) Kind() ValueKind      { return RefKind }
func (b *Binary) Kind() ValueKind   { return BinaryKind }
func (u *Unary) Kind() ValueKind    { return UnaryKind }
func (t *Ternary) Kind() ValueKind  { return TernaryKind }
func (c *Call) Kind() ValueKind     { return CallKind }
func (s *Shadow) Kind() ValueKind   { return ShadowKind }
func (m *Modifier) Kind() ValueKind { return ModifierValueKind }

// Pos implementations.

func (s *String) Pos() Pos  { return s.At }
func (n *Number) Pos() Pos  { return n.At }
func (b *Bool) Pos() Pos    { return b.At }
func (c *Color) Pos() Pos   { return c.At }
func (i *Ident) Pos() Pos   { return i.At }
func (m *Map) Pos() Pos     { return m.At }
func (p *Percent) Pos() Pos { return p.At }
func (r *Ref) Pos() Pos     { return r.At }

// Text is the reference as written: `store.Auth.selectedDevice.Name`.
func (r *Ref) Text() string {
	out := r.ID + "." + r.Prop
	for _, f := range r.Path {
		out += "." + f
	}
	return out
}

// End is the position just past the last field, so a diagnostic underlines the
// whole reference.
func (r *Ref) End() Pos {
	n := len(r.ID) + 1 + len(r.Prop)
	for _, f := range r.Path {
		n += 1 + len(f)
	}
	return r.At + Pos(n)
}
func (b *Binary) Pos() Pos   { return b.At }
func (u *Unary) Pos() Pos    { return u.At }
func (t *Ternary) Pos() Pos  { return t.At }
func (c *Call) Pos() Pos     { return c.At }
func (s *Shadow) Pos() Pos   { return s.At }
func (m *Modifier) Pos() Pos { return m.At }
