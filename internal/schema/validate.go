package schema

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"regexp"
	"sort"
	"strings"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/syntax"
)

// idPattern accepts a scoped id: an instance prefixes the ids it owns with its
// own name, so `card1.title` is a normal id after expansion.
var idPattern = regexp.MustCompile(`^[a-z][A-Za-z0-9_]*(\.[a-z][A-Za-z0-9_]*)*$`)

// Result is what validation learned that instantiation cannot recompute cheaply.
type Result struct {
	// IDs maps each element to its resolved id, for the elements that have one.
	IDs map[*syntax.Element]string
}

// Validate checks the AST against the schema, reporting every problem rather
// than stopping at the first. The AST itself is never modified.
//
// Any element may be the root: a fragment is a piece of a design, not a window.
// Use ValidateEntry for the file a program loads.
func Validate(f *syntax.File) (*Result, syntax.Diagnostics) {
	return validateFile(f, false)
}

// validateFile is the shared body. entry adds the rules that only hold for the file
// a program opens: a Window root, and no `props.name` left unexpanded.
func validateFile(f *syntax.File, entry bool) (*Result, syntax.Diagnostics) {
	if f == nil || f.Root == nil {
		return nil, syntax.Diagnostics{{Message: "the file has no root element"}}
	}
	v := &validator{
		file:         f,
		ids:          map[*syntax.Element]string{},
		elems:        map[string]*syntax.Element{},
		parentOf:     map[*syntax.Element]*syntax.Element{},
		seen:         map[string]syntax.Pos{},
		entry:        entry,
		funcCaptures: map[string][]syntax.Field{},
	}
	if _, ok := Lookup(f.Root.Name); !ok {
		v.elementUnknown(f.Root)
	}
	v.setupFuncs, v.setupValues = setupDecls(f)
	v.checkStores()
	v.checkProps()
	v.walk(f.Root, "")
	if at, ok := v.secondRouter(f.Root); ok {
		v.add(at, at+syntax.Pos(len("Router")), "a window can have one Router", "")
	}
	if v.diag.Empty() {
		v.walkRefs(f.Root)
	}
	if !v.diag.Empty() {
		return nil, v.diag
	}
	return &Result{IDs: v.ids}, nil
}

// secondRouter reports the second Router in the file. A window has one Router,
// which the `router` handle and Window.Router address.
func (v *validator) secondRouter(root *syntax.Element) (syntax.Pos, bool) {
	first, second := syntax.Pos(-1), syntax.Pos(-1)
	add := func(at syntax.Pos) {
		switch {
		case first < 0 || at < first:
			second, first = first, at
		case second < 0 || at < second:
			second = at
		}
	}
	if root != nil && root.Name == "Router" {
		add(root.NameAt)
	}
	for e := range v.parentOf {
		if e.Name == "Router" {
			add(e.NameAt)
		}
	}
	return second, second >= 0
}

// ValidateStore checks a `*.store.goi` file: exactly one store, its fields and
// types, and no root, props or setup.
func ValidateStore(f *syntax.File) (*Result, syntax.Diagnostics) {
	if f == nil {
		return nil, syntax.Diagnostics{{Message: "the store file has no declarations"}}
	}
	v := &validator{file: f, entry: true}
	if len(f.Stores) == 0 {
		v.add(0, 1, "a .store.goi file must declare one store", "")
	}
	if f.Root != nil {
		v.add(f.Root.NameAt, f.Root.Open+1, "a .store.goi file declares a store, not a window", "")
	}
	if len(f.Props) > 0 {
		v.add(f.PropsAt, f.PropsAt+syntax.Pos(len("props")), "a .store.goi file cannot declare props", "")
	}
	if len(f.Setups) > 0 {
		v.add(f.Setups[0].At, f.Setups[0].At+syntax.Pos(len("setup")), "a .store.goi file cannot declare a setup block", "")
	}
	v.checkStores()
	if !v.diag.Empty() {
		return nil, v.diag
	}
	return &Result{}, nil
}

// ValidateEntry is Validate plus the rule that an entry point must be a Window,
// because that is what a program opens.
func ValidateEntry(f *syntax.File) (*Result, syntax.Diagnostics) {
	res, diag := validateFile(f, true)
	if f == nil || f.Root == nil || !diag.Empty() {
		return res, diag
	}
	if f.Root.Name != "Window" {
		return res, syntax.Diagnostics{{
			Pos:     f.Root.NameAt,
			End:     f.Root.Close,
			Src:     f.Root.Src,
			Message: fmt.Sprintf("the root element must be Window, not %s", f.Root.Name),
			Hint:    syntax.Suggest(f.Root.Name, RootNames()),
		}}
	}
	return res, nil
}

type validator struct {
	ids   map[*syntax.Element]string
	elems map[string]*syntax.Element
	// parentOf is the element that encloses each one, which is what a
	// `parent` reference in an expression reads. A block or a slot is not an
	// element, so it does not sit between the two.
	parentOf map[*syntax.Element]*syntax.Element
	cur      *syntax.Element
	seen     map[string]syntax.Pos
	diag     syntax.Diagnostics
	// src is the file the element being validated came from, so a diagnostic
	// lands in the right file after imports are expanded.
	src string
	// entry reports `props.name` refs, which are legal only in a fragment.
	entry bool
	// file supplies the data declarations an {#each} walks.
	file *syntax.File
	// scopes is the stack of loop variables in scope, innermost last.
	scopes []map[string]*syntax.DataShape
	// loopTypes holds the primitive type of each loop variable that is not a
	// row: a slice's index, a map's key, or a scalar element. It is what lets
	// `store.Auth.onPick(i)` type-check the way Go does.
	loopTypes []map[string]*syntax.Type
	// loopNames holds every loop variable in scope, including one whose type
	// the checker cannot resolve, so a bare name still reads a variable rather
	// than the literal word a string property would take.
	loopNames []map[string]bool
	// loopDepth is non-zero inside a for body, where continue and break are
	// legal.
	loopDepth int
	// setupFuncs and setupValues are the names a file's setup blocks declare,
	// so a value can call or read them where a literal would be expected.
	setupFuncs  map[string]setupSig
	setupValues map[string]*syntax.Type
	// funcCaptures caches the loop variables each inline function captures,
	// keyed by its source position. A fragment copies one literal into both
	// its props and its body, and the caller's loop is only in scope at the
	// first copy.
	funcCaptures map[string][]syntax.Field
	// keyProps marks the key properties a loop body may write: a row's direct
	// children. Any other key has no row to name.
	keyProps map[*syntax.Property]bool
}

func (v *validator) add(at, end syntax.Pos, msg, hint string) {
	v.diag = append(v.diag, syntax.Diagnostic{Pos: at, End: end, Message: msg, Hint: hint, Src: v.src})
}

// addIn is add for a position that belongs to a specific file, which is the case
// when an instance overrides a fragment property.
func (v *validator) addIn(src string, at, end syntax.Pos, msg, hint string) {
	v.diag = append(v.diag, syntax.Diagnostic{Pos: at, End: end, Message: msg, Hint: hint, Src: src})
}

// scalarTypes are the primitive names a declaration may use. They are Go's
// primitives plus `color`, which the design needs and Go spells as a uint32.
var scalarTypes = []string{
	"bool", "string", "color",
	"int", "int8", "int16", "int32", "int64",
	"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
	"float32", "float64", "byte", "rune",
}

// numericTypes are the declared types that become a number in a design.
var numericTypes = []string{
	"int", "int8", "int16", "int32", "int64",
	"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
	"float32", "float64", "byte", "rune",
}

// isNumericType reports whether a declared type is a Go number.
func isNumericType(name string) bool {
	for _, n := range numericTypes {
		if n == name {
			return true
		}
	}
	return false
}

// TypeOf maps a declared type to the value type a property checks against.
// The second result is false for a slice, a map or a handler, which are not
// values a property can read.
func TypeOf(t *syntax.Type) (ValueType, bool) {
	if t == nil || t.Kind != syntax.TypeScalar {
		return TypeString, false
	}
	switch t.Name {
	case "bool":
		return TypeBool, true
	case "string":
		return TypeString, true
	case "color":
		return TypeColor, true
	}
	if isNumericType(t.Name) {
		return TypeNumber, true
	}
	return TypeString, false
}

// checkStores validates the store declarations and the row types they name.
// A file may declare one store; names are unique across the whole app, so a
// second declaration is reported here as well as by the parser and loader.
func (v *validator) checkStores() {
	v.src = ""
	seenShape := map[string]syntax.Pos{}
	for _, sh := range v.file.Shapes {
		if at, dup := seenShape[sh.Name]; dup {
			_ = at
			v.add(sh.NameAt, sh.NameAt+syntax.Pos(len(sh.Name)), fmt.Sprintf("duplicate type %q", sh.Name), "")
			continue
		}
		seenShape[sh.Name] = sh.NameAt
		seenField := map[string]bool{}
		for _, f := range sh.Fields {
			v.src = ""
			if seenField[f.Name] {
				v.add(f.NameAt, f.NameAt+syntax.Pos(len(f.Name)), fmt.Sprintf("%s repeats the field %q", sh.Name, f.Name), "")
			}
			seenField[f.Name] = true
			v.checkType(f.Type, "field "+sh.Name+"."+f.Name)
		}
	}
	seenName := map[string]syntax.DataStore{}
	perFile := map[string]string{}
	for _, st := range v.file.Stores {
		if prev, dup := perFile[st.Src]; dup {
			v.add(st.NameAt, st.NameAt+syntax.Pos(len(st.Name)),
				fmt.Sprintf("a file may declare only one store; %q is already the store of this file", prev), "")
		} else {
			perFile[st.Src] = st.Name
		}
		if prev, dup := seenName[st.Name]; dup {
			v.add(st.NameAt, st.NameAt+syntax.Pos(len(st.Name)),
				fmt.Sprintf("store %q is already declared in %s", st.Name, prev.Src), "")
			continue
		}
		seenName[st.Name] = st
		if reservedDeclName(st.Name) {
			v.add(st.NameAt, st.NameAt+syntax.Pos(len(st.Name)), fmt.Sprintf("%q is a reserved name", st.Name), "")
		}
		seenField := map[string]bool{}
		for _, f := range st.Fields {
			v.src = ""
			if seenField[f.Name] {
				v.add(f.NameAt, f.NameAt+syntax.Pos(len(f.Name)),
					fmt.Sprintf("%s repeats the field %q", st.Name, f.Name), "")
			}
			seenField[f.Name] = true
			if reservedDeclName(f.Name) {
				v.add(f.NameAt, f.NameAt+syntax.Pos(len(f.Name)), fmt.Sprintf("%q is a reserved name", f.Name), "")
			}
			v.checkType(f.Type, "store "+st.Name+"."+f.Name)
		}
	}
}

// reservedDeclName reports a name a store or field may not use because the
// design language already gives it a meaning.
func reservedDeclName(name string) bool {
	switch name {
	case "data", "bridge", "store", "props", "app", "window", "formatf", "t", "event":
		return true
	}
	return false
}

// checkType validates one declared type: a primitive, a slice or map of one, a
// declared shape (or a slice of one), or a func whose parameters are primitives.
func (v *validator) checkType(t syntax.Type, what string) {
	v.src = ""
	switch t.Kind {
	case syntax.TypeSlice:
		if t.Elem == nil {
			return
		}
		if t.Elem.Kind == syntax.TypeScalar && v.file.Shape(t.Elem.Name) == nil && !isPrimitive(t.Elem.Name) {
			v.add(t.Elem.At, t.Elem.At+syntax.Pos(len(t.Elem.Name)),
				fmt.Sprintf("%s: unknown type %q", what, t.Elem.Name),
				syntax.Suggest(t.Elem.Name, append(scalarTypes, shapeNames(v.file)...)))
			return
		}
		v.checkType(*t.Elem, what)
	case syntax.TypeMap:
		if t.Name != "string" {
			v.add(t.At, t.At+syntax.Pos(len("map")),
				fmt.Sprintf("%s: a map key must be a string, not %q", what, t.Name), "")
		}
		if t.Elem != nil {
			v.checkType(*t.Elem, what)
		}
	case syntax.TypeFunc:
		for i, a := range t.Args {
			v.checkType(a.Type, what)
			if a.Type.Kind == syntax.TypeFunc {
				v.add(a.At, a.At+syntax.Pos(len(a.Type.String())),
					fmt.Sprintf("handler parameter %q cannot be a function", a.Name), "")
			}
			if a.Type.Variadic && i != len(t.Args)-1 {
				v.add(a.At, a.At+syntax.Pos(len(a.Type.String())),
					fmt.Sprintf("variadic handler parameter %q must be last", a.Name), "")
			}
		}
		if t.Result != nil {
			v.checkType(*t.Result, what+" result")
			if t.Result.Kind == syntax.TypeFunc {
				v.add(t.Result.At, t.Result.At+syntax.Pos(len("func")),
					fmt.Sprintf("%s result cannot be a function", what), "")
			}
		}
	default:
		if isPrimitive(t.Name) || v.file.Shape(t.Name) != nil {
			return
		}
		v.add(t.At, t.At+syntax.Pos(len(t.Name)), fmt.Sprintf("%s: unknown type %q", what, t.Name),
			syntax.Suggest(t.Name, append(scalarTypes, shapeNames(v.file)...)))
	}
}

// isPrimitive reports whether name is one of the primitive type names.
func isPrimitive(name string) bool {
	for _, n := range scalarTypes {
		if n == name {
			return true
		}
	}
	return false
}

// shapeNames lists the declared shapes, for suggestions.
func shapeNames(f *syntax.File) []string {
	out := make([]string, 0, len(f.Shapes))
	for _, sh := range f.Shapes {
		out = append(out, sh.Name)
	}
	return out
}

// storeNames lists the stores a file may read, for suggestions.
func (v *validator) storeNames(src string) []string {
	out := make([]string, 0, len(v.file.Stores))
	for _, st := range v.file.Stores {
		if st.Global || st.Src == src {
			out = append(out, st.Name)
		}
	}
	return out
}

// storeFor returns the named store when it is visible from src.
func (v *validator) storeFor(name, src string) *syntax.DataStore {
	st := v.file.Store(name)
	if st == nil || (!st.Global && st.Src != src) {
		return nil
	}
	return st
}

// storeFieldNames lists a store's fields, for suggestions.
func storeFieldNames(st *syntax.DataStore) []string {
	if st == nil {
		return nil
	}
	out := make([]string, 0, len(st.Fields))
	for _, f := range st.Fields {
		out = append(out, f.Name)
	}
	return out
}

// lookupLoopType returns the primitive type a loop variable holds, if it is a
// scalar variable in scope.
func (v *validator) lookupLoopType(name string) *syntax.Type {
	for i := len(v.loopTypes) - 1; i >= 0; i-- {
		if t, ok := v.loopTypes[i][name]; ok {
			return t
		}
	}
	return nil
}

// lookupLoopName reports whether name is a loop variable in scope, even when
// the checker could not resolve its type.
func (v *validator) lookupLoopName(name string) bool {
	for i := len(v.loopNames) - 1; i >= 0; i-- {
		if v.loopNames[i][name] {
			return true
		}
	}
	return false
}

// lookupLoopVar returns the shape a loop variable holds, if it is in scope.
func (v *validator) lookupLoopVar(name string) *syntax.DataShape {
	for i := len(v.scopes) - 1; i >= 0; i-- {
		if sh, ok := v.scopes[i][name]; ok {
			return sh
		}
	}
	return nil
}

func (v *validator) elementUnknown(e *syntax.Element) {
	v.add(e.NameAt, e.NameAt+2, fmt.Sprintf("unknown element %q", e.Name), syntax.Suggest(e.Name, ElementNames()))
}

// walk validates one element and recurses into its children. parent is the
// enclosing element name, "" for the root.
func (v *validator) walk(e *syntax.Element, parent string) {
	v.src = e.Src
	if strings.HasPrefix(e.Name, "$") {
		// A slot belongs to the component that declares it: a direct child or
		// one inside a control block under it.
		if componentdef.Slot(parent, e.Name) {
			v.walkSlot(e, parent)
			return
		}
		owner := componentdef.SlotOwner(e.Name)
		msg := fmt.Sprintf("%s is a slot: write it directly inside the component that declares it", e.Name)
		if owner != "" {
			msg = fmt.Sprintf("%s is a slot of %s: write it directly inside one", e.Name, owner)
		}
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)), msg, "")
		return
	}
	v.parentOf[e] = v.cur
	v.cur = e
	defer func() { v.cur = v.parentOf[e] }()
	def, ok := Lookup(e.Name)
	if !ok {
		v.elementUnknown(e)
		return // children of an unknown element cannot be meaningfully checked
	}
	if e.Name == "Positioned" && parent != "Stack" {
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)), "Positioned must be a direct child of Stack", "")
	}
	if e.Name == "Route" && parent != "Router" {
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)), "Route must be a direct child of Router", "")
	}
	if parent == "RichText" && e.Name != "Text" {
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)), "RichText children are its runs, so each one is a Text", "")
	}
	// A chart's children are its series, and only its children: a ChartSeries
	// anywhere else is data with nothing to belong to.
	if e.Name == "ChartSeries" && !isChart(parent) {
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)), "ChartSeries must be a direct child of a chart", "")
	}
	if e.Name == "SankeyLink" && parent != "SankeyChart" {
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)), "SankeyLink must be a direct child of a SankeyChart", "")
	}
	if e.Name == "SankeyChart" {
		for _, m := range e.Members {
			if x, ok := m.(*syntax.Element); ok && x.Name != "SankeyLink" {
				v.add(x.NameAt, x.NameAt+syntax.Pos(len(x.Name)),
					"SankeyChart children are its links, so each one is a SankeyLink", "")
			}
		}
	}
	if isChart(e.Name) {
		for _, m := range e.Members {
			if x, ok := m.(*syntax.Element); ok && x.Name != "ChartSeries" {
				v.add(x.NameAt, x.NameAt+syntax.Pos(len(x.Name)),
					fmt.Sprintf("%s children are its series, so each one is a ChartSeries", e.Name), "")
			}
		}
	}

	seen := map[string]syntax.Pos{}
	for _, p := range e.Props() {
		// A property may come from the file that instantiates this fragment, so
		// the position belongs to that file, not to the element's own.
		if p.Src != "" {
			v.src = p.Src
		}
		at := p.NameAt
		if _, dup := seen[p.Name]; dup {
			v.add(at, at+syntax.Pos(len(p.Name)), fmt.Sprintf("duplicate property %q", p.Name), "")
			continue
		}
		seen[p.Name] = at

		if p.Name == "key" && !v.keyProps[p] {
			v.add(at, at+syntax.Pos(len(p.Name)),
				"key is only allowed on a direct child of a for loop", "write it on the element the loop repeats")
		}
		pd := def.Prop(p.Name)
		if pd == nil {
			if _, ok := Event(p.Name); ok && def.HasEvent(p.Name) {
				switch x := p.Value.(type) {
				case *syntax.FuncLit, *syntax.Ref, *syntax.Ident:
					// A function value, checked in walkRefs once every id exists.
				case *syntax.Call:
					v.add(at, at+syntax.Pos(len(p.Name)),
						fmt.Sprintf("%s.%s takes a function value, not a call; write %s without parentheses",
							e.Name, p.Name, callWithoutArgs(x)),
						"a handler runs when the event fires, so it is a value: drop the (...) and pass any arguments in the handler itself")
				default:
					v.add(at, at+syntax.Pos(len(p.Name)),
						fmt.Sprintf("%s.%s expects a function value such as store.Name.handler or a func literal", e.Name, p.Name),
						"declare the handler in a `store Name { ... }` block and pass it here; it runs only when the event fires")
				}
				continue
			}
			v.add(at, at+syntax.Pos(len(p.Name)),
				fmt.Sprintf("unknown property %q on %s", p.Name, e.Name), syntax.Suggest(p.Name, propNames(def)))
			continue
		}
		v.checkValue(e, p, pd)
		v.src = e.Src
	}
	v.checkVirtual(e)
	// A prop an instance passed may be an inline function. It lives outside the
	// element's members, so validate its body here where the caller's loop
	// variables are still in scope.
	for _, ip := range e.InstanceProps {
		if lit, ok := ip.Value.(*syntax.FuncLit); ok {
			v.src = ip.Src
			v.checkFuncBody(e, "prop", lit)
			v.src = e.Src
		}
	}

	if first := firstChild(e); first != nil && !def.Children {
		v.add(first.At, first.At+syntax.Pos(len(first.Name)), fmt.Sprintf("%s cannot contain child elements", e.Name), "")
	}

	for _, m := range e.Members {
		switch x := m.(type) {
		case *syntax.Element:
			v.walk(x, e.Name)
		case *syntax.Block:
			v.walkBlock(x, e.Name)
		}
	}
}

// checkVirtual enforces what the window math needs: virtual: auto is only
// useful on an element that directly repeats rows, and one container windows
// one loop.
func (v *validator) checkVirtual(e *syntax.Element) {
	p := e.Prop("virtual")
	if p == nil {
		return
	}
	name, ok := literalName(p.Value)
	if !ok || name != "auto" {
		return
	}
	n := 0
	for _, m := range e.Members {
		if b, ok := m.(*syntax.Block); ok && b.Kind == syntax.BlockFor {
			n++
		}
	}
	switch {
	case n == 0:
		v.add(p.NameAt, p.NameAt+syntax.Pos(len(p.Name)),
			"virtual: auto needs a for loop directly inside this element",
			"write the rows as a direct for loop, or remove virtual to build every child")
	case n > 1:
		v.add(p.NameAt, p.NameAt+syntax.Pos(len(p.Name)),
			"virtual: auto windows one for loop, but this element has "+fmt.Sprint(n),
			"move the loops into separate scroll containers, or remove virtual")
	}
}

// literalName reads an enum written as a bare word or a string.
func literalName(v syntax.Value) (string, bool) {
	switch x := v.(type) {
	case *syntax.Ident:
		return x.Val, true
	case *syntax.String:
		return x.Val, true
	}
	return "", false
}

// walkSlot checks a `$name` child slot: it takes elements only, and its content
// is ordinary children of the component that declares it.
func (v *validator) walkSlot(e *syntax.Element, owner string) {
	v.src = e.Src
	if e.Open == e.NameAt {
		// A built-in declares its slot itself, so the design is the caller: it
		// fills the slot with braces, the same shape a fragment call uses.
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)),
			fmt.Sprintf("%s of %s takes its elements here: write %s { … }", e.Name, owner, e.Name), "")
	}
	if props := e.Props(); len(props) > 0 {
		p := props[0]
		v.add(p.NameAt, p.NameAt+syntax.Pos(len(p.Name)),
			fmt.Sprintf("%s takes elements only: a slot is filled with children, not properties", e.Name), "")
	}
	for _, m := range e.Members {
		switch x := m.(type) {
		case *syntax.Element:
			if componentdef.Slot(e.Name, x.Name) {
				v.walkSlot(x, e.Name)
				continue
			}
			v.walk(x, owner)
		case *syntax.Block:
			v.walkBlock(x, owner)
		}
	}
}

// childStart is where a child member begins, for a diagnostic range.
type childStart struct {
	At   syntax.Pos
	Name string
}

// firstChild returns the first child element or block of e, or nil. A slot is
// not content: a built-in `$name` child is how a component takes a body, so it
// does not make a component that takes no children into one that does.
func firstChild(e *syntax.Element) *childStart {
	for _, m := range e.Members {
		switch x := m.(type) {
		case *syntax.Element:
			if len(x.Name) > 0 && x.Name[0] == '$' {
				continue
			}
			return &childStart{At: x.NameAt, Name: x.Name}
		case *syntax.Block:
			return &childStart{At: x.At, Name: "{#if}"}
		}
	}
	return nil
}

// walkBlock checks one control block: an if arm's condition is a bool, and a
// for block's range value is a list, a map or a number, with its loop variables
// bound for the body.
func (v *validator) walkBlock(blk *syntax.Block, parent string) {
	v.src = blk.Src
	if blk.Kind == syntax.BlockContinue || blk.Kind == syntax.BlockBreak {
		if v.loopDepth == 0 {
			name := "continue"
			if blk.Kind == syntax.BlockBreak {
				name = "break"
			}
			v.add(blk.At, blk.At+syntax.Pos(len(name)), name+" is only allowed inside a for loop", "")
		}
		return
	}
	if blk.Kind == syntax.BlockFor {
		v.walkFor(blk, parent)
		return
	}
	if blk.Kind == syntax.BlockSwitch {
		v.checkSwitch(blk)
	}
	for _, br := range blk.Branches {
		if br.Cond != nil {
			v.checkCond(br)
		}
		v.walkArm(br.Members, parent)
	}
}

// checkSwitch rejects what Go rejects about a switch's arms: at most one
// default. The subject and the case values are ordinary expressions, so their
// types are left to the comparison at runtime.
func (v *validator) checkSwitch(blk *syntax.Block) {
	seenDefault := false
	for _, br := range blk.Branches {
		if br.Vals != nil {
			continue
		}
		if seenDefault {
			v.add(br.At, br.At+1, "a switch has at most one default", "")
			continue
		}
		seenDefault = true
	}
}

// walkArm validates the elements of one arm.
func (v *validator) walkArm(members []syntax.Member, parent string) {
	for _, m := range members {
		switch x := m.(type) {
		case *syntax.Element:
			v.walk(x, parent)
		case *syntax.Block:
			v.walkBlock(x, parent)
		case *syntax.Property:
			v.addIn(x.Src, x.NameAt, x.NameAt+syntax.Pos(len(x.Name)),
				fmt.Sprintf("a block cannot declare the property %q", x.Name), "")
		}
	}
}

// walkFor validates a range loop and binds its loop variables.
func (v *validator) walkFor(blk *syntax.Block, parent string) {
	// A key names the row, so it belongs to the direct children of the loop
	// body; one written on a nested element has no row to name.
	if len(blk.Branches) > 0 {
		if v.keyProps == nil {
			v.keyProps = map[*syntax.Property]bool{}
		}
		for _, m := range blk.Branches[0].Members {
			el, ok := m.(*syntax.Element)
			if !ok {
				continue
			}
			for _, p := range el.Props() {
				if p.Name == "key" {
					v.keyProps[p] = true
				}
			}
		}
	}
	keyShape, valShape, keyType, valType := v.checkForRange(blk)
	defer func() {
		v.scopes = v.scopes[:len(v.scopes)-1]
		v.loopTypes = v.loopTypes[:len(v.loopTypes)-1]
		v.loopNames = v.loopNames[:len(v.loopNames)-1]
	}()
	v.scopes = append(v.scopes, map[string]*syntax.DataShape{})
	v.loopTypes = append(v.loopTypes, map[string]*syntax.Type{})
	v.loopNames = append(v.loopNames, map[string]bool{})
	top := v.scopes[len(v.scopes)-1]
	types := v.loopTypes[len(v.loopTypes)-1]
	names := v.loopNames[len(v.loopNames)-1]
	for _, lv := range []struct {
		name string
		at   syntax.Pos
	}{{blk.LoopKey(), blk.KeyAt}, {blk.LoopVal(), blk.ValAt}} {
		if lv.name != "" {
			names[lv.name] = true
		}
		if reservedValueName(lv.name) {
			v.add(lv.at, lv.at+syntax.Pos(len(lv.name)),
				fmt.Sprintf("%q is a reserved name; a loop variable cannot shadow it", lv.name), "")
		}
	}
	if k := blk.LoopKey(); k != "" {
		if keyShape != nil {
			top[k] = keyShape
		} else if keyType != nil {
			types[k] = keyType
		}
	}
	if k := blk.LoopVal(); k != "" {
		if valShape != nil {
			top[k] = valShape
		} else if valType != nil {
			types[k] = valType
		}
	}
	v.loopDepth++
	for _, br := range blk.Branches {
		v.walkArm(br.Members, parent)
	}
	v.loopDepth--
}

// intType is the type of a slice index, which is Go's int.
func intType() *syntax.Type {
	return &syntax.Type{Kind: syntax.TypeScalar, Name: "int"}
}

// keyTypeOf is the type of the first loop variable for a ranged value: the key's
// own type for a map, an int for a slice, Go's rule.
func keyTypeOf(t *syntax.Type) *syntax.Type {
	if t != nil && t.Kind == syntax.TypeMap {
		return &syntax.Type{Kind: syntax.TypeScalar, Name: t.Name}
	}
	return intType()
}

// valueTypeOf is the type of the second loop variable: a scalar, a nested
// slice, or the value of a map. A row is a shape, not a type.
func valueTypeOf(t *syntax.Type, f *syntax.File) *syntax.Type {
	if t == nil || t.Elem == nil {
		return nil
	}
	if t.Elem.Kind == syntax.TypeScalar && f.Shape(t.Elem.Name) != nil {
		return nil // a row: its fields are what a design reads
	}
	return t.Elem
}

// reservedValueName reports a name a reference reads as a namespace, so a loop
// variable cannot take it.
func reservedValueName(name string) bool {
	switch name {
	case "app", "window", "theme", "customColor", "store", "props", "parent":
		return true
	}
	return false
}

// callReturnType is the declared result of a setup function or a store/props
// handler call, so a loop can walk a list it returns.
func (v *validator) callReturnType(call *syntax.Call) (*syntax.Type, bool) {
	if call.Callee == nil {
		if sig, ok := v.setupFuncs[call.Name]; ok && sig.result != nil {
			return sig.result, true
		}
		return nil, false
	}
	switch call.Callee.ID {
	case "setup":
		if sig, ok := v.setupFuncs[call.Callee.Prop]; ok && sig.result != nil {
			return sig.result, true
		}
	case "store":
		if len(call.Callee.Path) != 1 {
			return nil, false
		}
		if st := v.file.Store(call.Callee.Prop); st != nil {
			if f := st.Field(call.Callee.Path[0]); f != nil && f.Type.Kind == syntax.TypeFunc && f.Type.Result != nil {
				return f.Type.Result, true
			}
		}
	case "props":
		if pr := v.file.Prop(call.Callee.Prop); pr != nil && pr.Type.Kind == syntax.TypeFunc && pr.Type.Result != nil {
			return pr.Type.Result, true
		}
	}
	return nil, false
}

// rangeTypesOf is what a range over a declared type yields: an int key and a
// value for a list, the key's type and a value for a map, or an int key for a
// number.
func (v *validator) rangeTypesOf(t *syntax.Type) (keyType, valType *syntax.Type, keyShape, valShape *syntax.DataShape, ok bool) {
	if t == nil {
		return nil, nil, nil, nil, false
	}
	switch t.Kind {
	case syntax.TypeSlice:
		return intType(), valueTypeOf(t, v.file), nil, shapeFor(t.Elem, v.file), true
	case syntax.TypeMap:
		return &syntax.Type{Kind: syntax.TypeScalar, Name: t.Name}, valueTypeOf(t, v.file), nil, shapeFor(t.Elem, v.file), true
	case syntax.TypeScalar:
		if isNumericType(t.Name) {
			return intType(), nil, nil, nil, true
		}
	}
	return nil, nil, nil, nil, false
}

// checkForRange resolves `range X` and returns what the loop variables hold: a
// shape for a row, a type for a scalar, and an int key for a slice or the key's
// type for a map, Go's rule. A number range gives an int key and no value.
func (v *validator) checkForRange(blk *syntax.Block) (keyShape, valShape *syntax.DataShape, keyType, valType *syntax.Type) {
	at, end := blk.RangeAt, blk.RangeAt+1
	if blk.Range != nil {
		end = blk.RangeAt + syntax.Pos(len(edgeOf(blk.Range)))
	}
	ref, ok := blk.Range.(*syntax.Ref)
	if !ok {
		switch x := blk.Range.(type) {
		case *syntax.Ident:
			if t, ok := v.setupValues[x.Val]; ok {
				if t == nil {
					return nil, nil, intType(), nil // a setup value whose type is not known here
				}
				switch t.Kind {
				case syntax.TypeSlice, syntax.TypeMap:
					return nil, shapeFor(t.Elem, v.file), keyTypeOf(t), valueTypeOf(t, v.file)
				case syntax.TypeScalar:
					switch t.Name {
					case "int", "int8", "int16", "int32", "int64",
						"uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "byte", "rune":
						return nil, nil, intType(), nil
					}
				}
				v.add(at, end, fmt.Sprintf("cannot range over %s: it is %s, not a slice, a map or a number",
					x.Val, t.String()), "")
				return nil, nil, nil, nil
			}
			if v.lookupLoopType(x.Val) != nil || v.lookupLoopVar(x.Val) != nil {
				return nil, nil, intType(), nil // `range imageList`
			}
		case *syntax.Number, *syntax.Binary:
			return nil, nil, intType(), nil // `for i := range 5`
		case *syntax.Call:
			if x.Name == "len" || x.Name == "cap" {
				return nil, nil, intType(), nil // `for i := range len(store.Auth.rows)`
			}
			if t, ok := v.callReturnType(x); ok {
				if kt, vt, ks, vs, ok := v.rangeTypesOf(t); ok {
					return ks, vs, kt, vt
				}
			}
		}
		v.add(at, end, "a for loop ranges over a list, a map or a number", "")
		return nil, nil, nil, nil
	}
	var typ *syntax.Type
	path := ref.Path
	switch ref.ID {
	case "store":
		src := ref.Src
		if src == "" {
			src = blk.Src
		}
		st := v.storeFor(ref.Prop, src)
		if st == nil {
			if known := v.file.Store(ref.Prop); known != nil {
				v.add(at, end, fmt.Sprintf("store %q is local to %s; declare it in a .store.goi file to use it here", ref.Prop, known.Src), "")
			} else {
				v.add(at, end, fmt.Sprintf("no store %q", ref.Prop),
					syntax.Suggest(ref.Prop, v.storeNames(src)))
			}
			return nil, nil, nil, nil
		}
		if len(ref.Path) == 0 {
			v.add(at, end, "a store is not a value; read store.Name.field", "")
			return nil, nil, nil, nil
		}
		field := st.Field(ref.Path[0])
		if field == nil {
			v.add(at, end, fmt.Sprintf("store %s has no field %q", st.Name, ref.Path[0]),
				syntax.Suggest(ref.Path[0], storeFieldNames(st)))
			return nil, nil, nil, nil
		}
		typ = &field.Type
		path = ref.Path[1:]
	case "props":
		pr := v.file.Prop(ref.Prop)
		if pr == nil {
			v.add(at, end, fmt.Sprintf("no prop %q", ref.Prop),
				syntax.Suggest(ref.Prop, declaredPropNames(v.file)))
			return nil, nil, nil, nil
		}
		typ = &pr.Type
	default:
		if sh := v.lookupLoopVar(ref.ID); sh != nil {
			for i := range sh.Fields {
				if sh.Fields[i].Name != ref.Prop {
					continue
				}
				typ = &sh.Fields[i].Type
				break
			}
		}
	}
	if typ == nil {
		v.add(at, end, fmt.Sprintf("cannot range over %s", ref.Text()), "")
		return nil, nil, nil, nil
	}
	if len(path) > 0 {
		field, sh, missing := resolveFieldPath(v.file, typ, path)
		if field == nil {
			v.add(at, end, pathDiagnostic(ref, typ, sh, missing), pathSuggestion(sh, missing))
			return nil, nil, nil, nil
		}
		typ = &field.Type
	}
	if typ.Kind == syntax.TypeScalar && isNumericType(typ.Name) {
		return nil, nil, intType(), nil // `for i := range store.Auth.count`
	}
	if typ.Kind != syntax.TypeSlice && typ.Kind != syntax.TypeMap {
		v.add(at, end, fmt.Sprintf("cannot range over %s: it is %s, not a slice, a map or a number",
			ref.Text(), typ.String()), "")
		return nil, nil, nil, nil
	}
	return nil, shapeFor(typ.Elem, v.file), keyTypeOf(typ), valueTypeOf(typ, v.file)
}

// shapeFor resolves a type to the declared shape it names, or nil.
func shapeFor(t *syntax.Type, f *syntax.File) *syntax.DataShape {
	if t == nil || t.Kind != syntax.TypeScalar {
		return nil
	}
	return f.Shape(t.Name)
}

// resolveFieldPath walks the fields a reference names after its first one,
// returning the field it ends on. A nil field also returns the shape and the
// name it did not have, so the caller can suggest the real ones.
func resolveFieldPath(f *syntax.File, t *syntax.Type, path []string) (field *syntax.DataField, sh *syntax.DataShape, missing string) {
	for _, name := range path {
		sh = shapeFor(t, f)
		if sh == nil {
			return nil, nil, name
		}
		field = nil
		for i := range sh.Fields {
			if sh.Fields[i].Name == name {
				field = &sh.Fields[i]
				break
			}
		}
		if field == nil {
			return nil, sh, name
		}
		t = &field.Type
	}
	return field, nil, ""
}

// fieldNames lists a shape's fields, for a "did you mean" hint.
func fieldNames(sh *syntax.DataShape) []string {
	if sh == nil {
		return nil
	}
	out := make([]string, len(sh.Fields))
	for i := range sh.Fields {
		out[i] = sh.Fields[i].Name
	}
	return out
}

// pathDiagnostic explains the first field of a nested reference that did not
// resolve.
func pathDiagnostic(ref *syntax.Ref, t *syntax.Type, sh *syntax.DataShape, missing string) string {
	if sh == nil {
		return fmt.Sprintf("%s has no field %q: it is %s, not a declared type", ref.Text(), missing, t.String())
	}
	return fmt.Sprintf("%s has no field %q", ref.Text(), missing)
}

func pathSuggestion(sh *syntax.DataShape, missing string) string {
	return syntax.Suggest(missing, fieldNames(sh))
}

// edgeOf returns a short text for a value, so a diagnostic can cover it.
func edgeOf(val syntax.Value) string {
	return fmt.Sprintf("%v", val.Kind())
}

// checkCond accepts the value types that can produce a bool. A bare identifier
// or a string is a value, not a condition, and would silently never be true.
func (v *validator) checkCond(br syntax.Branch) {
	switch x := br.Cond.(type) {
	case *syntax.Bool, *syntax.Unary, *syntax.Binary, *syntax.Ternary, *syntax.Ref, *syntax.Call:
	case *syntax.Ident:
		// A setup variable is typed by the interpreter; a known non-bool is
		// never true, so reject it here. An unknown initializer is left to Go.
		if t, ok := v.setupValues[x.Val]; ok {
			if t == nil || (t.Kind == syntax.TypeScalar && t.Name == "bool") {
				return
			}
			v.add(br.Cond.Pos(), br.Cond.Pos()+1,
				fmt.Sprintf("an if condition must be a bool: %s is %s", x.Val, t.String()), "")
			return
		}
		if t := v.lookupLoopType(x.Val); t != nil {
			if t.Kind == syntax.TypeScalar && t.Name == "bool" {
				return
			}
			v.add(br.Cond.Pos(), br.Cond.Pos()+1,
				fmt.Sprintf("an if condition must be a bool: %s is %s", x.Val, t.String()), "")
			return
		}
		v.add(br.Cond.Pos(), br.Cond.Pos()+1,
			"an if condition must be a bool: a comparison, app.dark, store.Auth.loading or an id.prop that is a bool", "")
	case *syntax.String, *syntax.Number, *syntax.Color, *syntax.Percent:
		v.add(br.Cond.Pos(), br.Cond.Pos()+1,
			"an if condition must be a bool: a comparison, app.dark, store.Auth.loading or an id.prop that is a bool", "")
	}
}

// boolIdent reports whether a bare name holds a bool: a setup variable or a
// loop variable whose Go type is known to be bool. An unknown setup type is
// left to the interpreter.
func (v *validator) boolIdent(name string) bool {
	if t, ok := v.setupValues[name]; ok {
		return t == nil || (t.Kind == syntax.TypeScalar && t.Name == "bool")
	}
	if t := v.lookupLoopType(name); t != nil {
		return t.Kind == syntax.TypeScalar && t.Name == "bool"
	}
	return false
}

func propNames(def *Element) []string {
	out := make([]string, len(def.Attrs), len(def.Attrs)+len(def.Events))
	for i, a := range def.Attrs {
		out[i] = a.Name
	}
	return append(out, def.Events...)
}

// checkValue verifies the literal kind and records the element's id.
func (v *validator) checkValue(e *syntax.Element, p *syntax.Property, pd *Prop) {
	v.checkEntryValue(e, pd, p.Value)
}

// checkEntryValue checks one value inside a map or modifier entry, where a
// nested modifier is legal.
func (v *validator) checkEntryValue(e *syntax.Element, pd *Prop, val syntax.Value) {
	// A setup variable carries the type its Go declaration gives it, which is
	// what decides whether it can feed this property.
	if id, ok := val.(*syntax.Ident); ok {
		if t, exists := v.setupValues[id.Val]; exists {
			v.checkSetupValue(e, pd, id, t)
			return
		}
		if _, exists := v.setupFuncs[id.Val]; exists {
			v.add(id.At, id.At+syntax.Pos(len(id.Val)),
				fmt.Sprintf("%s.%s: %s is a setup function; call it, as %s(...)", e.Name, pd.Name, id.Val, id.Val), "")
			return
		}
	}
	switch x := val.(type) {
	case *syntax.Map:
		v.checkMap(e, pd, x)
	case *syntax.Modifier:
		v.checkModifier(e, pd, x)
	default:
		v.checkLiteral(e, pd, val)
	}
}

// checkProps validates a fragment's input block: unique names and a declared
// type. A prop is filled by the instance, so it has no default.
func (v *validator) checkProps() {
	v.src = ""
	seen := map[string]syntax.Pos{}
	for i := range v.file.Props {
		pr := &v.file.Props[i]
		at := pr.NameAt
		if _, dup := seen[pr.Name]; dup {
			v.add(at, at+syntax.Pos(len(pr.Name)), fmt.Sprintf("duplicate prop %q", pr.Name), "")
			continue
		}
		seen[pr.Name] = at
		if pr.Name == "props" {
			v.add(at, at+syntax.Pos(len(pr.Name)), `"props" is a reserved name`, "")
		}
		v.checkType(pr.Type, "prop "+pr.Name)
	}
}

// declaredPropNames lists the props a fragment declares, for suggestions.
func declaredPropNames(f *syntax.File) []string {
	out := make([]string, 0, len(f.Props))
	for _, pr := range f.Props {
		out = append(out, pr.Name)
	}
	return out
}

// checkPropRef validates `props.name` in a fragment against the property it
// feeds, using the prop's declared type. Expansion replaces every reference
// before a design is loaded, so one that is still here was written in the
// fragment itself.
func (v *validator) checkPropRef(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos, free bool) {
	if v.entry {
		v.add(at, end, fmt.Sprintf("%s.%s has no value: only an imported fragment receives props", x.ID, x.Prop), "")
		return
	}
	pr := v.file.Prop(x.Prop)
	if pr == nil {
		v.add(at, end,
			fmt.Sprintf("%s.%s: no prop %q", e.Name, pd.Name, x.Prop),
			syntax.Suggest(x.Prop, declaredPropNames(v.file)))
		return
	}
	if pd.Type == TypeID {
		v.add(at, end,
			fmt.Sprintf("%s.%s cannot come from a prop: an id names a node once", e.Name, pd.Name), "")
		return
	}
	ft := &pr.Type
	if len(x.Path) > 0 {
		field, sh, missing := resolveFieldPath(v.file, ft, x.Path)
		if field == nil {
			v.add(at, end, pathDiagnostic(x, ft, sh, missing), pathSuggestion(sh, missing))
			return
		}
		ft = &field.Type
	}
	nested := len(x.Path) > 0
	switch ft.Kind {
	case syntax.TypeFunc:
		if nested {
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s is a handler; call it in an event", e.Name, pd.Name, x.Text()), "")
		} else {
			v.add(at, end,
				fmt.Sprintf("%s.%s: props.%s is a handler; call it in an event, as onClick: props.%s(...)", e.Name, pd.Name, pr.Name, pr.Name), "")
		}
		return
	case syntax.TypeSlice, syntax.TypeMap:
		if pd == lenProp || free {
			return // len and cap take a list; an index reads one entry
		}
		if pd.Type == TypeList && listSliceFits(*ft, pd.Elem) {
			return
		}
		if nested {
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s is not a value; walk it with for i, row := range %s",
					e.Name, pd.Name, x.Text(), x.Text()), "")
		} else {
			v.add(at, end,
				fmt.Sprintf("%s.%s: props.%s is not a value; walk it with for i, row := range props.%s", e.Name, pd.Name, pr.Name, pr.Name), "")
		}
		return
	}
	vft, ok := TypeOf(ft)
	if !ok || free {
		return
	}
	if !typesFit(vft, pd.Type) {
		if nested {
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, x.Text(), typeName(vft), typeName(pd.Type)), "")
		} else {
			v.add(at, end,
				fmt.Sprintf("%s.%s: prop %q is %s, not %s", e.Name, pd.Name, x.Prop, typeName(vft), typeName(pd.Type)), "")
		}
	}
}

// checkMap verifies the older brace map, which is the responsive form.
func (v *validator) checkMap(e *syntax.Element, pd *Prop, m *syntax.Map) {
	if pd.Type == TypeID {
		v.add(m.At, m.At+1, fmt.Sprintf("%s.%s cannot be responsive", e.Name, pd.Name), "")
		return
	}
	seen := map[string]bool{}
	for _, entry := range m.Entries {
		keyAt, keyEnd := entry.KeyAt, entry.KeyAt+syntax.Pos(len(entry.Key))
		if _, ok := BreakpointMin(entry.Key); !ok {
			v.add(keyAt, keyEnd,
				fmt.Sprintf("%s.%s has no breakpoint %q", e.Name, pd.Name, entry.Key),
				syntax.Suggest(entry.Key, BreakpointNames()))
			continue
		}
		if seen[entry.Key] {
			v.add(keyAt, keyEnd,
				fmt.Sprintf("%s.%s repeats the breakpoint %q", e.Name, pd.Name, entry.Key), "")
			continue
		}
		seen[entry.Key] = true
		v.checkEntryValue(e, pd, entry.Value)
	}
}

// checkModifier verifies a responsive, conditional or state value block. Every
// entry value may itself be a modifier, so the three forms nest in any order.
func (v *validator) checkModifier(e *syntax.Element, pd *Prop, m *syntax.Modifier) {
	if pd.Type == TypeID {
		v.add(m.At, m.At+1, fmt.Sprintf("%s.%s cannot be %s", e.Name, pd.Name, m.Form), "")
		return
	}
	if len(m.Entries) == 0 {
		v.add(m.At, m.At+1, fmt.Sprintf("%s.%s: an empty %s block does nothing", e.Name, pd.Name, m.Form), "")
		return
	}
	switch m.Form {
	case syntax.ModifierResponsive:
		seen := map[string]bool{}
		for _, entry := range m.Entries {
			keyAt, keyEnd := entry.KeyAt, entry.KeyAt+syntax.Pos(len(entry.Key))
			if _, ok := BreakpointMin(entry.Key); !ok {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s has no breakpoint %q", e.Name, pd.Name, entry.Key),
					syntax.Suggest(entry.Key, BreakpointNames()))
				continue
			}
			if seen[entry.Key] {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s repeats the breakpoint %q", e.Name, pd.Name, entry.Key), "")
				continue
			}
			seen[entry.Key] = true
			v.checkEntryValue(e, pd, entry.Value)
		}
	case syntax.ModifierState:
		seen := map[string]bool{}
		for _, entry := range m.Entries {
			keyAt, keyEnd := entry.KeyAt, entry.KeyAt+syntax.Pos(len(entry.Key))
			if !StateName(entry.Key) {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s has no state %q", e.Name, pd.Name, entry.Key),
					syntax.Suggest(entry.Key, StateNames))
				continue
			}
			if seen[entry.Key] {
				v.add(keyAt, keyEnd,
					fmt.Sprintf("%s.%s repeats the state %q", e.Name, pd.Name, entry.Key), "")
				continue
			}
			seen[entry.Key] = true
			v.checkEntryValue(e, pd, entry.Value)
		}
	case syntax.ModifierConditional:
		sawDefault := false
		for _, entry := range m.Entries {
			if entry.Cond == nil {
				if sawDefault {
					v.add(entry.At, entry.At+1,
						fmt.Sprintf("%s.%s repeats the default value", e.Name, pd.Name), "")
				}
				sawDefault = true
				v.checkEntryValue(e, pd, entry.Value)
				continue
			}
			if !isExprValue(entry.Cond) {
				ok := false
				switch c := entry.Cond.(type) {
				case *syntax.Bool:
					ok = c.Val
				case *syntax.Ident:
					// A bare setup variable or loop variable can hold a bool,
					// which is how a toggle reads: `isFavourite: red`.
					ok = v.boolIdent(c.Val)
				}
				if !ok {
					v.add(entry.Cond.Pos(), entry.Cond.Pos()+1,
						fmt.Sprintf("%s.%s: a condition must be a bool, got %s", e.Name, pd.Name, kindName(entry.Cond)), "")
				}
			}
			v.checkEntryValue(e, pd, entry.Value)
		}
	}
}

// checkSetupValue checks a setup variable against the property it feeds. A
// nil type is one the parser could not infer; the interpreter decides then.
func (v *validator) checkSetupValue(e *syntax.Element, pd *Prop, id *syntax.Ident, t *syntax.Type) {
	if t == nil || pd == nil || pd == anyProp {
		return
	}
	if t.Kind == syntax.TypeScalar && t.Name == "any" {
		return
	}
	at, end := id.At, id.At+syntax.Pos(len(id.Val))
	if pd == lenProp {
		switch t.Kind {
		case syntax.TypeSlice, syntax.TypeMap:
			return
		}
		if t.Kind == syntax.TypeScalar && t.Name == "string" {
			return
		}
		v.add(at, end, fmt.Sprintf("%s takes a string, a list or a map, but %s is %s", pd.Name, id.Val, t.String()), "")
		return
	}
	if pd.Type == TypeID {
		v.add(at, end, fmt.Sprintf("%s.%s cannot come from a setup value: an id names a node once", e.Name, pd.Name), "")
		return
	}
	if pd.Type == TypeList {
		if t.Kind == syntax.TypeSlice && listSliceFits(*t, pd.Elem) {
			return
		}
		v.add(at, end, fmt.Sprintf("%s.%s: %s is %s, not a list of %s", e.Name, pd.Name, id.Val, t.String(), pd.Elem), "")
		return
	}
	ft, known := TypeOf(t)
	if known && typesFit(ft, pd.Type) {
		return
	}
	v.add(at, end, fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, id.Val, t.String(), typeName(pd.Type)), "")
}

// bareString reports a bare name in a text position: a name means a setup or
// loop variable, so text itself needs quotes. It returns true when the value
// was rejected, and BareStringProp's words (an icon, a scheme) pass silently.
func (v *validator) bareString(e *syntax.Element, pd *Prop, id *syntax.Ident) bool {
	if BareStringProp(pd.Name) {
		return false
	}
	at := id.At
	end := at + syntax.Pos(len(id.Val))
	v.add(at, end, fmt.Sprintf("%s.%s: %s is not a variable; a string value needs quotes, as \"%s\"",
		e.Name, pd.Name, id.Val, id.Val), "")
	return true
}

// checkLiteral verifies one non-map value against the property type.
func (v *validator) checkLiteral(e *syntax.Element, pd *Prop, val syntax.Value) {
	at, end := val.Pos(), val.Pos()+1
	fail := func(want string) {
		v.add(at, end, fmt.Sprintf("%s.%s expects %s, got %s", e.Name, pd.Name, want, kindName(val)), "")
	}

	// A bare name may be a loop variable, and Go says what it holds: an index
	// for a slice, a key for a map, the element for a scalar list. It is a value
	// of that type, not the literal word a string property would read. The same
	// holds for a setup value when this is an argument rather than a property.
	if id, ok := val.(*syntax.Ident); ok {
		if t, exists := v.setupValues[id.Val]; exists {
			v.checkSetupValue(e, pd, id, t)
			return
		}
		if t := v.lookupLoopType(id.Val); t != nil {
			if ft, ok := TypeOf(t); ok && !typesFit(ft, pd.Type) {
				v.add(at, end, fmt.Sprintf("%s.%s: %s is %s, which cannot feed %s",
					e.Name, pd.Name, id.Val, typeName(ft), typeName(pd.Type)), "")
			}
			return
		}
		if v.lookupLoopName(id.Val) {
			return // a loop variable whose type the checker cannot resolve
		}
	}

	if isExprValue(val) {
		// `theme.primary` and `customColor.brand` are colour references, not
		// expressions: the checker knows both namespaces.
		if r, ok := val.(*syntax.Ref); ok && pd.Type == TypeColor {
			switch r.ID {
			case "theme":
				if _, ok := (m3.Colors{}).Role(r.Prop); !ok {
					v.add(at, end,
						fmt.Sprintf("%s.%s: %q is not a theme colour", e.Name, pd.Name, r.Prop),
						syntax.Suggest(r.Prop, m3.ColorRoles()))
				}
				return
			case "customColor":
				if !idPattern.MatchString(r.Prop) {
					v.add(at, end, fmt.Sprintf("%s.%s: %q is not a custom colour name", e.Name, pd.Name, r.Prop), "")
				}
				return
			}
			// Any other reference is an ordinary expression (an id's property,
			// props.x, a store field) and goes through the expression path.
		}
		// Expressions are evaluated at runtime against the property type, so a
		// string, bool, color or enum can be conditional too. A percentage is
		// still only meaningful where a parent offers a size.
		if pd.Type == TypeNumber {
			if !v.checkNumeric(e, pd, val) {
				fail("a number")
			}
			return
		}
		if valueHasPercent(val) && !percentAllowed(pd.Name) {
			v.add(at, at+1,
				fmt.Sprintf("%s.%s: a percentage is only supported for width, height, size and opacity", e.Name, pd.Name), "")
		}
		return
	}

	switch pd.Type {
	case TypeTransition:
		if _, ok := val.(*syntax.Transition); !ok {
			fail("a transition list like `width 500ms, background 1s`")
		}
		return
	case TypeDuration:
		if _, ok := val.(*syntax.Duration); !ok {
			fail("a duration like `500ms`, `1s` or `0`")
		}
		return
	case TypeThemeTransition:
		if _, ok := val.(*syntax.ThemeTransition); !ok {
			fail("a theme transition like `crossfade 500ms`, `wipe 500ms` or `none`")
		}
		return
	case TypeEffect:
		eff, ok := val.(*syntax.Effect)
		if !ok {
			fail("an effect such as `fade { duration: 200ms }`, or `none`")
			return
		}
		v.checkEffect(e.Name, pd.Name, eff)
		return
	case TypeBackdropBlur:
		switch x := val.(type) {
		case *syntax.Number:
			if x.Val < 0 {
				fail("a non-negative blur radius or a blur gradient")
			}
			return
		case *syntax.String:
			if !csscolor.IsGradient(x.Val) {
				fail("a blur radius or a linear-gradient/radial-gradient of radii")
				return
			}
			if _, ok := csscolor.ParseValueGradient(x.Val); !ok {
				fail("a valid blur gradient such as `linear-gradient(90deg, 0 0%, 6 60%, 0 100%)`")
			}
			return
		case *syntax.Call, *syntax.Binary, *syntax.Unary, *syntax.Ternary, *syntax.Ref:
			// A numeric expression evaluates at runtime and lands in the
			// scalar form; a gradient expression is not supported.
			if !v.checkNumeric(e, pd, val) {
				fail("a number or a blur gradient")
			}
			return
		}
		fail("a blur radius or a linear-gradient/radial-gradient of radii")
		return
	case TypeRotate:
		if _, ok := val.(*syntax.Rotate); !ok {
			fail("a rotate value: none, 90deg, x 90deg or 1 1 1 90deg")
		}
		return
	case TypeScale:
		if _, ok := val.(*syntax.Scale); !ok {
			fail("a scale value: none, 2, 50%, 2 0.5 or 200% 50% 200%")
		}
		return
	case TypeList:
		list, ok := val.(*syntax.List)
		if !ok {
			fail(fmt.Sprintf("a list like %s", listExample(pd.Elem)))
			return
		}
		for _, item := range list.Items {
			// A string item follows the same rule as a string property: a bare
			// name is a setup or loop variable, never the text itself.
			if id, ok := item.(*syntax.Ident); ok && pd.Elem == TypeString {
				if t, exists := v.setupValues[id.Val]; exists {
					v.checkSetupValue(e, &Prop{Name: pd.Name, Type: TypeString}, id, t)
					continue
				}
				if t := v.lookupLoopType(id.Val); t != nil {
					if ft, known := TypeOf(t); known && !typesFit(ft, TypeString) {
						v.add(id.At, id.At+syntax.Pos(len(id.Val)),
							fmt.Sprintf("%s: %s is %s, which cannot feed a string list",
								pd.Name, id.Val, typeName(ft)), "")
					}
					continue
				}
				if v.lookupLoopName(id.Val) {
					continue
				}
				v.bareString(e, pd, id)
				continue
			}
			// An expression is only typed when it runs, so the checker leaves
			// it alone. A colour role is known now, which is why the one thing
			// it can still get wrong is asking a number list for a colour.
			if isColorRefValue(item) && pd.Elem != TypeColor {
				at := item.Pos()
				v.add(at, at+syntax.Pos(listItemLen(item)),
					fmt.Sprintf("%s: a colour role does not belong in a %s list", pd.Name, pd.Elem), "")
				continue
			}
			if dynamicValue(item) {
				continue
			}
			if _, err := ListItem(pd.Elem, item); err != nil {
				at := item.Pos()
				v.add(at, at+syntax.Pos(listItemLen(item)), fmt.Sprintf("%s: %v", pd.Name, err), "")
			}
		}
		return
	case TypeScalar:
		switch x := val.(type) {
		case *syntax.String, *syntax.Number, *syntax.Bool:
			return
		case *syntax.Ident:
			v.bareString(e, pd, x)
			return
		}
		fail("a string, number or bool")
		return
	case TypeShadow:
		sh, ok := val.(*syntax.Shadow)
		if !ok {
			fail("a shadow, written `x y [blur [spread]] [color] [inset]`")
			return
		}
		v.checkShadow(e, pd, sh)
		return
	case TypeID:
		txt, ok := literalText(val)
		if !ok {
			fail("an identifier")
			return
		}
		if !idPattern.MatchString(txt) {
			v.add(at, end, fmt.Sprintf("invalid id %q: must match [a-z][A-Za-z0-9_]* (or a.b, the form an instance gives its fragment's ids)", txt), "")
			return
		}
		if _, dup := v.seen[txt]; dup {
			msg := fmt.Sprintf("duplicate id %q", txt)
			if !strings.Contains(txt, ".") {
				msg += ": two fragment instances declare it; give each instance an id to scope them"
			}
			v.add(at, end, msg, "")
			return
		}
		v.seen[txt] = at
		v.ids[e] = txt
		v.elems[txt] = e

	case TypeString:
		switch x := val.(type) {
		case *syntax.String, *syntax.Call:
		case *syntax.Ident:
			if v.bareString(e, pd, x) {
				return
			}
		default:
			fail("a string")
			return
		}
		if pd.Name == "decoration" {
			if txt, ok := literalText(val); ok {
				v.checkDecoration(e, pd, txt, at, end)
			}
		}

	case TypeNumber:
		if !v.checkNumeric(e, pd, val) {
			fail("a number")
		}

	case TypeBool:
		if _, ok := val.(*syntax.Bool); !ok {
			fail("true or false")
		}

	case TypeColor:
		switch c := val.(type) {
		case *syntax.Color:
			// Already normalized by the lexer.
		case *syntax.String:
			if csscolor.IsGradient(c.Val) {
				if pd.Name != "background" {
					v.add(at, end, fmt.Sprintf("%s.%s cannot be a gradient: a gradient is a box fill, so only background takes one", e.Name, pd.Name), "")
					return
				}
				if _, ok := csscolor.ParseGradient(c.Val); !ok {
					v.add(at, end, fmt.Sprintf("%s.%s is not a valid gradient: %q", e.Name, pd.Name, c.Val), "")
				}
				return
			}
			if _, ok := csscolor.ParseWithOpacity(c.Val); !ok {
				v.add(at, end, fmt.Sprintf("%s.%s is not a valid color: %q (a hex literal, a CSS colour name, rgb()/rgba() or a gradient)", e.Name, pd.Name, c.Val), "")
			}
		case *syntax.Ident:
			// A CSS keyword is a fixed colour. A scheme role has to be written
			// as a reference: a bare `surfaceContainerHigh` is a typo the
			// compiler can catch, and a bare word that is neither a role nor a
			// CSS colour is not a colour at all.
			if _, ok := csscolor.ParseWithOpacity(c.Val); ok {
				return
			}
			if _, ok := (m3.Colors{}).Role(c.Val); ok {
				v.add(at, end, fmt.Sprintf("%s.%s: %q is a theme colour; write theme.%s",
					e.Name, pd.Name, c.Val, c.Val), "")
				return
			}
			v.add(at, end, fmt.Sprintf("%s.%s: %q is not a colour; write theme.<role> or customColor.<name>, or a CSS colour such as #rrggbb",
				e.Name, pd.Name, c.Val), "")
		default:
			fail("a color like #3b82f6 or a role like surfaceContainerHigh")
		}

	case TypeEnum:
		name, ok := literalText(val)
		if !ok {
			fail("an identifier (" + strings.Join(pd.Enum, ", ") + ")")
			return
		}
		for _, allowed := range pd.Enum {
			if name == allowed {
				return
			}
		}
		v.add(at, end, fmt.Sprintf("%s.%s has no value %q", e.Name, pd.Name, name), syntax.Suggest(name, pd.Enum))
	}
}

// checkNumeric accepts a number, a percentage, a reference or an arithmetic
// expression. Percentages only make sense where a parent offers a width or
// height; more than one `%` in one value would mix unrelated parent axes, so
// the whole value must be one percentage.
func (v *validator) checkNumeric(e *syntax.Element, pd *Prop, val syntax.Value) bool {
	switch x := val.(type) {
	case *syntax.Number:
		return true
	case *syntax.Percent:
		if !percentAllowed(pd.Name) {
			v.add(x.At, x.At+1,
				fmt.Sprintf("%s.%s: a percentage is only supported for width, height, size and opacity", e.Name, pd.Name), "")
		}
		return true
	case *syntax.Ref:
		return true // the target is checked in walkRefs, after every id exists
	case *syntax.Nil:
		if !NullableProp(pd.Name) {
			v.add(x.At, x.At+4,
				fmt.Sprintf("%s.%s cannot be nil: only an inherited side or a size can (margin, padding, radius, border, a Positioned edge, or width/height/size/min/max)", e.Name, pd.Name), "")
		}
		return true
	case *syntax.Index:
		// A map or a list entry is a value of its container's element type,
		// which the checker does not resolve here; the runtime reads it.
		return true
	case *syntax.Call:
		// Every call is resolved in walkRefs, where its result type is checked
		// against the property; checking here too would report the same mistake
		// twice.
		return true
	case *syntax.Binary, *syntax.Unary, *syntax.Ternary:
		if valueHasPercent(val) && !percentAllowed(pd.Name) {
			v.add(val.Pos(), val.Pos()+1,
				fmt.Sprintf("%s.%s: a percentage is only supported for width, height, size and opacity", e.Name, pd.Name), "")
		}
		return true
	}
	return false
}

// percentAllowed reports whether a property resolves a percentage. Size uses
// the parent's space; opacity uses the whole range, so 50% is 0.5.
func percentAllowed(name string) bool {
	return name == "width" || name == "height" || name == "size" || name == "opacity"
}

// checkDecoration checks the keywords a `decoration` value combines. `none`
// stands alone; the other three may appear together.
func (v *validator) checkDecoration(e *syntax.Element, pd *Prop, text string, at, end syntax.Pos) {
	words := strings.Fields(text)
	for _, w := range words {
		switch w {
		case "underline", "overline", "line-through":
		case "none":
			if len(words) > 1 {
				v.add(at, end, fmt.Sprintf("%s.%s: `none` cannot be combined with another decoration", e.Name, pd.Name), "")
				return
			}
		default:
			v.add(at, end, fmt.Sprintf("%s.%s has no decoration %q", e.Name, pd.Name, w),
				syntax.Suggest(w, []string{"none", "underline", "overline", "line-through"}))
			return
		}
	}
}

// checkShadow checks a shadow list: offsets, a non-negative blur and spread, and
// a colour that is a hex literal or a name. A shadow is CSS-shaped, so the
// validator's job is the shape, not the numbers: a negative offset is how every
// text shadow works.
func (v *validator) checkShadow(e *syntax.Element, pd *Prop, sh *syntax.Shadow) {
	for _, l := range sh.Layers {
		if l.Blur < 0 || l.Spread < 0 {
			v.add(l.At, l.At+1,
				fmt.Sprintf("%s.%s: blur and spread cannot be negative", e.Name, pd.Name), "")
		}
		switch c := l.Color.(type) {
		case nil, *syntax.Color:
		case *syntax.Ref:
			// `theme.primary` or `customColor.brand`: the namespace is what
			// keeps the scheme and the app's own names apart. An unknown name is
			// invisible here and warns at runtime, like a colour property.
			if c.ID != "theme" && c.ID != "customColor" || c.Prop == "" {
				v.add(c.At, c.At+syntax.Pos(len(c.ID)+len(c.Prop)+1),
					fmt.Sprintf("%s.%s: a shadow color names theme.<role> or customColor.<name>", e.Name, pd.Name), "")
			}
		case *syntax.String:
			if _, ok := csscolor.ParseWithOpacity(c.Val); !ok {
				v.add(c.At, c.At+syntax.Pos(len(c.Val)+2),
					fmt.Sprintf("%s.%s is not a valid shadow color: %q", e.Name, pd.Name, c.Val), "")
			}
		case *syntax.Ident:
			v.add(c.At, c.At+syntax.Pos(len(c.Val)),
				fmt.Sprintf("%s.%s: a shadow color needs its namespace: theme.%s or customColor.<name>",
					e.Name, pd.Name, c.Val), "")
		default:
			v.add(l.At, l.At+1,
				fmt.Sprintf("%s.%s: a shadow color is a hex literal, a CSS name, or theme.<role>/customColor.<name>", e.Name, pd.Name), "")
		}
	}
}

// globalProp validates the two namespaces an expression can read besides node
// properties. They are reserved ids, so a design cannot shadow them.
func globalProp(id, prop string) (bool, string) {
	var names []string
	switch id {
	case "app":
		names = []string{"theme", "mode", "systemMode", "systemLanguage", "language", "dark", "os",
			"statusBarHeight", "navigationBarHeight", "safeAreaLeft", "safeAreaRight", "keyboardHeight", "textScale", "reduceMotion"}
	case "window":
		names = []string{"width", "height", "minimized", "minimizable", "maximized", "maximizable", "resizable", "fullscreen"}
	default:
		return true, ""
	}
	for _, n := range names {
		if n == prop {
			return true, ""
		}
	}
	return false, syntax.Suggest(prop, names)
}

func typeName(t ValueType) string { return t.String() }

// isExprValue reports whether a value is computed rather than a literal.
func isExprValue(v syntax.Value) bool {
	switch v.(type) {
	// A builtin call is a value too: `width: max(120, min(window.width / 3, 480))`
	// is evaluated at runtime like any other expression.
	case *syntax.Ref, *syntax.Index, *syntax.Binary, *syntax.Unary, *syntax.Ternary, *syntax.Call:
		return true
	}
	return false
}

// walkRefs checks every reference once all ids are known, so a forward
// reference works like a backward one.
func (v *validator) walkRefs(e *syntax.Element) {
	def, ok := Lookup(e.Name)
	if !ok {
		// A slot wrapper has no definition of its own, but the elements the
		// caller wrote inside it still need their references checked. An
		// unknown element already has its diagnostic from walk.
		for _, m := range e.Members {
			switch x := m.(type) {
			case *syntax.Element:
				v.walkRefs(x)
			case *syntax.Block:
				v.walkBlockRefs(x)
			}
		}
		return
	}
	for _, p := range e.Props() {
		if ev, ok := Event(p.Name); ok && def.HasEvent(p.Name) {
			v.checkEventValue(e, ev, p)
			continue
		}
		v.checkRefs(e, def.Prop(p.Name), p.Value)
	}
	for _, m := range e.Members {
		switch x := m.(type) {
		case *syntax.Element:
			v.walkRefs(x)
		case *syntax.Block:
			v.walkBlockRefs(x)
		}
	}
}

// lenProp stands in for the argument of len and cap, where a list is a value
// like any other.
var lenProp = &Prop{Name: "len", Type: TypeNumber}

// builtinSigs is the arity of each Go builtin a design may call: formatf and t
// are ours, the rest are the pure ones. -1 means "any number".
var builtinSigs = map[string]struct {
	min, max int
	detail   string
}{
	"formatf":        {1, -1, `formatf("%d items", count) — Go's fmt verbs`},
	"t":              {1, -1, `t("settings.theme") — a translation from the i18n folder`},
	"tn":             {2, -1, `tn("cart.items", count, args…) — a plural translation`},
	"tg":             {2, -1, `tg("friend", gender, args…) — a gender-specific translation`},
	"formatNumber":   {1, 2, `formatNumber(1234.5, maxFractionDigits) — a local number`},
	"formatPercent":  {1, 2, `formatPercent(0.12, maxFractionDigits) — a local percent`},
	"formatCurrency": {2, 2, `formatCurrency(19.9, "TRY") — a local currency amount`},
	"formatDate":     {1, 2, `formatDate("2026-12-14", "medium") — a local date`},
	"len":            {1, 1, "len(x) — the length of a string, a list or a map"},
	"cap":            {1, 1, "cap(x) — a design list has no spare capacity, so this is its length"},
	"min":            {1, -1, "min(a, b, …) — the smallest number or string"},
	"max":            {1, -1, "max(a, b, …) — the largest number or string"},
}

// checkSetupArgs reports a setup call whose argument count does not fit the
// declaration, so the editor shows the mistake before the interpreter runs.
func (v *validator) checkSetupArgs(call *syntax.Call, sig setupSig, at syntax.Pos) {
	n := len(call.Args)
	if n >= sig.min && (sig.max < 0 || n <= sig.max) {
		return
	}
	want := fmt.Sprintf("%d", sig.min)
	switch {
	case sig.max < 0:
		want = fmt.Sprintf("at least %d", sig.min)
	case sig.max != sig.min:
		want = fmt.Sprintf("%d to %d", sig.min, sig.max)
	}
	v.add(at, at+syntax.Pos(len(call.Name)+2),
		fmt.Sprintf("%s takes %s argument(s), got %d", call.Name, want, n), "")
}

// checkValueCall validates a call in a value position: a setup function, a
// store handler, a props handler or a builtin. The result type must fit the
// property, and a boolean position only takes a bool result or a comparison.
func (v *validator) checkValueCall(e *syntax.Element, pd *Prop, call *syntax.Call) {
	if call.Name != "" {
		if sig, ok := v.setupFuncs[call.Name]; ok {
			v.checkSetupArgs(call, sig, call.At)
			for _, a := range call.Args {
				v.checkRefs(e, anyProp, a)
			}
			v.checkCallResult(e, pd, call, "setup function "+call.Name, sig.result)
			return
		}
		v.checkBuiltin(e, call)
		if t := builtinResultType(call); t != nil {
			v.checkCallResult(e, pd, call, call.Name, t)
		}
		return
	}
	callee := call.Callee
	if callee == nil {
		return
	}
	switch callee.ID {
	case "store":
		src := callee.Src
		if src == "" {
			src = e.Src
		}
		st := v.storeFor(callee.Prop, src)
		if st == nil {
			if known := v.file.Store(callee.Prop); known != nil {
				v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: store %q is local to %s", e.Name, pd.Name, callee.Prop, known.Src), "")
			} else {
				v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: no store %q", e.Name, pd.Name, callee.Prop),
					syntax.Suggest(callee.Prop, v.storeNames(src)))
			}
			return
		}
		if len(callee.Path) != 1 {
			v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: %s is not a handler; write store.%s.<handler>(…)", e.Name, pd.Name, callee.Text(), st.Name), "")
			return
		}
		field := st.Field(callee.Path[0])
		if field == nil {
			v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: store %s has no handler %q", e.Name, pd.Name, st.Name, callee.Path[0]),
				syntax.Suggest(callee.Path[0], handlerNamesOf(st)))
			return
		}
		if field.Type.Kind != syntax.TypeFunc {
			v.add(call.At, callee.End(), fmt.Sprintf("%s.%s: store.%s.%s is a value, not a handler; declare it as %s func(...)",
				e.Name, pd.Name, st.Name, field.Name, field.Name), "")
			return
		}
		v.checkCallArgs(e, pd.Name, call, field.Type.Args, callee.End())
		v.checkCallResult(e, pd, call, "store."+st.Name+"."+field.Name, field.Type.Result)
	case "setup":
		sig, ok := v.setupFuncs[callee.Prop]
		if !ok {
			v.add(call.At, call.At+syntax.Pos(len("setup.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: no setup function %q", e.Name, pd.Name, callee.Prop), "")
			return
		}
		v.checkSetupArgs(call, sig, call.At)
		for _, a := range call.Args {
			v.checkRefs(e, anyProp, a)
		}
		v.checkCallResult(e, pd, call, "setup function "+callee.Prop, sig.result)
	case "props":
		if v.entry {
			v.add(call.At, call.At+syntax.Pos(len("props.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: props.%s has no value: only an imported fragment receives props", e.Name, pd.Name, callee.Prop), "")
			return
		}
		pr := v.file.Prop(callee.Prop)
		if pr == nil {
			v.add(call.At, call.At+syntax.Pos(len("props.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: no prop %q", e.Name, pd.Name, callee.Prop),
				syntax.Suggest(callee.Prop, declaredPropNames(v.file)))
			return
		}
		if pr.Type.Kind != syntax.TypeFunc {
			v.add(call.At, call.At+syntax.Pos(len("props.")+len(callee.Prop)),
				fmt.Sprintf("%s.%s: props.%s is a value, not a handler; declare it as %s func(...)",
					e.Name, pd.Name, callee.Prop, callee.Prop), "")
			return
		}
		v.checkCallArgs(e, pd.Name, call, pr.Type.Args, call.At+syntax.Pos(len("props.")+len(callee.Prop)))
		v.checkCallResult(e, pd, call, "props."+callee.Prop, pr.Type.Result)
	default:
		v.add(call.At, call.At+syntax.Pos(len(callee.ID)+1+len(callee.Prop)),
			fmt.Sprintf("%s.%s: a call on %q is an event, not a value; use a store handler or a setup function", e.Name, pd.Name, callee.ID), "")
	}
}

// builtinResultType is the type a builtin returns, or nil when it is unknown.
func builtinResultType(call *syntax.Call) *syntax.Type {
	if call.Callee != nil {
		return nil
	}
	switch call.Name {
	case "formatf", "t", "tn", "tg", "formatNumber", "formatPercent", "formatCurrency", "formatDate":
		return &syntax.Type{Kind: syntax.TypeScalar, Name: "string", At: call.At}
	case "len", "cap":
		return &syntax.Type{Kind: syntax.TypeScalar, Name: "int", At: call.At}
	case "min", "max":
		return &syntax.Type{Kind: syntax.TypeScalar, Name: "any", At: call.At}
	}
	return nil
}

// checkCallResult reports a call whose declared result cannot feed the
// property, including the boolean case where a comparison is the way out.
func (v *validator) checkCallResult(e *syntax.Element, pd *Prop, call *syntax.Call, what string, result *syntax.Type) {
	n := len(call.Name) + 2
	if call.Callee != nil {
		n = len(call.Callee.ID) + 1 + len(call.Callee.Prop) + 2
	}
	at, end := call.At, call.At+syntax.Pos(n)
	if result == nil {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns nothing; a value needs a result", e.Name, pd.Name, what), "")
		return
	}
	if pd == nil || pd == anyProp || pd == lenProp {
		return
	}
	if result.Kind == syntax.TypeScalar && result.Name == "any" {
		return
	}
	if pd.Type == TypeID {
		v.add(at, end, fmt.Sprintf("%s.%s cannot come from a call: an id names a node once", e.Name, pd.Name), "")
		return
	}
	if pd.Type == TypeBool {
		if ft, ok := TypeOf(result); ok && ft == TypeBool {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns %s, not bool; compare it, as %s(...) == ...",
				e.Name, pd.Name, what, result.String(), what), "")
		return
	}
	if pd.Type == TypeList {
		if result.Kind == syntax.TypeSlice && listSliceFits(*result, pd.Elem) {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns %s, not a list of %s", e.Name, pd.Name, what, result.String(), pd.Elem), "")
		return
	}
	ft, known := TypeOf(result)
	if known && typesFit(ft, pd.Type) {
		return
	}
	v.add(at, end,
		fmt.Sprintf("%s.%s: %s returns %s, not %s", e.Name, pd.Name, what, result.String(), typeName(pd.Type)), "")
}

// checkBuiltin validates a call in a value position: the name is a builtin, the
// argument count fits, and each argument can be a value. len and cap accept a
// list, which no other value position does. A function a setup block declares is
// accepted too; its body and arguments are the interpreter's concern.
func (v *validator) checkBuiltin(e *syntax.Element, call *syntax.Call) {
	at := call.At
	end := at + syntax.Pos(len(call.Name)+2)
	if sig, ok := v.setupFuncs[call.Name]; ok {
		v.checkSetupArgs(call, sig, at)
		for _, a := range call.Args {
			v.checkRefs(e, anyProp, a)
		}
		return
	}
	sig, ok := builtinSigs[call.Name]
	if !ok {
		names := make([]string, 0, len(builtinSigs))
		for n := range builtinSigs {
			names = append(names, n+"(…)")
		}
		sort.Strings(names)
		v.add(at, end,
			fmt.Sprintf("%s.%s: %q is not a builtin; a value can call %s", e.Name, condName(call), call.Name, strings.Join(names, ", ")),
			syntax.Suggest(call.Name, builtinNames()))
		return
	}
	if len(call.Args) < sig.min || (sig.max >= 0 && len(call.Args) > sig.max) {
		want := fmt.Sprintf("%d", sig.min)
		if sig.max < 0 {
			want = fmt.Sprintf("at least %d", sig.min)
		} else if sig.max != sig.min {
			want = fmt.Sprintf("%d to %d", sig.min, sig.max)
		}
		v.add(at, end, fmt.Sprintf("%s.%s: %s takes %s argument(s), got %d", e.Name, condName(call), call.Name, want, len(call.Args)), "")
		return
	}
	argProp := anyProp
	if call.Name == "len" || call.Name == "cap" {
		argProp = lenProp
	}
	for _, a := range call.Args {
		v.checkRefs(e, argProp, a)
	}
}

// SetupDiagnostics parses setup bodies with Go's parser and maps the errors back
// to their .goi positions. The interpreter still owns type and runtime errors;
// this covers the syntax the language server can report immediately.
// InlineDiagnostics type-checks each inline function body in the setup
// environment of its file. The body's captures become parameters of a wrapper,
// so go/types can see lang.Code or a store handler call with a wrong arity.
func InlineDiagnostics(f *syntax.File) syntax.Diagnostics {
	if f == nil {
		return nil
	}
	var out syntax.Diagnostics
	seen := map[string]bool{}
	ids := inlineIDs(f)
	for _, lit := range syntax.FuncLits(f) {
		if lit == nil || lit.Src == "" {
			continue
		}
		var st *syntax.Setup
		for i := range f.Setups {
			if f.Setups[i].Src == lit.Src {
				st = &f.Setups[i]
				break
			}
		}
		if st == nil {
			// A file with inline handlers but no setup block still gets a
			// synthetic setup at runtime; type-check the body the same way.
			st = &syntax.Setup{Src: lit.Src, Props: lit.Props}
		}
		var params []string
		used := map[string]bool{}
		add := func(name string, t syntax.Type) {
			if name == "" || name == "_" || used[name] {
				return
			}
			used[name] = true
			params = append(params, name+" "+t.String())
		}
		for _, c := range lit.Captures {
			add(c.Name, c.Type)
		}
		for _, p := range lit.Params {
			add(p.Name, p.Type)
		}
		prefix := "\nfunc goiInline(" + strings.Join(params, ", ") + ")"
		if lit.Result != nil {
			prefix += " " + lit.Result.String()
		}
		prefix += " {\n"
		code := st.Code + prefix + lit.Body + "\n}"
		var stores []syntax.DataStore
		for _, store := range f.Stores {
			if store.Global || store.Src == st.Src {
				stores = append(stores, store)
			}
		}
		a := gosetup.AnalyzeWithStores(code, stores, f.Shapes, st.Props)
		bodyStart := len(st.Code) + len(prefix)
		for _, item := range a.Diagnostics() {
			if item.Offset < bodyStart || item.Offset > bodyStart+len(lit.Body) {
				continue
			}
			if isInlineKnownName(item.Msg, ids) {
				continue
			}
			pos := lit.BodyAt + syntax.Pos(item.Offset-bodyStart)
			key := fmt.Sprintf("%s:%d:%s", lit.Src, pos, item.Msg)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, syntax.Diagnostic{Src: lit.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	return out
}

// isInlineKnownName drops the undefined-name errors for element ids and
// window, which the setup analyzer does not declare but the runtime does.
func isInlineKnownName(msg string, ids map[string]bool) bool {
	for _, prefix := range []string{"undefined: ", "undefined selector: "} {
		if strings.HasPrefix(msg, prefix) {
			name := strings.TrimPrefix(msg, prefix)
			if name == "window" || name == "router" || ids[name] {
				return true
			}
		}
	}
	return false
}

// inlineIDs lists the element ids in the design, for the analyzer's placeholders.
func inlineIDs(f *syntax.File) map[string]bool {
	out := map[string]bool{}
	if f == nil || f.Root == nil {
		return out
	}
	syntax.WalkElements(f.Root, func(e *syntax.Element) {
		for _, p := range e.Props() {
			if p.Name != "id" {
				continue
			}
			if txt, ok := literalText(p.Value); ok {
				out[txt] = true
			}
		}
	})
	return out
}

func SetupDiagnostics(f *syntax.File) syntax.Diagnostics {
	if f == nil || len(f.Setups) == 0 {
		return nil
	}
	const prefix = "package setup\n"
	var out syntax.Diagnostics
	for _, st := range f.Setups {
		_, err := parser.ParseFile(token.NewFileSet(), "_.go", prefix+st.Code, parser.AllErrors)
		if err == nil {
			continue
		}
		list, ok := err.(scanner.ErrorList)
		if !ok {
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: st.Body, End: st.Body + 1, Message: err.Error()})
			continue
		}
		starts := setupLineStarts(st.Code)
		for _, item := range list {
			// go/parser sees `package setup` as line 1, so the body's first
			// line is line 2. Column is already a byte offset within that line.
			line := item.Pos.Line - 2
			if line < 0 {
				line = 0
			}
			base := 0
			if line < len(starts) {
				base = starts[line]
			}
			off := base + item.Pos.Column - 1
			pos := st.Body + syntax.Pos(off)
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	// A lifecycle hook with the wrong signature, a generic declaration or a
	// name that collides with the generated program is rejected before it can
	// fall back to an interpreter that hides the mistake.
	for _, st := range f.Setups {
		for _, item := range gosetup.CheckSetup(st.Code, f.Shapes) {
			pos := st.Body + syntax.Pos(item.Offset)
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	// Type-check the body with the compiler's own checker. It knows the
	// standard library, which is what a setup block may import.
	for _, st := range f.Setups {
		for _, item := range gosetup.AnalyzeWithStores(st.Code, visibleStores(f, st.Src), f.Shapes, st.Props).Diagnostics() {
			pos := st.Body + syntax.Pos(item.Offset)
			out = append(out, syntax.Diagnostic{Src: st.Src, Pos: pos, End: pos + 1, Message: item.Msg})
		}
	}
	return out
}

// setupLineStarts returns the byte offset of each line in a setup body.
func setupLineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// setupDecls collects the top-level functions and values a file's setup blocks
// declare. A broken block is reported by the interpreter at load; validation
// only needs the names it can read.
// setupSig is what the checker knows about one setup function: its declared
// result type and the number of arguments a call takes. max is -1 for a
// variadic function, where min is the fixed part.
type setupSig struct {
	result   *syntax.Type
	args     []syntax.Field
	min, max int
}

func setupDecls(f *syntax.File) (funcs map[string]setupSig, values map[string]*syntax.Type) {
	if f == nil || len(f.Setups) == 0 {
		return nil, nil
	}
	funcs, values = map[string]setupSig{}, map[string]*syntax.Type{}
	for _, st := range f.Setups {
		pf, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+st.Code, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		funcTypes := map[string]*syntax.Type{}
		// Functions first, so `var f = picked` can take picked's type.
		for _, d := range pf.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			var result *syntax.Type
			if fn.Type.Results != nil && len(fn.Type.Results.List) == 1 {
				result = goSetupType(fn.Type.Results.List[0].Type)
			}
			fixed, variadic := 0, false
			if fn.Type.Params != nil {
				for _, field := range fn.Type.Params.List {
					if _, ok := field.Type.(*ast.Ellipsis); ok {
						variadic = true
						continue
					}
					n := len(field.Names)
					if n == 0 {
						n = 1
					}
					fixed += n
				}
			}
			ft := goSetupFuncType(fn.Type)
			if ft == nil {
				ft = &syntax.Type{Kind: syntax.TypeFunc}
			}
			sig := setupSig{result: result, args: ft.Args, min: fixed, max: fixed}
			if variadic {
				sig.max = -1
			}
			funcs[fn.Name.Name] = sig
			funcTypes[fn.Name.Name] = ft
		}
		for _, d := range pf.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				typ := goSetupType(vs.Type)
				if typ == nil && len(vs.Values) == 1 {
					switch v := vs.Values[0].(type) {
					case *ast.FuncLit:
						typ = goSetupFuncType(v.Type)
					case *ast.Ident:
						typ = funcTypes[v.Name]
						if typ == nil {
							if prev := values[v.Name]; prev != nil && prev.Kind == syntax.TypeFunc {
								typ = prev
							}
						}
					default:
						typ = goSetupValueType(vs.Values)
					}
				}
				for _, name := range vs.Names {
					values[name.Name] = typ
					if typ != nil && typ.Kind == syntax.TypeFunc {
						funcs[name.Name] = sigOfType(typ)
					}
				}
			}
		}
	}
	return funcs, values
}

// sigOfType turns a function type into the call signature setupDecls records.
func sigOfType(t *syntax.Type) setupSig {
	fixed := 0
	variadic := false
	for _, a := range t.Args {
		if a.Type.Variadic {
			variadic = true
			continue
		}
		fixed++
	}
	sig := setupSig{result: t.Result, args: t.Args, min: fixed, max: fixed}
	if variadic {
		sig.max = -1
	}
	return sig
}

// goSetupFuncType converts a Go func type to the design's type form, which is
// what makes a function-valued setup variable callable from a design.
func goSetupFuncType(t *ast.FuncType) *syntax.Type {
	if t == nil {
		return nil
	}
	out := &syntax.Type{Kind: syntax.TypeFunc}
	if t.Params != nil {
		for _, field := range t.Params.List {
			typ := goSetupType(field.Type)
			if ell, ok := field.Type.(*ast.Ellipsis); ok {
				typ = goSetupType(ell.Elt)
				if typ != nil {
					typ.Variadic = true
				}
			}
			if typ == nil {
				return nil
			}
			n := len(field.Names)
			if n == 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				name := ""
				if i < len(field.Names) {
					name = field.Names[i].Name
				}
				out.Args = append(out.Args, syntax.Field{Name: name, Type: *typ})
			}
		}
	}
	if t.Results != nil && len(t.Results.List) == 1 {
		out.Result = goSetupType(t.Results.List[0].Type)
	}
	return out
}

// condName names the property a call was found in, for a diagnostic.
func condName(call *syntax.Call) string {
	if call.Name == "" {
		return "value"
	}
	return call.Name
}

// builtinNames lists the builtins, for suggestions.
func builtinNames() []string {
	out := make([]string, 0, len(builtinSigs))
	for n := range builtinSigs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// boolProp stands in for the property a block condition reads, so a reference
// in an `if` condition is type-checked exactly like a bool property value.
var boolProp = &Prop{Name: "condition", Type: TypeBool}

// condElement names a block condition in diagnostics: "{#if}.condition: ...".
// The caller sets Src to the block's file, so a local store in a condition
// resolves the same way it does in an element.
func condElement(src string) *syntax.Element { return &syntax.Element{Name: "{#if}", Src: src} }

// anyProp marks a reference whose target type is not checked, because a
// comparison decides the type itself (`r.title == "hide"`).
var anyProp = &Prop{Name: "value", Type: TypeString}

// walkBlockRefs checks the references inside block conditions and arms.
func (v *validator) walkBlockRefs(blk *syntax.Block) {
	v.src = blk.Src
	if blk.Kind == syntax.BlockContinue || blk.Kind == syntax.BlockBreak {
		return
	}
	if blk.Kind == syntax.BlockFor {
		v.walkForRefs(blk)
		return
	}
	if blk.Kind == syntax.BlockSwitch {
		v.checkRefs(condElement(blk.Src), anyProp, blk.Subject)
	}
	for _, br := range blk.Branches {
		if br.Cond != nil {
			v.checkRefs(condElement(blk.Src), boolProp, br.Cond)
		}
		for _, val := range br.Vals {
			v.checkRefs(condElement(blk.Src), anyProp, val)
		}
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				v.walkRefs(x)
			case *syntax.Block:
				v.walkBlockRefs(x)
			}
		}
	}
}

// walkForRefs checks the references inside a range loop with its loop variables
// in scope.
func (v *validator) walkForRefs(blk *syntax.Block) {
	v.src = blk.Src
	keyShape, valShape, keyType, valType := v.checkForRange(blk)
	defer func() {
		v.scopes = v.scopes[:len(v.scopes)-1]
		v.loopTypes = v.loopTypes[:len(v.loopTypes)-1]
		v.loopNames = v.loopNames[:len(v.loopNames)-1]
	}()
	v.scopes = append(v.scopes, map[string]*syntax.DataShape{})
	v.loopTypes = append(v.loopTypes, map[string]*syntax.Type{})
	v.loopNames = append(v.loopNames, map[string]bool{})
	top := v.scopes[len(v.scopes)-1]
	types := v.loopTypes[len(v.loopTypes)-1]
	names := v.loopNames[len(v.loopNames)-1]
	for _, lv := range []struct {
		name string
		at   syntax.Pos
	}{{blk.LoopKey(), blk.KeyAt}, {blk.LoopVal(), blk.ValAt}} {
		if lv.name != "" {
			names[lv.name] = true
		}
		if reservedValueName(lv.name) {
			v.add(lv.at, lv.at+syntax.Pos(len(lv.name)),
				fmt.Sprintf("%q is a reserved name; a loop variable cannot shadow it", lv.name), "")
		}
	}
	if k := blk.LoopKey(); k != "" {
		if keyShape != nil {
			top[k] = keyShape
		} else if keyType != nil {
			types[k] = keyType
		}
	}
	if k := blk.LoopVal(); k != "" {
		if valShape != nil {
			top[k] = valShape
		} else if valType != nil {
			types[k] = valType
		}
	}
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				v.walkRefs(x)
			case *syntax.Block:
				v.walkBlockRefs(x)
			}
		}
	}
}

func (v *validator) checkRefs(e *syntax.Element, pd *Prop, val syntax.Value) {
	switch x := val.(type) {
	case *syntax.Map:
		for _, entry := range x.Entries {
			v.checkRefs(e, pd, entry.Value)
		}
	case *syntax.Modifier:
		for _, entry := range x.Entries {
			v.checkRefs(e, pd, entry.Value)
			if entry.Cond != nil {
				v.checkRefs(e, boolProp, entry.Cond)
			}
		}
	case *syntax.Binary:
		// A comparison mixes two values of the same type on purpose, so
		// neither side is checked against the property; a logical operator
		// combines two bools.
		if isComparison(x.Op) {
			v.checkRefs(e, anyProp, x.Left)
			v.checkRefs(e, anyProp, x.Right)
			return
		}
		v.checkRefs(e, pd, x.Left)
		v.checkRefs(e, pd, x.Right)
	case *syntax.Unary:
		v.checkRefs(e, pd, x.X)
	case *syntax.Ternary:
		// The condition is a bool; only the two results feed the property.
		v.checkRefs(e, boolProp, x.Cond)
		v.checkRefs(e, pd, x.Then)
		v.checkRefs(e, pd, x.Else)
	case *syntax.Call:
		v.checkValueCall(e, pd, x)
	case *syntax.Index:
		v.checkRefs(e, anyProp, x.Base)
		v.checkRefs(e, anyProp, x.Key)
	case *syntax.Ref:
		if pd == nil {
			return
		}
		at := x.At
		end := x.End()
		free := pd == anyProp || pd == lenProp
		// A colour reference is checked by checkLiteral, which knows the two
		// namespaces; it is not an element id.
		if pd.Type == TypeColor && (x.ID == "theme" || x.ID == "customColor") {
			return
		}
		if target, key, isState, ok := v.stateRef(e, pd, x, at, end); isState {
			if !ok {
				return
			}
			switch {
			case !StateValueName(key):
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s has no state %q", e.Name, pd.Name, target.Name, key),
					syntax.Suggest(key, StateValueNames()))
			case !free && pd.Type != TypeBool:
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s.state.%s is a bool, not %s", e.Name, pd.Name, target.Name, key, typeName(pd.Type)), "")
			}
			return
		}
		if x.ID == "props" {
			v.checkPropRef(e, pd, x, at, end, free)
			return
		}
		if x.ID == "store" {
			v.checkStoreRef(e, pd, x, at, end, free)
			return
		}
		if sh := v.lookupLoopVar(x.ID); sh != nil {
			v.checkFieldRef(e, pd, x, sh, at, end, free)
			return
		}
		if v.lookupLoopType(x.ID) != nil || v.lookupLoopName(x.ID) {
			// A loop over a setup value can hold a type declared in setup,
			// whose fields only Go can check. Accept the field access rather
			// than calling the loop variable an unknown id.
			return
		}
		if x.ID == "app" || x.ID == "window" {
			if ok, hint := globalProp(x.ID, x.Prop); !ok {
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s has no property %q", e.Name, pd.Name, x.ID, x.Prop), hint)
			}
			return
		}
		target, prop, ok := v.refTarget(e, pd, x, at, end)
		if !ok {
			return
		}
		tdef, ok := Lookup(target.Name)
		if !ok {
			return
		}
		tp := tdef.Prop(prop)
		switch {
		case tp == nil:
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s has no property %q", e.Name, pd.Name, target.Name, prop),
				syntax.Suggest(prop, propNames(tdef)))
		case free:
			// The comparison decides the type.
		case tp.Type != pd.Type && !(tp.Type == TypeString && pd.Type == TypeEnum) && !(tp.Type == TypeEnum && pd.Type == TypeString):
			v.add(at, end,
				fmt.Sprintf("%s.%s: %s.%s is %s, not %s", e.Name, pd.Name, target.Name, prop,
					typeName(tp.Type), typeName(pd.Type)), "")
		case targetValueHasPercent(target, prop):
			// A parent's percentage is resolved by the time its children are
			// placed; any other target has no parent known here.
			if x.ID != "parent" {
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s.%s is a percentage, which cannot be referenced", e.Name, pd.Name, target.Name, prop), "")
			}
		}
	}
}

// refTarget resolves the element and the property a node reference reads,
// following the `parent` steps it names: `card.width` reads the element's own
// width, `parent.width` its enclosing element's, and `parent.parent.width` the
// one above that. The last name is always the property.
func (v *validator) refTarget(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos) (*syntax.Element, string, bool) {
	var target *syntax.Element
	steps := make([]string, 0, len(x.Path)+2)
	if x.ID == "parent" {
		target = e
		steps = append(steps, "parent")
	} else {
		t, ok := v.elems[x.ID]
		if !ok {
			v.add(at, end, fmt.Sprintf("%s.%s references unknown id %q", e.Name, pd.Name, x.ID), "")
			return nil, "", false
		}
		target = t
	}
	steps = append(steps, x.Prop)
	steps = append(steps, x.Path...)
	prop := steps[len(steps)-1]
	for _, step := range steps[:len(steps)-1] {
		if step != "parent" {
			v.add(at, end,
				fmt.Sprintf("%s.%s: only `parent` can stand before a property, got %q", e.Name, pd.Name, step), "")
			return nil, "", false
		}
		target = v.parentOf[target]
		if target == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no parent element", e.Name, pd.Name, x.ID), "")
			return nil, "", false
		}
	}
	if prop == "parent" {
		v.add(at, end,
			fmt.Sprintf("%s.%s: `parent` is a step, not a value; read a property after it, such as parent.width", e.Name, pd.Name), "")
		return nil, "", false
	}
	return target, prop, true
}

// stateRef reports whether x reads a state value, `parent.state.hover` or
// `card.parent.state.focus`: the element whose state it reads and the key. The
// bools are "this is a state reference" and "it names an element".
func (v *validator) stateRef(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos) (*syntax.Element, string, bool, bool) {
	steps := make([]string, 0, len(x.Path)+2)
	steps = append(steps, x.ID, x.Prop)
	steps = append(steps, x.Path...)
	if len(steps) < 3 || steps[len(steps)-2] != "state" {
		return nil, "", false, false
	}
	base := steps[:len(steps)-2]
	key := steps[len(steps)-1]
	var target *syntax.Element
	up := base
	if x.ID == "parent" {
		target = e
	} else {
		t, ok := v.elems[x.ID]
		if !ok {
			v.add(at, end, fmt.Sprintf("%s.%s references unknown id %q", e.Name, pd.Name, x.ID), "")
			return nil, "", true, false
		}
		target = t
		up = base[1:]
	}
	for _, step := range up {
		if step != "parent" {
			v.add(at, end,
				fmt.Sprintf("%s.%s: only `parent` can stand before `state`, got %q", e.Name, pd.Name, step), "")
			return nil, "", true, false
		}
		target = v.parentOf[target]
		if target == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no parent element", e.Name, pd.Name, x.ID), "")
			return nil, "", true, false
		}
	}
	return target, key, true, true
}

// checkPropCall validates an event value inside a fragment: the call names a

// checkCallArgs checks a handler call's argument count and each argument's type
// against the declared parameters.
func (v *validator) checkCallArgs(e *syntax.Element, pname string, call *syntax.Call, params []syntax.Field, end syntax.Pos) {
	fixed := len(params)
	variadic := fixed > 0 && params[fixed-1].Type.Variadic
	if variadic {
		fixed--
	}
	if (!variadic && len(call.Args) != fixed) || (variadic && len(call.Args) < fixed) {
		want := fmt.Sprintf("%d", fixed)
		if variadic {
			want = fmt.Sprintf("at least %d", fixed)
		}
		v.add(call.At, end,
			fmt.Sprintf("%s.%s: %s takes %s argument(s), got %d",
				e.Name, pname, call.Callee.Prop, want, len(call.Args)), "")
		return
	}
	for i, a := range call.Args {
		param := &params[len(params)-1]
		if i < fixed {
			param = &params[i]
		}
		ft, known := TypeOf(&param.Type)
		if !known {
			// A slice, map, shape or any parameter: the runtime converts the
			// value, so only the reference is checked here.
			v.checkRefs(e, anyProp, a)
			continue
		}
		prop := &Prop{Name: pname, Type: ft}
		v.checkLiteral(e, prop, a)
		v.checkRefs(e, prop, a)
	}
}

// handlerNamesOf lists a store's handlers, for suggestions.
func handlerNamesOf(st *syntax.DataStore) []string {
	if st == nil {
		return nil
	}
	out := make([]string, 0, len(st.Fields))
	for _, f := range st.Fields {
		if f.Type.Kind == syntax.TypeFunc {
			out = append(out, f.Name)
		}
	}
	return out
}

// checkEventValue validates the function value an event property takes. It may
// be a store handler, a props handler, a setup function or an inline function,
// and its signature must be exactly the event's payload.
func (v *validator) checkEventValue(e *syntax.Element, ev EventDef, p *syntax.Property) {
	switch x := p.Value.(type) {
	case *syntax.FuncLit:
		v.checkFuncLit(e, p.Name, x, &syntax.Type{Kind: syntax.TypeFunc, Args: ev.Payload}, true)
	case *syntax.Ref:
		v.checkEventRef(e, ev, p, x)
	case *syntax.Ident:
		sig, ok := v.setupFuncs[x.Val]
		if !ok {
			v.add(x.At, x.At+syntax.Pos(len(x.Val)),
				fmt.Sprintf("%s.%s: %q is not a setup function; an event takes a function value such as store.Name.handler or props.handler", e.Name, p.Name, x.Val), "")
			return
		}
		v.checkFuncType(e, p.Name, x.At, x.At+syntax.Pos(len(x.Val)), x.Val, &syntax.Type{Kind: syntax.TypeFunc, Args: sig.args, Result: sig.result}, ev.Payload, true)
	case *syntax.Call:
		v.add(x.At, x.At+syntax.Pos(len(edgeOf(x))),
			fmt.Sprintf("%s.%s: an event takes a function value, not a call; write %s without parentheses",
				e.Name, p.Name, callWithoutArgs(x)), "")
	default:
		v.add(p.NameAt, p.NameAt+syntax.Pos(len(p.Name)),
			fmt.Sprintf("%s.%s expects a function value such as store.Name.handler or a func literal", e.Name, p.Name), "")
	}
}

// checkEventRef validates a named handler in an event position.
func (v *validator) checkEventRef(e *syntax.Element, ev EventDef, p *syntax.Property, x *syntax.Ref) {
	at, end := x.At, x.End()
	switch x.ID {
	case "store":
		src := x.Src
		if src == "" {
			src = e.Src
		}
		st := v.storeFor(x.Prop, src)
		if st == nil {
			if known := v.file.Store(x.Prop); known != nil {
				v.add(at, end, fmt.Sprintf("%s.%s: store %q is local to %s", e.Name, p.Name, x.Prop, known.Src), "")
			} else {
				v.add(at, end, fmt.Sprintf("%s.%s: no store %q", e.Name, p.Name, x.Prop),
					syntax.Suggest(x.Prop, v.storeNames(src)))
			}
			return
		}
		if len(x.Path) != 1 {
			v.add(at, end, fmt.Sprintf("%s.%s: %s is not a handler; write store.%s.<handler>", e.Name, p.Name, x.Text(), st.Name), "")
			return
		}
		field := st.Field(x.Path[0])
		if field == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: store %s has no handler %q", e.Name, p.Name, st.Name, x.Path[0]),
				syntax.Suggest(x.Path[0], handlerNamesOf(st)))
			return
		}
		if field.Type.Kind != syntax.TypeFunc {
			v.add(at, end, fmt.Sprintf("%s.%s: store.%s.%s is a value, not a handler; declare it as %s func(...)",
				e.Name, p.Name, st.Name, field.Name, field.Name), "")
			return
		}
		v.checkFuncType(e, p.Name, at, end, "store."+st.Name+"."+field.Name, &field.Type, ev.Payload, true)
	case "props":
		if v.entry {
			v.add(at, end, fmt.Sprintf("%s.%s: props.%s has no value: only an imported fragment receives props", e.Name, p.Name, x.Prop), "")
			return
		}
		pr := v.file.Prop(x.Prop)
		if pr == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: no prop %q", e.Name, p.Name, x.Prop),
				syntax.Suggest(x.Prop, declaredPropNames(v.file)))
			return
		}
		if pr.Type.Kind != syntax.TypeFunc {
			v.add(at, end, fmt.Sprintf("%s.%s: props.%s is a value, not a handler; declare it as %s func(...)",
				e.Name, p.Name, x.Prop, x.Prop), "")
			return
		}
		v.checkFuncType(e, p.Name, at, end, "props."+x.Prop, &pr.Type, ev.Payload, true)
	case "setup":
		sig, ok := v.setupFuncs[x.Prop]
		if !ok {
			v.add(at, end, fmt.Sprintf("%s.%s: no setup function %q", e.Name, p.Name, x.Prop), "")
			return
		}
		v.checkFuncType(e, p.Name, at, end, x.Prop, &syntax.Type{Kind: syntax.TypeFunc, Args: sig.args, Result: sig.result}, ev.Payload, true)
	case "router":
		if !RouterMethod(x.Prop) {
			v.add(at, end, fmt.Sprintf("%s.%s: router has no method %q", e.Name, p.Name, x.Prop),
				syntax.Suggest(x.Prop, RouterMethods))
			return
		}
		if routerMethodTakesArgs(x.Prop) {
			v.add(at, end,
				fmt.Sprintf("%s.%s: router.%s takes arguments; write onClick: func() { router.%s(…) }",
					e.Name, p.Name, x.Prop, x.Prop), "")
			return
		}
		v.checkNoPayload(e, p.Name, at, end, x.Text(), ev.Payload)
	case "window":
		if !WindowMethod(x.Prop) {
			v.add(at, end, fmt.Sprintf("%s.%s: window has no method %q", e.Name, p.Name, x.Prop),
				syntax.Suggest(x.Prop, WindowMethods))
			return
		}
		if windowMethodTakesArgs(x.Prop) {
			v.add(at, end,
				fmt.Sprintf("%s.%s: window.%s takes arguments; write onClick: func() { window.%s(…) }",
					e.Name, p.Name, x.Prop, x.Prop), "")
			return
		}
		v.checkNoPayload(e, p.Name, at, end, x.Text(), ev.Payload)
	default:
		if target, ok := v.elems[x.ID]; ok && NodeMethod(x.Prop) {
			if nodeMethodTakesArgs(x.Prop) {
				v.add(at, end,
					fmt.Sprintf("%s.%s: %s takes arguments; write onClick: func() { %s(…) }",
						e.Name, p.Name, x.Text(), x.Text()), "")
				return
			}
			v.checkNodeMethodTarget(e, p.Name, at, end, target, x.Prop)
			v.checkNoPayload(e, p.Name, at, end, x.Text(), ev.Payload)
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is not a handler; an event takes store.Name.handler, props.handler or a func literal",
				e.Name, p.Name, x.Text()), "")
	}
}

// MethodTakesArgs reports whether a node method needs arguments of its own.
func MethodTakesArgs(name string) bool { return nodeMethodTakesArgs(name) }

func nodeMethodTakesArgs(name string) bool {
	switch name {
	case "play", "pause", "stop", "toggle", "expand", "clear", "toggleFullscreen",
		"fullscreen", "windowed":
		return false
	}
	return true
}

// routerMethodTakesArgs reports whether a Router action needs an inline call in
// an event position.
func routerMethodTakesArgs(name string) bool {
	switch name {
	case "back", "forward":
		return false
	}
	return true
}

func windowMethodTakesArgs(name string) bool {
	switch name {
	case "minimize", "toggleMaximize", "close":
		return false
	}
	return true
}

// checkNodeMethodTarget rejects a method the target element does not have.
func (v *validator) checkNodeMethodTarget(e *syntax.Element, pname string, at, end syntax.Pos, target *syntax.Element, method string) {
	def, ok := Lookup(target.Name)
	if !ok {
		return
	}
	switch method {
	case "expand":
		if def.Prop("expanded") == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no expanded state to set", e.Name, pname, target.Name), "")
		}
	case "clear":
		switch target.Name {
		case "TextField", "SearchBar", "TextArea":
		default:
			v.add(at, end, fmt.Sprintf("%s.%s: only a text input has clear", e.Name, pname), "")
		}
	case "setObscureText":
		if def.Prop("obscureText") == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s has no obscureText to set", e.Name, pname, target.Name), "")
		}
	case "show":
		if def.Name != "Popover" {
			v.add(at, end, fmt.Sprintf("%s.%s: only a Popover has show", e.Name, pname), "")
		}
	case "scrollTo", "scrollToSmooth", "scrollToNthChild", "scrollToNthChildSmooth",
		"scrollToChild", "scrollToChildSmooth", "autoScroll", "autoScrollSmooth":
		if def.Prop("scroll") == nil {
			v.add(at, end, fmt.Sprintf("%s.%s: %s does not scroll", e.Name, pname, target.Name), "")
		}
	}
}

// checkNoPayload accepts an element or window method value, which takes no
// arguments of its own, only on an event that passes none.
func (v *validator) checkNoPayload(e *syntax.Element, pname string, at, end syntax.Pos, label string, payload []syntax.Field) {
	if len(payload) > 0 {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s takes no parameters; this event passes %s",
				e.Name, pname, label, funcText(payload, nil)), "")
	}
}

// checkFuncType reports a function value whose signature is not the exact one
// the position needs. A handler for an event takes the event's payload and
// returns nothing; a callback prop may return the value its props block names.
func (v *validator) checkFuncType(e *syntax.Element, pname string, at, end syntax.Pos, label string, ft *syntax.Type, want []syntax.Field, event bool) {
	if ft == nil || ft.Kind != syntax.TypeFunc {
		v.add(at, end, fmt.Sprintf("%s.%s: %s is not a function", e.Name, pname, label), "")
		return
	}
	if event && ft.Result != nil {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s returns a value; an event needs a function that returns nothing", e.Name, pname, label), "")
	}
	if !sameFields(ft.Args, want) {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s has signature %s; this event passes %s",
				e.Name, pname, label, funcText(ft.Args, ft.Result), funcText(want, nil)), "")
	}
}

// checkFuncLit validates an inline function's signature and body.
func (v *validator) checkFuncLit(e *syntax.Element, pname string, lit *syntax.FuncLit, want *syntax.Type, event bool) {
	if event && lit.Result != nil {
		v.add(lit.At, lit.At+syntax.Pos(len("func")),
			fmt.Sprintf("%s.%s: an inline event handler returns nothing", e.Name, pname), "")
	}
	if want != nil && !sameFields(lit.Params, want.Args) {
		v.add(lit.At, lit.At+syntax.Pos(len("func")),
			fmt.Sprintf("%s.%s: the inline function has signature %s; this position needs %s",
				e.Name, pname, funcText(lit.Params, lit.Result), funcText(want.Args, want.Result)), "")
	}
	v.checkFuncBody(e, pname, lit)
}

// collectBaseIdents collects the identifiers a selector base reads, walking
// through nested selectors without treating a field name as a variable.
func collectBaseIdents(n ast.Node, out map[string]bool) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			collectBaseIdents(x.X, out)
			return false
		case *ast.Ident:
			out[x.Name] = true
		}
		return true
	})
}

// checkFuncBody parses the raw Go body, records the loop variables it captures
// and reports a body that is not Go.
func (v *validator) checkFuncBody(e *syntax.Element, pname string, lit *syntax.FuncLit) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "inline.go", "package p\nfunc _() {\n"+lit.Body+"\n}\n", parser.SkipObjectResolution)
	if err != nil {
		line := 1
		if scan, ok := err.(scanner.ErrorList); ok && len(scan) > 0 {
			line = scan[0].Pos.Line
		}
		at := lit.BodyAt
		if line > 1 {
			at += syntax.Pos(line - 1)
		}
		v.add(at, at+1, fmt.Sprintf("%s.%s: inline function body: %v", e.Name, pname, err), "")
		return
	}
	params := map[string]bool{}
	for _, p := range lit.Params {
		params[p.Name] = true
	}
	captures := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			// The selected field is not a capture; its base expression may be.
			// Walk the whole base chain, so `row.meta.title` still captures row.
			collectBaseIdents(x.X, captures)
			return false
		case *ast.Ident:
			captures[x.Name] = true
		}
		return true
	})
	// A name-based walk over-captures locals and composite-literal keys and
	// under-captures a shadowed name. Let go/types resolve the body against the
	// loop variables when it can; fall back to names if the wrapper does not
	// type-check.
	candidates := make([]string, 0, len(captures))
	for name := range captures {
		if v.lookupLoopName(name) {
			candidates = append(candidates, name)
		}
	}
	free, resolved := gosetup.CapturedNames(lit.Body, candidates)
	seen := map[string]bool{}
	var list []syntax.Field
	for _, name := range identOrder(f) {
		if !captures[name] || params[name] || seen[name] || !v.lookupLoopName(name) {
			continue
		}
		if resolved && !free[name] {
			continue
		}
		seen[name] = true
		t := v.lookupLoopType(name)
		if t == nil {
			if sh := v.lookupLoopVar(name); sh != nil {
				t = &syntax.Type{Kind: syntax.TypeScalar, Name: sh.Name, At: lit.BodyAt}
			} else {
				t = &syntax.Type{Kind: syntax.TypeScalar, Name: "any", At: lit.BodyAt}
			}
		}
		list = append(list, syntax.Field{Name: name, Type: *t, At: lit.BodyAt, Raw: rawCaptureType(t, v.file)})
	}
	if strings.Contains(lit.Body, "save") {
		fmt.Printf("DBG body=%q caps=%+v\n", lit.Body, list)
	}
	key := syntax.FuncLitKey(lit)
	if cached, ok := v.funcCaptures[key]; ok && len(cached) > 0 {
		lit.Captures = cached
		return
	}
	// A fragment copy can be validated before the caller copy; its scope has no
	// caller loop variable, so an empty result must not win the cache.
	v.funcCaptures[key] = list
	lit.Captures = list
}

// rawCaptureType reports a capture whose Go value must be passed through: a
// type declared in setup, which the tree cannot turn into a design row map.
func rawCaptureType(t *syntax.Type, f *syntax.File) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case syntax.TypeSlice, syntax.TypeMap:
		return rawCaptureType(t.Elem, f)
	case syntax.TypeFunc:
		return false
	}
	switch t.Name {
	case "any", "string", "bool", "color",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return false
	}
	return f == nil || f.Shape(t.Name) == nil
}

// identOrder lists every identifier in the parsed body once, in source order.
func identOrder(f *ast.File) []string {
	seen := map[string]bool{}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && !seen[id.Name] {
			seen[id.Name] = true
			out = append(out, id.Name)
		}
		return true
	})
	return out
}

// sameFields reports whether two parameter lists are exactly the same types.
func sameFields(a, b []syntax.Field) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameParamType(&a[i].Type, &b[i].Type) {
			return false
		}
	}
	return true
}

// sameParamType is sameType for a parameter position: the design has one
// number type, so an int and a float64 are the same argument, and color is the
// uint32 Go carries it in.
func sameParamType(a, b *syntax.Type) bool {
	if a == nil || b == nil || a.Kind != b.Kind {
		return sameType(a, b)
	}
	if a.Kind == syntax.TypeScalar {
		if isNumericType(a.Name) && isNumericType(b.Name) {
			return true
		}
		if (a.Name == "color" && b.Name == "uint32") || (a.Name == "uint32" && b.Name == "color") {
			return true
		}
	}
	return sameType(a, b)
}

// sameType reports whether two design types are identical.
func sameType(a, b *syntax.Type) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.Variadic != b.Variadic || a.Name != b.Name {
		return false
	}
	if !sameType(a.Elem, b.Elem) {
		return false
	}
	if !sameFields(a.Args, b.Args) {
		return false
	}
	return sameType(a.Result, b.Result)
}

// funcText writes a signature for a diagnostic, with the parameter names the
// declaration used.
func funcText(args []syntax.Field, result *syntax.Type) string {
	parts := make([]string, len(args))
	for i, a := range args {
		name := a.Name
		if name == "" {
			name = fmt.Sprintf("arg%d", i+1)
		}
		parts[i] = name + " " + a.Type.String()
	}
	s := "func(" + strings.Join(parts, ", ") + ")"
	if result != nil {
		s += " " + result.String()
	}
	return s
}

// callWithoutArgs is the callee text a diagnostic suggests for a call written
// where a function value belongs.
func callWithoutArgs(call *syntax.Call) string {
	if call.Callee != nil {
		return call.Callee.Text()
	}
	return call.Name
}

// visibleStores lists the stores a file may read: every global store plus the
// local store declared in src.
func visibleStores(f *syntax.File, src string) []syntax.DataStore {
	out := make([]syntax.DataStore, 0, len(f.Stores))
	for _, st := range f.Stores {
		if st.Global || st.Src == src {
			out = append(out, st)
		}
	}
	return out
}

// checkStoreRef validates `store.Name.field` against the store declaration and
// the property it feeds.
func (v *validator) checkStoreRef(e *syntax.Element, pd *Prop, x *syntax.Ref, at, end syntax.Pos, free bool) {
	src := x.Src
	if src == "" {
		src = e.Src
	}
	if len(x.Path) == 0 {
		v.add(at, end, fmt.Sprintf("%s.%s: a store is not a value; read store.%s.<field>", e.Name, pd.Name, x.Prop), "")
		return
	}
	st := v.file.Store(x.Prop)
	if st == nil {
		v.add(at, end, fmt.Sprintf("%s.%s: no store %q", e.Name, pd.Name, x.Prop),
			syntax.Suggest(x.Prop, v.storeNames(src)))
		return
	}
	if !st.Global && st.Src != src {
		v.add(at, end, fmt.Sprintf("%s.%s: store %q is local to %s; declare it in a .store.goi file to use it here",
			e.Name, pd.Name, x.Prop, st.Src), "")
		return
	}
	field := st.Field(x.Path[0])
	if field == nil {
		v.add(at, end, fmt.Sprintf("%s.%s: store %s has no field %q", e.Name, pd.Name, st.Name, x.Path[0]),
			syntax.Suggest(x.Path[0], storeFieldNames(st)))
		return
	}
	if field.Type.Kind == syntax.TypeFunc {
		v.add(at, end, fmt.Sprintf("%s.%s: store.%s.%s is a handler; call it in an event such as onClick: store.%s.%s(...)",
			e.Name, pd.Name, st.Name, field.Name, st.Name, field.Name), "")
		return
	}
	ft := &field.Type
	if len(x.Path) > 1 {
		next, sh, missing := resolveFieldPath(v.file, ft, x.Path[1:])
		if next == nil {
			v.add(at, end, pathDiagnostic(x, ft, sh, missing), pathSuggestion(sh, missing))
			return
		}
		ft = &next.Type
	}
	switch ft.Kind {
	case syntax.TypeFunc:
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is a handler; call it in an event", e.Name, pd.Name, x.Text()), "")
		return
	case syntax.TypeSlice, syntax.TypeMap:
		if pd == lenProp || free {
			return
		}
		if pd.Type == TypeList && listSliceFits(*ft, pd.Elem) {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is not a value; walk it with for i, row := range %s",
				e.Name, pd.Name, x.Text(), x.Text()), "")
		return
	}
	vft, _ := TypeOf(ft)
	if !free && !typesFit(vft, pd.Type) {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, x.Text(), typeName(vft), typeName(pd.Type)), "")
	}
}

// checkFieldRef validates `row.field` for a loop variable, against the shape the
// list holds.
func (v *validator) checkFieldRef(e *syntax.Element, pd *Prop, x *syntax.Ref, sh *syntax.DataShape, at, end syntax.Pos, free bool) {
	var field *syntax.DataField
	for i := range sh.Fields {
		if sh.Fields[i].Name == x.Prop {
			field = &sh.Fields[i]
			break
		}
	}
	if field == nil {
		names := make([]string, 0, len(sh.Fields))
		for _, f := range sh.Fields {
			names = append(names, f.Name)
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s has no field %q", e.Name, pd.Name, sh.Name, x.Prop),
			syntax.Suggest(x.Prop, names))
		return
	}
	ft := &field.Type
	if len(x.Path) > 0 {
		next, nsh, missing := resolveFieldPath(v.file, ft, x.Path)
		if next == nil {
			v.add(at, end, pathDiagnostic(x, ft, nsh, missing), pathSuggestion(nsh, missing))
			return
		}
		ft = &next.Type
	}
	if (ft.Kind == syntax.TypeSlice || ft.Kind == syntax.TypeMap) && pd != lenProp {
		if pd.Type == TypeList && listSliceFits(*ft, pd.Elem) {
			return
		}
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is not a value; walk it with for i, row := range %s",
				e.Name, pd.Name, x.Text(), x.Text()), "")
		return
	}
	vft, _ := TypeOf(ft)
	if !free && !typesFit(vft, pd.Type) {
		v.add(at, end,
			fmt.Sprintf("%s.%s: %s is %s, not %s", e.Name, pd.Name, x.Text(), typeName(vft), typeName(pd.Type)), "")
	}
}

// isComparison reports whether op compares two values.
func isComparison(op string) bool {
	switch op {
	case "==", "!=", "<", "<=", ">", ">=":
		return true
	}
	return false
}

// typesFit reports whether a data field type can feed a property type. A string
// may feed an enum and the other way round, as with id references.
// listSliceFits reports whether a store slice can feed a list property: the
// slice's element type must be the list's element type. A coordinate list also
// accepts a slice of two-number slices, which is how a GIS export writes pairs.
func listSliceFits(t syntax.Type, elem ValueType) bool {
	if t.Kind != syntax.TypeSlice || t.Elem == nil {
		return false
	}
	if elem == TypeCoords {
		if t.Elem.Kind != syntax.TypeSlice || t.Elem.Elem == nil {
			return false
		}
		ft, ok := TypeOf(t.Elem.Elem)
		return ok && typesFit(ft, TypeNumber)
	}
	ft, ok := TypeOf(t.Elem)
	return ok && typesFit(ft, elem)
}

func typesFit(from, to ValueType) bool {
	if from == to {
		return true
	}
	if from == TypeString && to == TypeEnum || from == TypeEnum && to == TypeString {
		return true
	}
	// A string field can name a colour role, which the runtime resolves; the
	// same leniency the schema gives a bare identifier.
	if from == TypeString && to == TypeColor {
		return true
	}
	// A scalar property takes any of the three, so a data field of any simple
	// type can fill a table cell's value.
	if to == TypeScalar {
		return from == TypeString || from == TypeNumber || from == TypeBool || from == TypeEnum
	}
	// A number can feed a string property: the runtime formats it, so
	// `text: store.Auth.count` shows the count.
	return from == TypeNumber && to == TypeString
}

// targetValueHasPercent reports whether the element declares the property as a
// percentage, directly or in a breakpoint map.
func targetValueHasPercent(e *syntax.Element, name string) bool {
	p := e.Prop(name)
	return p != nil && valueHasPercent(p.Value)
}

func valueHasPercent(val syntax.Value) bool {
	switch x := val.(type) {
	case *syntax.Percent:
		return true
	case *syntax.Binary:
		return valueHasPercent(x.Left) || valueHasPercent(x.Right)
	case *syntax.Unary:
		return valueHasPercent(x.X)
	case *syntax.Ternary:
		return valueHasPercent(x.Cond) || valueHasPercent(x.Then) || valueHasPercent(x.Else)
	case *syntax.Call:
		for _, a := range x.Args {
			if valueHasPercent(a) {
				return true
			}
		}
	case *syntax.Index:
		return valueHasPercent(x.Base) || valueHasPercent(x.Key)
	case *syntax.Map:
		for _, entry := range x.Entries {
			if valueHasPercent(entry.Value) {
				return true
			}
		}
	case *syntax.Modifier:
		for _, entry := range x.Entries {
			if valueHasPercent(entry.Value) || valueHasPercent(entry.Cond) {
				return true
			}
		}
	}
	return false
}

func literalText(val syntax.Value) (string, bool) {
	switch v := val.(type) {
	case *syntax.String:
		return v.Val, true
	case *syntax.Ident:
		return v.Val, true
	}
	return "", false
}

func kindName(val syntax.Value) string {
	switch val.Kind() {
	case syntax.StringKind:
		return "a string"
	case syntax.NumberKind:
		return "a number"
	case syntax.BoolKind:
		return "a bool"
	case syntax.ColorKind:
		return "a color"
	case syntax.IdentKind:
		return "an identifier"
	case syntax.MapKind:
		return "a map"
	case syntax.ModifierValueKind:
		return "a modifier"
	case syntax.PercentKind:
		return "a percentage"
	case syntax.RefKind:
		return "a reference"

	case syntax.BinaryKind, syntax.UnaryKind, syntax.TernaryKind:
		return "an expression"
	case syntax.CallKind:
		return "a handler call"
	case syntax.IndexKind:
		return "an index expression"
	}
	return "an unknown value"
}

// parseColor accepts #rgb, #rrggbb and #rrggbbaa.

// isChart reports whether an element name is one of the chart kinds, which are
// the only elements whose children are series.
func isChart(name string) bool { return componentdef.Chart(name) }

// listExample shows the shape a list property wants, so the diagnostic names
// the form instead of only rejecting the value.
func listExample(elem ValueType) string {
	switch elem {
	case TypeNumber:
		return "[42, 27, 18]"
	case TypeColor:
		return "[theme.primary, theme.tertiary, #c62828]"
	case TypeCoords:
		return "[[28.97, 41.01], [29.06, 41.08]]"
	}
	return `["Direct", "Search"]`
}

// listItemLen is how many source bytes an item covers, so a diagnostic can
// underline it. A literal with a known width uses it; everything else gets one
// byte, which still marks the spot.
func listItemLen(v syntax.Value) int {
	switch x := v.(type) {
	case *syntax.String:
		return len(x.Val) + 2
	case *syntax.Ident:
		return len(x.Val)
	case *syntax.Ref:
		return int(x.End() - x.At)
	}
	return 1
}

// scrollAlignValue reports whether a scroll alignment could be start, center or

// boolishValue reports whether a value could be a bool at run time: a literal
// bool, or an expression whose type the checker cannot know without running it.

// goSetupType turns a Go type expression in a setup declaration into the
// design's type shape, so a block condition or a loop range can be checked
// without running the interpreter. nil means "not known here".
func goSetupType(e ast.Expr) *syntax.Type {
	switch x := e.(type) {
	case *ast.Ident:
		return &syntax.Type{Kind: syntax.TypeScalar, Name: x.Name}
	case *ast.ArrayType:
		elem := goSetupType(x.Elt)
		if elem == nil {
			return nil
		}
		return &syntax.Type{Kind: syntax.TypeSlice, Elem: elem}
	case *ast.MapType:
		key, ok := x.Key.(*ast.Ident)
		if !ok {
			return nil
		}
		elem := goSetupType(x.Value)
		if elem == nil {
			return nil
		}
		return &syntax.Type{Kind: syntax.TypeMap, Name: key.Name, Elem: elem}
	case *ast.FuncType:
		return goSetupFuncType(x)
	}
	return nil
}

// goSetupValueType infers the type of a setup value from its initializer when
// it has no written type: the common `var ready = true` or `var items =
// []string{}` forms.
func goSetupValueType(values []ast.Expr) *syntax.Type {
	if len(values) == 0 {
		return nil
	}
	switch x := values[0].(type) {
	case *ast.BasicLit:
		switch x.Kind {
		case token.STRING:
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "string"}
		case token.INT:
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "int"}
		case token.FLOAT:
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "float64"}
		}
	case *ast.Ident:
		if x.Name == "true" || x.Name == "false" {
			return &syntax.Type{Kind: syntax.TypeScalar, Name: "bool"}
		}
	case *ast.CompositeLit:
		return goSetupType(x.Type)
	}
	return nil
}

// effectNames are the effects an in or out may name.
var effectNames = []string{"fade", "fly", "scale", "slide", "blur"}

// effectKeys is every parameter an effect accepts. delay, duration and easing
// are common to all of them.
var effectKeys = map[string][]string{
	"fade":  {"delay", "duration", "easing"},
	"fly":   {"delay", "duration", "easing", "x", "y", "opacity"},
	"scale": {"delay", "duration", "easing", "start", "opacity"},
	"slide": {"delay", "duration", "easing", "axis", "opacity"},
	"blur":  {"delay", "duration", "easing", "amount", "opacity"},
}

// checkEffect validates one effect against its kind. A blur is parsed but not
// drawn yet, so it gets a clear diagnostic instead of an effect that does
// nothing.
func (v *validator) checkEffect(element, prop string, eff *syntax.Effect) {
	what := element + "." + prop
	at, end := eff.At, eff.At+syntax.Pos(len(eff.Name))
	if eff.Name == "none" {
		if len(eff.Entries) > 0 {
			v.add(at, end, what+": none takes no parameters", "")
		}
		return
	}
	allowed, ok := effectKeys[eff.Name]
	if !ok {
		v.add(at, end, what+": unknown effect "+eff.Name,
			syntax.Suggest(eff.Name, effectNames))
		return
	}
	if eff.Name == "blur" {
		v.add(at, end, what+": blur is not drawn yet; use fade, fly, scale or slide", "")
	}
	seen := map[string]bool{}
	for _, en := range eff.Entries {
		keyAt, keyEnd := en.KeyAt, en.KeyAt+syntax.Pos(len(en.Key))
		if seen[en.Key] {
			v.add(keyAt, keyEnd, what+": "+en.Key+" is written twice", "")
			continue
		}
		seen[en.Key] = true
		known := false
		for _, k := range allowed {
			if k == en.Key {
				known = true
				break
			}
		}
		if !known {
			v.add(keyAt, keyEnd, what+": "+eff.Name+" has no parameter "+en.Key,
				syntax.Suggest(en.Key, allowed))
			continue
		}
		switch en.Key {
		case "delay", "duration":
			d, ok := en.Value.(*syntax.Duration)
			if !ok || d.Val < 0 {
				v.add(keyAt, keyEnd, what+": "+en.Key+" must be a duration such as 200ms or 0", "")
			}
		case "easing":
			id, ok := en.Value.(*syntax.Ident)
			if !ok || !effectTiming[id.Val] {
				v.add(keyAt, keyEnd, what+": easing must be linear, ease, ease-in, ease-out, ease-in-out or spring", "")
			}
		case "opacity":
			n, ok := en.Value.(*syntax.Number)
			if !ok || n.Val < 0 || n.Val > 1 {
				v.add(keyAt, keyEnd, what+": opacity must be a number from 0 to 1", "")
			}
		case "start":
			n, ok := en.Value.(*syntax.Number)
			if !ok || n.Val <= 0 {
				v.add(keyAt, keyEnd, what+": start must be a number above 0", "")
			}
		case "amount":
			n, ok := en.Value.(*syntax.Number)
			if !ok || n.Val < 0 {
				v.add(keyAt, keyEnd, what+": amount must be a non-negative number", "")
			}
		case "x", "y":
			if _, ok := en.Value.(*syntax.Number); !ok {
				v.add(keyAt, keyEnd, what+": "+en.Key+" must be a number", "")
			}
		case "axis":
			id, ok := en.Value.(*syntax.Ident)
			if !ok || (id.Val != "x" && id.Val != "y") {
				v.add(keyAt, keyEnd, what+": axis must be x or y", "")
			}
		}
	}
}

// effectTiming is the timing-function set an effect's easing accepts.
var effectTiming = map[string]bool{
	"linear": true, "ease": true, "ease-in": true, "ease-out": true, "ease-in-out": true,
	"spring": true,
}
