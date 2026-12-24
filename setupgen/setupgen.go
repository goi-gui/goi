// Package setupgen is the small public runtime bridge that generated setup
// packages use. goi build compiles supported setup and inline blocks into Go
// packages in the app module; those packages call a Bridge for store, props,
// tree and effect access.
package setupgen

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// Runtime is the framework side of one generated setup program.
type Runtime struct {
	Data       func(string) (any, bool)
	Call       func(string, []any) (any, error)
	Set        func(string, any)
	Version    func() uint64
	Effect     func(func(), ...any)
	Props      func() any
	Store      func() any
	Enter      func(any, any)
	State      func() any
	EnterState func(any)
	NodeCall   func(id, method string, args []any)
	WindowCall func(method string, args []any)
	RouterCall func(method string, args []any) string
}

// Bridge forwards calls made by generated setup code into its Runtime.
type Bridge struct {
	rt Runtime
}

func NewBridge() *Bridge { return &Bridge{} }

func (b *Bridge) Attach(rt Runtime) {
	if b != nil {
		b.rt = rt
	}
}

func (b *Bridge) Data(name string) (any, bool) {
	if b == nil || b.rt.Data == nil {
		return nil, false
	}
	return b.rt.Data(name)
}

func (b *Bridge) Call(name string, args ...any) (any, error) {
	if b == nil || b.rt.Call == nil {
		return nil, errors.New("goi: setup store is not bound to a window")
	}
	return b.rt.Call(name, args)
}

func (b *Bridge) Set(name string, v any) {
	if b != nil && b.rt.Set != nil {
		b.rt.Set(name, v)
	}
}

func (b *Bridge) Version() uint64 {
	if b == nil || b.rt.Version == nil {
		return 0
	}
	return b.rt.Version()
}

func (b *Bridge) Equal(a, c any) bool { return reflect.DeepEqual(a, c) }

func (b *Bridge) Effect(fn func(), deps ...any) {
	if b == nil || b.rt.Effect == nil {
		panic("goi: effect needs a setup instance")
	}
	b.rt.Effect(fn, deps...)
}

func (b *Bridge) Props() any {
	if b == nil || b.rt.Props == nil {
		return nil
	}
	return b.rt.Props()
}

func (b *Bridge) Store() any {
	if b == nil || b.rt.Store == nil {
		return nil
	}
	return b.rt.Store()
}

func (b *Bridge) Enter(props, store any) {
	if b != nil && b.rt.Enter != nil {
		b.rt.Enter(props, store)
	}
}

func (b *Bridge) State() any {
	if b == nil || b.rt.State == nil {
		return nil
	}
	return b.rt.State()
}

func (b *Bridge) EnterState(state any) {
	if b != nil && b.rt.EnterState != nil {
		b.rt.EnterState(state)
	}
}

func (b *Bridge) NodeCall(id, method string, args []any) {
	if b != nil && b.rt.NodeCall != nil {
		b.rt.NodeCall(id, method, args)
	}
}

func (b *Bridge) WindowCall(method string, args []any) {
	if b != nil && b.rt.WindowCall != nil {
		b.rt.WindowCall(method, args)
	}
}

func (b *Bridge) RouterCall(method string, args []any) string {
	if b != nil && b.rt.RouterCall != nil {
		return b.rt.RouterCall(method, args)
	}
	return ""
}

func (b *Bridge) Field(m map[string]any, name string) any { return rowField(m, name) }

type handlerRef interface {
	CallHandler([]any) (any, error)
}

func (b *Bridge) IsHandler(v any) bool {
	_, ok := v.(handlerRef)
	return ok
}

func (b *Bridge) CallHandler(v any, args []any) (any, error) {
	h, ok := v.(handlerRef)
	if !ok {
		return nil, errors.New("goi: the prop handler is not set")
	}
	return h.CallHandler(args)
}

func (b *Bridge) AsString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(v)
	}
}

func (b *Bridge) AsBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(x, "true")
	default:
		return v != nil
	}
}

func (b *Bridge) AsInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int8:
		return int(x)
	case int16:
		return int(x)
	case int32:
		return int(x)
	case int64:
		return int(x)
	case uint:
		return int(x)
	case uint8:
		return int(x)
	case uint16:
		return int(x)
	case uint32:
		return int(x)
	case uint64:
		return int(x)
	case uintptr:
		return int(x)
	case float64:
		return int(x)
	case float32:
		return int(x)
	}
	return 0
}

func (b *Bridge) AsFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int8:
		return float64(x)
	case int16:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint8:
		return float64(x)
	case uint16:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	}
	return 0
}

func (b *Bridge) AsUint32(v any) uint32 {
	switch x := v.(type) {
	case uint8:
		return uint32(x)
	case uint16:
		return uint32(x)
	case uint32:
		return x
	case uint:
		return uint32(x)
	case uint64:
		return uint32(x)
	case int:
		return uint32(x)
	case int8:
		return uint32(x)
	case int16:
		return uint32(x)
	case int32:
		return uint32(x)
	case int64:
		return uint32(x)
	case float64:
		return uint32(x)
	case float32:
		return uint32(x)
	}
	return 0
}

// NormalizeData turns a Go store value into the map/slice rows generated store
// converters expect.
func NormalizeData(v any) any { return storeDataValue(v) }

func storeDataValue(v any) any {
	if v == nil {
		return nil
	}
	switch v.(type) {
	case string, bool, int, int8, int16, int32, int64,
		uint, uint16, uint32, uint64, uintptr, float32, float64:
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
			if name := bridgeFieldName(f); name != "" {
				m[name] = storeDataValue(rv.Field(i).Interface())
			}
		}
		return m
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return v
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = storeDataValue(rv.Index(i).Interface())
		}
		return out
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return v
		}
		m := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			m[iter.Key().String()] = storeDataValue(iter.Value().Interface())
		}
		return m
	}
	return v
}

func rowField(m map[string]any, name string) any {
	if v, ok := m[name]; ok {
		return v
	}
	for k, v := range m {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return nil
}

func bridgeFieldName(f reflect.StructField) string {
	if tag, ok := f.Tag.Lookup("goi"); ok {
		name := strings.Split(tag, ",")[0]
		if name == "-" {
			return ""
		}
		if name != "" {
			return name
		}
	}
	if f.Name == "" {
		return ""
	}
	return strings.ToLower(f.Name[:1]) + f.Name[1:]
}

// Meta is the declaration metadata a release build precomputes from a setup
// block, so the runtime does not need the Go source after goi build strips it.
type Meta struct {
	Values []string
	Funcs  []string
	Hooks  bool
}

// Factory is one generated setup package registered into the binary.
type Factory struct {
	New    func(func() map[string]any) any
	Bridge *Bridge
	Meta   Meta
}

var (
	mu        sync.RWMutex
	factories = map[string]Factory{}
)

func RegisterCompiled(src string, newFn func(func() map[string]any) any, bridge *Bridge, meta ...Meta) {
	if src == "" || newFn == nil || bridge == nil {
		return
	}
	f := Factory{New: newFn, Bridge: bridge}
	if len(meta) > 0 {
		f.Meta = meta[0]
	}
	mu.Lock()
	factories[src] = f
	mu.Unlock()
}

func LookupCompiled(src string) (Factory, bool) {
	mu.RLock()
	f, ok := factories[src]
	mu.RUnlock()
	return f, ok
}
