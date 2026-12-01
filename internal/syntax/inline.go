package syntax

import "strconv"

// FuncLitKey identifies one inline function by the file and byte offset it was
// written at. A fragment copies its elements per instance, so the pointer is not
// stable; the source position is.
func FuncLitKey(lit *FuncLit) string {
	if lit == nil {
		return ""
	}
	return lit.Src + "\x00" + strconv.Itoa(int(lit.BodyAt))
}

// FuncLits collects every inline function in the file, including the ones an
// instance passed as props. It returns them once per source position.
func FuncLits(f *File) []*FuncLit {
	if f == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []*FuncLit
	add := func(v Value) {
		WalkValueFuncs(v, func(lit *FuncLit) {
			key := FuncLitKey(lit)
			if key == "" || seen[key] {
				return
			}
			seen[key] = true
			out = append(out, lit)
		})
	}
	var walkMembers func([]Member)
	var walk func(*Element)
	walkMembers = func(members []Member) {
		for _, m := range members {
			switch x := m.(type) {
			case *Property:
				add(x.Value)
			case *Element:
				walk(x)
			case *Block:
				for _, br := range x.Branches {
					walkMembers(br.Members)
				}
			}
		}
	}
	walk = func(e *Element) {
		if e == nil {
			return
		}
		walkMembers(e.Members)
		for _, ip := range e.InstanceProps {
			add(ip.Value)
		}
	}
	walk(f.Root)
	return out
}

// WalkValueFuncs calls fn for each inline function nested in v.
func WalkValueFuncs(v Value, fn func(*FuncLit)) {
	switch x := v.(type) {
	case *FuncLit:
		fn(x)
	case *List:
		for _, it := range x.Items {
			WalkValueFuncs(it, fn)
		}
	case *Map:
		for _, e := range x.Entries {
			WalkValueFuncs(e.Value, fn)
		}
	case *Modifier:
		for _, e := range x.Entries {
			WalkValueFuncs(e.Value, fn)
		}
	case *Binary:
		WalkValueFuncs(x.Left, fn)
		WalkValueFuncs(x.Right, fn)
	case *Unary:
		WalkValueFuncs(x.X, fn)
	case *Ternary:
		WalkValueFuncs(x.Cond, fn)
		WalkValueFuncs(x.Then, fn)
		WalkValueFuncs(x.Else, fn)
	case *Index:
		WalkValueFuncs(x.Base, fn)
		WalkValueFuncs(x.Key, fn)
	case *Call:
		for _, a := range x.Args {
			WalkValueFuncs(a, fn)
		}
	}
}

// MarkFuncLits records the file and its props on every inline function, so a
// copied literal still compiles against the file it was written in.
func MarkFuncLits(f *File, src string) {
	if f == nil {
		return
	}
	WalkRootFuncLits(f.Root, func(lit *FuncLit) {
		if lit.Src == "" {
			lit.Src = src
		}
		lit.Props = f.Props
	})
}

// WalkRootFuncLits visits every inline function in the element tree.
func WalkRootFuncLits(root *Element, fn func(*FuncLit)) {
	var walkMembers func([]Member)
	var walk func(*Element)
	walkMembers = func(members []Member) {
		for _, m := range members {
			switch x := m.(type) {
			case *Property:
				WalkValueFuncs(x.Value, fn)
			case *Element:
				walk(x)
			case *Block:
				for _, br := range x.Branches {
					walkMembers(br.Members)
				}
			}
		}
	}
	walk = func(e *Element) {
		if e == nil {
			return
		}
		walkMembers(e.Members)
		for _, ip := range e.InstanceProps {
			WalkValueFuncs(ip.Value, fn)
		}
	}
	walk(root)
}
