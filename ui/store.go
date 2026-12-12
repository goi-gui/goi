package ui

import (
	"fmt"
	"reflect"

	"github.com/goi-gui/goi/internal/tree"
)

// Store is a handle to one named store declared in a design. Get it from
// Window.Store and write its fields or register its handlers:
//
//	auth := w.Store("Auth")
//	auth.SetData("username", "ksckaan1")
//	auth.SetHandler("login", func() { openLogin() })
//
// A store declared in a page file is local to that page's elements, but its
// name is unique across the app, so Window.Store finds it as well.
type Store struct {
	w    *Window
	name string
}

// Store returns a handle to the named store. A store that does not exist is
// reported when a field is written or a handler is registered, so a Bind that
// runs before a page is loaded can still keep one handle.
func (w *Window) Store(name string) *Store {
	return &Store{w: w, name: name}
}

// HasStore reports whether the design declares the named store.
func (w *Window) HasStore(name string) bool {
	return w != nil && w.tree != nil && w.tree.HasStore(name)
}

// StoreNames lists the stores the loaded design declares, sorted.
func (w *Window) StoreNames() []string {
	if w == nil || w.tree == nil {
		return nil
	}
	return w.tree.StoreNames()
}

// Name is the store's declared name.
func (s *Store) Name() string {
	if s == nil {
		return ""
	}
	return s.name
}

// Get reads a store field into T, the way a map lookup does:
//
//	count, ok := w.Store("Counters").Get[int]("count")
//
// A missing store or field reports false. A value that cannot become T also
// reports false, so a design field that changed type is caught at the read.
func (s *Store) Get[T any](field string) (T, bool) {
	var zero T
	if s == nil || s.w == nil || s.w.tree == nil {
		return zero, false
	}
	v, ok := s.w.tree.Data(s.name + "." + field)
	if !ok {
		return zero, false
	}
	if v == nil {
		return zero, true
	}
	want := reflect.TypeFor[T]()
	rv := reflect.ValueOf(v)
	if rv.Type().AssignableTo(want) {
		return rv.Interface().(T), true
	}
	if numericKind(rv.Kind()) && numericKind(want.Kind()) {
		return rv.Convert(want).Interface().(T), true
	}
	switch want.Kind() {
	case reflect.Struct, reflect.Slice, reflect.Map, reflect.Pointer:
		// A declared shape or a Go struct read from a map still converts the
		// way a handler argument does.
		if rv, err := tree.StoreArg(v, want); err == nil {
			if out, ok := rv.Interface().(T); ok {
				return out, true
			}
		}
	}
	return zero, false
}

// SetData sets one store field and rebuilds the blocks that walk it. Call it
// from Bind or App.Post: it touches the tree. A hot reload carries the value
// into the new tree.
func (s *Store) SetData(field string, v any) {
	if s == nil || s.w == nil || s.w.tree == nil {
		return
	}
	if !s.w.tree.HasStoreField(s.name, field) {
		s.w.app.reportError(fmt.Errorf("goi: store %q has no field %q; declare it in a store block", s.name, field))
		return
	}
	s.w.tree.SetStoreData(s.name, field, v)
	if err := s.w.tree.Err(); err != nil {
		s.w.app.reportError(err)
	}
	s.w.app.markDirty(tree.DirtyLayout)
}

// SetHandler registers the Go function a store handler calls. The design
// declares the name and the parameter types; Go supplies the body. A call's
// arguments are evaluated when the event fires.
func (s *Store) SetHandler(handler string, fn any) error {
	if s == nil || s.w == nil || s.w.tree == nil {
		return fmt.Errorf("goi: no window to register handler %q on", handler)
	}
	if !s.w.tree.HasStore(s.name) {
		return fmt.Errorf("goi: no store %q; declare it in a store block or a %s.store.goi file", s.name, s.name)
	}
	return s.w.tree.SetStoreHandler(s.name+"."+handler, fn)
}

// Watch calls fn when the field is written with a value that differs from the
// one it last had. It returns a function that removes the watcher.
//
// A watcher runs on the UI goroutine when the next frame starts, not inside the
// write, so a frame that writes three fields calls each watcher once. A value
// written twice with the same contents does not fire. Hot reload drops every
// watcher with the tree it belonged to; Bind registers them again.
//
//	w.Store("Board").Watch("cards", func() { save() })
func (s *Store) Watch(field string, fn func()) func() {
	if s == nil || s.w == nil || s.w.tree == nil || fn == nil {
		return func() {}
	}
	if !s.w.tree.HasStoreField(s.name, field) {
		s.w.app.reportError(fmt.Errorf("goi: store %q has no field %q; declare it in a store block", s.name, field))
		return func() {}
	}
	return s.w.tree.WatchField(s.name+"."+field, fn)
}

// OnEachStore runs fn for every row a loop builds from a store list field, with
// the row's first element and the item itself. It is how a row gets a click
// handler:
//
//	ui.OnEachStore[*ui.ListItem](w.Store("Auth"), "posts", func(row *ui.ListItem, post Post) {
//		row.OnClick(func(ui.ClickEvent) { open(post) })
//	})
//
// The hook runs again for every rebuilt row, so it must be safe to call more
// than once. Rows that already exist are hooked when the call is made.
func OnEachStore[T Node, I any](s *Store, field string, fn func(T, I)) {
	if s == nil || s.w == nil || s.w.tree == nil || fn == nil {
		return
	}
	s.w.tree.OnEach(s.name+"."+field, func(n Node, item any) {
		row, ok := n.(T)
		if !ok {
			return
		}
		it, ok := item.(I)
		if !ok {
			return
		}
		fn(row, it)
	})
}

// numericKind reports a Go number kind, so an int field read as float64 and a
// design's float64 zero read as int both work.
func numericKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}
