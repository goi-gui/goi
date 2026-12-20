package syntax

// WalkValue visits v and every value nested inside it, including modifier
// conditions, effect entries, shadow colours and a call's callee.
func WalkValue(v Value, fn func(Value)) {
	if v == nil {
		return
	}
	fn(v)
	switch x := v.(type) {
	case *List:
		for _, it := range x.Items {
			WalkValue(it, fn)
		}
	case *Map:
		for _, e := range x.Entries {
			WalkValue(e.Value, fn)
		}
	case *Modifier:
		for _, e := range x.Entries {
			WalkValue(e.Cond, fn)
			WalkValue(e.Value, fn)
		}
	case *Effect:
		for _, e := range x.Entries {
			WalkValue(e.Value, fn)
		}
	case *Call:
		if x.Callee != nil {
			WalkValue(x.Callee, fn)
		}
		for _, a := range x.Args {
			WalkValue(a, fn)
		}
	case *Binary:
		WalkValue(x.Left, fn)
		WalkValue(x.Right, fn)
	case *Unary:
		WalkValue(x.X, fn)
	case *Ternary:
		WalkValue(x.Cond, fn)
		WalkValue(x.Then, fn)
		WalkValue(x.Else, fn)
	case *Index:
		WalkValue(x.Base, fn)
		WalkValue(x.Key, fn)
	case *Shadow:
		for _, l := range x.Layers {
			WalkValue(l.Color, fn)
		}
	}
}

// CloneValue deep-copies a value, including its mutable slices and references,
// so two fragment instances never share AST pointers.
func CloneValue(v Value) Value {
	switch x := v.(type) {
	case nil:
		return nil
	case *Ident:
		c := *x
		return &c
	case *String:
		c := *x
		return &c
	case *Number:
		c := *x
		return &c
	case *Bool:
		c := *x
		return &c
	case *Color:
		c := *x
		return &c
	case *Percent:
		c := *x
		return &c
	case *Nil:
		c := *x
		return &c
	case *SlotRef:
		c := *x
		return &c
	case *Duration:
		c := *x
		return &c
	case *Rotate:
		c := *x
		return &c
	case *Scale:
		c := *x
		return &c
	case *ThemeTransition:
		c := *x
		return &c
	case *Transition:
		c := *x
		c.Entries = append([]TransitionEntry(nil), x.Entries...)
		return &c
	case *Ref:
		return &Ref{At: x.At, ID: x.ID, Prop: x.Prop, Path: append([]string(nil), x.Path...), Src: x.Src, Alpha: x.Alpha, HasAlpha: x.HasAlpha}
	case *List:
		out := &List{At: x.At, Items: make([]Value, len(x.Items))}
		for i, it := range x.Items {
			out.Items[i] = CloneValue(it)
		}
		return out
	case *Map:
		out := &Map{At: x.At, Entries: make([]MapEntry, len(x.Entries))}
		for i, e := range x.Entries {
			e.Value = CloneValue(e.Value)
			out.Entries[i] = e
		}
		return out
	case *Modifier:
		out := &Modifier{At: x.At, Form: x.Form, Entries: make([]ModifierEntry, len(x.Entries))}
		for i, e := range x.Entries {
			e.Value = CloneValue(e.Value)
			e.Cond = CloneValue(e.Cond)
			out.Entries[i] = e
		}
		return out
	case *Effect:
		out := &Effect{At: x.At, Name: x.Name, Entries: make([]EffectEntry, len(x.Entries))}
		for i, e := range x.Entries {
			e.Value = CloneValue(e.Value)
			out.Entries[i] = e
		}
		return out
	case *Shadow:
		out := &Shadow{At: x.At, Layers: make([]ShadowLayer, len(x.Layers))}
		for i, l := range x.Layers {
			l.Color = CloneValue(l.Color)
			out.Layers[i] = l
		}
		return out
	case *Binary:
		return &Binary{At: x.At, Op: x.Op, Left: CloneValue(x.Left), Right: CloneValue(x.Right)}
	case *Unary:
		return &Unary{At: x.At, Op: x.Op, X: CloneValue(x.X)}
	case *Ternary:
		return &Ternary{At: x.At, Cond: CloneValue(x.Cond), Then: CloneValue(x.Then), Else: CloneValue(x.Else)}
	case *Index:
		return &Index{At: x.At, Base: CloneValue(x.Base), Key: CloneValue(x.Key)}
	case *Call:
		out := &Call{At: x.At, Name: x.Name, Args: make([]Value, len(x.Args)), CallerSrc: x.CallerSrc, CallerScope: x.CallerScope}
		if x.Callee != nil {
			out.Callee = CloneValue(x.Callee).(*Ref)
		}
		for i, a := range x.Args {
			out.Args[i] = CloneValue(a)
		}
		return out
	case *FuncLit:
		out := *x
		out.Params = append([]Field(nil), x.Params...)
		out.Captures = append([]Field(nil), x.Captures...)
		out.Props = append([]Prop(nil), x.Props...)
		return &out
	}
	return v
}
