package schema

import (
	"fmt"
	"strings"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/syntax"
)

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
	// A palette's children are its commands, and only its children: a Command
	// anywhere else is data with nothing to belong to.
	if e.Name == "Command" && parent != "CommandPalette" {
		v.add(e.NameAt, e.NameAt+syntax.Pos(len(e.Name)), "Command must be a direct child of a CommandPalette", "")
	}
	if e.Name == "CommandPalette" {
		for _, m := range e.Members {
			if x, ok := m.(*syntax.Element); ok && x.Name != "Command" {
				v.add(x.NameAt, x.NameAt+syntax.Pos(len(x.Name)),
					"CommandPalette children are its commands, so each one is a Command", "")
			}
		}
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
