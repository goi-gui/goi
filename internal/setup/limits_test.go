package setup

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

func parseErr(src []byte) (*syntax.File, syntax.Diagnostics) {
	return syntax.ParseNamed(src, "Main.goi")
}

// TestSetupCompositeArguments: a function called from the design takes a
// slice, a map, a shape and variadic primitives, which the runtime converts
// from the values a row or a bridge field holds.
func TestSetupCompositeArguments(t *testing.T) {
	f := parse(t, `type Row struct { Name string }
setup {
	func first(xs []string) string { return xs[0] }
	func total(m map[string]int) int { return m["a"] }
	func name(r Row) string { return r.Name }
	func rows(rs []Row) string { return rs[0].Name }
	func join(sep string, xs ...string) string {
		out := ""
		for _, x := range xs { out += sep + x }
		return out
	}
}
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	sc := r.For(f.Src, "")
	if sc == nil {
		t.Fatal(r.Err())
	}
	for _, tc := range []struct {
		name string
		args []any
		want any
	}{
		{"first", []any{[]any{"a", "b"}}, "a"},
		{"total", []any{map[string]any{"a": float64(3)}}, float64(3)},
		{"name", []any{map[string]any{"Name": "Kaan"}}, "Kaan"},
		{"rows", []any{[]any{map[string]any{"Name": "A"}}}, "A"},
		{"join", []any{"-", "a", "b"}, "-a-b"},
	} {
		got, found, err := sc.Call(tc.name, tc.args)
		if err != nil || !found || fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s = %#v, found %v, err %v; want %#v", tc.name, got, found, err, tc.want)
		}
	}
}

// TestSetupVariadicWithStateMethod: the generated program accepts a variadic
// setup function beside a method that reads setup state.
func TestSetupVariadicWithStateMethod(t *testing.T) {
	f := parse(t, `setup {
	var n = 1
	type box struct{}
	func (b box) one() int { return n }
	func sum(xs ...int) int {
		total := 0
		for _, x := range xs { total += x }
		return total
	}
}
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatalf("a state-reading method stayed on the fallback: %v", r.Err())
	}
	sc := r.For(f.Src, "")
	got, _, err := sc.Call("sum", []any{float64(1), float64(2), float64(3)})
	if err != nil || fmt.Sprint(got) != "6" {
		t.Fatalf("sum = %v, %v", got, err)
	}
}

// TestBridgeVariadicHandler calls a variadic bridge handler from setup, which
// exercises the generated bridge method and the runtime call conversion.
func TestBridgeVariadicHandler(t *testing.T) {
	f := parse(t, `store Test { all(ids ...string) }
setup { func runIt() { store.Test.all("a", "b") } }
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	var got []string
	if err := tr.SetStoreHandler("Test.all", func(ids ...string) { got = ids }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.For(f.Src, "").Call("runIt", nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "a,b" {
		t.Fatalf("variadic handler got %v", got)
	}
}

// TestSetupBridgeErrorIsReported: a missing handler called from setup returns
// an error instead of panicking out of the generated program.
func TestSetupBridgeErrorIsReported(t *testing.T) {
	f := parse(t, `store Test { missing() }
setup { func runIt() { store.Test.missing() } }
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	_, _, err = r.For(f.Src, "").Call("runIt", nil)
	if err == nil || !strings.Contains(err.Error(), "no handler") {
		t.Fatalf("call error = %v", err)
	}
}

// TestSetupDeclarationLimits reports the declarations the framework cannot
// express instead of falling back silently.
func TestSetupDeclarationLimits(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"hook parameter", `setup { func onMount(x int) {} }
Window {}`, "onMount must take no parameters"},
		{"hook result", `setup { func onUnmount() bool { return true } }
Window {}`, "onUnmount must take no parameters"},
		{"generic function", `setup { func id[T any](v T) T { return v } }
Window {}`, "is generic"},
		{"reserved name", `setup { var value = 1 }
Window {}`, "collides with the generated program"},
		{"generated prefix", `setup { func goiConv0() {} }
Window {}`, "collides with the generated program"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, diag := parseErr([]byte(tc.src))
			if !diag.Empty() {
				t.Fatalf("parse: %v", diag)
			}
			_, err := New(f.Setups, f.Stores, f.Shapes)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("New error = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestSetupFunctionRange: a setup function that returns a list drives a range
// at build time, like a setup value.
func TestSetupFunctionRange(t *testing.T) {
	f := parse(t, `setup {
	func rows() []string { return []string{"a", "b"} }
}
Window { Column { for _, v := range rows() { Text { text: v } } } }`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	tr.ApplyExpressions()
	var texts []string
	for _, n := range tr.All() {
		if tx, ok := n.(*tree.Text); ok {
			texts = append(texts, tx.Text.Get())
		}
	}
	if strings.Join(texts, ",") != "a,b" {
		t.Fatalf("texts = %v", texts)
	}
}

func TestSetupGeneratedLocalNamesCollide(t *testing.T) {
	for _, name := range []string{"flush", "flushLocal", "syncProps", "syncStore", "setupCall", "rawCall", "inline", "goiProps", "goiNode", "goiWindow", "goiCurrentProps"} {
		src := `setup { var ` + name + ` = 1 }
Window {}`
		f, diag := parseErr([]byte(src))
		if !diag.Empty() {
			t.Fatalf("%s parse: %v", name, diag)
		}
		if _, err := New(f.Setups, f.Stores, f.Shapes); err == nil || !strings.Contains(err.Error(), "collides with the generated program") {
			t.Errorf("setup var %s error = %v, want a collision", name, err)
		}
	}
}
