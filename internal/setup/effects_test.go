package setup

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

// mountedRegistry starts one setup file and mounts its instance, the way the
// frame loop does, and returns the registry and the instance.
func mountedRegistry(t *testing.T, src string) (*Registry, interface {
	Call(string, []any) (any, bool, error)
}) {
	t.Helper()
	f := parse(t, src)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	sc := r.For(f.Src, "")
	if sc == nil {
		t.Fatal("no setup instance")
	}
	var posts []func()
	r.Start(func(fn func()) { posts = append(posts, fn) }, func(err error) { t.Error(err) })
	for len(posts) > 0 {
		fn := posts[0]
		posts = posts[1:]
		fn()
	}
	c, ok := sc.(interface {
		Call(string, []any) (any, bool, error)
	})
	if !ok {
		t.Fatalf("%T does not expose Call", sc)
	}
	return r, c
}

// TestEffectFiresOnSetupValueChange is the whole feature: an effect registered in
// onMount runs when the setup variable it depends on changes, and not on mount.
func TestEffectFiresOnSetupValueChange(t *testing.T) {
	r, c := mountedRegistry(t, `setup {
	var name string
	var calls int

	func onMount() {
		effect(func() { calls++ }, &name)
	}
	func setName(v string) { name = v }
	func state() string { return fmt.Sprintf("%s/%d", name, calls) }
}

Window {}`)
	defer r.Unmount()

	if v, _, _ := c.Call("state", nil); v != "/0" {
		t.Fatalf("effect ran on mount: %v", v)
	}
	if _, _, err := c.Call("setName", []any{"Kaan"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := c.Call("state", nil); v != "Kaan/1" {
		t.Fatalf("after a change: %v", v)
	}
	// A pump with no change runs nothing.
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := c.Call("state", nil); v != "Kaan/1" {
		t.Fatalf("an unchanged pump fired the effect: %v", v)
	}
	// Unmount drops the registrations.
	r.Unmount()
	if _, _, err := c.Call("setName", []any{"Yine"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := c.Call("state", nil); v != "Yine/1" {
		t.Fatalf("an unmounted effect ran: %v", v)
	}
}

// TestEffectOnStoreField: a &store dependency follows a write from Go.
func TestEffectOnStoreField(t *testing.T) {
	f := parse(t, `store App { count float64 }
setup {
	var calls int
	func onMount() {
		effect(func() { calls++ }, &store.App.count)
	}
	func state() string { return fmt.Sprintf("%d", calls) }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("App", "count", 0.0)
	r.Bind(tr)
	sc := r.For(f.Src, "")
	var posts []func()
	r.Start(func(fn func()) { posts = append(posts, fn) }, func(err error) { t.Error(err) })
	for len(posts) > 0 {
		fn := posts[0]
		posts = posts[1:]
		fn()
	}
	c := sc.(interface {
		Call(string, []any) (any, bool, error)
	})
	if v, _, _ := c.Call("state", nil); v != "0" {
		t.Fatalf("effect ran on mount: %v", v)
	}
	tr.SetStoreData("App", "count", 1.0)
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := c.Call("state", nil); v != "1" {
		t.Fatalf("after a store write: %v", v)
	}
	r.Unmount()
}

// parseLoose parses a design the validator would report, so the runtime checks
// can be exercised on their own.
func parseLoose(t *testing.T, src string) *syntax.File {
	t.Helper()
	f, _ := syntax.ParseNamed([]byte(src), "Main.goi")
	if f == nil {
		t.Fatal("the design did not parse")
	}
	return f
}

// TestEffectPanicIsReported: a callback that panics is reported, and the frame
// goes on.
func TestEffectPanicIsReported(t *testing.T) {
	r, c := mountedRegistry(t, `setup {
	var name string
	var calls int

	func onMount() {
		effect(func() {
			calls++
			if name == "bad" {
				panic("boom")
			}
		}, &name)
	}
	func setName(v string) { name = v }
	func state() string { return fmt.Sprintf("%s/%d", name, calls) }
}

Window {}`)
	defer r.Unmount()

	if _, _, err := c.Call("setName", []any{"bad"}); err != nil {
		t.Fatal(err)
	}
	err := r.Pump()
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("pump error = %v, want the panic", err)
	}
	if v, _, _ := c.Call("state", nil); v != "bad/1" {
		t.Fatalf("the instance stopped: %v", v)
	}
}

// TestEffectRoundLimit: an effect that keeps changing its own dependency is
// stopped with a report instead of hanging the frame.
func TestEffectRoundLimit(t *testing.T) {
	r, c := mountedRegistry(t, `setup {
	var n float64
	var calls int

	func onMount() {
		effect(func() { n = n + 1; calls++ }, &n)
	}
	func poke() { n = 1 }
	func state() string { return fmt.Sprintf("%v/%d", n, calls) }
}

Window {}`)
	defer r.Unmount()
	if _, _, err := c.Call("poke", nil); err != nil {
		t.Fatal(err)
	}
	err := r.Pump()
	if err == nil || !strings.Contains(err.Error(), "rounds") {
		t.Fatalf("pump error = %v, want the round limit", err)
	}
}
