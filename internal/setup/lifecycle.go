package setup

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"

	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/tree"
)

// A setup file may declare these to run when its instance appears and leaves.
// They are framework hooks, not design functions.

func setupHooks(code string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+code, 0)
	if err != nil {
		return false
	}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && gosetup.IsLifecycle(fn.Name.Name) {
			return true
		}
	}
	return false
}

// effector is a setup scope whose effect registrations the frame runs.
type effector interface {
	tickEffects() error
	clearEffects()
}

// Pump runs the effects of every mounted instance for this frame and reports the
// first callback that failed. An instance that is not mounted has none: its
// registrations went with onUnmount.
func (r *Registry) Pump() error {
	if r == nil || r.stopped {
		return nil
	}
	for _, sc := range r.order {
		if !r.mounted[sc] {
			continue
		}
		e, ok := sc.(effector)
		if !ok {
			continue
		}
		if err := e.tickEffects(); err != nil {
			return err
		}
	}
	return nil
}

// clearEffects drops the registrations of an instance that leaves the screen.
func (r *Registry) clearEffects(sc tree.SetupScope) {
	if e, ok := sc.(effector); ok {
		e.clearEffects()
	}
}

// lifecycle is implemented by every scope that can carry a mount or unmount
// hook. errScope does not: a file that failed to compile has nothing to run.
type lifecycle interface {
	hasHook(name string) bool
	callHook(name string) error
}

// Note creates the setup instance of a scope that is on screen, even when no
// expression reads its names, so a file with only a lifecycle hook still
// mounts.
func (r *Registry) Note(src, scope string) {
	if r == nil || !r.hookSrc[src] {
		return
	}
	r.For(src, scope)
}

// Start runs onMount for every instance created so far and for instances
// created later. post queues work on the UI goroutine; the caller runs it after
// the first frame, so loading never waits for a mount hook. onBeforeMount has
// already run: Bind runs it before the first frame.
func (r *Registry) Start(post func(func()), report func(error)) {
	if r == nil || r.started {
		return
	}
	r.started = true
	r.post = post
	r.report = report
	for _, sc := range r.order {
		if r.visibilityKnown && !r.visible[sc] {
			continue
		}
		r.schedule(sc)
	}
}

// Unmount runs onUnmount once for every started instance, newest first. It is
// idempotent and stays synchronous so cleanup finishes before teardown.
func (r *Registry) Unmount() {
	if r == nil || r.stopped {
		return
	}
	r.stopped = true
	for i := len(r.order) - 1; i >= 0; i-- {
		sc := r.order[i]
		if !r.mounted[sc] {
			continue
		}
		delete(r.mounted, sc)
		r.hook(sc, "onUnmount")
		r.clearEffects(sc)
	}
	r.post = nil
}

// track records a new instance and mounts it at once when Start has already
// run, which is the case for an instance a data fill creates later.
func (r *Registry) track(sc tree.SetupScope) {
	if sc == nil {
		return
	}
	r.order = append(r.order, sc)
	// A scope created after Bind is new to the tree, so its pre-mount hook runs
	// now; Bind covers the scopes that existed before it.
	if r.tr != nil {
		r.beforeMount(sc)
	}
	if r.started {
		r.schedule(sc)
	}
}

// beforeMount runs onBeforeMount once, before the instance's first frame. Bind
// runs it for the scopes built with the design; track and SetVisible run it for
// the ones a later fill or a condition adds.
func (r *Registry) beforeMount(sc tree.SetupScope) {
	if sc == nil || r.before[sc] {
		return
	}
	if r.visibilityKnown && !r.visible[sc] {
		return
	}
	r.before[sc] = true
	r.hook(sc, "onBeforeMount")
}

func (r *Registry) schedule(sc tree.SetupScope) {
	if sc == nil || !r.started || r.stopped || r.mounted[sc] || r.queued[sc] {
		return
	}
	if r.visibilityKnown && !r.visible[sc] {
		return
	}
	r.queued[sc] = true
	run := func() {
		delete(r.queued, sc)
		if r.stopped || r.mounted[sc] {
			return
		}
		if r.visibilityKnown && !r.visible[sc] {
			return
		}
		r.mounted[sc] = true
		r.hook(sc, "onMount")
	}
	if r.post != nil {
		r.post(run)
		return
	}
	run()
}

// SetVisible mounts an instance when its fragment is shown and unmounts it when
// a condition hides it. A hidden instance is not created until it is shown.
func (r *Registry) SetVisible(src, scope string, visible bool) {
	if r == nil || scope == "" {
		return
	}
	r.visibilityKnown = true
	key := scopeKey(src, scope)
	sc := r.scopes[key]
	if visible {
		if sc == nil {
			sc = r.For(src, scope)
		}
		if sc == nil {
			return
		}
		r.visible[sc] = true
		r.beforeMount(sc)
		if r.started {
			r.schedule(sc)
		}
		return
	}
	if sc == nil {
		return
	}
	r.visible[sc] = false
	delete(r.queued, sc)
	if r.mounted[sc] {
		delete(r.mounted, sc)
		r.hook(sc, "onUnmount")
		r.clearEffects(sc)
	}
	// A hidden instance runs onBeforeMount again before it is shown again, the
	// way onMount does.
	delete(r.before, sc)
}

func (r *Registry) hook(sc tree.SetupScope, name string) {
	h, ok := sc.(lifecycle)
	if !ok || !h.hasHook(name) {
		return
	}
	if err := h.callHook(name); err != nil && r.report != nil {
		r.report(err)
	}
}

func (e *errScope) hasHook(string) bool { return false }

func (e *errScope) callHook(string) error { return nil }

func (p *programInstance) field(name string) reflect.Value {
	switch name {
	case "onBeforeMount":
		return p.beforeMount
	case "onMount":
		return p.mount
	case "onUnmount":
		return p.unmount
	}
	return reflect.Value{}
}

func (p *programInstance) hasHook(name string) bool {
	f := p.field(name)
	return f.IsValid() && !f.IsNil()
}

func (p *programInstance) callHook(name string) error {
	f := p.field(name)
	if !f.IsValid() || f.IsNil() {
		return nil
	}
	restore := p.enter()
	defer restore()
	p.sync()
	if name == "onMount" {
		p.p.mounting = true
		defer func() { p.p.mounting = false }()
	}
	var callErr error
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				callErr = fmt.Errorf("setup %s: %v", name, rec)
			}
		}()
		f.Call(nil)
	}()
	return callErr
}

func (l *lazyScope) hasHook(name string) bool {
	if l.private != nil {
		return l.private.hasHook(name)
	}
	return l.base != nil && l.base.hasHook(name)
}

func (l *lazyScope) callHook(name string) error {
	sc, err := l.materialize()
	if err != nil {
		return err
	}
	return sc.callHook(name)
}

func (s *Scope) hasHook(name string) bool {
	fn, err := s.hookFn(name)
	return err == nil && fn.IsValid()
}

func (s *Scope) callHook(name string) error {
	fn, err := s.hookFn(name)
	if err != nil || !fn.IsValid() {
		return err
	}
	s.syncProps()
	if err := s.syncStore(); err != nil {
		return err
	}
	if s.writesStore {
		defer s.flushLocal()
	}
	if s.stateful[name] {
		defer func() { s.funcs = nil }()
	}
	var callErr error
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				callErr = fmt.Errorf("setup %s: %v", name, rec)
			}
		}()
		fn.Call(nil)
	}()
	return callErr
}

func (s *Scope) hookFn(name string) (reflect.Value, error) {
	if !gosetup.IsLifecycle(name) || s == nil || (s.names != nil && !s.names[name]) {
		return reflect.Value{}, nil
	}
	fn, ok := s.fn(name)
	if !ok {
		return reflect.Value{}, nil
	}
	t := fn.Type()
	if t.NumIn() != 0 || t.NumOut() != 0 {
		return reflect.Value{}, fmt.Errorf("setup %s must take no parameters and return nothing", name)
	}
	return fn, nil
}

// propGetter reads the props of one instance when setup code asks. The tree is
// bound after the build, so the getter is lazy: a prop may name a loop variable
// or a bridge value that changed since the node was built.
func (r *Registry) propGetter(scope string) func() map[string]any {
	return func() map[string]any {
		if r == nil || r.tr == nil || scope == "" {
			return nil
		}
		m := r.tr.InstanceProps(scope)
		if m == nil {
			return nil
		}
		out := make(map[string]any, len(m))
		for name, v := range m {
			if _, ok := v.(tree.HandlerRef); ok {
				out[name] = v // a handler keeps its call, not a map of fields
				continue
			}
			out[name] = storeDataValue(v)
		}
		return out
	}
}
