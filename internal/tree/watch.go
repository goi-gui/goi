package tree

import (
	"fmt"
	"reflect"
)

// watchRounds bounds how many times a watcher may change a watched field within
// one frame, so two watchers writing each other's fields cannot hang a frame.
const watchRounds = 8

// fieldWatch is one Go-side watcher on a store field. last is the value the
// watcher was registered with, so the first write of a different value fires
// and a write of the same one does not.
type fieldWatch struct {
	fn   func()
	last any
}

// watchState is the set of watchers a tree carries. A design with none pays one
// nil check on every store write.
type watchState struct {
	byField map[string][]*fieldWatch
	// pending holds the fields written since the last drain, in the order they
	// were written, so watchers run in a predictable order.
	pending []string
	seen    map[string]bool
}

// WatchField calls fn when the named store field is written with a value that
// differs from the one it last had. The returned function removes the watcher;
// it is safe to call more than once and after the tree is replaced.
//
// A watcher runs on the UI goroutine when the frame drains, not inside the
// write, so a frame that writes three fields calls each watcher once.
func (t *Tree) WatchField(name string, fn func()) func() {
	if t == nil || fn == nil {
		return func() {}
	}
	if t.watchSet == nil {
		t.watchSet = &watchState{byField: map[string][]*fieldWatch{}, seen: map[string]bool{}}
	}
	w := &fieldWatch{fn: fn}
	if t.vars != nil {
		w.last = t.vars[name]
	}
	t.watchSet.byField[name] = append(t.watchSet.byField[name], w)
	return func() {
		if t == nil || t.watchSet == nil {
			return
		}
		list := t.watchSet.byField[name]
		for i, item := range list {
			if item != w {
				continue
			}
			t.watchSet.byField[name] = append(list[:i], list[i+1:]...)
			return
		}
	}
}

// noteWatch records a written field for the next drain.
func (t *Tree) noteWatch(name string) {
	if t == nil || t.watchSet == nil {
		return
	}
	if t.watchSet.seen[name] {
		return
	}
	t.watchSet.seen[name] = true
	t.watchSet.pending = append(t.watchSet.pending, name)
}

// DrainWatch runs the watchers of every field written since the last drain, and
// again while a watcher writes another field, up to watchRounds. It reports a
// set of watchers that keep changing each other's fields instead of looping.
func (t *Tree) DrainWatch() error {
	if t == nil || t.watchSet == nil {
		return nil
	}
	for round := 0; round < watchRounds; round++ {
		if len(t.watchSet.pending) == 0 {
			return nil
		}
		batch := t.watchSet.pending
		t.watchSet.pending = nil
		clear(t.watchSet.seen)
		for _, name := range batch {
			var current any
			if t.vars != nil {
				current = t.vars[name]
			}
			for _, w := range t.watchSet.byField[name] {
				if reflect.DeepEqual(w.last, current) {
					continue
				}
				w.last = current
				w.fn()
			}
		}
		if len(t.watchSet.pending) == 0 {
			t.watchSet.pending = batch[:0]
			return nil
		}
	}
	if len(t.watchSet.pending) > 0 {
		t.watchSet.pending = nil
		clear(t.watchSet.seen)
		return fmt.Errorf("goi: store watchers keep changing the fields they watch (stopped after %d rounds)", watchRounds)
	}
	return nil
}

// WatchCount reports the watchers registered on a field, for tests.
func (t *Tree) WatchCount(name string) int {
	if t == nil || t.watchSet == nil {
		return 0
	}
	return len(t.watchSet.byField[name])
}
