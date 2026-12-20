package schema

import (
	"fmt"
	"regexp"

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
