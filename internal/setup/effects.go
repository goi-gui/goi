package setup

import (
	"fmt"
	"reflect"
)

// effectRounds bounds how many times the effects of one instance may chain
// within a frame, so two effects writing each other's values cannot hang it.
const effectRounds = 8

// effectDep is one watched value: the address setup code passed with &, and the
// value it held when the effects last ran.
type effectDep struct {
	ptr  reflect.Value
	last any
}

// effect is one registration: a callback and the values it depends on.
type effect struct {
	fn   func()
	deps []*effectDep
}

// effects are the watch registrations of one setup instance. A page and each
// fragment instance have their own, so an instance that unmounts drops only its
// own.
type effects struct {
	list    []*effect
	running bool
}

// register adds a callback over the addresses setup code passed. A dependency
// that is not an address — what `effect(fn, name)` is — is refused here as well
// as by the editor.
func (e *effects) register(fn func(), deps ...any) error {
	if fn == nil {
		return fmt.Errorf("effect needs a function")
	}
	if len(deps) == 0 {
		return fmt.Errorf("effect needs at least one dependency, written as &name")
	}
	entry := &effect{fn: fn}
	for _, d := range deps {
		v := reflect.ValueOf(d)
		if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
			return fmt.Errorf("effect dependencies are addresses: write &name")
		}
		entry.deps = append(entry.deps, &effectDep{ptr: v, last: v.Elem().Interface()})
	}
	e.list = append(e.list, entry)
	return nil
}

// tick runs the callbacks whose dependencies changed, once per frame, and again
// while a callback changes another watched value, up to effectRounds. A panic
// from interpreted code is reported instead of reaching the frame loop.
func (e *effects) tick() error {
	if e == nil || e.running || len(e.list) == 0 {
		return nil
	}
	e.running = true
	defer func() { e.running = false }()
	var firstErr error
	for round := 0; round < effectRounds; round++ {
		changed := false
		for _, entry := range e.list {
			hit := false
			for _, d := range entry.deps {
				cur := d.ptr.Elem().Interface()
				if reflect.DeepEqual(cur, d.last) {
					continue
				}
				d.last = cur
				hit = true
			}
			if !hit {
				continue
			}
			changed = true
			if err := e.call(entry); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if !changed {
			return firstErr
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return fmt.Errorf("goi: an effect keeps changing the value it depends on (stopped after %d rounds)", effectRounds)
}

// call runs one callback and turns a panic from interpreted code into an error.
func (e *effects) call(entry *effect) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("setup effect: %v", rec)
		}
	}()
	entry.fn()
	return nil
}

// clear drops every registration; an unmounted instance watches nothing.
func (e *effects) clear() {
	if e == nil {
		return
	}
	e.list = nil
}

// count reports the registrations, for tests.
func (e *effects) count() int {
	if e == nil {
		return 0
	}
	return len(e.list)
}
