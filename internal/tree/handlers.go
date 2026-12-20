package tree

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// Handlers is the Go side of a `store { ... }` contract: the handlers a design
// declares by name and Go registers with Store.SetHandler. Keys are qualified
// as "Store.handler". The registry lives on the tree; a hot reload carries it
// over, and Bind runs again afterwards.
type Handlers struct {
	handlers map[string]reflect.Value
}

// CarryHandlers copies the handlers SetHandler registered on old, so a hot
// reload keeps the ones an app set outside Bind. Bind runs afterwards and may
// replace them.
func (t *Tree) CarryHandlers(old *Tree) {
	if t == nil || old == nil {
		return
	}
	t.handlers.copyFrom(old.handlers)
}

// Set registers fn for a handler name. A handler is any Go function; its
// parameters are converted from the design's values when the event fires.
func (b *Handlers) Set(name string, fn any) error {
	if b == nil {
		return fmt.Errorf("goi: no store handler registry to register %q on", name)
	}
	if name == "" {
		return errors.New("goi: a handler needs a name")
	}
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func {
		return fmt.Errorf("goi: handler %q is %T, not a function", name, fn)
	}
	if b.handlers == nil {
		b.handlers = map[string]reflect.Value{}
	}
	b.handlers[name] = v
	return nil
}

// copyFrom keeps the handlers old registered, so a hot reload does not drop
// one an app set outside Bind. Bind runs afterwards and may replace them.
func (b *Handlers) copyFrom(old *Handlers) {
	if b == nil || old == nil {
		return
	}
	for name, fn := range old.handlers {
		if b.handlers == nil {
			b.handlers = map[string]reflect.Value{}
		}
		b.handlers[name] = fn
	}
}

// HandlerRef is a handler an instance passed as a props value. The setup
// program turns it into the typed function its props block declared, so setup
// can call the same store handler the fragment's events call.
type HandlerRef struct {
	Call func([]any) (any, error)
}

// CallHandler runs the referenced handler with the arguments setup passes.
func (h HandlerRef) CallHandler(args []any) (any, error) {
	if h.Call == nil {
		return nil, errors.New("goi: the prop handler is not set")
	}
	return h.Call(args)
}

// Has reports whether a handler is registered under name, so an instance prop
// that names it can be handed to setup as a HandlerRef.
func (b *Handlers) Has(name string) bool {
	if b == nil {
		return false
	}
	_, ok := b.handlers[name]
	return ok
}

// Call invokes the handler registered for name with the event's arguments.
func (b *Handlers) Call(name string, args []any) error {
	_, err := b.CallValue(name, args)
	return err
}

// CallValue is Call for a setup function: it returns the handler's first
// result, or the value before a final error. An event call ignores the result.
func (b *Handlers) CallValue(name string, args []any) (any, error) {
	if b == nil {
		return nil, fmt.Errorf("goi: no handler registered for %q", name)
	}
	fn, ok := b.handlers[name]
	if !ok {
		return nil, fmt.Errorf("goi: no handler registered for %q: call Window.SetHandler in Bind", name)
	}
	return callReflect(fn, args, "handler "+strconv.Quote(name))
}

// callAnyFunc invokes a function value the interpreter returned.
func callAnyFunc(v any, args []any) (any, error) {
	if fn, ok := v.(reflect.Value); ok {
		return callReflect(fn, args, "inline function")
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || rv.Kind() != reflect.Func {
		return nil, fmt.Errorf("goi: %T is not a function", v)
	}
	return callReflect(rv, args, "inline function")
}

// callReflect invokes fn, converting each design value to its parameter type.
// It returns the first result, or the value before a final error.
func callReflect(fn reflect.Value, args []any, label string) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			result = nil
			err = fmt.Errorf("goi: %s: %v", label, r)
		}
	}()
	ft := fn.Type()
	var out []reflect.Value
	if ft.IsVariadic() {
		fixed := ft.NumIn() - 1
		if len(args) < fixed {
			return nil, fmt.Errorf("goi: %s takes at least %d argument(s), the design passes %d", label, fixed, len(args))
		}
		in := make([]reflect.Value, fixed, fixed+1)
		for i := 0; i < fixed; i++ {
			v, err := storeArg(args[i], ft.In(i))
			if err != nil {
				return nil, fmt.Errorf("goi: %s argument %d: %w", label, i+1, err)
			}
			in[i] = v
		}
		rest := reflect.MakeSlice(ft.In(fixed), 0, len(args)-fixed)
		for i := fixed; i < len(args); i++ {
			v, err := storeArg(args[i], ft.In(fixed).Elem())
			if err != nil {
				return nil, fmt.Errorf("goi: %s argument %d: %w", label, i+1, err)
			}
			rest = reflect.Append(rest, v)
		}
		out = fn.CallSlice(append(in, rest))
	} else {
		if ft.NumIn() != len(args) {
			return nil, fmt.Errorf("goi: %s takes %d argument(s), the design passes %d", label, ft.NumIn(), len(args))
		}
		in := make([]reflect.Value, len(args))
		for i, a := range args {
			v, err := storeArg(a, ft.In(i))
			if err != nil {
				return nil, fmt.Errorf("goi: %s argument %d: %w", label, i+1, err)
			}
			in[i] = v
		}
		out = fn.Call(in)
	}
	if n := len(out); n > 0 {
		last := out[n-1]
		if last.Type().Implements(errorType) {
			if !IsNilValue(last) {
				return nil, last.Interface().(error)
			}
			out = out[:n-1]
		}
	}
	switch len(out) {
	case 0:
		return nil, nil
	case 1:
		if !out[0].IsValid() || !out[0].CanInterface() {
			return nil, nil
		}
		return out[0].Interface(), nil
	default:
		return nil, fmt.Errorf("goi: %s returns %d values; one value and an optional error are supported", label, len(out))
	}
}

// StoreArg converts one design value to a Go parameter type, using the same
// rules as a store handler. Setup calls use it for interpreted functions.
func StoreArg(v any, want reflect.Type) (reflect.Value, error) { return storeArg(v, want) }

// storeArg converts one design value to the Go parameter type. A number may
// feed an int, a float or a string; the declaration promised a type but Go may
// spell it more precisely.
func storeArg(v any, want reflect.Type) (reflect.Value, error) {
	if v == nil {
		return reflect.Zero(want), nil
	}
	rv := reflect.ValueOf(v)
	if rv.Type().AssignableTo(want) {
		return rv, nil
	}
	if want.Kind() == reflect.String {
		switch x := v.(type) {
		case float64:
			return reflect.ValueOf(strconv.FormatFloat(x, 'g', -1, 64)).Convert(want), nil
		case uint32:
			return reflect.ValueOf(fmt.Sprintf("#%06x", x>>8)).Convert(want), nil
		case bool:
			return reflect.ValueOf(strconv.FormatBool(x)).Convert(want), nil
		}
	}
	switch want.Kind() {
	case reflect.Slice:
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			out := reflect.MakeSlice(want, 0, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				v, err := storeArg(rv.Index(i).Interface(), want.Elem())
				if err != nil {
					return reflect.Value{}, err
				}
				out = reflect.Append(out, v)
			}
			return out, nil
		}
	case reflect.Map:
		if want.Key().Kind() == reflect.String && rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String {
			out := reflect.MakeMapWithSize(want, rv.Len())
			iter := rv.MapRange()
			for iter.Next() {
				v, err := storeArg(iter.Value().Interface(), want.Elem())
				if err != nil {
					return reflect.Value{}, err
				}
				out.SetMapIndex(iter.Key().Convert(want.Key()), v)
			}
			return out, nil
		}
	case reflect.Struct:
		return storeStructArg(v, rv, want)
	}
	if rv.Type().ConvertibleTo(want) {
		switch want.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			if f, ok := v.(float64); ok {
				return reflect.ValueOf(int64(f)).Convert(want), nil
			}
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			if f, ok := v.(float64); ok {
				return reflect.ValueOf(uint64(f)).Convert(want), nil
			}
		}
		return rv.Convert(want), nil
	}
	return reflect.Value{}, fmt.Errorf("%T cannot feed %s", v, want)
}

// storeStructArg fills a Go struct from a design row, which is a map keyed by
// the design's field names, or from another struct. A `goi` tag wins over the
// Go name; matching is case-insensitive otherwise.
func storeStructArg(v any, rv reflect.Value, want reflect.Type) (reflect.Value, error) {
	out := reflect.New(want).Elem()
	if m, ok := v.(map[string]any); ok {
		for i := 0; i < want.NumField(); i++ {
			f := want.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := strings.Split(f.Tag.Get("goi"), ",")[0]
			if name == "" {
				name = f.Name
			}
			raw, ok := m[name]
			if !ok {
				for k, got := range m {
					if strings.EqualFold(k, name) {
						raw, ok = got, true
						break
					}
				}
			}
			if !ok {
				continue
			}
			val, err := storeArg(raw, f.Type)
			if err != nil {
				return reflect.Value{}, fmt.Errorf("%s: %w", f.Name, err)
			}
			out.Field(i).Set(val)
		}
		return out, nil
	}
	if rv.Kind() == reflect.Struct {
		for i := 0; i < want.NumField(); i++ {
			f := want.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := strings.Split(f.Tag.Get("goi"), ",")[0]
			if name == "" {
				name = f.Name
			}
			src := -1
			for j := 0; j < rv.NumField(); j++ {
				sf := rv.Type().Field(j)
				if sf.PkgPath != "" {
					continue
				}
				sname := strings.Split(sf.Tag.Get("goi"), ",")[0]
				if sname == "" {
					sname = sf.Name
				}
				if sname == name || strings.EqualFold(sname, name) {
					src = j
					break
				}
			}
			if src < 0 {
				continue
			}
			val, err := storeArg(rv.Field(src).Interface(), f.Type)
			if err != nil {
				return reflect.Value{}, fmt.Errorf("%s: %w", f.Name, err)
			}
			out.Field(i).Set(val)
		}
		return out, nil
	}
	return reflect.Value{}, fmt.Errorf("%T cannot feed %s", v, want)
}

var errorType = reflect.TypeOf((*error)(nil)).Elem()

// IsNilValue reports whether v can be nil and is. A concrete error struct
// implements error but is not nil, so checking Kind first keeps a result check
// from panicking on IsNil.
func IsNilValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return v.IsNil()
	}
	return false
}

// SetStoreHandler registers the Go function a store handler name calls. Call it
// through Window.Store, usually from Window.Bind, which runs again after every
// hot reload; a handler registered outside Bind is carried over too:
//
//	w.Bind(func(w *ui.Window) error {
//		return w.Store("Auth").SetHandler("onOpen", func(id string) { open(id) })
//	})
func (t *Tree) SetStoreHandler(name string, fn any) error {
	if t == nil {
		return fmt.Errorf("goi: no tree to register %q on", name)
	}
	return t.handlers.Set(name, fn)
}

// funcValue is a handler the design named: a store handler, a setup function,
// a props callback or an inline Go function. It is called with the event's
// payload, never every frame.
type funcValue struct {
	call func([]any) (any, error)
}

// bindEvent wires one event property to the function value it names.
func (t *Tree) bindEvent(b *NodeBase, name string, p *syntax.Property) error {
	fn, err := t.eventFunc(b, name, p)
	if err != nil {
		return err
	}
	fire := func(args []any) {
		if _, err := fn.call(args); err != nil {
			t.storeErr(err)
		}
	}
	switch name {
	case "onClick":
		b.Click.On(func(ClickEvent) { fire(nil) })
	case "onClickOutside":
		b.Outside.On(func(ClickEvent) { fire(nil) })
	case "onScroll":
		b.Scroll.On(func(e ScrollEvent) { fire([]any{e.X, e.Y, e.MaxX, e.MaxY, e.ByUser}) })
	case "onScrollToEnd":
		b.ScrollEnd.On(func(struct{}) { fire(nil) })
	case "onScrollToStart":
		b.ScrollStart.On(func(struct{}) { fire(nil) })
	case "onToggle":
		if d, ok := b.node.(*DrawerWrapper); ok {
			d.OpenChange.On(func(on bool) { fire([]any{on}) })
			break
		}
		c := eventComponent(b)
		if c == nil {
			return fmt.Errorf("%s does not have onToggle", b.node.Kind())
		}
		c.Toggle.On(func(on bool) { fire([]any{on}) })
	case "onToggleLeading", "onToggleTrailing":
		d, ok := b.node.(*DrawerWrapper)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		if name == "onToggleLeading" {
			d.OpenLeadingChange.On(func(on bool) { fire([]any{on}) })
		} else {
			d.OpenTrailingChange.On(func(on bool) { fire([]any{on}) })
		}
	case "onChange":
		c := eventComponent(b)
		if c == nil {
			return fmt.Errorf("%s does not have onChange", b.node.Kind())
		}
		c.Change.On(func(v float64) { fire([]any{v}) })
	case "onEdit":
		c := eventComponent(b)
		if c == nil {
			return fmt.Errorf("%s does not have onEdit", b.node.Kind())
		}
		c.Edit.On(func(s string) { fire([]any{s}) })
	case "onSubmit":
		c := eventComponent(b)
		if c == nil {
			return fmt.Errorf("%s does not have onSubmit", b.node.Kind())
		}
		c.Submit.On(func(s string) { fire([]any{s}) })
	case "onSelect":
		c := eventComponent(b)
		if c == nil {
			return fmt.Errorf("%s does not have onSelect", b.node.Kind())
		}
		c.Select.On(func(i int) { fire([]any{float64(i)}) })
	case "onPlay", "onPause", "onEnd":
		m, ok := MediaNode(b.node)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		// The payload is the position in seconds, which is what a design
		// reading the value expects from a clock.
		secs := func(d time.Duration) float64 { return d.Seconds() }
		switch name {
		case "onPlay":
			m.Playback.On(func(on bool) {
				if on {
					fire([]any{secs(m.Position)})
				}
			})
		case "onPause":
			m.Playback.On(func(on bool) {
				if !on {
					fire([]any{secs(m.Position)})
				}
			})
		case "onEnd":
			m.End.On(func(d time.Duration) { fire([]any{secs(d)}) })
		}
	case "onAction":
		switch p := b.node.(type) {
		case *Snackbar:
			p.ActionClick.On(func(v string) { fire([]any{v}) })
			return nil
		case *Banner:
			p.ActionClick.On(func(v string) { fire([]any{v}) })
			return nil
		}
		return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
	case "onCancel", "onOK":
		switch p := b.node.(type) {
		case *TimePicker:
			if name == "onCancel" {
				p.Cancel.On(func(v string) { fire([]any{v}) })
			} else {
				p.OK.On(func(v string) { fire([]any{v}) })
			}
		case *ColorPicker:
			if name == "onCancel" {
				p.Cancel.On(func(v string) { fire([]any{v}) })
			} else {
				p.OK.On(func(v string) { fire([]any{v}) })
			}
		default:
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
	case "onDoubleTap", "onLongPress", "onMouseEnter", "onMouseMove", "onMouseLeave",
		"onPanStart", "onPanUpdate", "onPanEnd":
		g, ok := b.node.(*GestureDetector)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		switch name {
		case "onDoubleTap":
			g.DoubleTap.On(func(ClickEvent) { fire(nil) })
		case "onLongPress":
			g.LongPress.On(func(ClickEvent) { fire(nil) })
		case "onPanStart":
			g.PanStart.On(func(PanEvent) { fire(nil) })
		case "onPanUpdate":
			g.PanUpdate.On(func(PanEvent) { fire(nil) })
		case "onPanEnd":
			g.PanEnd.On(func(PanEvent) { fire(nil) })
		case "onMouseEnter":
			g.MouseEnter.On(func(MouseEvent) { fire(nil) })
		case "onMouseMove":
			g.MouseMove.On(func(MouseEvent) { fire(nil) })
		case "onMouseLeave":
			g.MouseLeave.On(func(MouseEvent) { fire(nil) })
		}
	case "onSubmitForm":
		f, ok := b.node.(*Form)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		f.Submitted.On(func(valid bool) { fire([]any{valid}) })
	case "onDismiss":
		d, ok := b.node.(*Dismissible)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		d.Dismiss.On(func(direction string) { fire([]any{direction}) })
	case "onRefresh":
		r, ok := b.node.(*RefreshIndicator)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		r.Refresh.On(func(struct{}) { fire(nil) })
	case "onDragStart", "onDragEnd":
		d, ok := b.node.(*Draggable)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		if name == "onDragStart" {
			d.Start.On(func(DragEvent) { fire(nil) })
		} else {
			d.End.On(func(DragEvent) { fire(nil) })
		}
	case "onDragEnter", "onDragLeave":
		d, ok := b.node.(*DropTarget)
		if !ok {
			return fmt.Errorf("%s does not have %s", b.node.Kind(), name)
		}
		if name == "onDragEnter" {
			d.Enter.On(func(DragEvent) { fire(nil) })
		} else {
			d.Leave.On(func(DragEvent) { fire(nil) })
		}
	case "onMove":
		f, ok := b.node.(*Flex)
		if !ok {
			return fmt.Errorf("%s does not have onMove", b.node.Kind())
		}
		f.Move.On(func(e ReorderEvent) { fire([]any{e.From, e.To}) })
	case "onDrop":
		switch n := b.node.(type) {
		case *DropTarget:
			n.Drop.On(func(e DragEvent) { fire([]any{e.Data, e.Index}) })
		case *Flex:
			n.Drop.On(func(e DragEvent) { fire([]any{e.Data, e.Index}) })
		default:
			return fmt.Errorf("%s does not have onDrop", b.node.Kind())
		}
	case "onDropFile":
		switch n := b.node.(type) {
		case *DropTarget:
			n.DropFile.On(func(e DropFileEvent) { fire([]any{e.Path, e.Index}) })
		case *Flex:
			n.DropFile.On(func(e DropFileEvent) { fire([]any{e.Path, e.Index}) })
		default:
			return fmt.Errorf("%s does not have onDropFile", b.node.Kind())
		}
	case "onHover":
		c := eventComponent(b)
		if c == nil {
			return fmt.Errorf("%s does not have onHover", b.node.Kind())
		}
		c.HoverPoint.On(func(i int) { fire([]any{float64(i)}) })
	case "run":
		c, ok := b.node.(*PaletteCommand)
		if !ok {
			return fmt.Errorf("%s does not have run", b.node.Kind())
		}
		c.Run.On(func(struct{}) { fire(nil) })
	default:
		return fmt.Errorf("%s.%s: unknown event", b.node.Kind(), name)
	}
	return nil
}

// eventFunc resolves the function value an event property names.
func (t *Tree) eventFunc(b *NodeBase, name string, p *syntax.Property) (funcValue, error) {
	src, scopeID := p.Src, nodeScope(b)
	if src == "" {
		src = nodeSource(b)
	}
	if p.CallerSrc != "" {
		src, scopeID = p.CallerSrc, t.callScope(b, p.CallerScope)
	}
	switch x := p.Value.(type) {
	case *syntax.FuncLit:
		return t.inlineFunc(b, x, scopeID)
	case *syntax.Ident:
		fn := x.Val
		return funcValue{call: func(args []any) (any, error) {
			v, found := t.setupCall(src, scopeID, fn, args)
			if !found {
				return nil, fmt.Errorf("goi: setup has no function %q", fn)
			}
			return v, nil
		}}, nil
	case *syntax.Ref:
		switch x.ID {
		case "store":
			if len(x.Path) != 1 {
				return funcValue{}, fmt.Errorf("%s.%s: %s is not a handler", b.node.Kind(), name, x.Text())
			}
			key := x.Prop + "." + x.Path[0]
			return funcValue{call: func(args []any) (any, error) {
				return t.CallStoreHandler(key, args)
			}}, nil
		case "setup":
			fn := x.Prop
			return funcValue{call: func(args []any) (any, error) {
				v, found := t.setupCall(src, scopeID, fn, args)
				if !found {
					return nil, fmt.Errorf("goi: setup has no function %q", fn)
				}
				return v, nil
			}}, nil
		case "props":
			// Expansion normally replaces a prop callback with the value the
			// instance passed. One that survives names a handler on the
			// instance's own props.
			if t.instances[scopeID] == nil {
				return funcValue{}, fmt.Errorf("%s.%s: props.%s has no callback", b.node.Kind(), name, x.Prop)
			}
			ip := t.instances[scopeID].instanceProps[x.Prop]
			if lit, ok := ip.Value.(*syntax.FuncLit); ok {
				return t.inlineFunc(t.instances[scopeID], lit, ip.Scope)
			}
			return funcValue{}, fmt.Errorf("%s.%s: props.%s is not an inline function", b.node.Kind(), name, x.Prop)
		case "router":
			method := x.Prop
			if !schema.RouterMethod(method) {
				return funcValue{}, fmt.Errorf("%s.%s: router has no method %q", b.node.Kind(), name, method)
			}
			return funcValue{call: func(args []any) (any, error) {
				t.CallRouterMethod(method, args)
				return nil, nil
			}}, nil
		case "window":
			method := x.Prop
			if !schema.WindowMethod(method) {
				return funcValue{}, fmt.Errorf("%s.%s: window has no method %q", b.node.Kind(), name, method)
			}
			return funcValue{call: func(args []any) (any, error) {
				t.CallWindowMethod(method, args)
				return nil, nil
			}}, nil
		default:
			// A no-argument method on an element by id: `spin.pause`.
			if !schema.NodeMethod(x.Prop) {
				return funcValue{}, fmt.Errorf("%s.%s: %s is not a handler", b.node.Kind(), name, x.Text())
			}
			if _, ok := t.ByID(x.ID); !ok {
				return funcValue{}, fmt.Errorf("%s.%s: no element with id %q", b.node.Kind(), name, x.ID)
			}
			id, method := x.ID, x.Prop
			return funcValue{call: func(args []any) (any, error) {
				t.CallNodeMethod(id, method, args)
				return nil, nil
			}}, nil
		}
	}
	return funcValue{}, fmt.Errorf("%s.%s: expected a function value", b.node.Kind(), name)
}

// inlineFunc compiles an inline function in the setup program of the file it
// was written in, with the loop variables its body captures. Compilation waits
// until the call: a fragment's props are not readable until the tree is bound,
// and a loop row's value is read from its own scope.
func (t *Tree) inlineFunc(b *NodeBase, lit *syntax.FuncLit, scopeID string) (funcValue, error) {
	return funcValue{call: func(args []any) (any, error) {
		if b == nil {
			return nil, errors.New("goi: inline function has no node")
		}
		caps := make([]any, len(lit.Captures))
		for i, c := range lit.Captures {
			v, ok := scopeRawVar(b.scope, c.Name)
			if !ok {
				return nil, fmt.Errorf("goi: inline function: %s is not in scope", c.Name)
			}
			if c.Raw {
				caps[i] = v
			} else {
				caps[i] = designValue(v)
			}
		}
		sc := t.setupScope(lit.Src, scopeID)
		if sc == nil {
			return nil, errors.New("goi: inline functions need the setup build (-tags setup or all)")
		}
		fn, err := sc.Inline(lit, caps, t.inlineProps(b, lit.Src))
		if err != nil {
			return nil, err
		}
		return callAnyFunc(fn, args)
	}}, nil
}

// eventComponent returns the component state behind a node, or nil.
func eventComponent(b *NodeBase) *Component {
	h, ok := b.node.(interface{ M3() *Component })
	if !ok {
		return nil
	}
	return h.M3()
}

// callWindowMethod runs one window control from an event. The ui layer owns the
// live window, so its hook gets the first chance; a headless tree falls back to
// the root's state props for the controls that have one.
func (t *Tree) callWindowMethod(method string, args []any) {
	if t.window != nil && t.window(method, args) {
		return
	}
	r := t.Root
	if r == nil {
		t.storeErr(errors.New("goi: window has no root to control"))
		return
	}
	boolArg := func() (bool, bool) {
		if len(args) != 1 {
			return false, false
		}
		b, ok := args[0].(bool)
		return b, ok
	}
	switch method {
	case "toggleMaximize":
		if len(args) != 0 {
			t.storeErr(errors.New("goi: window.toggleMaximize takes no arguments"))
			return
		}
		r.Maximized.Set(!r.Maximized.Get())
	case "maximize":
		b, ok := boolArg()
		if !ok {
			t.storeErr(errors.New("goi: window.maximize takes one bool"))
			return
		}
		r.Maximized.Set(b)
	case "minimize":
		if len(args) != 0 {
			t.storeErr(errors.New("goi: window.minimize takes no arguments"))
			return
		}
		r.Minimized.Set(true)
	case "fullscreen":
		b, ok := boolArg()
		if !ok {
			t.storeErr(errors.New("goi: window.fullscreen takes one bool"))
			return
		}
		r.Fullscreen.Set(b)
	case "close":
		t.storeErr(errors.New("goi: window.close needs a live window"))
	default:
		t.storeErr(fmt.Errorf("goi: window has no method %q", method))
	}
}

// CallWindowMethod runs one window control an inline function named. The ui
// layer owns the live window, so this forwards the request there.
func (t *Tree) CallWindowMethod(method string, args []any) {
	t.callWindowMethod(method, args)
}

// CallNodeMethod runs one element method an inline function named, such as
// `splitButton.expand()`.
func (t *Tree) CallNodeMethod(id, method string, args []any) {
	t.callNodeMethodX(id, method, args)
}

// callNodeMethodX drives an element's transport from an event, with the call's
// arguments: `spin.pause()`, or `clip.seek(12)` on a player.
func (t *Tree) callNodeMethodX(id, method string, args []any) {
	n, ok := t.ByID(id)
	if !ok {
		t.storeErr(fmt.Errorf("goi: no element with id %q", id))
		return
	}
	if sel, ok := n.(*Select); ok {
		switch method {
		case "open":
			sel.SetOpen(true)
			return
		case "close":
			sel.SetOpen(false)
			return
		case "toggle":
			sel.Toggle()
			return
		case "select":
			if len(args) != 1 {
				t.storeErr(fmt.Errorf("goi: %s.select takes one index", n.Kind()))
				return
			}
			i, ok := numberArg(args[0])
			if !ok {
				t.storeErr(fmt.Errorf("goi: %s.select takes an index", n.Kind()))
				return
			}
			sel.SelectIndex(i)
			return
		}
	}
	if p, ok := n.(*Popover); ok {
		switch method {
		case "show":
			if len(args) != 1 {
				t.storeErr(fmt.Errorf("goi: %s.show takes one bool", n.Kind()))
				return
			}
			on, ok := args[0].(bool)
			if !ok {
				t.storeErr(fmt.Errorf("goi: %s.show takes a bool", n.Kind()))
				return
			}
			p.Show(on)
			return
		case "toggle":
			if len(args) != 0 {
				t.storeErr(fmt.Errorf("goi: %s.toggle takes no arguments", n.Kind()))
				return
			}
			p.Toggle()
			return
		}
	}
	// `id.scrollTo(200)` and its child forms move a scroll area without a Go
	// handler, which is what a "jump to top" button in a design needs.
	if method == "autoScroll" || method == "autoScrollSmooth" {
		on, ok := args[0].(bool)
		if !ok {
			t.storeErr(fmt.Errorf("goi: %s.%s takes a bool", n.Kind(), method))
			return
		}
		if method == "autoScroll" {
			n.Base().AutoScroll(on)
			return
		}
		d, ok := args[1].(time.Duration)
		if !ok {
			t.storeErr(fmt.Errorf("goi: %s.autoScrollSmooth takes a duration", n.Kind()))
			return
		}
		n.Base().AutoScrollSmooth(on, d)
		return
	}
	if schema.ScrollMethod(method) {
		if err := callScrollMethod(n.Base(), method, args); err != nil {
			t.storeErr(err)
		}
		return
	}
	// `id.clear()` empties a text input, the clear button a design can wire
	// without a Go handler.
	if method == "clear" {
		switch n := n.(type) {
		case *TextField:
			n.Clear()
		case *SearchBar:
			n.Clear()
		case *TextArea:
			n.Clear()
		default:
			t.storeErr(fmt.Errorf("goi: %s has no clear", n.Kind()))
		}
		return
	}
	// `id.setObscureText(false)` reveals a password field, the reveal button
	// a design can wire without a Go handler.
	if method == "setObscureText" {
		if len(args) != 1 {
			t.storeErr(fmt.Errorf("goi: %s.setObscureText takes one bool", n.Kind()))
			return
		}
		v, ok := args[0].(bool)
		if !ok {
			t.storeErr(fmt.Errorf("goi: %s.setObscureText takes a bool", n.Kind()))
			return
		}
		if !n.Base().SetPropBool("obscureText", v) {
			t.storeErr(fmt.Errorf("goi: %s has no obscureText to set", n.Kind()))
		}
		return
	}
	// `id.expand()` toggles a component's expanded state and `id.expand(true)`
	// sets it; the prop is what the design reads back as `id.expanded`.
	if method == "expand" {
		b := n.Base()
		cur, has := b.PropValue("expanded")
		if !has {
			t.storeErr(fmt.Errorf("goi: %s has no expanded state to set", n.Kind()))
			return
		}
		on, _ := cur.(bool)
		switch len(args) {
		case 0:
			on = !on
		case 1:
			v, ok := args[0].(bool)
			if !ok {
				t.storeErr(fmt.Errorf("goi: %s.expand takes a bool", n.Kind()))
				return
			}
			on = v
		default:
			t.storeErr(fmt.Errorf("goi: %s.expand takes no argument or one bool", n.Kind()))
			return
		}
		b.SetPropBool("expanded", on)
		return
	}
	if _, isMedia := MediaNode(n); isMedia {
		if h := n.Base().hooks; h != nil && h.Media != nil && h.Media(n, method, args) {
			return
		}
		t.storeErr(fmt.Errorf("goi: %s has no %s", n.Kind(), method))
		return
	}
	tr, ok := n.(interface{ Transport(string) bool })
	if !ok || !tr.Transport(method) {
		t.storeErr(fmt.Errorf("goi: %s has no method %s", n.Kind(), method))
	}
}

// numberArg reads a numeric method argument, which the interpreter hands over
// as a float64.
func numberArg(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok {
		return 0, false
	}
	return int(f), true
}

// scrollAlignArg reads the start, center or end word a scroll shortcut may name.
func scrollAlignArg(v any) (ScrollAlign, bool) {
	s, ok := v.(string)
	if !ok {
		return ScrollStart, false
	}
	switch a := ScrollAlign(s); a {
	case ScrollStart, ScrollCenter, ScrollEnd:
		return a, true
	}
	return ScrollStart, false
}

// callScrollMethod runs one of the scroll shortcuts a design calls by id.
func callScrollMethod(b *NodeBase, method string, args []any) error {
	if b.ScrollAxis() == AxisNone {
		return fmt.Errorf("goi: %s does not scroll", b.Node().Kind())
	}
	number := func(i int) (float64, bool) {
		if i >= len(args) {
			return 0, false
		}
		switch v := args[i].(type) {
		case float64:
			return v, true
		case int:
			return float64(v), true
		case int64:
			return float64(v), true
		}
		return 0, false
	}
	duration := func(i int) (time.Duration, bool) {
		if i >= len(args) {
			return 0, false
		}
		switch d := args[i].(type) {
		case time.Duration:
			return d, true
		case int:
			return time.Duration(d), true
		case int64:
			return time.Duration(d), true
		case float64:
			return time.Duration(d), true
		case string:
			if v, err := time.ParseDuration(d); err == nil {
				return v, true
			}
		}
		return 0, false
	}
	childID := func() (string, bool) {
		if len(args) < 1 {
			return "", false
		}
		v, ok := args[0].(string)
		return v, ok
	}
	switch method {
	case "scrollTo":
		v, ok := number(0)
		if !ok || len(args) != 1 {
			return fmt.Errorf("goi: %s.scrollTo takes one number", b.Node().Kind())
		}
		b.ScrollTo(v)
	case "scrollToSmooth":
		v, ok := number(0)
		d, dok := duration(1)
		if !ok || !dok || len(args) != 2 {
			return fmt.Errorf("goi: %s.scrollToSmooth takes a number and a duration", b.Node().Kind())
		}
		b.ScrollToSmooth(v, d)
	case "scrollToNthChild":
		n, ok := number(0)
		if !ok || len(args) > 2 {
			return fmt.Errorf("goi: %s.scrollToNthChild takes a child number and an optional start, center or end", b.Node().Kind())
		}
		align := ScrollStart
		if len(args) == 2 {
			align, ok = scrollAlignArg(args[1])
			if !ok {
				return fmt.Errorf("goi: %s.scrollToNthChild takes start, center or end as its alignment", b.Node().Kind())
			}
		}
		if !b.ScrollToNthChild(int(n), align) {
			return fmt.Errorf("goi: %s has no visible child %d", b.Node().Kind(), int(n))
		}
	case "scrollToNthChildSmooth":
		n, ok := number(0)
		if !ok || (len(args) != 2 && len(args) != 3) {
			return fmt.Errorf("goi: %s.scrollToNthChildSmooth takes a child number, an optional start, center or end, and a duration", b.Node().Kind())
		}
		align := ScrollStart
		d, dok := time.Duration(0), false
		if len(args) == 2 {
			d, dok = duration(1)
		} else {
			align, ok = scrollAlignArg(args[1])
			d, dok = duration(2)
			if !ok || !dok {
				return fmt.Errorf("goi: %s.scrollToNthChildSmooth takes a child number, an optional start, center or end, and a duration", b.Node().Kind())
			}
		}
		if !dok {
			return fmt.Errorf("goi: %s.scrollToNthChildSmooth takes a number and a duration", b.Node().Kind())
		}
		if !b.ScrollToNthChildSmooth(int(n), d, align) {
			return fmt.Errorf("goi: %s has no visible child %d", b.Node().Kind(), int(n))
		}
	case "scrollToChild":
		id, ok := childID()
		if !ok || len(args) > 2 {
			return fmt.Errorf("goi: %s.scrollToChild takes an id and an optional start, center or end", b.Node().Kind())
		}
		align := ScrollStart
		if len(args) == 2 {
			align, ok = scrollAlignArg(args[1])
			if !ok {
				return fmt.Errorf("goi: %s.scrollToChild takes start, center or end as its alignment", b.Node().Kind())
			}
		}
		if !b.ScrollToChild(id, align) {
			return fmt.Errorf("goi: %s has no child %q to scroll to", b.Node().Kind(), id)
		}
	case "scrollToChildSmooth":
		id, ok := childID()
		if !ok || (len(args) != 2 && len(args) != 3) {
			return fmt.Errorf("goi: %s.scrollToChildSmooth takes an id, an optional start, center or end, and a duration", b.Node().Kind())
		}
		align := ScrollStart
		d, dok := time.Duration(0), false
		if len(args) == 2 {
			d, dok = duration(1)
		} else {
			align, ok = scrollAlignArg(args[1])
			d, dok = duration(2)
			if !ok || !dok {
				return fmt.Errorf("goi: %s.scrollToChildSmooth takes an id, an optional start, center or end, and a duration", b.Node().Kind())
			}
		}
		if !dok {
			return fmt.Errorf("goi: %s.scrollToChildSmooth takes an id and a duration", b.Node().Kind())
		}
		if !b.ScrollToChildSmooth(id, d, align) {
			return fmt.Errorf("goi: %s has no child %q to scroll to", b.Node().Kind(), id)
		}
	}
	return nil
}

// storeErr reports a handler problem to the app instead of killing the frame.
func (t *Tree) storeErr(err error) {
	t.setErr(err)
	if t.report != nil {
		t.report(err)
	}
}

// designValue turns an app struct or slice into the map and list form the
// generated setup program converts from. scalars pass through unchanged.
func designValue(v any) any {
	if v == nil {
		return nil
	}
	switch v.(type) {
	case string, bool, int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr, float32, float64:
		return v
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		m := make(map[string]any, rv.NumField())
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := f.Name
			if tag := f.Tag.Get("goi"); tag != "" {
				name = strings.Split(tag, ",")[0]
				if name == "-" {
					continue
				}
			} else if name != "" {
				name = strings.ToLower(name[:1]) + name[1:]
			}
			m[name] = designValue(rv.Field(i).Interface())
		}
		return m
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return v
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = designValue(rv.Index(i).Interface())
		}
		return out
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return v
		}
		m := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			m[iter.Key().String()] = designValue(iter.Value().Interface())
		}
		return m
	}
	return v
}
